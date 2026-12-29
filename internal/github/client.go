// Package github is the GitHub Source: the issues of one repo are its Tasks, and orka's own issue comments hold its Run Records.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jasondilworth56/orka/internal/gittrack"
	"github.com/jasondilworth56/orka/internal/settings"
)

// APIBase is the GitHub REST API that orka talks to.
const APIBase = "https://api.github.com"

const (
	requestTimeout = 30 * time.Second
	maxReplySize   = 16 << 20
)

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// Response is one reply from GitHub.
type Response struct {
	Status int
	ETag   string
	// Next is the URL of the next page, from the Link header, or empty on the last page.
	Next string
	Body []byte
}

// Client sends one REST request to GitHub. The path is relative to the API base, or a Next URL from an earlier reply.
// With an etag, a reply of 304 means that nothing changed, and it costs no rate limit.
type Client interface {
	Do(method, path string, body any, etag string) (Response, error)
}

// RateLimitError says that GitHub asked orka to wait.
type RateLimitError struct {
	Until time.Time
}

func (limited *RateLimitError) Error() string {
	return "GitHub asked orka to wait until " + limited.Until.Format("15:04:05")
}

// httpClient talks to the REST API with Go's own HTTP client.
type httpClient struct {
	base *url.URL
	// token gives the token for the next request, such as an app installation token that orka makes again before it expires.
	token func() (string, error)
	http  *http.Client

	mutex       sync.Mutex
	pausedUntil time.Time
	// pause is the wait after a limit reply that gives no time. It doubles each time, and resets after a reply that is not a limit.
	pause time.Duration
}

// firstPause is GitHub's advice for a secondary rate limit that gives no wait time.
const firstPause = time.Minute

// NewClient gives a client with the token from GH_TOKEN or GITHUB_TOKEN, or else from `gh auth token`.
func NewClient() (Client, error) {
	base, err := apiBase()
	if err != nil {
		return nil, err
	}
	token, err := findToken(tokenHost(base.Hostname()))
	if err != nil {
		return nil, err
	}
	return NewClientFor(base.String(), token)
}

// apiBase gives the API base from GITHUB_API_URL, or else APIBase, with a slash at the end.
func apiBase() (*url.URL, error) {
	// GITHUB_API_URL is the name that GitHub itself uses, such as for GitHub Enterprise.
	base := APIBase
	if fromEnvironment := os.Getenv("GITHUB_API_URL"); fromEnvironment != "" {
		base = fromEnvironment
	}
	parsed, err := url.Parse(strings.TrimSuffix(base, "/") + "/")
	if err != nil || (parsed.Scheme != "https" && !isLoopback(parsed.Hostname())) {
		return nil, fmt.Errorf("the GitHub API %q must use https", base)
	}
	return parsed, nil
}

// tokenHost gives the host whose token gh keeps for an API host: github.com for api.github.com, or the host itself.
func tokenHost(apiHost string) string {
	if apiHost == "api.github.com" {
		return "github.com"
	}
	return apiHost
}

// isLoopback reports whether host is this machine, where plain HTTP cannot leak the token, such as a test server.
func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// NewClientFor gives a client for another API base, such as a test server.
func NewClientFor(base, token string) (Client, error) {
	return newHTTPClient(base, func() (string, error) { return token, nil })
}

// newHTTPClient gives a client for base that asks token for the token of each request.
func newHTTPClient(base string, token func() (string, error)) (*httpClient, error) {
	parsed, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	client := &httpClient{base: parsed, token: token}
	client.http = &http.Client{
		Timeout: requestTimeout,
		// The token must never reach another host, so orka follows no redirect there.
		CheckRedirect: func(request *http.Request, _ []*http.Request) error {
			if !client.sameHost(request.URL) {
				return errors.New("GitHub redirected orka to another host")
			}
			return nil
		},
	}
	return client, nil
}

// findToken gives the GitHub token that gh would use for host.
func findToken(host string) (string, error) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(name)); token != "" {
			return token, nil
		}
	}
	output, err := exec.Command("gh", "auth", "token", "--hostname", host).Output() //nolint:gosec // The host comes from the API URL, and gh takes it as a value.
	if token := strings.TrimSpace(string(output)); err == nil && token != "" {
		return token, nil
	}
	return "", errors.New("no GitHub token: set GITHUB_TOKEN, or sign in with gh auth login")
}

// sameHost reports whether target has the scheme and host of the API base.
func (client *httpClient) sameHost(target *url.URL) bool {
	return target.Scheme == client.base.Scheme && target.Host == client.base.Host
}

// Do sends one request. It refuses a URL on another host, and every request while GitHub has asked orka to wait.
func (client *httpClient) Do(method, path string, body any, etag string) (Response, error) {
	client.mutex.Lock()
	pausedUntil := client.pausedUntil
	client.mutex.Unlock()
	if time.Now().Before(pausedUntil) {
		return Response{}, &RateLimitError{Until: pausedUntil}
	}
	target, err := client.base.Parse(strings.TrimPrefix(path, "/"))
	if err != nil {
		return Response{}, err
	}
	if !client.sameHost(target) {
		return Response{}, fmt.Errorf("orka refuses a GitHub link to another host: %s", target.Host)
	}
	request, err := client.newRequest(method, target, body, etag)
	if err != nil {
		return Response{}, err
	}
	reply, err := client.http.Do(request)
	if err != nil {
		return Response{}, fmt.Errorf("GitHub %s %s: %w", method, target.Path, err)
	}
	defer reply.Body.Close()
	content, err := io.ReadAll(io.LimitReader(reply.Body, maxReplySize+1))
	if err != nil {
		return Response{}, err
	}
	// A reply cut short would fail to decode on every pass, so a reply that is too large is an error that says so.
	if len(content) > maxReplySize {
		return Response{}, fmt.Errorf("GitHub %s %s: the reply is larger than %d bytes", method, target.Path, maxReplySize)
	}
	response := Response{Status: reply.StatusCode, ETag: reply.Header.Get("ETag"), Body: content}
	if match := nextLink.FindStringSubmatch(reply.Header.Get("Link")); match != nil {
		response.Next = match[1]
	}
	if limited := client.rateLimited(reply, content); limited != nil {
		return response, limited
	}
	client.mutex.Lock()
	client.pause = 0
	client.mutex.Unlock()
	if reply.StatusCode >= 400 {
		return response, fmt.Errorf("GitHub %s %s: %d %s", method, target.Path, reply.StatusCode, gitHubMessage(content))
	}
	return response, nil
}

// newRequest builds a request with orka's headers and the body as JSON.
func (client *httpClient) newRequest(method string, target *url.URL, body any, etag string) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	token, err := client.token()
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(context.Background(), method, target.String(), reader)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}
	return request, nil
}

// rateLimited gives a RateLimitError, and pauses the client, when GitHub's reply asks orka to wait.
// A 403 can also mean "no permission", so it counts only with a wait header or a message about a rate limit.
func (client *httpClient) rateLimited(reply *http.Response, content []byte) *RateLimitError {
	limitHeaders := reply.Header.Get("Retry-After") != "" || reply.Header.Get("X-RateLimit-Remaining") == "0"
	switch {
	case reply.StatusCode == http.StatusTooManyRequests:
	case reply.StatusCode == http.StatusForbidden && (limitHeaders || strings.Contains(strings.ToLower(gitHubMessage(content)), "rate limit")):
	default:
		return nil
	}
	var until time.Time
	if seconds, err := strconv.Atoi(reply.Header.Get("Retry-After")); err == nil {
		until = time.Now().Add(time.Duration(seconds) * time.Second)
	} else if reply.Header.Get("X-RateLimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(reply.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			until = time.Unix(reset, 0)
		}
	}
	client.mutex.Lock()
	defer client.mutex.Unlock()
	if until.IsZero() {
		// GitHub's secondary limit can come with no wait time. Its advice is to wait a minute, and longer each time.
		client.pause = max(firstPause, 2*client.pause)
		until = time.Now().Add(client.pause)
	}
	client.pausedUntil = until
	return &RateLimitError{Until: until}
}

// gitHubMessage gives the message field of a GitHub error reply, or a short part of the reply.
func gitHubMessage(content []byte) string {
	var reply struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(content, &reply) == nil && reply.Message != "" {
		return reply.Message
	}
	return strings.TrimSpace(string(content[:min(len(content), 200)]))
}

var remoteForms = []*regexp.Regexp{
	regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+?)(?:\.git)?/?$`),
	regexp.MustCompile(`^git@github\.com:([^/]+/[^/]+?)(?:\.git)?$`),
	regexp.MustCompile(`^ssh://git@github\.com/([^/]+/[^/]+?)(?:\.git)?/?$`),
}

// RepoFromRemote reads owner/name from git remote origin in projectFolder.
func RepoFromRemote(projectFolder string) (string, error) {
	output, err := gittrack.Command(projectFolder, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", errors.New("no git remote origin: give source.repo as owner/name")
	}
	return ParseRemote(strings.TrimSpace(string(output)))
}

// ParseRemote gives owner/name from a GitHub remote URL in the https, scp or ssh form.
func ParseRemote(remote string) (string, error) {
	for _, form := range remoteForms {
		if match := form.FindStringSubmatch(remote); match != nil && settings.IsRepo(match[1]) {
			return match[1], nil
		}
	}
	return "", fmt.Errorf("git remote origin %q is not a GitHub repo: give source.repo as owner/name", remote)
}

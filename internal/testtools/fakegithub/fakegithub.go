// Package fakegithub is a GitHub REST API in memory, for orka's tests. It serves only the calls that orka makes,
// with paging, ETags and 304s as GitHub gives them.
package fakegithub

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Repo is the one repo that the server holds.
const Repo = "owner/project"

const (
	// AppID is the ID of the GitHub App that InstallApp installs on Repo.
	AppID = 4242
	// AppLogin is the login of the GitHub App, which its comments and issues get.
	AppLogin       = "orka[bot]"
	appSlug        = "orka"
	installationID = 77
	tokenPrefix    = "installation-token-"
)

// Issue is one issue on the server.
type Issue struct {
	Number            int      `json:"number"`
	Title             string   `json:"title"`
	Body              string   `json:"body"`
	State             string   `json:"state"`
	StateReason       string   `json:"state_reason,omitempty"`
	Labels            []string `json:"-"`
	AuthorAssociation string   `json:"author_association"`
	Author            string   `json:"-"`
	PullRequest       bool     `json:"-"`
	BlockedBy         int      `json:"-"`
	SubIssues         int      `json:"-"`
	SubIssuesDone     int      `json:"-"`
	// Parent is the number of the issue that this issue is a sub-issue of, or zero.
	Parent    int       `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

// Comment is one issue comment on the server.
type Comment struct {
	ID        int64
	Issue     int
	Body      string
	Login     string
	UpdatedAt time.Time
}

// Server is the fake API.
type Server struct {
	*httptest.Server
	// Login is the account of the token. Comments that the Source posts get it.
	Login string
	// PageSize is the number of items on one page.
	PageSize int

	// Permissions gives the repo permission of each login, such as "read" or "write", for the collaborator call.
	Permissions map[string]string
	// SecondaryLimit makes every call give a 403 secondary rate limit with no wait header, while it is true.
	SecondaryLimit bool
	// TokenLife is how long an installation token of the app lasts: one hour, as on GitHub, unless the test sets otherwise.
	TokenLife time.Duration
	// GitFolder is a bare git repo that holds the branches of the pull requests.
	GitFolder string
	// MergeMethods are the merge methods that the repo allows: all three, unless the test sets otherwise.
	MergeMethods []string

	appKey *rsa.PublicKey
	// tokens gives the time when each installation token expires.
	tokens map[string]time.Time

	mutex        sync.Mutex
	issues       map[int]*Issue
	pulls        map[int]*PullRequest
	comments     map[int64]*Comment
	nextComment  int64
	loseNextPost bool
	requests     []string
}

// databaseID gives the id of an issue, which GitHub keeps apart from its number. The sub-issues call takes this id.
func databaseID(number int) int64 {
	return int64(number) + 5000
}

var labelPath = regexp.MustCompile(`^/repos/` + regexp.QuoteMeta(Repo) + `/issues/(\d+)/labels/(.+)$`)

// New starts a server with no issues. The test closes it when it ends.
func New() *Server {
	server := &Server{
		Login: "orka-bot", PageSize: 100, Permissions: map[string]string{}, TokenLife: time.Hour, MergeMethods: []string{"merge", "squash", "rebase"},
		issues: map[int]*Issue{}, pulls: map[int]*PullRequest{}, comments: map[int64]*Comment{}, nextComment: 1000, tokens: map[string]time.Time{},
	}
	server.Server = httptest.NewServer(http.HandlerFunc(server.serve))
	return server
}

// InstallApp makes a GitHub App with a new key, installs it on Repo, and gives its private key in PEM, as GitHub does.
func (server *Server) InstallApp() []byte {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.appKey = &key.PublicKey
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

// TokensMade gives the number of installation tokens that the app asked for.
func (server *Server) TokensMade() int {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return len(server.tokens)
}

// AddIssue puts an issue on the server, open and by the owner unless the test sets otherwise.
func (server *Server) AddIssue(issue Issue) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	if issue.State == "" {
		issue.State = "open"
	}
	if issue.AuthorAssociation == "" {
		issue.AuthorAssociation = "OWNER"
	}
	issue.UpdatedAt = time.Now()
	server.issues[issue.Number] = &issue
}

// AddComment puts a comment on an issue, as the given login.
func (server *Server) AddComment(number int, login, body string) int64 {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.nextComment++
	server.comments[server.nextComment] = &Comment{ID: server.nextComment, Issue: number, Body: body, Login: login, UpdatedAt: time.Now()}
	return server.nextComment
}

// DeleteComment removes a comment, as a person can on GitHub.
func (server *Server) DeleteComment(id int64) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	delete(server.comments, id)
}

// LoseNextPost makes the server do the next POST but give an error, as when a reply is lost.
func (server *Server) LoseNextPost() {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.loseNextPost = true
}

// GetIssue gives a copy of an issue.
func (server *Server) GetIssue(number int) Issue {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return *server.issues[number]
}

// Comments gives copies of the comments on an issue, in order.
func (server *Server) Comments(number int) []Comment {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	var found []Comment
	for _, each := range server.comments {
		if each.Issue == number {
			found = append(found, *each)
		}
	}
	slices.SortFunc(found, func(first, second Comment) int { return int(first.ID - second.ID) })
	return found
}

// Requests gives each request that the server got, as "METHOD path".
func (server *Server) Requests() []string {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return slices.Clone(server.requests)
}

func (server *Server) serve(writer http.ResponseWriter, request *http.Request) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.requests = append(server.requests, request.Method+" "+request.URL.RequestURI())
	if request.Header.Get("Authorization") == "" {
		http.Error(writer, `{"message":"Requires authentication"}`, http.StatusUnauthorized)
		return
	}
	if server.SecondaryLimit {
		http.Error(writer, `{"message":"You have exceeded a secondary rate limit."}`, http.StatusForbidden)
		return
	}
	base := "/repos/" + Repo
	path := request.URL.EscapedPath()
	token := strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")
	if path == "/app" || strings.HasPrefix(path, "/app/") || path == base+"/installation" {
		server.serveApp(writer, request, path, token)
		return
	}
	login, known := server.loginOf(token)
	if !known {
		http.Error(writer, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	if server.servePulls(writer, request, path) {
		return
	}
	switch {
	case request.Method == "GET" && path == base:
		server.writeJSON(writer, request, map[string]any{"full_name": Repo, "default_branch": "main",
			"allow_merge_commit": slices.Contains(server.MergeMethods, "merge"), "allow_squash_merge": slices.Contains(server.MergeMethods, "squash"),
			"allow_rebase_merge": slices.Contains(server.MergeMethods, "rebase")})
	case request.Method == "GET" && path == "/user" && login == AppLogin:
		http.Error(writer, `{"message":"Resource not accessible by integration"}`, http.StatusForbidden)
	case request.Method == "GET" && path == "/user":
		server.writeJSON(writer, request, map[string]string{"login": server.Login})
	case request.Method == "GET" && strings.HasPrefix(path, base+"/collaborators/") && strings.HasSuffix(path, "/permission"):
		login, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(path, base+"/collaborators/"), "/permission"))
		permission, known := server.Permissions[login]
		if !known {
			http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		server.writeJSON(writer, request, map[string]string{"permission": permission})
	case request.Method == "GET" && path == base+"/issues":
		server.listIssues(writer, request)
	case request.Method == "POST" && path == base+"/issues":
		server.createIssue(writer, request, login)
	case request.Method == "GET" && path == base+"/issues/comments":
		server.listComments(writer, request, 0)
	case labelPath.MatchString(path) && request.Method == "DELETE":
		match := labelPath.FindStringSubmatch(path)
		name, _ := url.PathUnescape(match[2])
		server.removeLabel(writer, request, atoi(match[1]), name)
	default:
		server.serveIssue(writer, request, strings.TrimPrefix(path, base+"/issues/"), login)
	}
}

// loginOf gives the login of a token: the app for an installation token, and Login for any other token.
// It reports false for an installation token that expired or that the server never made.
func (server *Server) loginOf(token string) (string, bool) {
	if !strings.HasPrefix(token, tokenPrefix) {
		return server.Login, true
	}
	expires, made := server.tokens[token]
	return AppLogin, made && time.Now().Before(expires)
}

// serveApp serves the calls that need the app's own JSON Web Token: the app, its installation on Repo, and new installation tokens.
func (server *Server) serveApp(writer http.ResponseWriter, request *http.Request, path, token string) {
	if server.appKey == nil || !server.validAppToken(token) {
		http.Error(writer, `{"message":"A JSON web token could not be decoded"}`, http.StatusUnauthorized)
		return
	}
	switch {
	case request.Method == "GET" && path == "/app":
		server.writeJSON(writer, request, map[string]any{"id": AppID, "slug": appSlug})
	case request.Method == "GET" && path == "/repos/"+Repo+"/installation":
		server.writeJSON(writer, request, map[string]any{"id": installationID})
	case request.Method == "POST" && path == fmt.Sprintf("/app/installations/%d/access_tokens", installationID):
		made := fmt.Sprintf("%s%d", tokenPrefix, len(server.tokens)+1)
		expires := time.Now().Add(server.TokenLife)
		server.tokens[made] = expires
		writer.WriteHeader(http.StatusCreated)
		server.writeJSON(writer, request, map[string]any{"token": made, "expires_at": expires.UTC().Format(time.RFC3339)})
	default:
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
	}
}

// validAppToken reports whether token is a JSON Web Token that the app's key signed, for the app, and not expired.
func (server *Server) validAppToken(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(server.appKey, crypto.SHA256, digest[:], signature) != nil {
		return false
	}
	encoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Issuer  string `json:"iss"`
		Expires int64  `json:"exp"`
	}
	if err != nil || json.Unmarshal(encoded, &claims) != nil {
		return false
	}
	return claims.Issuer == strconv.Itoa(AppID) && time.Now().Before(time.Unix(claims.Expires, 0))
}

// serveIssue serves the calls under /issues/N and /issues/comments/ID.
func (server *Server) serveIssue(writer http.ResponseWriter, request *http.Request, rest, login string) {
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 2 && parts[0] == "comments" && request.Method == "PATCH":
		server.editComment(writer, request, int64(atoi(parts[1])), login)
	case len(parts) == 1 && request.Method == "GET":
		if issue := server.issues[atoi(parts[0])]; issue != nil {
			server.writeJSON(writer, request, server.issueJSON(issue))
			return
		}
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
	case len(parts) == 1 && request.Method == "PATCH":
		server.editIssue(writer, request, atoi(parts[0]))
	case len(parts) == 2 && parts[1] == "sub_issues" && request.Method == "POST":
		server.addSubIssue(writer, request, atoi(parts[0]))
	case len(parts) == 2 && parts[1] == "labels" && request.Method == "POST":
		server.addLabels(writer, request, atoi(parts[0]))
	case len(parts) == 2 && parts[1] == "comments" && request.Method == "GET":
		server.listComments(writer, request, atoi(parts[0]))
	case len(parts) == 2 && parts[1] == "comments" && request.Method == "POST":
		server.createComment(writer, request, atoi(parts[0]), login)
	default:
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
	}
}

func (server *Server) issueJSON(issue *Issue) map[string]any {
	labels := []map[string]string{}
	for _, name := range issue.Labels {
		labels = append(labels, map[string]string{"name": name})
	}
	encoded := map[string]any{
		"id": databaseID(issue.Number), "number": issue.Number, "html_url": fmt.Sprintf("%s/%s/issues/%d", server.URL, Repo, issue.Number), "title": issue.Title, "body": issue.Body, "state": issue.State, "labels": labels,
		"author_association": issue.AuthorAssociation, "updated_at": issue.UpdatedAt.UTC().Format(time.RFC3339),
		"user":                       map[string]string{"login": issue.Author},
		"issue_dependencies_summary": map[string]int{"blocked_by": issue.BlockedBy},
		"sub_issues_summary":         map[string]int{"total": issue.SubIssues, "completed": issue.SubIssuesDone},
	}
	if issue.StateReason != "" {
		encoded["state_reason"] = issue.StateReason
	}
	if issue.PullRequest {
		encoded["pull_request"] = map[string]string{}
	}
	return encoded
}

func (server *Server) listIssues(writer http.ResponseWriter, request *http.Request) {
	state := request.URL.Query().Get("state")
	since, _ := time.Parse(time.RFC3339, request.URL.Query().Get("since"))
	var numbers []int
	for number, issue := range server.issues {
		if (state == "all" || issue.State == state) && !issue.UpdatedAt.Before(since) {
			numbers = append(numbers, number)
		}
	}
	slices.Sort(numbers)
	items := []any{}
	for _, number := range numbers {
		items = append(items, server.issueJSON(server.issues[number]))
	}
	server.writePage(writer, request, items)
}

func (server *Server) listComments(writer http.ResponseWriter, request *http.Request, number int) {
	since, _ := time.Parse(time.RFC3339, request.URL.Query().Get("since"))
	var found []*Comment
	for _, each := range server.comments {
		if (number == 0 || each.Issue == number) && !each.UpdatedAt.Before(since) {
			found = append(found, each)
		}
	}
	slices.SortFunc(found, func(first, second *Comment) int { return int(first.ID - second.ID) })
	items := []any{}
	for _, each := range found {
		items = append(items, map[string]any{
			"id": each.ID, "body": each.Body, "user": map[string]string{"login": each.Login},
			"issue_url": fmt.Sprintf("%s/repos/%s/issues/%d", server.URL, Repo, each.Issue),
		})
	}
	server.writePage(writer, request, items)
}

// writePage writes one page of items, with a Link header to the next page, an ETag, and a 304 if the ETag matches.
func (server *Server) writePage(writer http.ResponseWriter, request *http.Request, items []any) {
	pageNumber := max(atoi(request.URL.Query().Get("page")), 1)
	start := min((pageNumber-1)*server.PageSize, len(items))
	end := min(start+server.PageSize, len(items))
	if end < len(items) {
		next := *request.URL
		query := next.Query()
		query.Set("page", strconv.Itoa(pageNumber+1))
		next.RawQuery = query.Encode()
		writer.Header().Set("Link", fmt.Sprintf(`<%s%s>; rel="next"`, server.URL, next.RequestURI()))
	}
	server.writeJSON(writer, request, items[start:end])
}

// writeJSON writes a reply with a weak ETag, or a 304 with no body and no Link header when the ETag matches, as GitHub does.
func (server *Server) writeJSON(writer http.ResponseWriter, request *http.Request, value any) {
	encoded, _ := json.Marshal(value)
	sum := sha256.Sum256(encoded)
	etag := `W/"` + hex.EncodeToString(sum[:8]) + `"`
	if request.Header.Get("If-None-Match") == etag {
		writer.Header().Del("Link")
		writer.WriteHeader(http.StatusNotModified)
		return
	}
	writer.Header().Set("ETag", etag)
	writer.Header().Set("Content-Type", "application/json")
	_, _ = writer.Write(encoded)
}

func (server *Server) editIssue(writer http.ResponseWriter, request *http.Request, number int) {
	issue := server.issues[number]
	var change struct {
		State       string `json:"state"`
		StateReason string `json:"state_reason"`
	}
	if issue == nil || json.NewDecoder(request.Body).Decode(&change) != nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	issue.State, issue.StateReason = change.State, change.StateReason
	issue.UpdatedAt = time.Now()
	server.writeJSON(writer, request, server.issueJSON(issue))
}

func (server *Server) addLabels(writer http.ResponseWriter, request *http.Request, number int) {
	issue := server.issues[number]
	var change struct {
		Labels []string `json:"labels"`
	}
	if issue == nil || json.NewDecoder(request.Body).Decode(&change) != nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	for _, name := range change.Labels {
		if !slices.ContainsFunc(issue.Labels, func(have string) bool { return strings.EqualFold(have, name) }) {
			issue.Labels = append(issue.Labels, name)
		}
	}
	issue.UpdatedAt = time.Now()
	server.writeJSON(writer, request, []any{})
}

func (server *Server) removeLabel(writer http.ResponseWriter, request *http.Request, number int, name string) {
	issue := server.issues[number]
	if issue == nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	index := slices.IndexFunc(issue.Labels, func(have string) bool { return strings.EqualFold(have, name) })
	if index < 0 {
		http.Error(writer, `{"message":"Label does not exist"}`, http.StatusNotFound)
		return
	}
	issue.Labels = slices.Delete(issue.Labels, index, index+1)
	issue.UpdatedAt = time.Now()
	server.writeJSON(writer, request, []any{})
}

func (server *Server) createIssue(writer http.ResponseWriter, request *http.Request, login string) {
	var created struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if json.NewDecoder(request.Body).Decode(&created) != nil {
		http.Error(writer, `{"message":"Problems parsing JSON"}`, http.StatusBadRequest)
		return
	}
	number := 1
	for existing := range server.issues {
		number = max(number, existing+1)
	}
	association := "OWNER"
	if login == AppLogin {
		association = "NONE"
	}
	issue := &Issue{Number: number, Title: created.Title, Body: created.Body, State: "open", AuthorAssociation: association, Author: login, UpdatedAt: time.Now()}
	server.issues[number] = issue
	writer.WriteHeader(http.StatusCreated)
	server.writeJSON(writer, request, server.issueJSON(issue))
}

// addSubIssue makes the issue with the given id a sub-issue of a parent, as GitHub does for a sub-issue that has no parent yet.
func (server *Server) addSubIssue(writer http.ResponseWriter, request *http.Request, parentNumber int) {
	var added struct {
		SubIssueID int64 `json:"sub_issue_id"`
	}
	parent := server.issues[parentNumber]
	if parent == nil || json.NewDecoder(request.Body).Decode(&added) != nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	child := server.issues[int(added.SubIssueID-databaseID(0))]
	if child == nil || child.Parent != 0 {
		http.Error(writer, `{"message":"Validation Failed"}`, http.StatusUnprocessableEntity)
		return
	}
	child.Parent = parentNumber
	parent.SubIssues++
	parent.UpdatedAt = time.Now()
	writer.WriteHeader(http.StatusCreated)
	server.writeJSON(writer, request, server.issueJSON(parent))
}

func (server *Server) createComment(writer http.ResponseWriter, request *http.Request, number int, login string) {
	var created struct {
		Body string `json:"body"`
	}
	if server.issues[number] == nil || json.NewDecoder(request.Body).Decode(&created) != nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	server.nextComment++
	server.comments[server.nextComment] = &Comment{ID: server.nextComment, Issue: number, Body: created.Body, Login: login, UpdatedAt: time.Now()}
	server.issues[number].UpdatedAt = time.Now()
	if server.loseNextPost {
		server.loseNextPost = false
		http.Error(writer, `{"message":"Bad Gateway"}`, http.StatusBadGateway)
		return
	}
	writer.WriteHeader(http.StatusCreated)
	server.writeJSON(writer, request, map[string]any{"id": server.nextComment})
}

func (server *Server) editComment(writer http.ResponseWriter, request *http.Request, id int64, login string) {
	each := server.comments[id]
	var change struct {
		Body string `json:"body"`
	}
	if each == nil || json.NewDecoder(request.Body).Decode(&change) != nil {
		http.Error(writer, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	if each.Login != login {
		http.Error(writer, `{"message":"Forbidden"}`, http.StatusForbidden)
		return
	}
	each.Body, each.UpdatedAt = change.Body, time.Now()
	server.writeJSON(writer, request, map[string]any{"id": id})
}

func atoi(text string) int {
	number, _ := strconv.Atoi(text)
	return number
}

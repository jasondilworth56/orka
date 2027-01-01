// Package openrouter signs a person in to OpenRouter with OAuth and PKCE, and gets an API key for Routing.
package openrouter

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BaseURL is the address of OpenRouter.
const BaseURL = "https://openrouter.ai"

// SignInTimeout is the longest that a sign-in waits. OpenRouter's codes expire after 10 minutes.
const SignInTimeout = 10 * time.Minute

const maxAnswerSize = 64 << 10

// callback is what the browser brings back to orka's local listener.
type callback struct {
	code string
	err  error
}

// SignIn asks the person to sign in at baseURL, waits for the callback, and gives the API key.
// It prints the address to out, and also gives it to openBrowser. If openBrowser fails, the person can open the address.
func SignIn(ctx context.Context, baseURL string, openBrowser func(string) error, out io.Writer) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, SignInTimeout)
	defer cancel()

	verifier := rand.Text() + rand.Text()
	state := rand.Text()
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("cannot listen for the sign-in callback: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	callbacks := make(chan callback, 1)
	server := &http.Server{Handler: callbackHandler(state, callbacks), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()

	address := authAddress(baseURL, port, challenge(verifier), state)
	_, _ = fmt.Fprintf(out, "orka: open this address to sign in to OpenRouter:\n%s\n", address)
	_ = openBrowser(address)

	select {
	case <-ctx.Done():
		return "", fmt.Errorf("the sign-in stopped before OpenRouter answered: %w", ctx.Err())
	case received := <-callbacks:
		if received.err != nil {
			return "", received.err
		}
		return exchange(ctx, baseURL, received.code, verifier)
	}
}

// SignInWithCode asks the person to sign in at baseURL on any machine, reads the code that OpenRouter shows from in, and gives the API key.
// The address has no callback_url, so OpenRouter shows the code on the page in place of a redirect to this machine.
func SignInWithCode(ctx context.Context, baseURL string, in io.Reader, out io.Writer) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, SignInTimeout)
	defer cancel()

	verifier := rand.Text() + rand.Text()
	address := baseURL + "/auth?" + authQuery(challenge(verifier)).Encode()
	_, _ = fmt.Fprintf(out, "orka: open this address on any machine to sign in to OpenRouter:\n%s\n", address)
	_, _ = fmt.Fprintln(out, "orka: sign in, then type the code that OpenRouter shows, and press Enter:")

	// The goroutine can stay blocked on in after ctx ends. orka exits right after, so it does not leak for long.
	codes := make(chan string, 1)
	go func() { codes <- readCode(in) }()

	select {
	case <-ctx.Done():
		return "", fmt.Errorf("the sign-in stopped before a code was typed: %w", ctx.Err())
	case code := <-codes:
		if code == "" {
			return "", errors.New("no code was typed: start the sign-in again")
		}
		return exchange(ctx, baseURL, code, verifier)
	}
}

// readCode gives the first line of in without the spaces around it, or "" if in has no text.
func readCode(in io.Reader) string {
	line, _ := bufio.NewReader(in).ReadString('\n')
	return strings.TrimSpace(line)
}

// callbackHandler sends the code, or why OpenRouter gave none, from the first request to /callback with the right state.
// It refuses a request with the wrong state and keeps waiting, so a stray local request cannot stop the sign-in.
func callbackHandler(state string, callbacks chan<- callback) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("state") != state {
			http.Error(w, "orka refused this sign-in callback, because it did not come from the sign-in that orka started.", http.StatusBadRequest)
			return
		}
		var received callback
		if query.Get("code") == "" {
			received.err = errors.New("the sign-in callback had no code: start the sign-in again")
			http.Error(w, "orka refused this sign-in. Start it again in the terminal.", http.StatusBadRequest)
		} else {
			received.code = query.Get("code")
			_, _ = io.WriteString(w, "orka is signed in to OpenRouter. You can close this tab.\n")
		}
		select {
		case callbacks <- received:
		default:
		}
	})
	return mux
}

// authAddress gives the OpenRouter page where the person signs in, which sends the browser back to orka's local listener.
func authAddress(baseURL string, port int, codeChallenge, state string) string {
	query := authQuery(codeChallenge)
	query.Set("callback_url", "http://localhost:"+strconv.Itoa(port)+"/callback")
	query.Set("state", state)
	return baseURL + "/auth?" + query.Encode()
}

// authQuery gives the query of the sign-in page that both ways to sign in send.
func authQuery(codeChallenge string) url.Values {
	return url.Values{
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
		"key_label":             {"orka"},
	}
}

// challenge gives the S256 PKCE challenge of verifier.
func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// exchange gives the code and the verifier to OpenRouter, and gives the API key from the answer.
// Its errors never hold the answer body, because the body can hold the key.
func exchange(ctx context.Context, baseURL, code, verifier string) (string, error) {
	body, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier, "code_challenge_method": "S256"})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/auth/keys", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("cannot reach OpenRouter for the key: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OpenRouter refused to give a key: HTTP %d", response.StatusCode)
	}
	var answer struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswerSize)).Decode(&answer); err != nil || answer.Key == "" {
		return "", errors.New("OpenRouter gave an answer with no key")
	}
	return answer.Key, nil
}

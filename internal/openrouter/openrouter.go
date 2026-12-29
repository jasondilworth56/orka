// Package openrouter signs a person in to OpenRouter with OAuth and PKCE, and gets an API key for Routing.
package openrouter

import (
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
	"time"
)

// BaseURL is the address of OpenRouter.
const BaseURL = "https://openrouter.ai"

// SignInTimeout is the longest that a sign-in waits. OpenRouter's codes expire after 10 minutes.
const SignInTimeout = 10 * time.Minute

const maxAnswerSize = 64 << 10

// errWrongState says that a callback did not come from the sign-in that orka started.
var errWrongState = errors.New("the sign-in callback had the wrong state, so orka refused it: start the sign-in again")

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

// callbackHandler takes the first request to /callback, and sends its code, or why orka refused it.
func callbackHandler(state string, callbacks chan<- callback) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var received callback
		switch {
		case query.Get("state") != state:
			received.err = errWrongState
		case query.Get("code") == "":
			received.err = errors.New("the sign-in callback had no code: start the sign-in again")
		default:
			received.code = query.Get("code")
		}
		if received.err != nil {
			http.Error(w, "orka refused this sign-in. Start it again in the terminal.", http.StatusBadRequest)
		} else {
			_, _ = io.WriteString(w, "orka is signed in to OpenRouter. You can close this tab.\n")
		}
		select {
		case callbacks <- received:
		default:
		}
	})
	return mux
}

// authAddress gives the OpenRouter page where the person signs in.
func authAddress(baseURL string, port int, codeChallenge, state string) string {
	query := url.Values{
		"callback_url":          {"http://localhost:" + strconv.Itoa(port) + "/callback"},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"key_label":             {"orka"},
	}
	return baseURL + "/auth?" + query.Encode()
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

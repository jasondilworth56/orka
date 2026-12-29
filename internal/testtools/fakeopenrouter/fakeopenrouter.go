// Package fakeopenrouter is the OpenRouter OAuth flow in memory, for orka's tests.
// Its /auth page sends the browser straight back to the callback, as if the person signed in at once.
package fakeopenrouter

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
)

// Key is the API key that the server gives for a good code.
const Key = "sk-or-v1-test-key"

// Server is the fake OpenRouter.
type Server struct {
	*httptest.Server

	mutex      sync.Mutex
	challenges map[string]string
	refuseKeys bool
}

// RefusalBody is the answer body of a refused key exchange. It holds the Key, so a test can see if an error leaks the body.
const RefusalBody = `{"error":"forbidden","key":"` + Key + `"}`

// RefuseKeys makes each later key exchange answer HTTP 403 with RefusalBody.
func (server *Server) RefuseKeys() {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.refuseKeys = true
}

// New starts a fake OpenRouter.
func New() *Server {
	server := &Server{challenges: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth", server.auth)
	mux.HandleFunc("POST /api/v1/auth/keys", server.keys)
	server.Server = httptest.NewServer(mux)
	return server
}

// auth keeps the challenge under a new code, and redirects to the callback with the code and the state.
func (server *Server) auth(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	callback, err := url.Parse(query.Get("callback_url"))
	if err != nil || query.Get("code_challenge_method") != "S256" || query.Get("code_challenge") == "" {
		http.Error(w, "bad auth request", http.StatusBadRequest)
		return
	}
	code := rand.Text()
	server.mutex.Lock()
	server.challenges[code] = query.Get("code_challenge")
	server.mutex.Unlock()

	callback.RawQuery = url.Values{"code": {code}, "state": {query.Get("state")}}.Encode()
	http.Redirect(w, r, callback.String(), http.StatusFound)
}

// keys gives the Key when the verifier matches the challenge of the code.
func (server *Server) keys(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
		Method       string `json:"code_challenge_method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "bad JSON", http.StatusBadRequest)
		return
	}
	server.mutex.Lock()
	want, found := server.challenges[request.Code]
	delete(server.challenges, request.Code)
	refuse := server.refuseKeys
	server.mutex.Unlock()

	if refuse {
		http.Error(w, RefusalBody, http.StatusForbidden)
		return
	}

	sum := sha256.Sum256([]byte(request.CodeVerifier))
	if !found || request.Method != "S256" || base64.RawURLEncoding.EncodeToString(sum[:]) != want {
		http.Error(w, `{"error":"invalid code"}`, http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"key": Key, "user_id": "user-1"})
}

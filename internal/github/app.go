package github

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// App is a GitHub App that orka signs in as, in place of the person's own account.
type App struct {
	ID int64
	// PrivateKey is the key that GitHub gave for the app, in PEM.
	PrivateKey []byte
}

const (
	// GitHub refuses an app token that lasts longer than 10 minutes, and its clock can be a little behind this one.
	appTokenLife = 9 * time.Minute
	appClockSkew = time.Minute
	tokenRenewal = 5 * time.Minute
	botSuffix    = "[bot]"
)

// NewAppClient gives a client that signs in as the installation of the app on repo, and the login of the app, such as orka[bot].
func NewAppClient(app App, repo string) (Client, string, error) {
	base, err := apiBase()
	if err != nil {
		return nil, "", err
	}
	return NewAppClientFor(base.String(), app, repo)
}

// NewAppClientFor gives an app client for another API base, such as a test server.
func NewAppClientFor(base string, app App, repo string) (Client, string, error) {
	key, err := ParsePrivateKey(app.PrivateKey)
	if err != nil {
		return nil, "", err
	}
	appClient, err := newHTTPClient(base, func() (string, error) { return appToken(app.ID, key, time.Now()) })
	if err != nil {
		return nil, "", err
	}
	var appFields struct {
		Slug string `json:"slug"`
	}
	err = getJSON(appClient, "app", &appFields)
	if err == nil && appFields.Slug == "" {
		err = errors.New("GitHub gave no app slug")
	}
	if err != nil {
		return nil, "", fmt.Errorf("cannot sign in as the GitHub App %d: check its ID and private key: %w", app.ID, err)
	}
	var installation struct {
		ID int64 `json:"id"`
	}
	err = getJSON(appClient, "repos/"+repo+"/installation", &installation)
	if err == nil && installation.ID == 0 {
		err = errors.New("GitHub gave no installation ID")
	}
	if err != nil {
		return nil, "", fmt.Errorf("the GitHub App %s is not installed on %s: install it there: %w", appFields.Slug, repo, err)
	}
	tokens := &installationTokens{appClient: appClient, path: "app/installations/" + strconv.FormatInt(installation.ID, 10) + "/access_tokens"}
	client, err := newHTTPClient(base, tokens.current)
	if err != nil {
		return nil, "", err
	}
	return client, appFields.Slug + botSuffix, nil
}

// ParsePrivateKey reads an RSA private key in PEM, in the PKCS #1 form that GitHub gives for an app.
func ParsePrivateKey(content []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(content)
	if block == nil || block.Type != "RSA PRIVATE KEY" {
		return nil, errors.New("the GitHub App private key is not an RSA PRIVATE KEY in PEM, as GitHub gives it")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("cannot read the GitHub App private key: %w", err)
	}
	return key, nil
}

// getJSON sends a GET and reads the reply into fields.
func getJSON(client Client, path string, fields any) error {
	reply, err := client.Do("GET", path, nil, "")
	if err != nil {
		return err
	}
	return json.Unmarshal(reply.Body, fields)
}

// appToken gives a JSON Web Token, signed with the app's key, that lets orka ask GitHub for installation tokens.
func appToken(appID int64, key *rsa.PrivateKey, now time.Time) (string, error) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{
		"iat": now.Add(-appClockSkew).Unix(),
		"exp": now.Add(appTokenLife).Unix(),
		"iss": strconv.FormatInt(appID, 10),
	})
	if err != nil {
		return "", err
	}
	signed := header + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// installationTokens keeps the installation token of the app, and asks for a new one before it expires.
type installationTokens struct {
	appClient *httpClient
	path      string

	mutex   sync.Mutex
	token   string
	expires time.Time
}

// current gives a token that lasts at least tokenRenewal more.
func (tokens *installationTokens) current() (string, error) {
	tokens.mutex.Lock()
	defer tokens.mutex.Unlock()
	if time.Until(tokens.expires) > tokenRenewal {
		return tokens.token, nil
	}
	reply, err := tokens.appClient.Do("POST", tokens.path, nil, "")
	if err != nil {
		return "", fmt.Errorf("cannot get a token for the GitHub App: %w", err)
	}
	var fields struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(reply.Body, &fields); err != nil || fields.Token == "" {
		return "", errors.New("GitHub gave no token for the GitHub App")
	}
	tokens.token, tokens.expires = fields.Token, fields.ExpiresAt
	return tokens.token, nil
}

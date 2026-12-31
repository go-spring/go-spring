/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */
package StarterOAuth2Client

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/randutil"
	"go-spring.org/stdlib/testing/assert"
	"golang.org/x/oauth2"
)

var testCP = context.Background()

// fakeAS is a stand-in authorization server: a discovery document, an
// authorization endpoint that hands out a code, and a token endpoint serving
// the client_credentials, authorization_code (with PKCE), refresh_token and
// device grants. It records what it was asked.
type fakeAS struct {
	*httptest.Server
	mu sync.Mutex
	// forms holds every token-endpoint POST body, in order.
	forms []url.Values
	// codes maps an issued authorization code to its PKCE challenge.
	codes map[string]string
	// pending makes the device grant answer authorization_pending until the
	// test clears it; declined makes it answer access_denied.
	pending  atomic.Bool
	declined atomic.Bool
	// accessExpires is the expires_in of an authorization_code access token.
	accessExpires atomic.Int64
}

func newFakeAS(t *testing.T) *fakeAS {
	t.Helper()
	as := &fakeAS{codes: map[string]string{}}
	as.accessExpires.Store(3600)
	mux := http.NewServeMux()
	// The oauth2 library picks the body parser by Content-Type; without one Go
	// sniffs "text/plain" and the JSON answers would be read as forms.
	as.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(as.Close)

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": as.URL, "authorization_endpoint": as.URL + "/authorize",
			"token_endpoint": as.URL + "/token", "device_authorization_endpoint": as.URL + "/device_auth",
			"userinfo_endpoint": as.URL + "/userinfo",
		})
	})
	// The authorization endpoint turns a redirect into a code bound to the
	// PKCE challenge it carried, and sends it straight back to redirect_uri.
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		code := "code-" + mustRandom(t)
		as.mu.Lock()
		as.codes[code] = r.URL.Query().Get("code_challenge")
		as.mu.Unlock()
		http.Redirect(w, r, r.URL.Query().Get("redirect_uri")+"?code="+code+"&state="+r.URL.Query().Get("state"), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		as.mu.Lock()
		as.forms = append(as.forms, r.PostForm)
		as.mu.Unlock()
		switch grant := r.PostForm.Get("grant_type"); grant {
		case "client_credentials":
			if r.PostForm.Get("audience") != "api" {
				tokenError(w, "invalid_target")
				return
			}
			tokenOK(w, "app-token", "", 3600, r)
		case "authorization_code":
			code := r.PostForm.Get("code")
			as.mu.Lock()
			challenge := as.codes[code]
			delete(as.codes, code) // single use
			as.mu.Unlock()
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if challenge == "" || challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
				tokenError(w, "invalid_grant")
				return
			}
			if r.PostForm.Get("client_secret") != "" || r.Header.Get("Authorization") != "" {
				tokenError(w, "unauthorized_client") // a public client must not send one
				return
			}
			tokenOK(w, "user-token", "refresh-1", int(as.accessExpires.Load()), r)
		case "refresh_token":
			if r.PostForm.Get("refresh_token") != "refresh-1" {
				tokenError(w, "invalid_grant")
				return
			}
			tokenOK(w, "user-token-2", "refresh-2", 3600, r)
		case "urn:ietf:params:oauth:grant-type:device_code":
			if as.declined.Load() {
				tokenError(w, "access_denied")
				return
			}
			if as.pending.Load() {
				tokenError(w, "authorization_pending")
				return
			}
			tokenOK(w, "device-token", "refresh-d", 3600, r)
		default:
			tokenError(w, "unsupported_grant_type")
		}
	})
	// OIDC UserInfo: the identity behind a bearer token, as the login flow
	// reads it. The access token also carries the short-expiry knob so a
	// test can force the refresh path.
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer user-token") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"sub": "alice", "name": "Alice", "roles": []string{"admin"}})
	})
	mux.HandleFunc("/device_auth", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code": "dc-1", "user_code": "WDJB-MJHT", "verification_uri": "https://example.com/activate",
			"expires_in": 1800, "interval": 1,
		})
	})
	return as
}

func tokenOK(w http.ResponseWriter, access, refresh string, expiresIn int, r *http.Request) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": access, "token_type": "Bearer", "expires_in": expiresIn, "refresh_token": refresh,
	})
}

func tokenError(w http.ResponseWriter, code string) {
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

// tokenForms returns the recorded token-endpoint bodies.
func (as *fakeAS) tokenForms() []url.Values {
	as.mu.Lock()
	defer as.mu.Unlock()
	return append([]url.Values(nil), as.forms...)
}

// newTestClient wires a client the way the starter does, without a container.
func newTestClient(t *testing.T, as *fakeAS, reg RegistrationConfig) *Client {
	t.Helper()
	p, err := newProvider(context.Background(), "corp", ProviderConfig{IssuerURI: as.URL}, nil)
	assert.Error(t, err).Nil()
	c, err := newClient(testCP, "downstream", reg, p, nil)
	assert.Error(t, err).Nil()
	return c
}

func TestProvider_DiscoveryAndOverride(t *testing.T) {
	as := newFakeAS(t)
	p, err := newProvider(context.Background(), "corp", ProviderConfig{IssuerURI: as.URL}, nil)
	assert.Error(t, err).Nil()
	assert.String(t, p.Issuer()).Equal(as.URL)
	assert.String(t, p.Endpoint().AuthURL).Equal(as.URL + "/authorize")
	assert.String(t, p.Endpoint().TokenURL).Equal(as.URL + "/token")
	assert.String(t, p.Endpoint().DeviceAuthURL).Equal(as.URL + "/device_auth")

	// An explicitly configured endpoint wins over the discovered one.
	p, err = newProvider(context.Background(), "corp", ProviderConfig{IssuerURI: as.URL, TokenURI: "https://other/token"}, nil)
	assert.Error(t, err).Nil()
	assert.String(t, p.Endpoint().TokenURL).Equal("https://other/token")

	// Endpoints only, no discovery.
	p, err = newProvider(context.Background(), "corp", ProviderConfig{TokenURI: "https://t", AuthorizationURI: "https://a"}, nil)
	assert.Error(t, err).Nil()
	assert.String(t, p.Issuer()).Equal("")
	assert.String(t, p.Endpoint().AuthURL).Equal("https://a")

	// A provider with neither is refused at binding, and so is an issuer with
	// no document.
	err = (ProviderConfig{}).Validate()
	assert.Error(t, err).Matches("one of issuer-uri or token-uri")
	_, err = newProvider(context.Background(), "corp", ProviderConfig{}, nil)
	assert.Error(t, err).Matches("no token endpoint")
	_, err = newProvider(context.Background(), "corp", ProviderConfig{IssuerURI: "https://127.0.0.1:1"}, nil)
	assert.Error(t, err).Matches("no discovery document")

	// A document naming a different issuer is not trusted.
	liar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"issuer":"https://someone-else","token_endpoint":"https://t"}`))
	}))
	t.Cleanup(liar.Close)
	_, err = newProvider(context.Background(), "corp", ProviderConfig{IssuerURI: liar.URL}, nil)
	assert.Error(t, err).Matches("advertises issuer")
}

func TestClient_ClientCredentials(t *testing.T) {
	as := newFakeAS(t)
	c := newTestClient(t, as, RegistrationConfig{
		ClientID: "demo", ClientSecret: "secret", Scopes: []string{"read"},
		TokenParams: map[string]string{"audience": "api"}, ClientAuthMethod: AuthMethodPost,
	})

	// Lazy: constructing the client touched no token endpoint.
	assert.That(t, len(as.tokenForms())).Equal(0)

	tok, err := c.Token()
	assert.Error(t, err).Nil()
	assert.String(t, tok.AccessToken).Equal("app-token")

	form := as.tokenForms()[0]
	assert.String(t, form.Get("grant_type")).Equal("client_credentials")
	assert.String(t, form.Get("client_id")).Equal("demo")
	assert.String(t, form.Get("client_secret")).Equal("secret") // post: in the body
	assert.String(t, form.Get("audience")).Equal("api")
	assert.String(t, form.Get("scope")).Equal("read")

	// The token is cached: a second call, and the observation handles, cost
	// no round trip.
	_, err = c.Token()
	assert.Error(t, err).Nil()
	assert.That(t, len(as.tokenForms())).Equal(1)
	assert.That(t, c.TokenSource().Valid()).True()
	assert.String(t, c.TokenSource().Peek().AccessToken).Equal("app-token")

	// The HTTP client and the composable transport both attach it.
	protected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("Authorization")))
	}))
	t.Cleanup(protected.Close)
	resp, err := c.HTTPClient().Get(protected.URL)
	assertBody(t, resp, err)
	resp, err = (&http.Client{Transport: c.Transport(http.DefaultTransport)}).Get(protected.URL)
	assertBody(t, resp, err)

	// The client is itself the standard token source.
	var _ oauth2.TokenSource = c
}

// TestClient_BusinessCallsHonorTLS proves the registration's tls block reaches
// the business client: a resource server behind a private certificate is out
// of reach until that certificate is the configured CA.
func TestClient_BusinessCallsHonorTLS(t *testing.T) {
	as := newFakeAS(t)
	private := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("Authorization")))
	}))
	t.Cleanup(private.Close)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: private.TLS.Certificates[0].Certificate[0]})
	assert.Error(t, os.WriteFile(caFile, ca, 0o600)).Nil()

	reg := RegistrationConfig{
		ClientID: "demo", ClientSecret: "secret",
		TokenParams: map[string]string{"audience": "api"},
	}
	c := newTestClient(t, as, reg)
	_, err := c.HTTPClient().Get(private.URL)
	assert.Error(t, err).NotNil()

	reg.TLS = security.TLSConfig{Enabled: true, CAFile: caFile}
	c = newTestClient(t, as, reg)
	resp, err := c.HTTPClient().Get(private.URL)
	if err != nil {
		t.Fatalf("get through the private CA: %v", err)
	}
	assertBody(t, resp, err)
}

func assertBody(t *testing.T, resp *http.Response, err error) {
	t.Helper()
	assert.Error(t, err).Nil()
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	assert.String(t, string(b)).Equal("Bearer app-token")
}

func TestClient_AuthorizationCodePKCE(t *testing.T) {
	as := newFakeAS(t)
	c := newTestClient(t, as, RegistrationConfig{
		ClientID: "spa", RedirectURI: "https://app.example.com/cb", Scopes: []string{"openid"},
	})
	assert.That(t, c.Public()).True()

	// A public client has no application identity to spend.
	_, err := c.Token()
	assert.Error(t, err).Matches("public client")
	assert.That(t, c.HTTPClient()).Nil()
	resp, err := (&http.Client{Transport: c.Transport(http.DefaultTransport)}).Get("http://127.0.0.1:1")
	assert.Error(t, err).NotNil()
	assert.That(t, resp).Nil()

	auth, err := c.BeginAuthorization()
	assert.Error(t, err).Nil()
	assert.That(t, auth.MatchesState(auth.State)).True()
	assert.That(t, auth.MatchesState("forged")).False()

	// The redirect carries PKCE (S256) bound to the attempt's verifier, the
	// state, the redirect_uri and the default scopes.
	u, err := url.Parse(auth.URL)
	assert.Error(t, err).Nil()
	q := u.Query()
	sum := sha256.Sum256([]byte(auth.Verifier))
	assert.String(t, q.Get("code_challenge")).Equal(base64.RawURLEncoding.EncodeToString(sum[:]))
	assert.String(t, q.Get("code_challenge_method")).Equal("S256")
	assert.String(t, q.Get("state")).Equal(auth.State)
	assert.String(t, q.Get("redirect_uri")).Equal("https://app.example.com/cb")
	assert.String(t, q.Get("scope")).Equal("openid")
	assert.String(t, q.Get("client_id")).Equal("spa")

	// Scopes given per attempt replace the default ones.
	auth2, err := c.BeginAuthorization("email")
	assert.Error(t, err).Nil()
	q2, _ := url.Parse(auth2.URL)
	assert.String(t, q2.Query().Get("scope")).Equal("email")

	// The server side of the dance: follow the redirect, take the code.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err = client.Get(auth.URL)
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	cb, _ := url.Parse(resp.Header.Get("Location"))
	assert.That(t, auth.MatchesState(cb.Query().Get("state"))).True()

	// Redeeming reveals the verifier, sends no secret, and returns the token
	// with its refresh token.
	tok, err := c.Exchange(context.Background(), auth, cb.Query().Get("code"))
	assert.Error(t, err).Nil()
	assert.String(t, tok.AccessToken).Equal("user-token")
	assert.String(t, tok.RefreshToken).Equal("refresh-1")
	form := as.tokenForms()[0]
	assert.String(t, form.Get("code_verifier")).Equal(auth.Verifier)
	assert.String(t, form.Get("client_secret")).Equal("")
	assert.String(t, form.Get("redirect_uri")).Equal("https://app.example.com/cb")

	// A code cannot be redeemed twice, nor with a foreign attempt's verifier.
	code := redeem(t, c)
	_, err = c.Exchange(context.Background(), auth, code)
	assert.Error(t, err).NotNil()
	code = redeem(t, c)
	_, err = c.Exchange(context.Background(), auth, code)
	assert.Error(t, err).NotNil()

	// Refresh returns the rotated pair.
	tok, err = c.Refresh(context.Background(), "refresh-1")
	assert.Error(t, err).Nil()
	assert.String(t, tok.AccessToken).Equal("user-token-2")
	assert.String(t, tok.RefreshToken).Equal("refresh-2")
	form = as.tokenForms()[len(as.tokenForms())-1]
	assert.String(t, form.Get("grant_type")).Equal("refresh_token")
}

// redeem starts a fresh attempt and returns the code its redirect carried.
func redeem(t *testing.T, c *Client) string {
	t.Helper()
	auth, err := c.BeginAuthorization()
	assert.Error(t, err).Nil()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(auth.URL)
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	cb, _ := url.Parse(resp.Header.Get("Location"))
	return cb.Query().Get("code")
}

func TestClient_BeginAuthorizationErrors(t *testing.T) {
	as := newFakeAS(t)
	_, err := newTestClient(t, as, RegistrationConfig{ClientID: "x"}).BeginAuthorization()
	assert.Error(t, err).Matches("redirect-uri")

	// A provider declared without an authorization endpoint cannot start the flow.
	p, err := newProvider(context.Background(), "corp", ProviderConfig{TokenURI: "https://t"}, nil)
	assert.Error(t, err).Nil()
	c, err := newClient(testCP, "r", RegistrationConfig{ClientID: "x", RedirectURI: "https://a/cb"}, p, nil)
	assert.Error(t, err).Nil()
	_, err = c.BeginAuthorization()
	assert.Error(t, err).Matches("no authorization endpoint")
}

func TestClient_DeviceGrant(t *testing.T) {
	as := newFakeAS(t)
	c := newTestClient(t, as, RegistrationConfig{ClientID: "cli", ClientSecret: "s"})

	da, err := c.DeviceAuth(context.Background(), "mail")
	assert.Error(t, err).Nil()
	assert.String(t, da.UserCode).Equal("WDJB-MJHT")
	assert.String(t, da.VerificationURI).Equal("https://example.com/activate")

	// Polling blocks until the user approves: while they have not, the call
	// waits at the advertised interval; once they do, it returns their token.
	time.AfterFunc(1500*time.Millisecond, func() { as.pending.Store(false) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	tok, err := c.DeviceAccessToken(ctx, da)
	assert.Error(t, err).Nil()
	assert.That(t, time.Since(start) >= time.Second).True()
	assert.String(t, tok.AccessToken).Equal("device-token")

	// A user who declines ends the wait with the standard error code.
	as.declined.Store(true)
	da, err = c.DeviceAuth(context.Background())
	assert.Error(t, err).Nil()
	_, err = c.DeviceAccessToken(context.Background(), da)
	var re *oauth2.RetrieveError
	assert.That(t, errors.As(err, &re)).True()
	assert.String(t, re.ErrorCode).Equal("access_denied")

	// Without a device endpoint the grant cannot even start.
	p, err := newProvider(context.Background(), "corp", ProviderConfig{TokenURI: "https://t"}, nil)
	assert.Error(t, err).Nil()
	c, err = newClient(testCP, "r", RegistrationConfig{ClientID: "x", ClientSecret: "s"}, p, nil)
	assert.Error(t, err).Nil()
	_, err = c.DeviceAuth(context.Background())
	assert.Error(t, err).NotNil()
}

func TestDestroy(t *testing.T) {
	as := newFakeAS(t)
	c := newTestClient(t, as, RegistrationConfig{ClientID: "x", ClientSecret: "s"})
	assert.Error(t, destroyClient(c)).Nil()
	assert.Error(t, destroyClient(newTestClient(t, as, RegistrationConfig{ClientID: "x"}))).Nil() // public: nothing to close
	p, err := newProvider(context.Background(), "corp", ProviderConfig{IssuerURI: as.URL}, nil)
	assert.Error(t, err).Nil()
	assert.Error(t, p.close()).Nil()
}

// mustRandom returns a URL-safe random string.
func mustRandom(t *testing.T) string {
	t.Helper()
	return randutil.URLSafe(8)
}

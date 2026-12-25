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
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
	"golang.org/x/oauth2"
)

// loginApp is a small site behind the login flow, the way an application
// mounts it: the flow's own routes, a page only signed-in users may read, a
// page anyone may read, and a logout route.
type loginApp struct {
	*httptest.Server
	handler *LoginHandler
}

func newLoginApp(t *testing.T, as *fakeAS, mods ...func(*RegistrationConfig)) *loginApp {
	t.Helper()
	// The redirect-uri must point back at this site; its host is only known
	// once the server listens, so the client is built after.
	srv := httptest.NewUnstartedServer(nil)
	t.Cleanup(srv.Close)

	reg := RegistrationConfig{
		ClientID: "spa", RedirectURI: srv.URL + "/callback", Scopes: []string{"openid"},
		LoginPath: "/login", DefaultTargetURL: "/",
	}
	for _, m := range mods {
		m(&reg)
	}
	cl := newTestClient(t, as, reg)
	mgr, err := session.NewManager(session.NewMemory(), session.Options{IdleTimeout: 0}, nil)
	assert.Error(t, err).Nil()
	h, err := newLoginHandler(reg, cl, mgr)
	assert.Error(t, err).Nil()

	mux := http.NewServeMux()
	mux.Handle("/login", h.Handler())
	mux.Handle("/callback", h.Handler())
	mux.Handle("/private", h.Middleware(true)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, _ := security.FromContext(r.Context())
		tok, _ := h.Token(r)
		_, _ = w.Write([]byte("subject=" + a.Principal.Subject + " admin=" + map[bool]string{true: "yes", false: "no"}[a.HasAuthority("admin")] + " token=" + tok.AccessToken))
	})))
	mux.Handle("/public", h.Middleware(false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, signedIn := security.FromContext(r.Context())
		_, _ = w.Write([]byte("signedIn=" + map[bool]string{true: "yes", false: "no"}[signedIn]))
	})))
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		h.withSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.Logout(w, r) })).ServeHTTP(w, r)
	})
	srv.Config.Handler = mux
	srv.Start()
	return &loginApp{Server: srv, handler: h}
}

// browser is a client that keeps cookies and does not follow redirects, so
// each hop of the flow can be asserted.
func newBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	assert.Error(t, err).Nil()
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func get(t *testing.T, c *http.Client, url string) *http.Response {
	t.Helper()
	resp, err := c.Get(url)
	assert.Error(t, err).Nil()
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

// signIn drives the whole flow like a browser would and returns the response
// of the last hop (the landing on the return URL).
func signIn(t *testing.T, app *loginApp, c *http.Client, start string) *http.Response {
	t.Helper()
	// 1. The protected page bounces to the login path, remembering itself.
	resp := get(t, c, app.URL+start)
	assert.That(t, resp.StatusCode).Equal(http.StatusFound)
	login := resp.Header.Get("Location")
	assert.That(t, strings.HasPrefix(login, "/login?rd=")).True()

	// 2. The login path records the attempt and sends the user to the provider.
	resp = get(t, c, app.URL+login)
	assert.That(t, resp.StatusCode).Equal(http.StatusFound)
	assert.That(t, strings.HasPrefix(resp.Header.Get("Location"), "http")).True()

	// 3. The provider authenticates its user and redirects back with a code.
	cb := asRedirectBack(t, resp.Header.Get("Location"))

	// 4. The callback redeems the code and lands on the return URL.
	resp = get(t, c, app.URL+"/callback?"+cb.RawQuery)
	assert.That(t, resp.StatusCode).Equal(http.StatusFound)
	assert.That(t, resp.Header.Get("Location")).Equal(start)
	return get(t, c, app.URL+resp.Header.Get("Location"))
}

func TestLoginFlow(t *testing.T) {
	as := newFakeAS(t)
	app := newLoginApp(t, as)
	c := newBrowser(t)

	// Signed out: the protected page is unreachable, the public one is open.
	resp := get(t, c, app.URL+"/public")
	assert.String(t, body(t, resp)).Equal("signedIn=no")

	// Sign in: the landing page sees the identity read from UserInfo and the
	// stored access token.
	resp = signIn(t, app, c, "/private")
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	assert.String(t, body(t, resp)).Equal("subject=alice admin=yes token=user-token")
	assert.String(t, app.handler.LoginPath()).Equal("/login")

	// From now on the protected page is served directly, and the public page
	// sees the signed-in user.
	resp = get(t, c, app.URL+"/private")
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	resp = get(t, c, app.URL+"/public")
	assert.String(t, body(t, resp)).Equal("signedIn=yes")

	// A second sign-in while signed in skips the provider entirely.
	resp = get(t, c, app.URL+"/login?rd=/private")
	assert.That(t, resp.Header.Get("Location")).Equal("/private")

	// Logout ends it; the protected page bounces again, the session cookie is
	// gone (nothing else was in the session).
	_ = get(t, c, app.URL+"/logout")
	resp = get(t, c, app.URL+"/private")
	assert.That(t, resp.StatusCode).Equal(http.StatusFound)
	assert.That(t, resp.Header.Get("Location")).Equal("/login?rd=%2Fprivate")
	assert.That(t, len(c.Jar.Cookies(&url.URL{Scheme: "http", Host: strings.TrimPrefix(app.URL, "http://"), Path: "/"}))).Equal(0)
}

func body(t *testing.T, resp *http.Response) string {
	t.Helper()
	b := make([]byte, 0, 256)
	buf := make([]byte, 256)
	for {
		n, err := resp.Body.Read(buf)
		b = append(b, buf[:n]...)
		if err != nil {
			break
		}
	}
	return string(b)
}

// asRedirectBack plays the provider's user side: it follows the authorization
// redirect up to the point the provider sends the user back, and returns the
// callback URL carrying the code and the echoed state.
func asRedirectBack(t *testing.T, authorize string) *url.URL {
	t.Helper()
	resp, err := newBrowser(t).Get(authorize)
	assert.Error(t, err).Nil()
	_ = resp.Body.Close()
	assert.That(t, resp.StatusCode).Equal(http.StatusFound)
	cb, err := url.Parse(resp.Header.Get("Location"))
	assert.Error(t, err).Nil()
	return cb
}

func TestLoginCallbackRejects(t *testing.T) {
	as := newFakeAS(t)
	app := newLoginApp(t, as)
	c := newBrowser(t)

	// No attempt in the session.
	resp := get(t, c, app.URL+"/callback?code=x&state=y")
	assert.That(t, resp.StatusCode).Equal(http.StatusBadRequest)
	assert.String(t, body(t, resp)).Matches("no login attempt")

	// The provider refused (error redirect) — reported, not crashed.
	_ = get(t, c, app.URL+"/login")
	resp = get(t, c, app.URL+"/callback?error=access_denied&state=x")
	assert.That(t, resp.StatusCode).Equal(http.StatusUnauthorized)

	// A forged state does not match the session's attempt.
	_ = get(t, c, app.URL+"/login")
	resp = get(t, c, app.URL+"/callback?code=x&state=forged")
	assert.That(t, resp.StatusCode).Equal(http.StatusBadRequest)
	assert.String(t, body(t, resp)).Matches("state does not match")
}

// TestLoginOpenRedirectClosed proves the rd parameter cannot send the user
// anywhere but a relative path of this site: an unsafe value falls back to
// the registration's default target.
func TestLoginOpenRedirectClosed(t *testing.T) {
	as := newFakeAS(t)
	app := newLoginApp(t, as)
	for _, rd := range []string{"https://evil.examples/basic/wiring_test.go.com/", "//evil.examples/basic/wiring_test.go.com/", "/\\evil", "private"} {
		c := newBrowser(t)
		resp := get(t, c, app.URL+"/login?rd="+url.QueryEscape(rd))
		assert.That(t, resp.StatusCode).Equal(http.StatusFound)
		cb := asRedirectBack(t, resp.Header.Get("Location"))
		resp = get(t, c, app.URL+"/callback?"+cb.RawQuery)
		assert.That(t, resp.StatusCode).Equal(http.StatusFound)
		assert.That(t, resp.Header.Get("Location")).Equal("/")
	}
	// A safe relative value is honoured.
	c := newBrowser(t)
	resp := get(t, c, app.URL+"/login?rd=%2Fprivate")
	cb := asRedirectBack(t, resp.Header.Get("Location"))
	resp = get(t, c, app.URL+"/callback?"+cb.RawQuery)
	assert.That(t, resp.Header.Get("Location")).Equal("/private")
}

// TestLoginRefreshesExpiredToken proves a stored token that expired is
// renewed through the provider before it is used.
func TestLoginRefreshesExpiredToken(t *testing.T) {
	as := newFakeAS(t)
	as.accessExpires.Store(5) // inside the refresh slack from the start
	app := newLoginApp(t, as)
	c := newBrowser(t)

	resp := signIn(t, app, c, "/private")
	// The first use refreshed the pair: refresh-1 became user-token-2.
	assert.String(t, body(t, resp)).Equal("subject=alice admin=yes token=user-token-2")
}

func TestLoginConstructionFailFast(t *testing.T) {
	as := newFakeAS(t)
	mgr, err := session.NewManager(session.NewMemory(), session.Options{}, nil)
	assert.Error(t, err).Nil()

	// No userinfo endpoint on the provider: identity cannot be read.
	p, err := newProvider("corp", ProviderConfig{TokenURI: as.URL + "/token", AuthorizationURI: as.URL + "/authorize"}, nil)
	assert.Error(t, err).Nil()
	cl, err := newClient(testCP, "r", RegistrationConfig{ClientID: "x", ClientSecret: "s"}, p, nil)
	assert.Error(t, err).Nil()
	_, err = newLoginHandler(RegistrationConfig{LoginPath: "/login", RedirectURI: "https://app/cb"}, cl, mgr)
	assert.Error(t, err).Matches("no userinfo endpoint")

	// No callback path to serve.
	cl = newTestClient(t, as, RegistrationConfig{ClientID: "x"})
	_, err = newLoginHandler(RegistrationConfig{LoginPath: "/login", RedirectURI: "https://app"}, cl, mgr)
	assert.Error(t, err).Matches("redirect-uri with a path")

	// No manager.
	cl = newTestClient(t, as, RegistrationConfig{ClientID: "x", RedirectURI: "https://app/cb"})
	_, err = newLoginHandler(RegistrationConfig{LoginPath: "/login", RedirectURI: "https://app/cb"}, cl, nil)
	assert.Error(t, err).Matches("session.Manager")
}

var _ oauth2.TokenSource = (*Client)(nil)

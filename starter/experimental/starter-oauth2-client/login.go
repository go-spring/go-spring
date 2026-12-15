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
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"golang.org/x/oauth2"
)

// The login flow ("Sign in with <provider>"): a registration with login-path
// set gets a *LoginHandler. Its Handler() serves two routes — the login path
// starts authorization_code + PKCE and the redirect-uri's path finishes it —
// and keeps the signed-in user in the request's session (cloud/experimental/
// session). Middleware(required) then protects pages: a signed-in request
// carries a security.Authentication built from the provider's UserInfo
// claims, a signed-out one is redirected to the login path and, after
// signing in, lands back where it started.
//
// The access token is stored so the application can call the provider on the
// user's behalf (Token); it is refreshed through the provider when it
// expires. Identity is never read off the access token — this client cannot
// verify the provider's signature — it comes from the UserInfo endpoint.

// Session attribute keys, namespaced by registration id so several login
// providers can coexist in one session.
func loginTokenKey(id string) string   { return "oauth2:" + id + ":token" }
func loginUserKey(id string) string    { return "oauth2:" + id + ":user" }
func loginAttemptKey(id string) string { return "oauth2:" + id + ":attempt" }

const (
	// loginSubjectClaim is the UserInfo claim carrying the stable subject.
	loginSubjectClaim = "sub"
	// loginAuthoritiesClaim is the UserInfo claim (a string or an array)
	// flattened into the identity's authorities.
	loginAuthoritiesClaim = "roles"
	// loginReturnParam carries the post-login return URL on the login path.
	loginReturnParam = "rd"
	// loginExpirySlack refreshes a token this long before it actually expires.
	loginExpirySlack = 10 * time.Second
)

var (
	errNoLoginAttempt = errors.New("oauth2-client: no login attempt in this session (start at the login path)")
	errLoginState     = errors.New("oauth2-client: login callback state does not match the attempt in this session")
)

// storedToken is the user's token as kept in the session: the fields of an
// oauth2.Token that survive a JSON round trip through a remote session store.
type storedToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	Expiry       time.Time `json:"expiry"`
}

func storeToken(t *oauth2.Token) storedToken {
	return storedToken{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, TokenType: t.TokenType, Expiry: t.Expiry}
}

func (t storedToken) token() *oauth2.Token {
	return &oauth2.Token{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, TokenType: t.TokenType, Expiry: t.Expiry}
}

// usable reports whether the access token can be sent now, with a little
// slack so a token about to expire is refreshed rather than sent.
func (t storedToken) usable() bool {
	return t.AccessToken != "" && (t.Expiry.IsZero() || time.Now().Add(loginExpirySlack).Before(t.Expiry))
}

// loginAttempt is a pending authorization_code attempt, kept in the session
// across the redirect to the provider and back: the state defends the
// callback against CSRF, the verifier completes PKCE, the return URL is
// where to land afterwards.
type loginAttempt struct {
	State     string `json:"state"`
	Verifier  string `json:"verifier"`
	ReturnURL string `json:"return_url,omitempty"`
}

// LoginHandler is the login flow of one registration. It is a Contributor:
// it owns no listener. Mount Handler() for the two flow routes, wrap
// protected pages in Middleware(true), and read the signed-in user through
// User / Token. Sessions come from the injected *session.Manager; when the
// request already carries one (the application mounted the manager's
// middleware higher up) it is reused as is.
type LoginHandler struct {
	cfg         RegistrationConfig
	client      *Client
	manager     *session.Manager
	callbackURL *url.URL
}

// newLoginHandler builds the login flow for a registration that set
// login-path. It fails fast on what the flow cannot run without: a
// redirect-uri whose path can serve as the callback, and a provider with a
// UserInfo endpoint (identity is read there, see the package comment).
func newLoginHandler(c RegistrationConfig, cl *Client, mgr *session.Manager) (*LoginHandler, error) {
	if c.LoginPath == "" {
		return nil, errutil.Explain(nil, "oauth2-client: login handler needs login-path")
	}
	cb, err := url.Parse(c.RedirectURI)
	if err != nil || cb.Path == "" {
		return nil, errutil.Explain(nil, "oauth2-client: registration %q needs a redirect-uri with a path to serve as its login callback", cl.ID())
	}
	if cl.provider.UserInfoURI() == "" {
		return nil, errutil.Explain(nil, "oauth2-client: provider %q has no userinfo endpoint; the login flow reads identity there (set user-info-uri or a discoverable issuer-uri)", cl.provider.ID())
	}
	if mgr == nil {
		return nil, errutil.Explain(nil, "oauth2-client: login handler needs a *session.Manager")
	}
	if c.DefaultTargetURL == "" {
		c.DefaultTargetURL = "/"
	}
	return &LoginHandler{cfg: c, client: cl, manager: mgr, callbackURL: cb}, nil
}

// ID returns the registration id the handler belongs to.
func (h *LoginHandler) ID() string { return h.client.ID() }

// LoginPath is where a signed-out user is sent to start the flow.
func (h *LoginHandler) LoginPath() string { return h.cfg.LoginPath }

// Handler serves the login flow: the login path (start) and the redirect-uri's
// path (callback), each behind the session middleware when the request
// carries none. Mount it on the same host the redirect-uri names.
func (h *LoginHandler) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(h.cfg.LoginPath, h.withSession(http.HandlerFunc(h.Start)))
	mux.Handle(h.callbackURL.Path, h.withSession(http.HandlerFunc(h.Callback)))
	return mux
}

// withSession runs next with a session on the request: the one already
// attached by the application's own session middleware, or one loaded and
// committed by this handler's manager.
func (h *LoginHandler) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := session.FromContext(r.Context()); ok {
			next.ServeHTTP(w, r)
			return
		}
		h.manager.Middleware(next).ServeHTTP(w, r)
	})
}

// Start begins the login flow: it records the attempt in the session and
// redirects the user to the provider's authorization endpoint. A user who is
// already signed in goes straight to the target. The rd query parameter is
// the relative URL to land on afterwards; anything not starting with a
// single "/" is ignored so the flow cannot be turned into an open redirect.
func (h *LoginHandler) Start(w http.ResponseWriter, r *http.Request) {
	sess, ok := session.FromContext(r.Context())
	if !ok {
		http.Error(w, "session unavailable", http.StatusInternalServerError)
		return
	}
	target := h.target(r)
	if _, signedIn := h.identity(r); signedIn {
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	auth, err := h.client.BeginAuthorization()
	if err != nil {
		log.Error(r.Context(), log.TagAppDef, err, "oauth2-client: start login failed", log.String("registration", h.ID()))
		http.Error(w, "login unavailable", http.StatusBadGateway)
		return
	}
	session.Set(sess, loginAttemptKey(h.ID()), loginAttempt{State: auth.State, Verifier: auth.Verifier, ReturnURL: target})
	http.Redirect(w, r, auth.URL, http.StatusFound)
}

// target is where this request should land after signing in: the rd parameter
// when it is a safe relative URL, else the registration's default.
func (h *LoginHandler) target(r *http.Request) string {
	rd := r.URL.Query().Get(loginReturnParam)
	if rd != "" && strings.HasPrefix(rd, "/") && !strings.HasPrefix(rd, "//") && !strings.Contains(rd, "\\") {
		return rd
	}
	return h.cfg.DefaultTargetURL
}

// Callback finishes the login flow: it checks the echoed state against the
// session's attempt, exchanges the code (with the PKCE verifier), reads the
// user's identity from the provider's UserInfo endpoint, stores both in the
// session, rotates the session id (defence against session fixation) and
// redirects to the return URL.
func (h *LoginHandler) Callback(w http.ResponseWriter, r *http.Request) {
	sess, ok := session.FromContext(r.Context())
	if !ok {
		http.Error(w, "session unavailable", http.StatusInternalServerError)
		return
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		h.fail(w, r, http.StatusUnauthorized, "provider refused sign-in: "+e)
		return
	}
	attempt, ok, err := session.Get[loginAttempt](sess, loginAttemptKey(h.ID()))
	if err != nil || !ok {
		h.fail(w, r, http.StatusBadRequest, errNoLoginAttempt.Error())
		return
	}
	sess.Delete(loginAttemptKey(h.ID()))
	if subtle.ConstantTimeCompare([]byte(attempt.State), []byte(q.Get("state"))) != 1 {
		h.fail(w, r, http.StatusBadRequest, errLoginState.Error())
		return
	}

	tok, err := h.client.Exchange(r.Context(), &Authorization{Verifier: attempt.Verifier}, q.Get("code"))
	if err != nil {
		h.fail(w, r, http.StatusBadGateway, "token exchange failed")
		return
	}
	info, err := h.client.provider.UserInfo(r.Context(), tok.AccessToken)
	if err != nil {
		h.fail(w, r, http.StatusBadGateway, "reading user info failed")
		return
	}
	session.Set(sess, loginTokenKey(h.ID()), storeToken(tok))
	session.Set(sess, loginUserKey(h.ID()), info)
	sess.RenewID()
	http.Redirect(w, r, attempt.ReturnURL, http.StatusFound)
}

func (h *LoginHandler) fail(w http.ResponseWriter, r *http.Request, status int, msg string) {
	log.Error(r.Context(), log.TagAppDef, nil, "oauth2-client: login callback failed", log.String("registration", h.ID()), log.String("reason", msg))
	http.Error(w, msg, status)
}

// identity resolves the signed-in user on r: the session's token (refreshed
// through the provider when it has expired or is about to) and the UserInfo
// claims stored at sign-in, as a security.Authentication. ok is false for a
// signed-out session, or one whose token expired with no refresh token.
func (h *LoginHandler) identity(r *http.Request) (*security.Authentication, bool) {
	sess, ok := session.FromContext(r.Context())
	if !ok {
		return nil, false
	}
	st, ok, err := session.Get[storedToken](sess, loginTokenKey(h.ID()))
	if err != nil || !ok || st.AccessToken == "" {
		return nil, false
	}
	if !st.usable() {
		if st.RefreshToken == "" {
			return nil, false
		}
		tok, err := h.client.Refresh(r.Context(), st.RefreshToken)
		if err != nil {
			return nil, false
		}
		st = storeToken(tok)
		session.Set(sess, loginTokenKey(h.ID()), st)
	}
	info, _, _ := session.Get[map[string]any](sess, loginUserKey(h.ID()))
	subject, _ := info[loginSubjectClaim].(string)
	return &security.Authentication{
		Principal:     security.Principal{Subject: subject, Claims: info},
		Token:         st.AccessToken,
		Authenticated: true,
		Authorities:   userAuthorities(info[loginAuthoritiesClaim]),
	}, true
}

// Middleware protects pages behind the login flow. A signed-in request
// proceeds with its security.Authentication on the context (for
// security.Require and the server families' Authorize); a signed-out one is
// redirected to the login path — with the request's own URL as the return
// target when it is a GET — or, when required is false, proceeds anonymous.
func (h *LoginHandler) Middleware(required bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return h.withSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth, ok := h.identity(r)
			if !ok {
				if !required {
					next.ServeHTTP(w, r)
					return
				}
				login := h.cfg.LoginPath
				if r.Method == http.MethodGet {
					login += "?" + loginReturnParam + "=" + url.QueryEscape(r.URL.RequestURI())
				}
				http.Redirect(w, r, login, http.StatusFound)
				return
			}
			next.ServeHTTP(w, r.WithContext(security.WithAuthentication(r.Context(), auth)))
		}))
	}
}

// User returns the signed-in user's UserInfo claims and subject, reading
// (and refreshing) the session token as needed. ok is false when signed out.
func (h *LoginHandler) User(r *http.Request) (subject string, claims map[string]any, ok bool) {
	auth, ok := h.identity(r)
	if !ok {
		return "", nil, false
	}
	return auth.Principal.Subject, auth.Principal.Claims, true
}

// Token returns the signed-in user's access token for calls to the provider
// on their behalf, refreshed when expired. ok is false when signed out.
func (h *LoginHandler) Token(r *http.Request) (*oauth2.Token, bool) {
	sess, ok := session.FromContext(r.Context())
	if !ok {
		return nil, false
	}
	if _, ok := h.identity(r); !ok {
		return nil, false
	}
	st, _, err := session.Get[storedToken](sess, loginTokenKey(h.ID()))
	if err != nil {
		return nil, false
	}
	return st.token(), true
}

// Logout signs the user out: the login flow's attributes leave the session,
// and a session left with nothing else is destroyed outright.
func (h *LoginHandler) Logout(w http.ResponseWriter, r *http.Request) {
	sess, ok := session.FromContext(r.Context())
	if !ok {
		return
	}
	sess.Delete(loginTokenKey(h.ID()))
	sess.Delete(loginUserKey(h.ID()))
	sess.Delete(loginAttemptKey(h.ID()))
	if len(sess.Keys()) == 0 {
		sess.Invalidate()
	}
}

// userAuthorities flattens a UserInfo claim into authorities: a
// space-delimited string (the OAuth2 "scope" form) or a JSON array.
func userAuthorities(v any) []string {
	switch t := v.(type) {
	case string:
		return strings.Fields(t)
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

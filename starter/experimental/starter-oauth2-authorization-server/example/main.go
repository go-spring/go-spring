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
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterHTTPServer "go-spring.org/starter-http-server"
	StarterOAuth2AuthorizationServer "go-spring.org/starter-oauth2-authorization-server"
	_ "go-spring.org/starter-oauth2-resourceserver"
	// Blank-importing the resourceserver starter registers the validator
	// configured under spring.security.oauth2.resourceserver.jwt.api.
)

// base is where the application listens; the authorization server is mounted
// under /oauth2 and must be reachable there for the issuer to be truthful.
const base = "http://127.0.0.1:9090"

// tokenResponse mirrors the RFC 6749 §5.1 token endpoint response.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

func init() {
	// The http entry's Driver builds the application's single handler on the
	// server starter-http-server assembles from ${spring.http.api}: it mounts
	// the authorization server's endpoints under /oauth2 and protects the
	// business API with the security middleware chain (CORS + authentication +
	// authorization), where authentication is the resourceserver starter's
	// validator — the same one an external resource server would build from the
	// issuer's metadata.
	gs.Provide(func(
		as *StarterOAuth2AuthorizationServer.AuthServer,
		validator security.TokenValidator,
	) StarterHTTPServer.Driver {
		return &apiDriver{as: as, validator: validator}
	},
		gs.IndexArg(0, gs.TagArg("")), gs.IndexArg(1, gs.TagArg("api"))).Name("api")

}

func main() {
	// The seam for the resource-owner login, contributed as a bean: this
	// example simulates an already-authenticated user "alice" holding the
	// "admin" authority. A real app checks its session / login here.
	gs.Provide(func() StarterOAuth2AuthorizationServer.ResourceOwnerAuthenticator {
		return StarterOAuth2AuthorizationServer.ResourceOwnerAuthenticatorFunc(func(*http.Request) (string, []string, bool) {
			return "alice", []string{"admin"}, true
		})
	}).Name("example.owner")

	// An optional TokenCustomizer: add an "aud" claim so the resource server's
	// audience check (spring.security.oauth2.resourceserver.jwt.api.audiences)
	// has something to match.
	gs.Provide(func() StarterOAuth2AuthorizationServer.TokenCustomizer {
		return StarterOAuth2AuthorizationServer.TokenCustomizerFunc(func(_ context.Context, _ *StarterOAuth2AuthorizationServer.TokenContext, claims jwt.MapClaims) error {
			claims["aud"] = "orders-api"
			return nil
		})
	}).Name("example.customizer")

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "Follow the README commands in another terminal.")
}

// apiDriver is the application's Driver for the http entry.
type apiDriver struct {
	as        *StarterOAuth2AuthorizationServer.AuthServer
	validator security.TokenValidator
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	cors := StarterHTTPServer.CORS(StarterHTTPServer.CORSConfig{
		AllowedOrigins: []string{"https://app.example.com"},
		AllowedHeaders: []string{"Authorization", "Content-Type"},
		MaxAge:         600,
	})

	mux := s.ServeMux()

	// Authorization server: /oauth2/authorize, /oauth2/token, /oauth2/jwks,
	// /oauth2/introspect, /oauth2/revoke and the RFC 8414 metadata document.
	mux.Handle("/oauth2/", http.StripPrefix("/oauth2", d.as.Handler()))

	// Resource server: /api/me requires a valid token; /api/admin additionally
	// requires the "admin" authority — the ordered chain authenticates before
	// it authorizes.
	mux.Handle("/api/me", StarterHTTPServer.Chain(cors, StarterHTTPServer.Authenticate(d.validator, true))(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a, _ := security.FromContext(r.Context())
			_, _ = fmt.Fprintf(w, "hello %s", a.Principal.Subject)
		})))
	mux.Handle("/api/admin", StarterHTTPServer.Chain(cors, StarterHTTPServer.Authenticate(d.validator, true), StarterHTTPServer.Authorize("admin"))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("admin ok"))
		})))

	// A browser-style, cookie-based route guarded by CSRF double-submit.
	mux.Handle("/session", StarterHTTPServer.CSRF(StarterHTTPServer.CSRFConfig{})(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("session ok"))
		})))

	return s, nil
}

func runTest() {
	// 1. Drive the authorization_code + PKCE flow as a public client would.
	verifier := StarterOAuth2AuthorizationServer.GenerateVerifier()
	challenge := StarterOAuth2AuthorizationServer.Challenge(verifier, "S256")

	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {"spa"},
		"redirect_uri":          {base + "/callback"},
		"scope":                 {"read write"},
		"state":                 {"xyz"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	code := authorizeCode(q, "xyz")

	// 2. Exchange the code (with the verifier) for tokens.
	tok := exchange(url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {base + "/callback"},
		"client_id":     {"spa"},
		"code_verifier": {verifier},
	})
	if tok.AccessToken == "" || tok.RefreshToken == "" {
		smoke.Fail("authorization_code: missing tokens: %+v", tok)
	}

	// 3. The resource server — the resourceserver starter's validator, sharing
	// the signing secret — accepts the issued token.
	if status, body := apiGet("/api/me", tok.AccessToken); status != 200 || body != "hello alice" {
		smoke.Fail("/api/me: status=%d body=%q", status, body)
	}
	if status, body := apiGet("/api/admin", tok.AccessToken); status != 200 || body != "admin ok" {
		smoke.Fail("/api/admin: status=%d body=%q", status, body)
	}
	if status, _ := apiGet("/api/me", ""); status != http.StatusUnauthorized {
		smoke.Fail("/api/me no-token: expected 401, got %d", status)
	}

	// 4. refresh_token mints a fresh access token; replaying the rotated one fails.
	refreshed := exchange(url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {"spa"},
	})
	if refreshed.AccessToken == "" {
		smoke.Fail("refresh_token: no access token")
	}
	if status, _ := postForm("/oauth2/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {"spa"},
	}, nil); status != http.StatusBadRequest {
		smoke.Fail("rotated refresh_token replay: expected 400, got %d", status)
	}

	// 5. client_credentials for the confidential client.
	cc := exchange(url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {"svc"},
		"client_secret": {"svc-secret"},
		"scope":         {"read"},
	})
	if cc.AccessToken == "" || cc.RefreshToken != "" {
		smoke.Fail("client_credentials: got %+v", cc)
	}

	// 6. The resource server introspects the user token, then revokes it.
	var intro map[string]any
	if status, body := postForm("/oauth2/introspect", url.Values{
		"token": {refreshed.AccessToken}, "client_id": {"rs"}, "client_secret": {"rs-secret"},
	}, &intro); status != 200 || intro["active"] != true {
		smoke.Fail("introspect live token: status=%d body=%q", status, body)
	}
	if status, _ := postForm("/oauth2/revoke", url.Values{
		"token": {refreshed.AccessToken}, "client_id": {"spa"},
	}, nil); status != http.StatusOK {
		smoke.Fail("revoke: expected 200, got %d", status)
	}
	intro = nil
	if status, body := postForm("/oauth2/introspect", url.Values{
		"token": {refreshed.AccessToken}, "client_id": {"rs"}, "client_secret": {"rs-secret"},
	}, &intro); status != 200 || intro["active"] != false {
		smoke.Fail("introspect revoked token: status=%d body=%q", status, body)
	}

	// 7. PKCE mismatch is rejected, /jwks is served, and the metadata document
	// names this server's endpoints.
	badVerifier := StarterOAuth2AuthorizationServer.GenerateVerifier()
	code2 := authorizeCode(url.Values{
		"response_type":         {"code"},
		"client_id":             {"spa"},
		"redirect_uri":          {base + "/callback"},
		"code_challenge":        {StarterOAuth2AuthorizationServer.Challenge(badVerifier, "S256")},
		"code_challenge_method": {"S256"},
	}, "")
	if status, _ := postForm("/oauth2/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code2},
		"redirect_uri":  {base + "/callback"},
		"client_id":     {"spa"},
		"code_verifier": {"not-the-verifier"},
	}, nil); status != http.StatusBadRequest {
		smoke.Fail("PKCE mismatch: expected 400, got %d", status)
	}
	if status, body := apiGetRaw(base + "/oauth2/jwks"); status != 200 || !strings.Contains(body, `"keys"`) {
		smoke.Fail("/oauth2/jwks: status=%d body=%q", status, body)
	}
	if status, body := apiGetRaw(base + "/oauth2/.well-known/oauth-authorization-server"); status != 200 {
		smoke.Fail("metadata: status=%d body=%q", status, body)
	} else {
		var meta map[string]any
		if err := json.Unmarshal([]byte(body), &meta); err != nil || meta["token_endpoint"] != base+"/oauth2/token" {
			smoke.Fail("metadata token_endpoint: %q", body)
		}
	}
	// Unsafe POST without a CSRF double-submit token is rejected with 403.
	if status, _ := postForm("/session", url.Values{}, nil); status != http.StatusForbidden {
		smoke.Fail("POST /session without CSRF token: expected 403, got %d", status)
	}

	fmt.Println("Response from resource server: hello alice; admin ok")
	fmt.Println("Authorization code + PKCE: issued access + refresh tokens; refresh rotated; PKCE mismatch rejected")
	fmt.Printf("Introspection after revoke: %s\n", `"active":false`)
}

// authorizeCode drives /authorize without following the redirect and returns
// the code it carries.
func authorizeCode(q url.Values, wantState string) string {
	loc := authorizeRedirect(q)
	if wantState != "" && loc.Query().Get("state") != wantState {
		smoke.Fail("state not echoed: %q", loc.Query().Get("state"))
	}
	code := loc.Query().Get("code")
	if code == "" {
		smoke.Fail("no code in authorize redirect: %s", loc)
	}
	return code
}

func authorizeRedirect(q url.Values) *url.URL {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(base + "/oauth2/authorize?" + q.Encode())
	if err != nil {
		smoke.Fail("GET /authorize: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusFound {
		smoke.Fail("/authorize status = %d, want 302", resp.StatusCode)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		smoke.Fail("parse Location: %v", err)
	}
	return loc
}

// exchange posts to the token endpoint and expects 200.
func exchange(form url.Values) tokenResponse {
	var tok tokenResponse
	if status, body := postForm("/oauth2/token", form, &tok); status != 200 {
		smoke.Fail("/token %s: status=%d body=%q", form.Get("grant_type"), status, body)
	}
	return tok
}

// postForm posts form to path on this server, decoding v when non-nil, and
// returns the status and raw body.
func postForm(path string, form url.Values, v any) (int, string) {
	resp := smoke.Post(base+path, "application/x-www-form-urlencoded", form.Encode())
	if v != nil {
		resp.JSON(v)
	}
	return resp.Status, resp.Body
}

// apiGet calls a protected route, token being the bearer token when non-empty.
func apiGet(path, token string) (int, string) {
	req, _ := http.NewRequest(http.MethodGet, base+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return do(req)
}

func apiGetRaw(url string) (int, string) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	return do(req)
}

func do(req *http.Request) (int, string) {
	resp := smoke.Do(req)
	return resp.Status, resp.Body
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

func init() {
	// Ensure relative paths like conf/app.properties resolve when launched from
	// outside this directory.
	_, file, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(file))
	}
}

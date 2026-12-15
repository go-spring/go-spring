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
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-http-client"
	StarterOAuth2Client "go-spring.org/starter-oauth2-client"
	"go-spring.org/stdlib/httpclt"
	// Blank-importing the HTTP client starter installs the DoRequest hook that
	// routes calls by Target and attaches the cited registration's token.
	"golang.org/x/oauth2"
)

// issuedToken is the access token the stand-in authorization server hands out
// for client_credentials and the resource server expects to see on protected
// requests.
const issuedToken = "demo-access-token"

// expectedAudience is the extra token-endpoint parameter configured via
// token-params; the stand-in token endpoint asserts it arrives.
const expectedAudience = "https://api.example.com"

// Service consumes both registrations defined under conf/app.properties:
//   - "downstream" (confidential) injected both as *Client and via the
//     standard oauth2.TokenSource interface,
//   - "login" (public, no secret) for the authorization_code + PKCE flow.
type Service struct {
	Downstream *StarterOAuth2Client.Client `autowire:"downstream"`
	Tokens     oauth2.TokenSource          `autowire:"downstream"`
	Login      *StarterOAuth2Client.Client `autowire:"login"`
}

// startAuthServer runs a minimal OIDC-discoverable authorization server on
// :9401. It binds the listener synchronously before returning so discovery
// during bean construction never races against startup.
func startAuthServer() error {
	var (
		mu    sync.Mutex
		codes = map[string]string{}
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"http://127.0.0.1:9401","authorization_endpoint":"http://127.0.0.1:9401/oauth/authorize","token_endpoint":"http://127.0.0.1:9401/oauth/token"}`))
	})
	mux.HandleFunc("/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		codes["demo-code"] = q.Get("code_challenge")
		mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?code=demo-code&state="+q.Get("state"), http.StatusFound)
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.PostForm.Get("grant_type") {
		case "client_credentials":
			if aud := r.PostForm.Get("audience"); aud != expectedAudience {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = fmt.Fprintf(w, `{"error":"invalid_target","error_description":"unexpected audience %q"}`, aud)
				return
			}
			_, _ = fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":3600}`, issuedToken)
		case "authorization_code":
			mu.Lock()
			challenge := codes[r.PostForm.Get("code")]
			delete(codes, r.PostForm.Get("code"))
			mu.Unlock()
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if challenge == "" || challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"user-access-token","refresh_token":"user-refresh-1","token_type":"Bearer","expires_in":3600}`))
		case "refresh_token":
			if r.PostForm.Get("refresh_token") != "user-refresh-1" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"user-access-token-2","refresh_token":"user-refresh-2","token_type":"Bearer","expires_in":3600}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "unsupported_grant_type"})
		}
	})
	ln, err := net.Listen("tcp", "127.0.0.1:9401")
	if err != nil {
		return err
	}
	go func() { _ = http.Serve(ln, mux) }()
	return nil
}

// startResourceServer runs a protected downstream API on :9402 that requires
// the bearer token minted above.
func startResourceServer() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/json", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+issuedToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"greeting":"hello from a declarative route"}`))
	})
	mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+issuedToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("missing or invalid bearer token"))
			return
		}
		_, _ = w.Write([]byte("hello from protected resource"))
	})
	// /api/flaky fails with 503 on its first two calls, then succeeds. It proves
	// the resilience transport retries transient 5xx responses transparently.
	mux.HandleFunc("/api/flaky", func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&flakyHits, 1) <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered after retries"))
	})
	ln, err := net.Listen("tcp", "127.0.0.1:9402")
	if err != nil {
		return err
	}
	go func() { _ = http.Serve(ln, mux) }()
	return nil
}

// flakyHits counts how many times /api/flaky has been hit, so the resilient
// client's retries are observable.
var flakyHits int32

func main() {
	if err := startAuthServer(); err != nil {
		fail("start auth server: %v", err)
	}
	if err := startResourceServer(); err != nil {
		fail("start resource server: %v", err)
	}

	// Register the service as a root object so the container instantiates it
	// even though nothing else depends on it.
	svrBean := gs.Provide(&Service{}).As[gs.Rooter]()

	gs.RunSmoke(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 1: confidential client_credentials via HTTPClient().
	resp, err := s.Downstream.HTTPClient().Get("http://127.0.0.1:9402/api/hello")
	if err != nil {
		fail("request failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "hello from protected resource" {
		fail("unexpected hello response: status=%d body=%q", resp.StatusCode, string(body))
	}

	// Feature 2: oauth2.TokenSource seam and cached observation handles.
	tok, err := s.Tokens.Token()
	if err != nil || tok.AccessToken != issuedToken {
		fail("token source failed: tok=%v err=%v", tok, err)
	}
	if !s.Downstream.TokenSource().Valid() {
		fail("expected cached token to be valid")
	}
	if peek := s.Downstream.TokenSource().Peek(); peek == nil || peek.AccessToken != issuedToken {
		fail("unexpected peeked token: %+v", peek)
	}

	// Feature 2b: a starter-http-client route cites the registration by name and
	// calls through the standard httpclt seam with the bearer token attached.
	_, viaRoute, err := httpclt.JSONResponse[map[string]string](ctx, httpclt.Metadata{
		Target: "127.0.0.1:9402", Schema: "http", Method: http.MethodGet, RawPath: "/api/json",
	})
	if err != nil || viaRoute["greeting"] != "hello from a declarative route" {
		fail("declarative route with oauth2: out=%v err=%v", viaRoute, err)
	}

	// Feature 3: composable Transport(next) wraps any custom transport.
	custom := &http.Client{Transport: s.Downstream.Transport(http.DefaultTransport)}
	cResp, err := custom.Get("http://127.0.0.1:9402/api/hello")
	if err != nil {
		fail("composable transport failed: %v", err)
	}
	_, _ = io.Copy(io.Discard, cResp.Body)
	_ = cResp.Body.Close()
	if cResp.StatusCode != http.StatusOK {
		fail("composable transport status: %d", cResp.StatusCode)
	}

	// Feature 4: public client authorization_code with PKCE + refresh_token.
	if !s.Login.Public() || s.Login.HTTPClient() != nil {
		fail("expected login to be a public client with no HTTPClient")
	}
	auth, err := s.Login.BeginAuthorization()
	if err != nil {
		fail("begin authorization: %v", err)
	}
	if !strings.HasPrefix(auth.URL, "http://127.0.0.1:9401/oauth/authorize") || !strings.Contains(auth.URL, "code_challenge_method=S256") {
		fail("unexpected authorization URL: %s", auth.URL)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	redir, err := noFollow.Get(auth.URL)
	if err != nil {
		fail("authorize redirect: %v", err)
	}
	_ = redir.Body.Close()
	cb, _ := url.Parse(redir.Header.Get("Location"))
	if !auth.MatchesState(cb.Query().Get("state")) {
		fail("callback state mismatch")
	}
	userTok, err := s.Login.Exchange(ctx, auth, cb.Query().Get("code"))
	if err != nil || userTok.AccessToken != "user-access-token" || userTok.RefreshToken != "user-refresh-1" {
		fail("exchange failed: tok=%+v err=%v", userTok, err)
	}
	refreshed, err := s.Login.Refresh(ctx, userTok.RefreshToken)
	if err != nil || refreshed.AccessToken != "user-access-token-2" || refreshed.RefreshToken != "user-refresh-2" {
		fail("refresh failed: tok=%+v err=%v", refreshed, err)
	}

	// Feature 5: resilience. The downstream client calls a flaky endpoint
	// that returns 503 twice before succeeding; governance retries recover it.
	flakyResp, err := s.Downstream.HTTPClient().Get("http://127.0.0.1:9402/api/flaky")
	if err != nil {
		fail("flaky request failed: %v", err)
	}
	flakyBody, _ := io.ReadAll(flakyResp.Body)
	_ = flakyResp.Body.Close()
	if flakyResp.StatusCode != http.StatusOK || string(flakyBody) != "recovered after retries" {
		fail("resilience retry did not recover: status=%d body=%q", flakyResp.StatusCode, string(flakyBody))
	}
	if got := atomic.LoadInt32(&flakyHits); got != 3 {
		fail("expected 3 attempts (2 failures + 1 success), got %d", got)
	}

	fmt.Println("Response from protected resource:", string(body))
	fmt.Println("Token from TokenSource:", tok.AccessToken)
	fmt.Println("Token expiry (observed):", s.Downstream.TokenSource().Expiry())
	fmt.Println("Authorization Code + PKCE + Refresh:", refreshed.AccessToken)
	fmt.Printf("Resilience: recovered after %d attempts: %s\n", atomic.LoadInt32(&flakyHits), string(flakyBody))
	verifyObservability()
}

func fail(format string, args ...any) {
	log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2, log.Msgf(format, args...))
	os.Exit(1)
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

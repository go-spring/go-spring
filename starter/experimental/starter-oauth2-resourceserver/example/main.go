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
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
	_ "go-spring.org/starter-oauth2-resourceserver"
	// Blank-importing the starter registers the validators configured under
	// spring.security.oauth2.resourceserver.jwt — one per key source.
)

// secret is the shared HMAC key behind the "hmac" entry. It matches
// spring.security.oauth2.resourceserver.jwt.hmac.secret in conf/app.properties,
// so tokens this example mints verify against the validator the starter builds.
const secret = "example-shared-secret"

func main() {
	// The stand-in identity provider comes up first: the "oidc" entry resolves
	// its discovery document when the validator is constructed, and both remote
	// entries fetch their keys from it — lazily, on the first validation.
	idp, err := newFakeIdP()
	if err != nil {
		fail("start fake idp: %v", err)
	}

	// Each entry is exported as the framework-neutral security.TokenValidator
	// bean named after its config sub-key, so the application depends only on
	// the seam and composes it with the security middleware kit.
	gs.Provide(func(hmac, remote, oidc, opaque security.TokenValidator) *gs.HttpServeMux {
		mux := http.NewServeMux()
		for name, v := range map[string]security.TokenValidator{"hmac": hmac, "remote": remote, "oidc": oidc, "opaque": opaque} {
			sub := http.NewServeMux()
			// /<entry>/me echoes the authenticated subject — reaching it means
			// the bearer token already verified in the Authenticate middleware.
			sub.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
				a, _ := security.FromContext(r.Context())
				_, _ = fmt.Fprintf(w, "hello %s", a.Principal.Subject)
			})
			mux.Handle("/"+name+"/", http.StripPrefix("/"+name, StarterHTTPServer.Authenticate(v, true)(sub)))
		}
		return &gs.HttpServeMux{Handler: mux}
	}, gs.IndexArg(0, gs.TagArg("hmac")), gs.IndexArg(1, gs.TagArg("remote")), gs.IndexArg(2, gs.TagArg("oidc")), gs.IndexArg(3, gs.TagArg("opaque")))

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(idp)
	}, "Follow the README commands in another terminal.")
}

// runTest walks the three key sources. The first request to each remote entry
// loads its key set; everything after is served from the cache unless a
// rotation forces a reload.
func runTest(idp *fakeIdP) {
	const api = "example-api"

	// --- hmac: a shared secret -------------------------------------------
	if status, _ := do("/hmac/me", ""); status != http.StatusUnauthorized {
		fail("hmac no token: expected 401, got %d", status)
	}
	user := mintHS(secret, jwt.MapClaims{"sub": "alice", "aud": api, "exp": time.Now().Add(time.Hour).Unix()})
	if status, body := do("/hmac/me", user); status != 200 || body != "hello alice" {
		fail("hmac /me: status=%d body=%q", status, body)
	}
	if status, _ := do("/hmac/me", mintHS(secret, jwt.MapClaims{"sub": "x", "aud": "other-api", "exp": time.Now().Add(time.Hour).Unix()})); status != http.StatusUnauthorized {
		fail("hmac wrong audience: expected 401, got %d", status)
	}
	if status, _ := do("/hmac/me", mintHS("wrong", jwt.MapClaims{"sub": "x", "aud": api, "exp": time.Now().Add(time.Hour).Unix()})); status != http.StatusUnauthorized {
		fail("hmac wrong secret: expected 401, got %d", status)
	}

	// --- remote: a JWKS endpoint without discovery ------------------------
	if status, body := do("/remote/me", idp.issue("bob", "", api)); status != 200 || body != "hello bob" {
		fail("remote /me: status=%d body=%q", status, body)
	}
	// Algorithm confusion: the public key pasted as an HMAC secret is refused.
	if status, _ := do("/remote/me", mintHS(idp.publicKeyPEM(), jwt.MapClaims{"sub": "mallory", "aud": api, "exp": time.Now().Add(time.Hour).Unix()})); status != http.StatusUnauthorized {
		fail("remote alg-confusion: expected 401, got %d", status)
	}
	// Rotation: the issuer swaps its key. The cache reloads at most once a
	// second, so wait out the throttle, then present the new token — it is
	// accepted on its first try, without a restart; the old key's is not.
	if err := idp.rotate("key-2"); err != nil {
		fail("rotate key: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if status, body := do("/remote/me", idp.issue("carol", "", api)); status != 200 || body != "hello carol" {
		fail("remote after rotation: status=%d body=%q", status, body)
	}

	// --- oidc: issuer-uri resolved through discovery ----------------------
	if status, body := do("/oidc/me", idp.issue("dave", "http://"+idpAddr, api)); status != 200 || body != "hello dave" {
		fail("oidc /me: status=%d body=%q", status, body)
	}
	if status, _ := do("/oidc/me", idp.issue("eve", "https://evil.example.com", api)); status != http.StatusUnauthorized {
		fail("oidc foreign issuer: expected 401, got %d", status)
	}

	// --- opaque: RFC 7662 introspection -------------------------------------
	// The issuer vouches for this token; the identity comes from its answer.
	if status, body := do("/opaque/me", "opaque-alice"); status != 200 || body != "hello alice" {
		fail("opaque /me: status=%d body=%q", status, body)
	}
	// A token the issuer does not vouch for is refused.
	if status, _ := do("/opaque/me", "opaque-revoked"); status != http.StatusUnauthorized {
		fail("opaque revoked: expected 401, got %d", status)
	}

	fmt.Println("Response from resource server: rejected missing, forged, wrong-audience, alg-confused and foreign-issuer tokens; verified hmac, jwk-set-uri, issuer-uri and opaque (introspected) tokens; picked up a rotated key without restart")
}

// do issues a GET and returns status and body. token, when non-empty, is sent
// as an Authorization: Bearer header.
func do(path, token string) (int, string) {
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:9090"+path, nil)
	if err != nil {
		fail("build request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fail("do %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func fail(format string, args ...any) {
	log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2, log.Msgf(format, args...))
	os.Exit(1)
}

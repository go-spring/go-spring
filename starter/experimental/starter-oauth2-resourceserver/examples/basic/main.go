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
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"

	// Blank-importing the starter registers the validators configured under
	// spring.security.oauth2.resourceserver.jwt — one per key source.
	_ "go-spring.org/starter-oauth2-resourceserver"
)

// secret is the shared HMAC key behind the "hmac" entry. It matches
// spring.security.oauth2.resourceserver.jwt.hmac.secret in conf/app.properties,
// so tokens this example mints verify against the validator the starter builds.
const secret = "example-shared-secret"

// newServer builds the net/http server's Server bean from the four validator
// beans.
func newServer(hmac, remote, oidc, opaque security.TokenValidator) StarterHTTPServer.Server {
	return &apiServer{hmac: hmac, remote: remote, oidc: oidc, opaque: opaque}
}

// apiServer is the net/http server's Server bean: the standard assembly, then
// one Authenticate-guarded subtree per entry.
type apiServer struct {
	hmac, remote, oidc, opaque security.TokenValidator
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	s, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	hmac, remote, oidc, opaque := d.hmac, d.remote, d.oidc, d.opaque
	for name, v := range map[string]security.TokenValidator{"hmac": hmac, "remote": remote, "oidc": oidc, "opaque": opaque} {
		sub := http.NewServeMux()
		// /<entry>/me echoes the authenticated subject — reaching it means
		// the bearer token already verified in the Authenticate middleware.
		sub.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
			a, _ := security.FromContext(r.Context())
			_, _ = fmt.Fprintf(w, "hello %s", a.Principal.Subject)
		})
		s.ServeMux.Handle("/"+name+"/", http.StripPrefix("/"+name, StarterHTTPServer.Authenticate(v, true)(sub)))
	}
	return s, nil
}

func init() {
	// Each entry is exported as the framework-neutral security.TokenValidator
	// bean named after its config sub-key, so the application depends only on
	// the seam and composes it with the security middleware kit.
	gs.Provide(newServer,
		gs.IndexArg(0, gs.TagArg("hmac")), gs.IndexArg(1, gs.TagArg("remote")), gs.IndexArg(2, gs.TagArg("oidc")), gs.IndexArg(3, gs.TagArg("opaque")),
	).Name("api")
}

// idp is the stand-in identity provider, started in main before the
// application and read by runTest, which issues tokens through it.
var idp *fakeIdP

func main() {
	// The stand-in identity provider comes up first: the "oidc" entry resolves
	// its discovery document when the validator is constructed, and both remote
	// entries fetch their keys from it — lazily, on the first validation.
	var err error
	idp, err = newFakeIdP()
	if err != nil {
		smoke.Fail("start fake idp: %v", err)
	}

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest walks the three key sources. The first request to each remote entry
// loads its key set; everything after is served from the cache unless a
// rotation forces a reload.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.http.api.addr}"`
}) {
	const api = "example-api"
	base := "http://" + ts.Addr

	// --- hmac: a shared secret -------------------------------------------
	if resp := do(base, "/hmac/me", ""); resp.Status != http.StatusUnauthorized {
		smoke.Fail("hmac no token: expected 401, got %d", resp.Status)
	}
	user := mintHS(secret, jwt.MapClaims{"sub": "alice", "aud": api, "exp": time.Now().Add(time.Hour).Unix()})
	if resp := do(base, "/hmac/me", user); resp.Status != 200 || resp.Body != "hello alice" {
		smoke.Fail("hmac /me: status=%d body=%q", resp.Status, resp.Body)
	}
	if resp := do(base, "/hmac/me", mintHS(secret, jwt.MapClaims{"sub": "x", "aud": "other-api", "exp": time.Now().Add(time.Hour).Unix()})); resp.Status != http.StatusUnauthorized {
		smoke.Fail("hmac wrong audience: expected 401, got %d", resp.Status)
	}
	if resp := do(base, "/hmac/me", mintHS("wrong", jwt.MapClaims{"sub": "x", "aud": api, "exp": time.Now().Add(time.Hour).Unix()})); resp.Status != http.StatusUnauthorized {
		smoke.Fail("hmac wrong secret: expected 401, got %d", resp.Status)
	}

	// --- remote: a JWKS endpoint without discovery ------------------------
	if resp := do(base, "/remote/me", idp.issue("bob", "", api)); resp.Status != 200 || resp.Body != "hello bob" {
		smoke.Fail("remote /me: status=%d body=%q", resp.Status, resp.Body)
	}
	// Algorithm confusion: the public key pasted as an HMAC secret is refused.
	if resp := do(base, "/remote/me", mintHS(idp.publicKeyPEM(), jwt.MapClaims{"sub": "mallory", "aud": api, "exp": time.Now().Add(time.Hour).Unix()})); resp.Status != http.StatusUnauthorized {
		smoke.Fail("remote alg-confusion: expected 401, got %d", resp.Status)
	}
	// Rotation: the issuer swaps its key. The cache reloads at most once a
	// second, so wait out the throttle, then present the new token — it is
	// accepted on its first try, without a restart; the old key's is not.
	if err := idp.rotate("key-2"); err != nil {
		smoke.Fail("rotate key: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if resp := do(base, "/remote/me", idp.issue("carol", "", api)); resp.Status != 200 || resp.Body != "hello carol" {
		smoke.Fail("remote after rotation: status=%d body=%q", resp.Status, resp.Body)
	}

	// --- oidc: issuer-uri resolved through discovery ----------------------
	if resp := do(base, "/oidc/me", idp.issue("dave", "http://"+idpAddr, api)); resp.Status != 200 || resp.Body != "hello dave" {
		smoke.Fail("oidc /me: status=%d body=%q", resp.Status, resp.Body)
	}
	if resp := do(base, "/oidc/me", idp.issue("eve", "https://evil.example.com", api)); resp.Status != http.StatusUnauthorized {
		smoke.Fail("oidc foreign issuer: expected 401, got %d", resp.Status)
	}

	// --- opaque: RFC 7662 introspection -------------------------------------
	// The issuer vouches for this token; the identity comes from its answer.
	if resp := do(base, "/opaque/me", "opaque-alice"); resp.Status != 200 || resp.Body != "hello alice" {
		smoke.Fail("opaque /me: status=%d body=%q", resp.Status, resp.Body)
	}
	// A token the issuer does not vouch for is refused.
	if resp := do(base, "/opaque/me", "opaque-revoked"); resp.Status != http.StatusUnauthorized {
		smoke.Fail("opaque revoked: expected 401, got %d", resp.Status)
	}

	fmt.Println("Response from resource server: rejected missing, forged, wrong-audience, alg-confused and foreign-issuer tokens; verified hmac, jwk-set-uri, issuer-uri and opaque (introspected) tokens; picked up a rotated key without restart")
}

// do sends GET to the server's path. token, when non-empty, is sent as an
// Authorization: Bearer header.
func do(base, path, token string) smoke.Resp {
	req, _ := http.NewRequest(http.MethodGet, base+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return smoke.Do(req)
}

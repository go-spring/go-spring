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
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/stdlib/goutil"
)

// idpAddr is the address of the stand-in authorization server this example
// runs inside its own process, next to the resource server under test.
const idpAddr = "127.0.0.1:9091"

// fakeIdP stands in for an external authorization server. It serves an OIDC
// discovery document, a JWKS and an RFC 7662 introspection endpoint, signs
// RS256 access tokens, and can rotate its signing key while running — which is what lets the example prove that
// a resource server picks a new key up without a restart. It is opened before
// the application starts, so the issuer-uri discovery fetch at construction
// finds it serving; the jwk-set-uri entry's first JWKS fetch happens lazily on
// the first validation.
type fakeIdP struct {
	mu   sync.Mutex
	kid  string
	key  *rsa.PrivateKey
	jwks []byte
}

func newFakeIdP() (*fakeIdP, error) {
	idp := &fakeIdP{}
	if err := idp.rotate("key-1"); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"http://` + idpAddr + `","jwks_uri":"http://` + idpAddr + `/jwks"}`))
	})
	// RFC 7662 introspection for the opaque tokens this stand-in issues: it
	// vouches for a fixed table, everything else is inactive, and it insists
	// on the resource server's client secret.
	mux.HandleFunc("/introspect", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if _, pass, ok := r.BasicAuth(); !ok || pass != "rs-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.PostForm.Get("token") {
		case "opaque-alice":
			_, _ = w.Write([]byte(`{"active":true,"sub":"alice","aud":"example-api","scope":"orders:read","exp":4102444800}`))
		default:
			_, _ = w.Write([]byte(`{"active":false}`))
		}
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		idp.mu.Lock()
		defer idp.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(idp.jwks)
	})
	ln, err := net.Listen("tcp", idpAddr)
	if err != nil {
		return nil, err
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = http.Serve(ln, mux) }, goutil.InheritCancel)
	return idp, nil
}

// rotate replaces the published signing key. Only the new key is published from
// now on, so tokens signed by the previous one stop verifying.
func (idp *fakeIdP) rotate(kid string) error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	doc, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": kid, "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
	}}})
	if err != nil {
		return err
	}
	idp.mu.Lock()
	defer idp.mu.Unlock()
	idp.kid, idp.key, idp.jwks = kid, key, doc
	return nil
}

// issue signs an RS256 access token for subject, accepted by the audience aud.
func (idp *fakeIdP) issue(subject, iss, aud string, scopes ...string) string {
	idp.mu.Lock()
	kid, key := idp.kid, idp.key
	idp.mu.Unlock()
	scopesClaim, _ := json.Marshal(scopes)
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub": subject, "iss": iss, "aud": aud, "scope": scopesClaim,
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		smoke.Fail("sign token: %v", err)
	}
	return s
}

// publicKeyPEM returns the current signing key's public half as a PEM block.
// It is what an attacker would paste as an HMAC secret to try the
// algorithm-confusion attack the example proves is refused.
func (idp *fakeIdP) publicKeyPEM() string {
	idp.mu.Lock()
	defer idp.mu.Unlock()
	der, err := x509.MarshalPKIXPublicKey(&idp.key.PublicKey)
	if err != nil {
		smoke.Fail("marshal public key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// mintHS signs claims with an HMAC secret — how the forged tokens are made.
func mintHS(secret string, claims jwt.MapClaims) string {
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString([]byte(secret))
	if err != nil {
		smoke.Fail("sign token: %v", err)
	}
	return s
}

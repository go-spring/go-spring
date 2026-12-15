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

package StarterOAuth2ResourceServer

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestEntryRegistersValidator pins the wiring: an entry becomes a
// security.TokenValidator bean named after the entry, so callers inject the
// seam rather than the concrete type — and the concrete type still resolves to
// the very same bean.
func TestEntryRegistersValidator(t *testing.T) {
	const secret = "topsecret"
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.resourceserver.jwt.api.secret", secret)
		app.Property("spring.security.oauth2.resourceserver.jwt.api.issuer", "iss-a")
		app.Property("spring.security.oauth2.resourceserver.jwt.api.audiences", "orders-api")
	}).RunTest(t, func(ts *struct {
		Validator security.TokenValidator `autowire:"api"`
		Concrete  *Validator              `autowire:"api"`
	}) {
		if ts.Validator == nil {
			t.Fatal(`expected a security.TokenValidator bean named "api"`)
		}
		if ts.Concrete != ts.Validator {
			t.Fatal("the seam and the concrete type must resolve to the same bean")
		}

		token := mintHS(t, secret, jwt.MapClaims{
			"sub": "user-1", "iss": "iss-a", "aud": "orders-api",
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		auth, err := ts.Validator.Validate(t.Context(), token)
		assert.Error(t, err).Nil()
		assert.String(t, auth.Principal.Subject).Equal("user-1")
	})
}

// TestInertWithoutConfig locks the enable switch: importing the starter with no
// "${spring.security.oauth2.resourceserver.jwt}" entry registers no validator.
func TestInertWithoutConfig(t *testing.T) {
	gs.Web(false).RunTest(t, func(ts *struct {
		Validator security.TokenValidator `autowire:"?"`
	}) {
		if ts.Validator != nil {
			t.Fatalf("no configuration must register nothing, got %T", ts.Validator)
		}
	})
}

// TestAmbiguousKeySourceFailsStartup proves the key-source rule is enforced at
// binding time: an entry with two sources must not reach a running app.
func TestAmbiguousKeySourceFailsStartup(t *testing.T) {
	err := gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.resourceserver.jwt.api.secret", "s")
		app.Property("spring.security.oauth2.resourceserver.jwt.api.issuer-uri", "https://auth.example.com")
	}).Validate()
	assert.Error(t, err).Matches("multiple verification key sources")
}

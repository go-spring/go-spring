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
package StarterOAuth2AuthorizationServer

import (
	"context"
	"net/http"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestInertWithoutEnabled locks the opt-in switch: importing the starter
// without spring.security.oauth2.authorizationserver.enabled=true registers
// nothing.
func TestInertWithoutEnabled(t *testing.T) {
	gs.Web(false).RunTest(t, func(ts *struct {
		Server  *AuthServer        `autowire:"?"`
		Clients ClientRegistry     `autowire:"?"`
		Store   AuthorizationStore `autowire:"?"`
	}) {
		assert.That(t, ts.Server).Nil()
		assert.That(t, ts.Clients).Nil()
		assert.That(t, ts.Store).Nil()
	})
}

// TestDefaultWiring pins the default assembly: enabled=true registers
// *AuthServer backed by the built-in ConfigClientRegistry and MemoryStore,
// with optional extensions absent.
func TestDefaultWiring(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.authorizationserver.enabled", "true")
		app.Property("spring.security.oauth2.authorizationserver.secret", "s3cret")
		app.Property("spring.security.oauth2.authorizationserver.clients.svc.secret", "svc-secret")
		app.Property("spring.security.oauth2.authorizationserver.clients.svc.grant-types", "client_credentials")
	}).RunTest(t, func(ts *struct {
		Server  *AuthServer        `autowire:""`
		Clients ClientRegistry     `autowire:""`
		Store   AuthorizationStore `autowire:""`
	}) {
		assert.That(t, ts.Server != nil).True()
		_, isCfg := ts.Clients.(*ConfigClientRegistry)
		_, isMem := ts.Store.(*MemoryStore)
		assert.That(t, isCfg).True()
		assert.That(t, isMem).True()
		assert.That(t, ts.Server.owner == nil).True()
		assert.That(t, ts.Server.customizer == nil).True()
	})
}

// TestCustomBeansDisplaceDefaults proves all four seams work through the
// container: custom ClientRegistry and AuthorizationStore displace the
// OnMissingBean defaults, and optional ResourceOwnerAuthenticator and
// TokenCustomizer wire into *AuthServer.
func TestCustomBeansDisplaceDefaults(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.authorizationserver.enabled", "true")
		app.Property("spring.security.oauth2.authorizationserver.secret", "s3cret")
		// Constructors rather than pre-built values: gs.Provide takes a
		// constructor (or a struct pointer to populate), not an arbitrary value.
		app.Provide(func() ClientRegistry { return &stubRegistry{} }).Name("test.clients")
		app.Provide(func() AuthorizationStore { return &stubStore{AuthorizationStore: NewMemoryStore()} }).Name("test.store")
		app.Provide(func() ResourceOwnerAuthenticator {
			return ResourceOwnerAuthenticatorFunc(func(*http.Request) (string, []string, bool) {
				return "bob", nil, true
			})
		}).Name("test.owner")
		app.Provide(func() TokenCustomizer {
			return TokenCustomizerFunc(func(context.Context, *TokenContext, jwt.MapClaims) error {
				return nil
			})
		}).Name("test.customizer")
	}).RunTest(t, func(ts *struct {
		Server *AuthServer `autowire:""`
	}) {
		assert.That(t, ts.Server != nil).True()
		_, isStub := ts.Server.clients.(*stubRegistry)
		assert.That(t, isStub).True() // displaced the OnMissingBean default
		_, isStubStore := ts.Server.store.(*stubStore)
		assert.That(t, isStubStore).True() // displaced the OnMissingBean default
		assert.That(t, ts.Server.owner != nil).True()
		assert.That(t, ts.Server.customizer != nil).True()
	})
}

type stubRegistry struct{}

func (*stubRegistry) FindByID(context.Context, string) (RegisteredClient, bool, error) {
	return RegisteredClient{}, false, nil
}

type stubStore struct{ AuthorizationStore }

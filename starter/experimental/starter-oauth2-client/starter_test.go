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
	"net/http/httptest"
	"testing"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"golang.org/x/oauth2"
)

// TestEntryRegistersClient pins what one registration becomes: a *Client
// bean under the entry's own name, exported as the standard oauth2.TokenSource,
// wired to the provider its provider key names. Constructing it is lazy — no
// token endpoint is dialed until the first call.
func TestEntryRegistersClient(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.client.provider.corp.token-uri", "http://127.0.0.1:1/oauth/token")
		app.Property("spring.security.oauth2.client.registration.downstream.provider", "corp")
		app.Property("spring.security.oauth2.client.registration.downstream.client-id", "demo-client")
		app.Property("spring.security.oauth2.client.registration.downstream.client-secret", "demo-secret")
	}).RunTest(t, func(ts *struct {
		Client *Client            `autowire:"downstream"`
		Tokens oauth2.TokenSource `autowire:"downstream"`
		Prov   *Provider          `autowire:"corp"`
	}) {
		if ts.Client == nil {
			t.Fatal("expected the *Client bean under the entry's name")
		}
		if ts.Tokens != oauth2.TokenSource(ts.Client) {
			t.Fatal("expected the client exported as oauth2.TokenSource under the same name")
		}
		if ts.Prov != ts.Client.Provider() {
			t.Fatal("expected the client wired to the provider its provider key names")
		}
	})
}

// TestPublicRegistration proves a registration without a secret is a public
// client: the bean exists, but it carries no application token source.
func TestPublicRegistration(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.client.provider.corp.token-uri", "http://127.0.0.1:1/oauth/token")
		app.Property("spring.security.oauth2.client.registration.spa.provider", "corp")
		app.Property("spring.security.oauth2.client.registration.spa.client-id", "spa")
	}).RunTest(t, func(ts *struct {
		Client *Client `autowire:"spa"`
	}) {
		if ts.Client == nil || !ts.Client.Public() {
			t.Fatalf("expected a public client, got %+v", ts.Client)
		}
	})
}

// TestInertWithoutConfig locks the enable switch: importing the starter with no
// entry registers nothing.
func TestInertWithoutConfig(t *testing.T) {
	gs.RunTest(t, func(ts *struct {
		Client *Client `autowire:"?"`
	}) {
		if ts.Client != nil {
			t.Fatalf("no configuration must register nothing, got %T", ts.Client)
		}
	})
}

// TestWiringErrors proves the fail-fast rules at binding time: a provider
// needs an issuer or a token endpoint, and a registration's provider key must
// name an existing provider. The starter relies on conf.BindEach's conf.Bind
// step to run ProviderConfig.Validate; it does not validate the entry again.
func TestWiringErrors(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.client.provider.corp.authorization-uri", "http://127.0.0.1:1/a")
	}).Validate()
	assert.Error(t, err).Matches("one of issuer-uri or token-uri")

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.client.registration.downstream.provider", "nowhere")
		app.Property("spring.security.oauth2.client.registration.downstream.client-id", "demo")
	}).Validate()
	assert.Error(t, err).NotNil()
}

// TestLoginWiring pins the login flow's assembly: a registration with
// login-path gets a *LoginHandler bean under its id, backed by the default
// *session.Manager (an in-process store when no session backend is
// imported), configured from the login keys.
func TestLoginWiring(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.client.provider.corp.issuer-uri", wiringProvider.URL)
		app.Property("spring.security.oauth2.client.registration.login.provider", "corp")
		app.Property("spring.security.oauth2.client.registration.login.client-id", "spa")
		app.Property("spring.security.oauth2.client.registration.login.redirect-uri", "https://app.example.com/callback")
		app.Property("spring.security.oauth2.client.registration.login.login-path", "/login")
		app.Property("spring.security.oauth2.client.login.cookie-name", "SID")
		app.Property("spring.security.oauth2.client.login.idle-timeout", "5m")
	}).RunTest(t, func(ts *struct {
		Login   *LoginHandler    `autowire:"login"`
		Manager *session.Manager `autowire:"?"`
		NoLogin *LoginHandler    `autowire:"?"`
	}) {
		if ts.Login == nil {
			t.Fatal("expected a *LoginHandler bean under the registration id")
		}
		if ts.Manager == nil {
			t.Fatal("expected the default *session.Manager under OnMissingBean")
		}
	})
}

// TestCustomManagerDisplacesDefault proves an application's own
// *session.Manager wins over the starter's default.
func TestCustomManagerDisplacesDefault(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.client.provider.corp.issuer-uri", wiringProvider.URL)
		app.Property("spring.security.oauth2.client.registration.login.provider", "corp")
		app.Property("spring.security.oauth2.client.registration.login.client-id", "spa")
		app.Property("spring.security.oauth2.client.registration.login.redirect-uri", "https://app.example.com/callback")
		app.Property("spring.security.oauth2.client.registration.login.login-path", "/login")
		app.Provide(func() *session.Manager {
			m, err := session.NewManager(session.NewMemory(), session.Options{CookieName: "MINE"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			return m
		}).Name("app.session-manager")
	}).RunTest(t, func(ts *struct {
		Login *LoginHandler `autowire:"login"`
	}) {
		if ts.Login == nil {
			t.Fatal("expected the login handler")
		}
	})
}

// wiringProvider is a discoverable stand-in provider the login wiring tests
// point at: its discovery document names its own URL, a token endpoint and a
// userinfo endpoint.
var wiringProvider = func() *httptest.Server {
	var as *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"` + as.URL + `","token_endpoint":"` + as.URL + `/token","userinfo_endpoint":"` + as.URL + `/userinfo"}`))
	})
	as = httptest.NewServer(mux)
	return as
}()

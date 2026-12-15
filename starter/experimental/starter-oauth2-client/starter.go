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
	"context"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"golang.org/x/oauth2"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("oauth2-client",
		starter.Kind("security"),
		starter.Claims("${spring.security.oauth2.client.provider}", ""),
		starter.Claims("${spring.security.oauth2.client.registration}", ""),
		starter.Claims("${spring.security.oauth2.client.login}", ""),
		starter.Config[ProviderConfig](),
		starter.Config[RegistrationConfig](),
		starter.Config[LoginConfig](),
	)

	// The session the login flow (RegistrationConfig.LoginPath) keeps the
	// signed-in user in. A real default under OnMissingBean: an application
	// that builds its own *session.Manager (another cookie, a shared store's
	// tuning) displaces it, and the login keys are then ignored. The store is
	// a nullable 0..1 injection of a session backend's SessionStore bean:
	// one registered store is used, none means the session lives in this
	// process (a single-instance deployment, as starter-session-memory
	// states it), and several are an ambiguity the application resolves by
	// providing the Manager itself.
	gs.Provide(newSessionManager,
		gs.IndexArg(0, gs.TagArg("${spring.security.oauth2.client.login}")),
		gs.IndexArg(1, gs.TagArg("?")),
	).Name("oauth2-client.session-manager").Condition(gs.OnMissingBean[*session.Manager]())
	// Providers: one *Provider bean per entry under
	// spring.security.oauth2.client.provider.<id>, named after the entry.
	// Config validation runs at binding time and discovery runs at bean
	// construction, so a wrong issuer fails startup.
	// A gs.Module (rather than gs.Group) is used so each bean carries a Name
	// and a Destroy hook for the executor behind its endpoint client.
	//
	// Both prefixes name the implementation, so no `backend` discriminator is
	// needed: every entry is an instance.
	gs.Module(gs.OnProperty("spring.security.oauth2.client.provider"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.security.oauth2.client.provider}", func(id string, c ProviderConfig) error {
			if err := c.Validate(); err != nil {
				return errutil.Explain(err, "oauth2-client: provider %q", id)
			}
			log.Debug(context.Background(), log.TagAppDef, "creating oauth2 provider", func() []log.Field {
				return []log.Field{log.String("provider", id), log.String("issuer_uri", c.IssuerURI)}
			})
			// Calls to the provider's endpoints are governed under its own label,
			// shared by every registration at this provider.
			r.Provide(newProvider,
				gs.IndexArg(0, gs.ValueArg(id)),
				gs.IndexArg(1, gs.ValueArg(c)),
				// The runtime is the family's sole injection point.
				gs.IndexArg(2, gs.TagArg("")),
			).Name(id).Destroy(destroyProvider)
			return nil
		})
	})
	// Registrations: one *Client bean per entry under
	// spring.security.oauth2.client.registration.<id>, named after the entry and
	// exported as oauth2.TokenSource (the application's own identity), so a
	// consumer of that standard interface gets the client without naming this
	// package's concrete type. The provider parameter is selected by the
	// entry's provider key — naming a provider that does not exist fails loud.
	gs.Module(gs.OnProperty("spring.security.oauth2.client.registration"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.security.oauth2.client.registration}", func(id string, c RegistrationConfig) error {
			r.Provide(newClient,
				gs.IndexArg(1, gs.ValueArg(id)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Provider)),
				// The runtime is the family's sole injection point.
				gs.IndexArg(4, gs.TagArg("")),
			).Name(id).Destroy(destroyClient).As[oauth2.TokenSource]()

			// A registration with login-path is also a login provider: a
			// *LoginHandler bean under the registration id, serving the login
			// path and the redirect-uri's path, keeping the user in the
			// session Manager (the default above, or the application's own).
			if c.LoginPath != "" {
				r.Provide(newLoginHandler,
					gs.IndexArg(0, gs.ValueArg(c)),
					gs.IndexArg(1, gs.TagArg(id)),
					gs.IndexArg(2, gs.TagArg("")),
				).Name(id)
			}
			return nil
		})
	})
}

// destroyProvider releases the executor behind the provider's endpoint client.
func destroyProvider(p *Provider) error { return p.close() }

// destroyClient releases the resilience executor behind the client's business
// transport. A public client holds none, so the hook does nothing.
func destroyClient(c *Client) error {
	if c.closer != nil {
		return c.closer.Close()
	}
	return nil
}

// newSessionManager builds the default session Manager for the login flow
// over the injected store — or, with none, an in-process store, which makes
// the statement "this deployment runs a single instance" the same way
// starter-session-memory does.
func newSessionManager(c LoginConfig, store session.SessionStore) (*session.Manager, error) {
	if store == nil {
		store = session.NewMemory()
	}
	return session.NewManager(store, c.options(), nil)
}

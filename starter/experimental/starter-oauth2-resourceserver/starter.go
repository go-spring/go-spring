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

// Package StarterOAuth2ResourceServer verifies the bearer tokens an OAuth2
// authorization server issued, behind the security.TokenValidator seam.
// Blank-importing it declares the "oauth2-resourceserver" component and binds
// two tables, each yielding one validator bean per entry, named after the
// entry and exported as security.TokenValidator:
//   - spring.security.oauth2.resourceserver.jwt.<name>: a [Validator] that
//     verifies JWTs locally. Exactly one of `issuer-uri`, `jwk-set-uri`,
//     `public-key`/`public-key-file` or `secret` must be set; a missing or
//     ambiguous key source fails at startup.
//   - spring.security.oauth2.resourceserver.opaque-token.<name>: an
//     [OpaqueValidator] that takes each token back to the authorization
//     server's RFC 7662 introspection endpoint; `introspection-uri` and
//     `client-id` are required. The endpoint is not contacted at
//     construction, so misconfiguration surfaces on the first request.
//
// Configuration is the enable switch: an empty table registers nothing. A
// validator holds no goroutine and no closable connection, so there is no
// destroy hook. Whether a missing token is rejected or passed through is not
// the validator's decision; it belongs to the middleware the bean is composed
// with.
package StarterOAuth2ResourceServer

import (
	"context"

	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("oauth2-resourceserver",
		starter.Kind("security"),
		starter.Claims("${spring.security.oauth2.resourceserver.jwt}", ""),
		starter.Claims("${spring.security.oauth2.resourceserver.opaque-token}", ""),
		starter.Config[Config](),
		starter.Config[OpaqueConfig](),
	)
	// One Validator bean per entry under spring.security.oauth2.resourceserver.jwt,
	// named after its config sub-key and exported as security.TokenValidator,
	// so an application injects the seam — and composes it with a server
	// family's Authenticate middleware or security.Require — without depending
	// on this package's concrete types. An empty map registers nothing:
	// configuration is the enable switch.
	//
	// The key source is resolved while binding, so a misconfigured entry fails
	// the application at startup instead of at the first request.
	//
	// The prefix names the implementation, so no `backend` discriminator is
	// needed: every entry under the prefix is an instance. A validator holds no
	// goroutine and no closable connection (remote keys are fetched on demand
	// through a pooled http.Client), so there is no destroy hook.
	gs.Module(gs.OnProperty("spring.security.oauth2.resourceserver.jwt"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.security.oauth2.resourceserver.jwt}", func(name string, c Config) error {
			if _, err := c.source(); err != nil {
				return errutil.Explain(err, "oauth2-resourceserver: instance %q", name)
			}
			log.Debug(ctx, log.TagAppDef, "creating jwt validator", func() []log.Field {
				return []log.Field{
					log.String("name", name),
					log.String("issuer_uri", c.IssuerURI),
					log.String("jwk_set_uri", c.JWKSetURI),
					log.String("issuer", c.Issuer),
					log.String("algorithm", c.Algorithm),
				}
			})
			r.Provide(newValidator, gs.ValueArg(c)).
				Name(name).
				As[security.TokenValidator]()
			return nil
		})
	})
	// One OpaqueValidator bean per entry under
	// spring.security.oauth2.resourceserver.opaque-token, exported the same
	// way as the JWT validators: to the application both are
	// security.TokenValidator beans, chosen by name. The token format is the
	// authorization server's decision, not the resource server's; this table
	// is how a resource server accepts the opaque kind.
	//
	// The introspection endpoint is not contacted at binding or construction
	// (see newOpaqueValidator), so the only fail-fast here is the required
	// introspection-uri and client-id, enforced by their expr tags.
	gs.Module(gs.OnProperty("spring.security.oauth2.resourceserver.opaque-token"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.security.oauth2.resourceserver.opaque-token}", func(name string, c OpaqueConfig) error {
			log.Debug(ctx, log.TagAppDef, "creating opaque-token validator", func() []log.Field {
				return []log.Field{
					log.String("name", name),
					log.String("introspection_uri", c.IntrospectionURI),
					log.String("client_id", c.ClientID),
				}
			})
			r.Provide(newOpaqueValidator, gs.ValueArg(c)).
				Name(name).
				As[security.TokenValidator]()
			return nil
		})
	})
}

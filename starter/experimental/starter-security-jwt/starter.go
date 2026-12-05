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

package StarterSecurityJWT

import (
	"go-spring.org/cloud/security"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("security-jwt",
		starter.Kind("security"),
		starter.Claims("${spring.security.jwt}", ""),
		starter.Config[Config](),
	)
	// One Authenticator bean per entry under "${spring.security.jwt}",
	// named after its config sub-key (e.g. ...jwt.api -> bean "api"). Each
	// is also exported as security.TokenValidator, so an application injects the
	// seam — and composes it with a server family's Authenticate middleware — by
	// name, without depending on this package's concrete types, exactly as the
	// sibling validators (oauth2-resource-server, luohua) do. Injecting
	// *Authenticator directly still works when Wrap is needed.
	//
	// An empty map registers nothing, so importing the starter without
	// configuration is inert — configuration is the enable switch.
	//
	// An authenticator holds no closable resource (the JWKS cache refreshes
	// on-demand with no background goroutine), so there is no destroy hook.
	// The prefix names the implementation, so no `backend` discriminator is
	// needed: every entry under the prefix is an instance.
	gs.Module(gs.OnProperty("spring.security.jwt"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.security.jwt}", func(name string, c Config) error {
			r.Provide(newAuthenticator,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c))).
				Name(name).
				Export(gs.As[security.TokenValidator]()).
				Caller(1)
			return nil
		})
	})
}

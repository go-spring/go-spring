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
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("oauth2-authorization-server",
		starter.Kind("security"),
		starter.Claims("${spring.security.oauth2.authorizationserver}", ""),
		starter.Config[Config](),
	)

	enabled := gs.OnProperty("spring.security.oauth2.authorizationserver.enabled").HavingValue("true")

	// Real default implementations under OnMissingBean: an application that
	// keeps its clients in SQL or runs multiple nodes over Redis contributes
	// its own ClientRegistry / AuthorizationStore bean to displace them.
	gs.Provide(NewMemoryStore).
		Name("oauth2-authorization-server.store").
		As[AuthorizationStore]().
		Condition(enabled, gs.OnMissingBean[AuthorizationStore]())

	gs.Provide(func(c Config) (*ConfigClientRegistry, error) {
		return NewConfigClientRegistry(c.Clients)
	}, gs.IndexArg(0, gs.TagArg("${spring.security.oauth2.authorizationserver}"))).
		Name("oauth2-authorization-server.clients").
		As[ClientRegistry]().
		Condition(enabled, gs.OnMissingBean[ClientRegistry]())

	// Register the authorization server as a single Contributor bean gated on
	// spring.security.oauth2.authorizationserver.enabled=true. It opens no
	// listener: the application injects *AuthServer and mounts Handler() onto
	// its HTTP server. Optional extensions (ResourceOwnerAuthenticator,
	// TokenCustomizer) are nullable-injected ("?") rather than backed by no-op
	// default beans.
	gs.Provide(NewAuthServer,
		gs.IndexArg(1, gs.TagArg("${spring.security.oauth2.authorizationserver}")),
		gs.IndexArg(4, gs.TagArg("?")),
		gs.IndexArg(5, gs.TagArg("?")),
	).Name("oauth2-authorization-server").
		Condition(enabled)
}

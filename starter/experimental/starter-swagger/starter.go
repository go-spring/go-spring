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

// Package StarterSwagger serves a Swagger UI page and the OpenAPI document
// next to it. Blank-importing it declares the "swagger" component, binds
// [Config] under spring.swagger and, while `enabled` is true (the default),
// registers a [UI] bean under "swagger.ui" plus an endpoint.Endpoint bean
// under "swagger.endpoint" that the actuator mounts on the management port.
// An application without the actuator injects *UI and mounts [UI.Path] on its
// own HTTP server.
//
// [UI] owns the whole `base-path` subtree (default /swagger): the HTML shell
// at the base path and at /index.html, and the document at /openapi.json.
// The document is read once from `spec-file` (default openapi.json) at
// startup, so a missing or unreadable file fails the application there. The
// UI's JavaScript and CSS are loaded from `asset-base-url` at runtime; the
// starter ships no assets of its own.
package StarterSwagger

import (
	"go-spring.org/cloud/actuator/endpoint"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("swagger",
		starter.Kind("swagger"),
		starter.Claims("${spring.swagger}", ""),
		starter.Config[Config](),
	)
	// Contribute the Swagger UI as an endpoint.Endpoint. The actuator autowires
	// every bean exported as endpoint.Endpoint and mounts it on the management
	// port.
	//
	// The *UI bean is also a plain http.Handler, so an app that does not run
	// the actuator can inject it and mount UI.Path() on its own HTTP server.
	//
	// Gated on spring.swagger.enabled (default on) so it can be disabled in
	// production without removing the import.
	gs.Provide(NewUI,
		gs.IndexArg(0, gs.ContextArg()),
		gs.IndexArg(1, gs.TagArg("${spring.swagger}"))).
		Name("swagger.ui").
		Condition(gs.OnProperty("spring.swagger.enabled").HavingValue("true").MatchIfMissing())
	gs.Provide(newEndpoint).
		Name("swagger.endpoint").
		Condition(gs.OnProperty("spring.swagger.enabled").HavingValue("true").MatchIfMissing())
}

// newEndpoint adapts the UI into the bean the actuator auto-mounts on the
// management port, so enabling this starter surfaces interactive API docs with
// zero wiring — no HTTP server or listening port of its own.
func newEndpoint(ui *UI) *endpoint.Endpoint {
	return &endpoint.Endpoint{Pattern: ui.Path(), Handler: ui}
}

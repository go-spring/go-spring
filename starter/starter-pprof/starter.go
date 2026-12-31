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

// Package StarterPProf exposes the standard net/http/pprof endpoints on a
// dedicated HTTP server managed as a gs.Server bean. The server is on by
// default; "spring.pprof.enabled=false" opts out.
//
// [Config] is the "spring.pprof" block: "addr" (":9981" by default), an
// optional bearer "token", and "username" / "password" for Basic auth, which
// must be set together. The registered bean is a [SimplePProfServer] named
// "pprof", built through [NewSimplePProfServer]; it binds its listener before
// the readiness signal, like every other server bean.
//
// The handlers are the standard ones under /debug/pprof/ (index, cmdline,
// profile, symbol, trace). They expose runtime internals, so the endpoints must
// not be reachable unauthenticated off-host: bind to loopback or set a token or
// credentials.
package StarterPProf

import (
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("pprof",
		starter.Kind("pprof"),
		starter.Claims("${spring.pprof}", ""),
		starter.Config[Config](),
	)
	// The pprof server is on by default and opted out of explicitly with
	// spring.pprof.enabled=false — unlike the server starters, which exist
	// only when configured, because an operator endpoint is wanted on every
	// process by default.
	enablePProfServer := gs.OnProperty("spring.pprof.enabled").
		HavingValue("true").MatchIfMissing()

	// Registers a SimplePProfServer bean in the IoC container. It exports
	// gs.Server so the application collects it alongside every other server
	// (all gathered into the []Server collection by type).
	gs.Provide(
		NewSimplePProfServer,
		gs.TagArg("${spring.pprof}"),
	).Name("pprof").Condition(enablePProfServer).As[gs.Server]()
}

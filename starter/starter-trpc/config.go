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

package StarterTRPC

// Config is the tRPC server's settings, bound from ${spring.trpc}.
//
// tRPC-Go configures itself from a framework file, trpc_go.yaml, and nearly
// every framework behavior — listening, filters, the client backends, plugins,
// the admin server — is tuned there. This component keeps that file as the one
// place a tRPC service is configured: it translates nothing, so the upstream
// documentation applies as written.
type Config struct {
	// Driver names the [Driver] bean that assembles the server, selected by
	// bean name; naming one is also what makes this process a server (see the
	// package doc). Empty means the single Driver bean in the container — fine
	// while the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=}"`

	// Conf is the path of the framework file trpc_go.yaml, the same one
	// trpc.NewServer reads. The default is tRPC-Go's own, relative to the
	// working directory.
	Conf string `value:"${conf:=trpc_go.yaml}"`
}

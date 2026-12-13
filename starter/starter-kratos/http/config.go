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
package StarterKratosHTTP

import (
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
)

// Config is one kratos HTTP server instance's listen and transport settings, bound
// from ${spring.kratos-http.<name>}. Addr must be explicitly configured;
// the server does not start without it. Network empty means kratos' default
// (tcp); Timeout is the transport's per-request timeout.
type Config struct {
	// RegisterFunc names the [RegisterFunc] bean that registers this instance's
	// routes/services. Empty means the single RegisterFunc bean in the container —
	// fine while it is the only one, an error once the application contributes
	// several (then name the one to use). Naming a bean that does not exist fails
	// construction. One bean may serve several instances when its function
	// dispatches on the name it is handed.
	RegisterFunc string `value:"${register-func:=}"`

	Addr    string        `value:"${addr}" expr:"$ != ''"`
	Name    string        `value:"${name:=kratos-http}"`
	Network string        `value:"${network:=}"`
	Timeout time.Duration `value:"${timeout:=1s}"`
}

// ServerOptions maps the bound Config onto khttp.ServerOption values for the
// transport server NewServer builds.
func (c Config) ServerOptions() []khttp.ServerOption {
	opts := []khttp.ServerOption{khttp.Address(c.Addr)}
	if c.Network != "" {
		opts = append(opts, khttp.Address(c.Network))
	}
	if c.Timeout != 0 {
		opts = append(opts, khttp.Timeout(c.Timeout))
	}
	return opts
}

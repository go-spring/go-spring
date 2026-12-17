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
package StarterKratosWS

import (
	kws "github.com/tx7do/kratos-transport/transport/websocket"
)

// Config is the kratos-transport WebSocket server's listen settings, bound
// from ${spring.kratos-ws.<name>}. Addr must be explicitly configured; the
// server does not start without it. Network empty means the transport's
// default; Path is the upgrade route.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. An entry that does not set it inherits the family-level key
	// `spring.kratos-ws.default-driver` (set once for every entry); an empty value
	// means the single Driver bean in the container — fine while the bundled
	// [DefaultDriver] is the only one, an error once the application contributes
	// its own. Naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=${spring.kratos-ws.default-driver:=}}"`

	Addr    string `value:"${addr}" expr:"$ != ''"`
	Name    string `value:"${name:=kratos-ws}"`
	Network string `value:"${network:=}"`
	Path    string `value:"${path:=/}"`
}

// ServerOptions maps the bound Config onto kws.ServerOption values for the
// transport server NewServer builds.
func (c Config) ServerOptions() []kws.ServerOption {
	opts := []kws.ServerOption{
		kws.WithPath(c.Path),
		kws.WithCodec("json"),
		kws.WithPayloadType(kws.PayloadTypeBinary),
		kws.WithAddress(c.Addr),
	}
	if c.Network != "" {
		opts = append(opts, kws.WithNetwork(c.Network))
	}
	return opts
}

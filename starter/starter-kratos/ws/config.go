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
	"go-spring.org/cloud/security"
)

// Config is the kratos-transport WebSocket server's listen settings, bound
// from ${spring.kratos-ws.<name>}. Addr must be explicitly configured; the
// server does not start without it. Network empty means the transport's
// default; Path is the upgrade route. TLS carries the server pair: cert-file
// and key-file, and ca-file requires and verifies client certificates.
type Config struct {
	Addr    string             `value:"${addr}" expr:"$ != ''"`
	Name    string             `value:"${name:=kratos-ws}"`
	Network string             `value:"${network:=}"`
	Path    string             `value:"${path:=/}"`
	TLS     security.TLSConfig `value:"${tls}"`
}

// ServerOptions maps the bound Config onto kws.ServerOption values for the
// transport server [NewInstance] builds. TLS is not among them: [NewInstance]
// appends kws.WithTLSConfig from [Config.TLS], so a Server bean that builds
// its own transport adds that option itself.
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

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

package StarterKitex

import (
	"crypto/tls"
	"net"
	"strconv"

	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// Config is the Kitex server's settings, bound from ${spring.kitex}. Addr must
// be explicitly configured; there is one server per process, so there is no
// instance name in the key family.
type Config struct {
	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=kitex}"`
	// CompatibleUnaryMiddleware turns on server.WithCompatibleMiddlewareForUnary,
	// which thrift-generated services need for the generated middleware chain.
	CompatibleUnaryMiddleware bool `value:"${compatible-unary-middleware:=false}"`

	// TLS turns the listener into a TLS one. cert-file and key-file are the
	// server pair (both required); ca-file is the bundle of CAs trusted to sign
	// client certificates, so setting it requires and verifies client
	// certificates. server-name and insecure-skip-verify are client-side knobs
	// and have no effect here. Off by default: the listener is plain TCP, and
	// the Server bean keeps the native way (a tls.Listener through
	// server.WithListener) open.
	TLS security.TLSConfig `value:"${tls}"`
}

// Validate checks Addr as host:port with a numeric port in 1..65535 at bind
// time; name resolution stays in [ServerOptions] at construction.
func (c Config) Validate() error {
	_, port, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return errutil.Explain(err, "kitex: parse addr %s", c.Addr)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return errutil.Explain(nil, "kitex: invalid port %q in addr %s", port, c.Addr)
	}
	return nil
}

// ServerOptions maps the bound Config onto kitex server.Option values: the
// listen address and the service name, plus the compatible-unary-middleware
// switch when it is on. [NewInstance] applies them first, then any options a
// [Server] bean hands it — the place registries, tracers, suites and
// middleware go, as the native server.Option values they are. The tls block
// is not among them: [NewInstance] turns it into a listener of its own.
func (c Config) ServerOptions() ([]server.Option, error) {
	addr, err := net.ResolveTCPAddr("tcp", c.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "kitex: resolve addr %s", c.Addr)
	}
	opts := []server.Option{
		server.WithServiceAddr(addr),
		server.WithServerBasicInfo(&rpcinfo.EndpointBasicInfo{
			ServiceName: c.Name,
		}),
	}
	if c.CompatibleUnaryMiddleware {
		opts = append(opts, server.WithCompatibleMiddlewareForUnary())
	}
	return opts, nil
}

// listen binds Addr and wraps it as a TLS listener when the tls block is on,
// or returns (nil, nil) when it is off, leaving kitex to bind its plain
// listener inside Run. Building the server *tls.Config here fails
// construction on a missing or unreadable pair.
func (c Config) listen() (net.Listener, error) {
	tlsCfg, err := c.TLS.BuildServer()
	if err != nil {
		return nil, errutil.Explain(err, "kitex: build tls")
	}
	if tlsCfg == nil {
		return nil, nil
	}
	ln, err := net.Listen("tcp", c.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "kitex: listen tls on %s", c.Addr)
	}
	return tls.NewListener(ln, tlsCfg), nil
}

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

package StarterEcho

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("echo", "server")

// Server is the bean that assembles an Echo [Instance]. Every entry
// spring.echo.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different routes is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what an Echo server serves with: the engine, its http.Server and
// an optional TLS configuration. A nil TLSConfig serves plaintext HTTP.
type Instance struct {
	Echo       *echo.Echo
	HTTPServer *http.Server
	TLSConfig  *tls.Config
}

// NewInstance builds the standard [Instance]: a bare engine, an
// http.Server configured from config and TLS when enabled. It mounts no route
// or middleware; a Server bean calls it and adds what the application owns.
// Invalid TLS configuration fails construction.
func NewInstance(config Config) (*Instance, error) {
	var tlsConfig *tls.Config
	if config.TLS.Enabled {
		var err error
		tlsConfig, err = config.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "echo: build TLS")
		}
	}

	engine := echo.New()
	engine.HideBanner = true
	instance := &Instance{
		Echo: engine,
		HTTPServer: &http.Server{
			Addr:              config.Addr,
			Handler:           engine,
			ReadTimeout:       config.ReadTimeout,
			ReadHeaderTimeout: config.ReadTimeout,
			WriteTimeout:      config.WriteTimeout,
			IdleTimeout:       config.IdleTimeout,
		},
		TLSConfig: tlsConfig,
	}
	return instance, nil
}

// ServerStarter adapts an Echo [Instance] to the Go-Spring server lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
}

// NewServerStarter wraps an Echo [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance}
}

// Run binds the listener immediately and serves after Go-Spring signals readiness.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	addr := s.instance.HTTPServer.Addr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return errutil.Explain(err, "echo: listen on %s", addr)
	}
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "echo server starting",
		log.String("name", s.name), log.String("addr", addr))

	if tlsConfig := s.instance.TLSConfig; tlsConfig != nil {
		err = s.instance.HTTPServer.Serve(tls.NewListener(ln, tlsConfig))
	} else {
		err = s.instance.HTTPServer.Serve(ln)
	}
	if errutil.IsServerClosed(err) {
		return nil
	}
	log.Error(ctx, serverTag, err, "echo server failed",
		log.String("name", s.name), log.String("addr", addr))
	return errutil.Explain(err, "echo: serve server %q", s.name)
}

// Stop gracefully shuts down the HTTP server.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "echo server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.HTTPServer.Addr))
	return s.instance.HTTPServer.Shutdown(ctx)
}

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

package StarterDubbo

import (
	"context"
	"net"
	"strconv"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	// The imports package registers dubbo-go's protocol/registry plugins; the
	// library owns it so the configured protocol works without the application
	// knowing about it. The application's registry choice still needs the
	// matching plugin, which the native config file selects.
	"dubbo.apache.org/dubbo-go/v3/global"
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's own lifecycle logs, so they can be routed and
// filtered apart from the application's events — and apart from dubbo-go's own
// logger, which owns the RPC-side stream. The two are not bridged: dubbo-go
// initializes its logger before the container is ready and writes at call time,
// so a bridge would have to map levels, formats and sinks between two models
// with no upstream contract — a second source of truth.
var serverTag = log.RegisterAppTag("dubbo", "server")

// Server adapts one dubbo-go server to the Go-Spring server lifecycle. A
// [Driver] builds it and returns it ready to serve; the standard assembly is
// [DefaultDriver.CreateServer].
type Server struct {
	name string
	addr string
	svr  *server.Server
	done chan struct{}
}

// newServer is the gs entry: it dispatches to the injected Driver — the
// required assembly Driver bean, which the container always supplies (the
// bundled DefaultDriver is registered unconditionally) — and the driver owns
// the full assembly, services included. See the Driver interface doc.
func newServer(ctx *gs.ContextProvider, name string, c ServerConfig, d Driver) (*Server, error) {
	log.Debug(ctx.Context, serverTag, "creating dubbo server", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("protocol", c.Protocol),
			log.String("driver", c.Driver),
		}
	})

	s, err := d.CreateServer(ctx.Context, name, c)
	if err != nil {
		log.Error(ctx.Context, serverTag, err, "dubbo create server failed")
		return nil, errutil.Explain(err, "failed to create dubbo server")
	}
	if s == nil {
		return nil, errutil.Explain(nil, "dubbo driver returned a nil server")
	}
	return s, nil
}

// Native returns the native dubbo-go server, for registering services inside a
// [Driver].
func (s *Server) Native() *server.Server { return s.svr }

// serverProtocol assembles this server's protocol config: the native file's
// protocols entry for the entry's kind (when a file is configured), with the
// endpoint and the protocol id overridden by the entry. Without a matching
// entry (or without a file) it starts from dubbo-go's defaults.
func serverProtocol(c ServerConfig, opts *dubbo.InstanceOptions) (*global.ProtocolConfig, error) {
	host, portStr, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: addr %q: want host:port", c.Addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, errutil.Explain(nil, "dubbo: addr %q: port must be 1..65535", c.Addr)
	}

	var base *global.ProtocolConfig
	if opts != nil {
		base, err = pickProtocol(opts.Protocols, c.Protocol)
		if err != nil {
			return nil, err
		}
	}
	if base == nil {
		base = global.DefaultProtocolConfig()
	}

	proto := base.Clone()
	proto.Name = c.Protocol
	proto.Ip = host
	proto.Port = strconv.Itoa(port)
	return proto, nil
}

// pickProtocol finds the config declared for kind. The map key equal to kind
// wins; otherwise the entry whose name is kind is used. More than one such
// entry is an error: which one to apply would be a coin flip.
func pickProtocol(protocols map[string]*global.ProtocolConfig, kind string) (*global.ProtocolConfig, error) {
	if p := protocols[kind]; p != nil {
		return p, nil
	}
	var found *global.ProtocolConfig
	for _, p := range protocols {
		if p == nil || p.Name != kind {
			continue
		}
		if found != nil {
			return nil, errutil.Explain(nil, "dubbo: config file declares more than one %q protocol", kind)
		}
		found = p
	}
	return found, nil
}

// Run serves after Go-Spring signals readiness and blocks until Serve fails or
// Stop is called. dubbo-go's Serve never returns on its own, so an error here
// means the export or the listener failed.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "dubbo server starting",
		log.String("name", s.name), log.String("addr", s.addr))

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.svr.Serve()
	}()

	select {
	case err := <-errCh:
		log.Error(ctx, serverTag, err, "dubbo server failed")
		return errutil.Explain(err, "dubbo: serve server %q", s.name)
	case <-s.done:
		// Stop already logged the shutdown at info; the Serve goroutine keeps
		// serving until the process exits, so there is no "stopped" to log.
		return nil
	}
}

// Stop signals Run to return so Go-Spring can complete its shutdown sequence.
// dubbo-go's *server.Server exposes no Stop: Serve blocks on an unbounded
// select, and graceful shutdown in dubbo-go is driven by its own OS signal
// handler, not by a method. The listener is therefore released when the
// process exits, and in-flight requests are bounded by that handler's
// configuration. ctx is only used for logging.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "dubbo server shutting down",
		log.String("name", s.name), log.String("addr", s.addr))
	close(s.done)
	return nil
}

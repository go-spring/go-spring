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

// RegisterFunc registers the application's services on one server. It is
// required for any configured server: a server bean is built around it, and a
// configuration that declares servers without one fails at startup rather than
// being silently skipped.
//
// It is called once per ${spring.dubbo.server.<name>} entry, and name is that
// entry's name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every server when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func(repo *Repo) StarterDubbo.RegisterFunc {
//		return func(name string, s *server.Server) error {
//			switch name {
//			case "tri":
//				return greet.RegisterGreetServiceHandler(s, &GreetServiceImpl{repo: repo})
//			case "dubbo":
//				return s.Register(&GreetProvider{}, nil, server.WithInterface(greet.Interface))
//			}
//			return nil
//		}
//	})
type RegisterFunc func(name string, s *server.Server) error

// Server adapts one dubbo-go server to the Go-Spring server lifecycle.
type Server struct {
	name string
	addr string
	svr  *server.Server
	done chan struct{}
}

var _ gs.Server = (*Server)(nil)

// newServer builds one server on the process-level instance and hands it to
// the application's [RegisterFunc]. [serverProtocol] builds this entry's
// protocol config, so protocol tuning (triple keep-alive, message-size limits,
// params) stays configuration, not code. The services r registers are exported
// when the server serves.
//
// An unresolvable Addr, an ambiguous protocol match, an error from the
// instance's server construction or an error from [RegisterFunc] is a
// construction error, so a bad configuration stops startup instead of
// surfacing on the first call.
//
// The bundle carries the live InstanceOptions the instance was built from, so
// both the protocol tuning and the provider defaults are the effective ones
// (config-center overrides included), not a re-parse of the file.
func newServer(b *instanceBundle, name string, c ServerConfig, r RegisterFunc) (*Server, error) {
	proto, err := serverProtocol(c, b.opts)
	if err != nil {
		return nil, err
	}
	// One protocol per server: the file may declare several protocol configs,
	// but each server serves only the kind its entry names.
	srvOpts := []server.ServerOption{
		server.SetServerProtocols(map[string]*global.ProtocolConfig{name: proto}),
	}
	// Instance.NewServer forwards application, registries, protocols and the
	// observability blocks, but not provider. Without this the file's
	// provider: defaults — including provider.filter, provider.services and
	// the retry/cluster defaults — would be silently dropped.
	if b.opts != nil && b.opts.Provider != nil {
		srvOpts = append(srvOpts, server.SetServerProvider(b.opts.Provider.Clone()))
	}
	svr, err := b.ins.NewServer(srvOpts...)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create server %q", name)
	}
	if err := r(name, svr); err != nil {
		return nil, errutil.Explain(err, "dubbo: register services on server %q", name)
	}

	// Diagnostic only: Run logs the serving start at info, but a startup that
	// fails while wiring a later server never gets there, and this line then
	// shows what was already built.
	log.Debug(context.Background(), serverTag, "dubbo server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("protocol", proto.Name),
			log.String("addr", c.Addr),
			log.String("register-func", c.RegisterFunc),
		}
	})

	return &Server{
		name: name,
		addr: c.Addr,
		svr:  svr,
		done: make(chan struct{}),
	}, nil
}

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

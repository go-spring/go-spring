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
	"sort"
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

// RegisterFunc registers the application's services on one server. It is the
// switch that creates the server beans: without one there is nothing to serve,
// so the starter registers no gs.Server at all.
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

// NewServer builds one server on the process-level instance and hands it to
// the application's [RegisterFunc]. Its protocol config comes from the native
// file's protocols: block matching this entry's protocol kind — so protocol
// tuning (triple keep-alive and message-size limits, params) is configuration,
// not code — with the endpoint (host:port and the protocol id) taken from the
// entry. The services r registers are exported when the server serves.
//
// An unresolvable Addr, an ambiguous protocol match, an error from the
// instance's server construction or an error from [RegisterFunc] is a
// construction error, so a bad configuration stops startup instead of
// surfacing on the first call.
func NewServer(ins *dubbo.Instance, name string, c ServerConfig, g GlobalConfig, r RegisterFunc) (*Server, error) {
	proto, err := serverProtocol(name, c, g)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer(server.ServerOption(func(o *server.ServerOptions) {
		// One protocol per server: the file may declare several protocol
		// configs, but each server serves only the kind its entry names.
		o.Protocols = map[string]*global.ProtocolConfig{name: proto}
	}))
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create server %q", name)
	}
	if err := r(name, svr); err != nil {
		return nil, errutil.Explain(err, "dubbo: register services on server %q", name)
	}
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
func serverProtocol(name string, c ServerConfig, g GlobalConfig) (*global.ProtocolConfig, error) {
	host, portStr, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: addr %q", c.Addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, errutil.Explain(nil, "dubbo: addr %q: port must be 1..65535", c.Addr)
	}
	kind := c.Protocol
	if kind == "" {
		kind = "tri"
	}
	var base *global.ProtocolConfig
	if g.ConfigFile != "" {
		protocols, err := nativeProtocols(g.ConfigFile)
		if err != nil {
			return nil, err
		}
		if base, err = pickProtocol(protocols, kind); err != nil {
			return nil, err
		}
	}
	if base == nil {
		base = global.DefaultProtocolConfig()
	}
	proto := base.Clone()
	proto.Name = kind
	proto.Ip = host
	proto.Port = strconv.Itoa(port)
	return proto, nil
}

// pickProtocol finds the config declared for kind. The map key equal to kind
// wins; otherwise the entry whose name is kind is used. More than one such
// entry is an error: which one to apply would be a coin flip.
func pickProtocol(protocols map[string]*global.ProtocolConfig, kind string) (*global.ProtocolConfig, error) {
	if p, ok := protocols[kind]; ok {
		return p, nil
	}
	keys := make([]string, 0, len(protocols))
	for key := range protocols {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var found *global.ProtocolConfig
	for _, key := range keys {
		p := protocols[key]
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
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
	log.Info(ctx, log.TagAppDef, "dubbo server starting",
		log.String("name", s.name), log.String("addr", s.addr))
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.svr.Serve()
	}()
	select {
	case err := <-errCh:
		log.Error(ctx, log.TagAppDef, err, "dubbo server failed")
		return errutil.Explain(err, "failed to serve dubbo server %q", s.name)
	case <-s.done:
		log.Debug(ctx, log.TagAppDef, "dubbo server stopped", nil)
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
	log.Info(ctx, log.TagAppDef, "dubbo server shutting down",
		log.String("name", s.name), log.String("addr", s.addr))
	close(s.done)
	return nil
}

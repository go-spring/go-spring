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
	"strconv"

	dubbo "dubbo.apache.org/dubbo-go/v3"

	// The imports package registers dubbo-go's built-in protocol, registry and
	// filter plugins (etcdv3, nacos, polaris, zookeeper and the rest); the
	// library owns it so the configured protocol and built-in registries work
	// without the application knowing about them. Only a custom plugin must be
	// imported or registered by the application.
	"dubbo.apache.org/dubbo-go/v3/global"
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("dubbo", "server")

// Server is the bean that assembles a dubbo [Instance]. Every entry
// spring.dubbo.server.<name> requires exactly one Server bean, named <name>;
// the bean builds on the [*Assembly] bean it injects, whose [Assembly.NewServer]
// is the standard assembly.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different services is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config ServerConfig, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a dubbo server serves with: the entry it belongs to, its
// listen address and the native dubbo-go server. Services are registered on
// Native until the server serves.
type Instance struct {
	Name   string
	Addr   string
	Native *server.Server
}

// Assembly is the standard server assembly on the process-level instance. The
// starter registers it as a bean ("dubbo.assembly"); a Server bean injects it
// and calls [Assembly.NewServer]. It exposes one method on purpose — the
// instance's effective options stay private to the starter.
type Assembly struct {
	b *instanceBundle
}

// NewServer builds one server on the process-level instance from c, applying
// the entry's protocol config and the file's provider defaults, then any opts
// handed in, and returns it ready to serve with no service registered.
//
// An unresolvable Addr, an ambiguous protocol match or an error from the
// instance's server construction is a construction error, so a bad
// configuration stops startup instead of surfacing on the first call.
func (a *Assembly) NewServer(name string, c ServerConfig, opts ...server.ServerOption) (*Instance, error) {
	b := a.b
	proto, err := serverProtocol(c, b.opts)
	if err != nil {
		return nil, err
	}
	// One protocol per server: the file may declare several protocol configs,
	// but each server serves only the kind its entry names.
	// The protocols map is keyed by the protocol kind, matching what
	// dubbogo.yaml writes in provider.protocol-ids / services.<svc>.protocol-ids
	// (dubbo-go matches protocol-ids against the map key, not ProtocolConfig.Name).
	// At most one served server per kind is allowed, so the key cannot collide.
	srvOpts := []server.ServerOption{
		server.SetServerProtocols(map[string]*global.ProtocolConfig{c.Protocol: proto}),
	}
	// Instance.NewServer forwards application, registries, protocols and the
	// observability blocks, but not provider. Without this the file's
	// provider: defaults — including provider.filter, provider.services and
	// the retry/cluster defaults — would be silently dropped.
	srvOpts = append(srvOpts, server.SetServerProvider(b.opts.Provider.Clone()))
	// Go-Spring owns process signals; turn dubbo-go's internal signal handler
	// off unconditionally, after any caller option so it cannot be re-enabled
	// through the native file or an option.
	srvOpts = append(srvOpts, opts...)
	srvOpts = append(srvOpts, server.SetServerShutdown(b.shutdownConfig()))
	svr, err := b.ins.NewServer(srvOpts...)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create server %q", name)
	}
	return &Instance{
		Name:   name,
		Addr:   c.Addr,
		Native: svr,
	}, nil
}

// serverProtocol assembles this server's protocol config: the native file's
// protocols entry for the entry's kind (when a file is configured), with the
// endpoint and the protocol id overridden by the entry. Without a matching
// entry (or without a file) it starts from dubbo-go's defaults.
func serverProtocol(c ServerConfig, opts *dubbo.InstanceOptions) (*global.ProtocolConfig, error) {
	host, port, err := splitServerAddr(c.Addr)
	if err != nil {
		return nil, err
	}

	var base *global.ProtocolConfig
	if opts != nil {
		var err error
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

// ServerStarter adapts a dubbo [Instance] to the Go-Spring server lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
}

var _ gs.Server = (*ServerStarter)(nil)

// NewServerStarter wraps a dubbo [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance, done: make(chan struct{})}
}

// Run serves after Go-Spring signals readiness and blocks until Serve fails or
// Stop is called. dubbo-go's Serve never returns on its own, so an error here
// means the export or the listener failed; a bind-failure panic from the
// dubbo/grpc protocols is recovered in the goroutine and returned the same way.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "dubbo server starting",
		log.String("name", s.name), log.String("addr", s.instance.Addr))

	errCh := make(chan error, 1)
	goutil.Go(ctx, func(ctx context.Context) {
		errCh <- goutil.SafeRun(ctx, func(context.Context) error {
			s.instance.Native.Serve()
			return nil
		})
	}, goutil.InheritCancel)

	select {
	case err := <-errCh:
		// Serve either blocks forever or returns an error; reaching here means
		// it failed (including a recovered bind-failure panic).
		log.Error(ctx, serverTag, err, "dubbo server failed",
			log.String("name", s.name), log.String("addr", s.instance.Addr))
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
// process exits; dubbo-go's handler drains on its own signal path, but
// Go-Spring's SIGTERM path returns here without waiting for it, so in-flight
// requests are not waited for on this path. ctx is only used for logging.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "dubbo server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	close(s.done)
	return nil
}

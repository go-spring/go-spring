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
	"context"

	"github.com/cloudwego/kitex/pkg/remote/trans/gonet"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("kitex", "server")

// Server is the bean that assembles a Kitex [Instance]. The process requires
// exactly one Server bean, named "kitex"; [NewInstance] is the standard
// assembly an application's Server bean builds on.
//
// The name a Server receives is OPAQUE: it identifies the family and is
// good for logs and labels only. There is one server per process, so
// anything that differs belongs in [Config] or in the Server bean itself.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a Kitex server serves with: the native server.Server the
// generated RegisterService functions take, and the address it listens on.
// With the tls block on the address is the one actually bound (a :0 port
// resolved), since the listener exists from construction on.
type Instance struct {
	Server server.Server
	Addr   string
}

// NewInstance builds the standard [Instance] from c — [Config.ServerOptions]
// first, then any opts handed in — and registers no service. A Server bean
// calls it and registers its services on [Instance.Server].
//
// An unresolvable Addr is a construction error, so a bad address stops
// startup instead of surfacing on the first call.
//
// With the tls block on, the listener is built here: bound on Addr, wrapped
// as a TLS listener and handed to kitex through server.WithListener, which
// takes precedence over the service address. The transport switches to gonet
// for it: the default netpoll transport reads the socket's fd directly and
// cannot see the TLS layer, while gonet accepts from a tls.Listener. A Server
// bean that replaces the transport factories with its own options must make
// the same switch itself. Because the listener exists from construction on,
// a port conflict surfaces here rather than at Run, and [Instance.Addr] is
// the bound address.
func NewInstance(c Config, opts ...server.Option) (*Instance, error) {
	configured, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	addr := c.Addr
	ln, err := c.listen()
	if err != nil {
		return nil, err
	}
	if ln != nil {
		configured = append(configured,
			server.WithTransServerFactory(gonet.NewTransServerFactory()),
			server.WithTransHandlerFactory(gonet.NewSvrTransHandlerFactory()),
			server.WithListener(ln))
		addr = ln.Addr().String()
	}
	svr := server.NewServer(append(configured, opts...)...)
	return &Instance{Server: svr, Addr: addr}, nil
}

// ServerStarter adapts a Kitex [Instance] to the Go-Spring server lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
}

// NewServerStarter wraps a Kitex [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance, done: make(chan struct{})}
}

var _ gs.Server = (*ServerStarter)(nil)

// Run serves after Go-Spring signals readiness and blocks until the server
// exits or Stop is called. Kitex binds the listener inside Run, so a port
// conflict surfaces here rather than at construction.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, serverTag, "kitex server starting",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	errCh := make(chan error, 1)
	goutil.Go(ctx, func(ctx context.Context) { errCh <- s.instance.Server.Run() }, goutil.InheritCancel)
	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, serverTag, err, "kitex server failed",
				log.String("name", s.name), log.String("addr", s.instance.Addr))
			return errutil.Explain(err, "kitex: serve server %q", s.name)
		}
		return nil
	case <-s.done:
		return nil
	}
}

// Stop stops the Kitex server. Kitex's Stop is a one-shot that only acts on a
// server whose Run has already bound its listener, so Stop must be called
// after Run has started serving, which is the Go-Spring lifecycle order.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "kitex server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	err := s.instance.Server.Stop()
	close(s.done)
	return err
}

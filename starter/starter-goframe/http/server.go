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

package StarterGoFrameHTTP

import (
	"context"
	"net"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("goframe_http", "server")

// Server is the bean that assembles a goframe HTTP [Instance]. Every entry
// spring.goframe-http.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different routes is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a goframe HTTP server serves with: the native *ghttp.Server,
// named from Config.Name, and the address it listens on.
type Instance struct {
	HTTP *ghttp.Server
	Addr string
}

// NewInstance builds the standard [Instance]: a *ghttp.Server named from
// config.Name on config.Addr, with no route and no middleware. A Server bean
// calls it and adds what the application owns.
func NewInstance(config Config) (*Instance, error) {
	svr := g.Server(config.Name)
	svr.SetAddr(config.Addr)
	return &Instance{HTTP: svr, Addr: config.Addr}, nil
}

// ServerStarter adapts a goframe HTTP [Instance] to the Go-Spring server
// lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
}

// NewServerStarter wraps a goframe HTTP [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance, done: make(chan struct{})}
}

var _ gs.Server = (*ServerStarter)(nil)

// Run binds the listener and hands it to goframe before Go-Spring signals
// readiness, so a port conflict surfaces as a Run error before any ready
// signal. goframe's Start() is non-blocking (it serves in a background
// goroutine), so Run then blocks on done until Stop is called.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	addr := s.instance.Addr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error(ctx, serverTag, err, "goframe http server listen failed",
			log.String("name", s.name), log.String("addr", addr))
		return errutil.Explain(err, "goframe-http: listen on %s for %q", addr, s.name)
	}
	if err := s.instance.HTTP.SetListener(ln); err != nil {
		_ = ln.Close()
		log.Error(ctx, serverTag, err, "goframe http server set listener failed",
			log.String("name", s.name), log.String("addr", addr))
		return errutil.Explain(err, "goframe-http: set listener on %s for %q", addr, s.name)
	}
	<-sig.TriggerAndWait()
	log.Info(ctx, serverTag, "goframe http server starting",
		log.String("name", s.name), log.String("addr", addr))
	if err := s.instance.HTTP.Start(); err != nil {
		log.Error(ctx, serverTag, err, "goframe http server start failed",
			log.String("name", s.name), log.String("addr", addr))
		return errutil.Explain(err, "goframe-http: serve server %q", s.name)
	}
	<-s.done
	return nil
}

// Stop gracefully shuts down the goframe server and unblocks Run. ghttp
// Shutdown takes no context, so ctx only tags the shutdown log.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "goframe http server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	err := s.instance.HTTP.Shutdown()
	close(s.done)
	return err
}

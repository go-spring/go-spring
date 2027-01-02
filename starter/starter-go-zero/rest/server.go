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

package StarterGoZeroREST

import (
	"context"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoZero "go-spring.org/starter-go-zero"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("gozero_rest", "server")

// Server is the bean that assembles a go-zero REST [Instance]. The process
// requires exactly one Server bean, named "go-zero-rest"; [NewInstance] is the
// standard assembly an application's Server bean builds on.
//
// The name a Server receives is OPAQUE: it identifies the family and is good
// for logs and labels only. Per-process differences belong in [Config] and in
// the config file it names.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a go-zero REST server serves with: the native server, its
// effective service name and its listen address.
type Instance struct {
	REST *rest.Server
	Name string
	Addr string
}

// NewInstance builds the standard [Instance]: the native RestConf comes from
// the config file (or go-zero's defaults) with shared applied on top, and any
// opts are the native run options. It mounts no route or middleware; a Server
// bean calls it and adds what the application owns.
//
// A bad address, a bad config file or a bad option is a construction error, so
// a bad configuration stops startup instead of surfacing on the first request.
func NewInstance(c Config, shared *service.ServiceConf, opts ...rest.RunOption) (*Instance, error) {
	rc, err := c.RestConf()
	if err != nil {
		return nil, err
	}
	StarterGoZero.ApplyServiceConf(&rc.ServiceConf, shared)
	svr, err := rest.NewServer(rc, opts...)
	if err != nil {
		return nil, errutil.Explain(err, "go-zero rest: create server")
	}
	return &Instance{REST: svr, Name: rc.Name, Addr: c.Addr}, nil
}

// ServerStarter adapts a go-zero REST [Instance] to the Go-Spring server
// lifecycle. The stock go-zero pattern is a blocking svr.Start() in main();
// here the starter implements gs.Server so Go-Spring drives startup and
// shutdown alongside every other managed server.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
}

var _ gs.Server = (*ServerStarter)(nil)

// NewServerStarter wraps a go-zero REST [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance, done: make(chan struct{})}
}

// Run serves once Go-Spring signals readiness. rest.Server.Start blocks until
// the listener is closed, so it runs in a goroutine while Run parks until Start
// returns, fails, or Stop is called. go-zero binds the listener inside Start,
// so the address is not probed at construction: one it cannot listen on panics
// out of Start, which the goroutine turns into a Run error through
// goutil.SafeRun instead of letting the panic kill the process.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, serverTag, "go-zero rest server starting",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	errCh := make(chan error, 1)
	goutil.Go(ctx, func(ctx context.Context) {
		errCh <- goutil.SafeRun(ctx, func(context.Context) error {
			s.instance.REST.Start()
			return nil
		})
	}, goutil.InheritCancel)
	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, serverTag, err, "go-zero rest server failed",
				log.String("name", s.name), log.String("addr", s.instance.Addr))
			return errutil.Explain(err, "go-zero rest: serve server %q", s.name)
		}
		return nil
	case <-s.done:
		return nil
	}
}

// Stop closes the listener and drains in-flight requests. go-zero does not
// expose a per-server stop: the listener is closed by the process-wide
// shutdown phase (proc.Shutdown, the same listeners go-zero's own signal
// handler runs), so Stop runs it. The native rest.Server.Stop only closes the
// logx writer and is deliberately not called. ctx only tags the shutdown log,
// because that phase takes no context.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "go-zero rest server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	proc.Shutdown()
	close(s.done)
	return nil
}

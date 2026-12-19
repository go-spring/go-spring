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

package StarterKratosHTTP

import (
	"context"
	"sync"

	"github.com/go-kratos/kratos/v2"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("kratos_http", "server")

// Server is the bean that assembles a kratos HTTP [Instance]. Every entry
// spring.kratos-http.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with different routes is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a kratos HTTP server serves with: the native transport
// server, the kratos.App that runs it, and the address the app listens on.
type Instance struct {
	HTTP *khttp.Server
	App  *kratos.App
	Addr string
}

// NewInstance builds the standard [Instance]: a khttp.Server from
// [Config.ServerOptions] and a kratos.App carrying [Config.Name] and that
// server, plus any opts. It mounts no route and installs no middleware; a
// Server bean calls it and adds what the application owns. Native
// kratos.Option values for the app, a registry say, go in opts.
func NewInstance(config Config, opts ...kratos.Option) (*Instance, error) {
	srv := khttp.NewServer(config.ServerOptions()...)
	appOpts := append([]kratos.Option{kratos.Name(config.Name), kratos.Server(srv)}, opts...)
	return &Instance{HTTP: srv, App: kratos.New(appOpts...), Addr: config.Addr}, nil
}

// ServerStarter adapts a kratos HTTP [Instance] to the Go-Spring server
// lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
	stopOnce sync.Once
}

// NewServerStarter wraps a kratos HTTP [Instance] for the Go-Spring lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{name: name, instance: instance, done: make(chan struct{})}
}

// Run starts the kratos.App once Go-Spring signals readiness. app.Run blocks
// until Stop is called, so it runs in a goroutine while Run parks on done;
// when Stop closes done, Run tears the App down with app.Stop().
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, serverTag, "kratos http server starting",
		log.String("name", s.name), log.String("addr", s.instance.Addr))
	errCh := make(chan error, 1)
	go func() { errCh <- s.instance.App.Run() }()

	select {
	case err := <-errCh:
		// A server that exited because it was shut down is a normal end, not a
		// failure; kratos may surface that as http.ErrServerClosed.
		if err == nil || errutil.IsServerClosed(err) {
			return nil
		}
		log.Error(ctx, serverTag, err, "kratos http server failed",
			log.String("name", s.name), log.String("addr", s.instance.Addr))
		return errutil.Explain(err, "kratos-http: serve server %q", s.name)
	case <-s.done:
		return s.instance.App.Stop()
	}
}

// Stop signals Run to tear down the kratos.App. The teardown itself is driven
// by Run via app.Stop() (which takes no context), so ctx only tags the
// shutdown log.
func (s *ServerStarter) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		log.Info(ctx, serverTag, "kratos http server shutting down",
			log.String("name", s.name), log.String("addr", s.instance.Addr))
		close(s.done)
	})
	return nil
}

var _ gs.Server = (*ServerStarter)(nil)

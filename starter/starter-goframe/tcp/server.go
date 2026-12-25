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

package StarterGoFrameTCP

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("goframe_tcp", "server")

// Server is the bean that assembles a goframe raw-TCP [Instance]. Every entry
// spring.goframe-tcp.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with a different handler is another
// Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a goframe raw-TCP server serves with: the native
// *gtcp.Server, named from Config.Name, and the address it listens on. No
// handler is bound until the application's Server bean sets one.
type Instance struct {
	TCP  *gtcp.Server
	Addr string
}

// NewInstance builds the standard [Instance]: a *gtcp.Server on config.Addr
// with no handler. A Server bean calls it and binds what the application owns.
func NewInstance(config Config) (*Instance, error) {
	return &Instance{
		TCP:  gtcp.NewServer(config.Addr, nil, config.Name),
		Addr: config.Addr,
	}, nil
}

// ServerStarter adapts a goframe raw-TCP [Instance] to the Go-Spring server
// lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	done     chan struct{}
	runErr   chan error
	stopping atomic.Bool
	stopOnce sync.Once
	stopErr  error
}

// NewServerStarter wraps a goframe raw-TCP [Instance] for the Go-Spring
// lifecycle.
func NewServerStarter(name string, instance *Instance) *ServerStarter {
	return &ServerStarter{
		name:     name,
		instance: instance,
		done:     make(chan struct{}),
		runErr:   make(chan error, 1),
	}
}

var _ gs.Server = (*ServerStarter)(nil)

// Run starts serving once Go-Spring signals readiness and parks until Stop
// closes done. gtcp.Server.Run() is blocking (it owns the Accept loop), so it
// runs in its own goroutine and forwards any error out through runErr; a
// late bind failure therefore surfaces as a Run error. After Stop the Accept
// error caused by Close lands in the buffered channel and is dropped.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	addr := s.instance.Addr
	log.Info(ctx, serverTag, "goframe tcp server starting",
		log.String("name", s.name), log.String("addr", addr))
	go func() { s.runErr <- s.instance.TCP.Run() }()
	select {
	case <-s.done:
		return nil
	case err := <-s.runErr:
		if s.stopping.Load() {
			// The accept loop ended because Stop closed the listener.
			<-s.done
			return nil
		}
		log.Error(ctx, serverTag, err, "goframe tcp server failed",
			log.String("name", s.name), log.String("addr", addr))
		return errutil.Explain(err, "goframe-tcp: serve server %q", s.name)
	}
}

// Stop closes the gtcp listener and unblocks Run. gtcp Close takes no
// context, so ctx only tags the shutdown log.
func (s *ServerStarter) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		log.Info(ctx, serverTag, "goframe tcp server shutting down",
			log.String("name", s.name), log.String("addr", s.instance.Addr))
		s.stopping.Store(true)
		s.stopErr = s.instance.TCP.Close()
		close(s.done)
	})
	return s.stopErr
}

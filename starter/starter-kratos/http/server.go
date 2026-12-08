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

	"github.com/go-kratos/kratos/v2"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// ServiceRegister binds services onto the kratos HTTP transport server,
// typically wrapping the generated xxx.RegisterXxxHTTPServer. It keeps Server
// service-agnostic.
type ServiceRegister func(hs *khttp.Server) error

// Server adapts a kratos.App wrapping a single HTTP transport server to the
// Go-Spring server lifecycle. The App implements startup and graceful
// shutdown; Go-Spring drives it alongside every other managed server.
type Server struct {
	addr string
	app  *kratos.App
	done chan struct{}
}

// NewServer builds the native kratos HTTP transport server from cfg (Network,
// Address, Timeout), applies reg, and wraps it in a kratos.App named
// cfg.Name. The App is bare: no middleware, no logger, no registrar — opts
// are appended last so the application can add its own kratos options
// (middleware, registrar, ...). Construction fails only when reg fails.
func NewServer(cfg Config, reg ServiceRegister, opts ...kratos.Option) (*Server, error) {
	srvOpts := []khttp.ServerOption{khttp.Address(cfg.Addr)}
	if cfg.Network != "" {
		srvOpts = append(srvOpts, khttp.Network(cfg.Network))
	}
	if cfg.Timeout != 0 {
		srvOpts = append(srvOpts, khttp.Timeout(cfg.Timeout))
	}
	srv := khttp.NewServer(srvOpts...)

	if err := reg(srv); err != nil {
		return nil, errutil.Explain(err, "failed to register kratos http service")
	}

	appOpts := append([]kratos.Option{
		kratos.Name(cfg.Name),
		kratos.Server(srv),
	}, opts...)

	log.Debug(context.Background(), log.TagAppDef, "create kratos http server success", func() []log.Field {
		return []log.Field{
			log.String("name", cfg.Name),
			log.String("addr", cfg.Addr),
			log.String("network", cfg.Network),
			log.String("timeout", cfg.Timeout.String()),
		}
	})
	return &Server{
		addr: cfg.Addr,
		app:  kratos.New(appOpts...),
		done: make(chan struct{}),
	}, nil
}

// Run starts the kratos.App once Go-Spring signals readiness. app.Run blocks
// until Stop is called, so it runs in a goroutine while Run parks on done;
// when Stop closes done, Run tears the App down with app.Stop().
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
	log.Info(ctx, log.TagAppDef, "kratos http server starting")
	errCh := make(chan error, 1)
	go func() { errCh <- s.app.Run() }()

	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kratos http app exited with error")
		}
		return errutil.Explain(err, "kratos http app exited with error")
	case <-s.done:
		return s.app.Stop()
	}
}

// Stop signals Run to tear down the kratos.App. The teardown itself is driven
// by Run via app.Stop() (which takes no context), so ctx only tags the
// shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "kratos http server shutting down", log.String("addr", s.addr))
	close(s.done)
	return nil
}

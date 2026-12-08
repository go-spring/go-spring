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
package StarterKratosWS

import (
	"context"

	"github.com/go-kratos/kratos/v2"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// ServiceRegister binds message handlers onto the kratos-transport WebSocket
// server, typically wrapping kws.RegisterServerMessageHandler. It keeps
// Server message-agnostic.
type ServiceRegister func(ws *kws.Server) error

// Server adapts a kratos.App wrapping a single WebSocket transport server to
// the Go-Spring server lifecycle. The App implements startup and graceful
// shutdown; Go-Spring drives it alongside every other managed server.
type Server struct {
	addr string
	app  *kratos.App
	done chan struct{}
}

// NewServer builds the native kratos-transport WebSocket server from cfg,
// applies reg, and wraps it in a kratos.App named cfg.Name. The App is bare:
// no logger, no registrar — opts are appended last so the application can add
// its own kratos options (registrar, ...). Construction fails only when reg
// fails.
//
// We use PayloadTypeBinary because kratos-transport's text-mode server has
// an asymmetric quirk in the pinned version: it unwraps a
// `{"type","payload"}` envelope on receive but sends back just the raw
// codec bytes with no envelope, which forces the client to speak two
// different formats depending on direction. Binary mode is symmetric:
// every frame on the wire is
//
//	<4-byte little-endian uint32 messageType><JSON-encoded payload bytes>
//
// so the consumer can hand-craft one format and expect the same shape back.
//
// The kratos-transport WS dep is pinned to v1.3.1 in go.mod: v1.3.4
// introduced a regression where the wsHandler no longer registers the
// session with the SessionManager, so Server.SendMessage always fails with
// "session not found" and no reply ever reaches the client. v1.3.1's
// register-channel-based session handoff still works correctly.
func NewServer(cfg Config, reg ServiceRegister, opts ...kratos.Option) (*Server, error) {
	srvOpts := []kws.ServerOption{
		kws.WithPath(cfg.Path),
		kws.WithCodec("json"),
		kws.WithPayloadType(kws.PayloadTypeBinary),
		kws.WithAddress(cfg.Addr),
	}
	if cfg.Network != "" {
		srvOpts = append(srvOpts, kws.WithNetwork(cfg.Network))
	}
	srv := kws.NewServer(srvOpts...)

	if err := reg(srv); err != nil {
		return nil, errutil.Explain(err, "failed to register kratos ws service")
	}

	appOpts := append([]kratos.Option{
		kratos.Name(cfg.Name),
		kratos.Server(srv),
	}, opts...)

	log.Debug(context.Background(), log.TagAppDef, "create kratos ws server success", func() []log.Field {
		return []log.Field{
			log.String("name", cfg.Name),
			log.String("addr", cfg.Addr),
			log.String("path", cfg.Path),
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
	log.Info(ctx, log.TagAppDef, "kratos ws server starting")
	errCh := make(chan error, 1)
	go func() { errCh <- s.app.Run() }()

	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kratos ws app exited with error")
		}
		return errutil.Explain(err, "kratos ws app exited with error")
	case <-s.done:
		return s.app.Stop()
	}
}

// Stop signals Run to tear down the kratos.App. The teardown itself is driven
// by Run via app.Stop() (which takes no context), so ctx only tags the
// shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "kratos ws server shutting down", log.String("addr", s.addr))
	close(s.done)
	return nil
}

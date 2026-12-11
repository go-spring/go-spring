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

package StarterGoZeroZRPC

import (
	"context"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// Server adapts a go-zero zrpc.RpcServer to the Go-Spring server lifecycle.
// The stock go-zero pattern is a blocking svr.Start() in main(); here the
// server implements gs.Server so Go-Spring drives startup and shutdown
// alongside every other managed server.
type Server struct {
	cfg  Config
	svr  *zrpc.RpcServer
	done chan struct{}
}

// NewServer wraps an assembled *zrpc.RpcServer in a [Server]. It is how a
// Driver returns what it built.
func NewServer(cfg Config, svr *zrpc.RpcServer) *Server {
	return &Server{cfg: cfg, svr: svr, done: make(chan struct{})}
}

// ZRPC returns the native server, for a Driver that adds interceptors to
// the standard assembly.
func (s *Server) ZRPC() *zrpc.RpcServer { return s.svr }

// Run serves once Go-Spring signals readiness. zrpc's Start blocks until the
// grpc server is stopped, so it runs in a goroutine while Run parks on the
// done channel. go-zero binds the listener inside Start and panics on a bind
// failure; that is the native behaviour and it is left as is.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))
	log.Info(ctx, log.TagAppDef, "go-zero zrpc server starting", log.String("addr", s.cfg.Addr))
	errCh := make(chan struct{})
	go func() {
		s.svr.Start()
		close(errCh)
	}()
	select {
	case <-errCh:
		log.Debug(ctx, log.TagAppDef, "go-zero zrpc server stopped", nil)
		return nil
	case <-s.done:
		return nil
	}
}

// Stop gracefully stops the grpc server. go-zero does not expose a per-server
// stop: the server is closed by the process-wide shutdown phase (proc.Shutdown,
// the same listeners go-zero's own signal handler runs), so Stop runs it. The
// native zrpc.RpcServer.Stop only closes the logx writer and is deliberately
// not called. ctx only tags the shutdown log, because that phase takes no
// context.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "go-zero zrpc server shutting down", log.String("addr", s.cfg.Addr))
	proc.Shutdown()
	close(s.done)
	return nil
}

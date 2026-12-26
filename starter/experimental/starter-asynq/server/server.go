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

// server.go is the server direction's resource entity and lifecycle: the
// Server worker bean, its handler registry and its Destroy. It is fully
// assembled by [NewServer] — there is no Init hook — and the application
// populates the mux before Run.

package StarterAsynqServer

import (
	"context"

	"github.com/hibiken/asynq"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// Server is the worker bean. It holds the handler mux the application
// populates (RegisterHandler) before the container runs the server, plus the
// asynq server built from Config. Destroy calls Shutdown, which drains
// in-flight tasks up to ShutdownTimeout.
//
// The worker declares no operation of its own (per-task handling is asynq's
// domain — handler errors/panics are recovered and retried by asynq), so it
// carries no observability config.
type Server struct {
	mux *asynq.ServeMux
	srv *asynq.Server
}

// RegisterHandler registers fn as the handler for task pattern. It may be
// called before or after the container wires the bean (handlers are fixed
// once the server starts consuming): the mux is created lazily so app code
// can register handlers against a freshly-constructed Server in its wiring
// without racing the constructor.
//
// pattern is the task type name, with ":" as the group separator for
// middleware scoping.
func (o *Server) RegisterHandler(pattern string, fn asynq.HandlerFunc) {
	o.muxLazy().HandleFunc(pattern, fn)
}

// muxLazy returns the shared mux, creating it on first use.
func (o *Server) muxLazy() *asynq.ServeMux {
	if o.mux == nil {
		o.mux = asynq.NewServeMux()
	}
	return o.mux
}

// Handler exposes the built mux, for a custom MiddlewareFunc chain or a
// manual Run.
func (o *Server) Handler() asynq.Handler { return o.muxLazy() }

// Run implements gs.Server: start the worker, block until ctx is cancelled or
// Stop is called, then shut down.
//
// We deliberately do NOT use asynq.Server.Run: that helper installs its own
// signal handler (waitForSignals) which would race gs's graceful-shutdown
// signal handling. Start + wait-on-ctx keeps signal handling in gs's hands.
func (o *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	if err := o.srv.Start(o.muxLazy()); err != nil {
		return err
	}
	if sig != nil {
		sig.TriggerAndWait()
	}
	<-ctx.Done()
	o.srv.Shutdown()
	return nil
}

// Stop shuts the worker down, draining in-flight tasks. asynq's Shutdown takes
// no context, so ctx is unused here - the drain is bounded by the configured
// ShutdownTimeout.
func (o *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "asynq worker shutting down")
	o.srv.Shutdown()
	return nil
}

// Destroy shuts the worker down, draining in-flight tasks (bean destroy path).
func (o *Server) Destroy() error {
	return o.Stop(log.RootFields())
}

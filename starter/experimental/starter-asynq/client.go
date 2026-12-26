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

// client.go is the "resource entity + lifecycle" of this starter: the Client
// wrapper bean (enqueue producer) and the Server wrapper bean (worker), plus
// their Destroy. Both are fully assembled by their constructors — there is no
// Init hook — and share the Config-derived RedisConnOpt; the server
// additionally holds the handler registry the app populates before Run. An
// enqueue's identity is [operation], also here — a declaration only — the signals (span, duration metrics, access log) are emitted by the resilience layer.

package StarterAsynq

import (
	"context"

	"github.com/hibiken/asynq"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go.opentelemetry.io/otel/trace"
)

// Client is the producer bean: it enqueues tasks into one Asynq queue. It
// embeds *asynq.Client so every enqueue method promotes unchanged; the
// executor guards the synchronous Enqueue path (the overload-sensitive
// operation, since enqueue touches Redis).
type Client struct {
	*asynq.Client

	// serviceLabel is the resilience service key ("asynq:<addr>") the executor
	// scopes limiter/breaker state by; it is fixed by [NewClient].
	serviceLabel string

	// exec is the governance executor every Enqueue runs under: observe wrapper
	// over rate limit/breaker over the raw client. Fixed by [NewClient].
	exec chain.Executor

	// prop is the process traffic convention, taken from the runtime when the
	// client is built; each enqueue's operation records its traffic class.
	prop traffic.Propagator
}

// NewClient builds a complete Client — governance executor attached — over the
// asynq producer built from connOpt. addr is the Redis host:port the instance
// addresses (the config entry's addr); the governance service label
// ("asynq:<addr>") is derived from it, and defaults is the static timeout/retry
// baseline seeded into the executor.
//
// The executor is attached HERE so a Client cannot exist half-assembled: every
// Enqueue runs under the observe wrapper and the resilience layers, and the
// observer emits the span, metrics and access log from the declared operation
// while rate limiting, breaking and retrying follow the pushed rules.
func NewClient(connOpt asynq.RedisConnOpt, addr string, defaults resilience.TimeoutRetry, runtime *outbound.Runtime) *Client {
	service := label.ServiceLabel("asynq", addr)
	return &Client{
		Client:       asynq.NewClient(connOpt),
		serviceLabel: service,
		exec:         runtime.ExecutorFor("asynq", service, nil, defaults),
		prop:         runtime.Traffic,
	}
}

// Destroy closes the producer and releases the governance executor.
func (o *Client) Destroy() error {
	err := o.Client.Close()
	if o.exec != nil {
		_ = o.exec.Close()
	}
	return err
}

// Enqueue is the governed enqueue path. It behaves like Client.Enqueue but runs
// under the client's executor, which applies rate limiting, breaking and retries
// and emits the span, the metrics and the access log from the declared
// operation.
func (o *Client) Enqueue(ctx context.Context, task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	op := operation(ctx, o.prop, "enqueue", task.Type())
	op.Service = o.serviceLabel
	return chain.Run(ctx, o.exec, op, func(callCtx context.Context, _ chain.Peer) (*asynq.TaskInfo, error) {
		return o.Client.EnqueueContext(callCtx, task, opts...)
	})
}

// Server is the worker bean. It holds the handler mux the application
// populates (RegisterHandler) before the container runs the server, plus the
// asynq server built from Config. Destroy calls Shutdown, which drains
// in-flight tasks up to ShutdownTimeout.
//
// Unlike the producer Client, the worker declares no operation of its own
// (per-task handling is asynq's domain — handler errors/panics are recovered
// and retried by asynq), so it carries no observability config.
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

// asynqSystem is the value the family's messaging.system label carries for this
// backend — the family's shared vocabulary, not a per-file choice.
const asynqSystem = "asynq"

// accessTag is the static log tag for the Asynq access log. It is registered
// here, at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("asynq", "access")

// operation is the semantic identity of one enqueue call. An enqueue is a
// publish — the task is handed to a broker for a worker to consume later — so
// the messaging family's vocabulary in [wire] describes it; this starter
// supplies only the system and the task type.
func operation(ctx context.Context, prop traffic.Propagator, op, taskType string) chain.Operation {
	o := chain.MessagingOp(ctx, prop, trace.SpanKindProducer, asynqSystem, op, taskType)
	o.Observe.Log.Tag = accessTag
	return o
}

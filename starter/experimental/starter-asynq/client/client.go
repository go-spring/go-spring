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

// client.go is the client direction's resource entity and lifecycle: the
// Client wrapper bean (enqueue producer) and its Destroy. It is fully assembled
// by [NewClient] — there is no Init hook. An enqueue's identity is [operation],
// also here — a declaration only — the signals (span, duration metrics, access
// log) are emitted by the resilience layer.

package StarterAsynqClient

import (
	"context"

	"github.com/hibiken/asynq"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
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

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

package StarterThrift

import (
	"context"

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/dataplane/inbound"
	observability "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/traffic"

	"github.com/apache/thrift/lib/go/thrift"
)

// Admit returns the middleware that runs every call through the service's
// governance executor before it reaches the service implementation: inbound
// rate limiting and bulkhead isolation for the whole server.
// It is the thrift counterpart of gin's and echo's inbound middleware.
//
// It sits on the same per-method seam as [Observe] rather than around
// TProcessor.Process. Both must be on the same seam for the ordering promise to
// hold: installed as `thrift.WrapProcessor(proc, ObserveWith(obs), admit)`, a call this
// middleware rejects still returns through Observe and is traced, counted and
// logged. With inbound one layer above, a rejection short-circuits before the
// per-method functions run and would leave no trace at all.
//
// The inbound governance object comes from the injected [governance.Runtime],
// which composes the observe object with the guard here — this package names
// neither observability nor a raw resilience manager. A nil center (a standalone
// call) is normalized inside the center to an unarmed authority, whose guard is a
// transparent pass-through, so the middleware runs and never rejects. The object
// resolves its backing engine per call and follows the manager's hot-reload, so
// inbound governance can be tightened without a restart, the same way every
// outbound client's policy is tuned.
func Admit(label string, system string, runtime *governance.Runtime) (thrift.ProcessorMiddleware, error) {
	ib, err := runtime.InboundFor(system, label)
	if err != nil {
		return nil, err
	}
	return func(name string, next thrift.TProcessorFunction) thrift.TProcessorFunction {
		return thrift.WrappedTProcessorFunction{
			Wrapped: func(ctx context.Context, seqID int32, in, out thrift.TProtocol) (bool, thrift.TException) {
				return admit(ctx, ib, label, name, seqID, in, out, next, runtime.Traffic)
			},
		}
	}, nil
}

// admit runs one call through the inbound governance object. A refusal (rate
// limit, bulkhead full) is surfaced as a TApplicationException with
// INTERNAL_ERROR — thrift has no status code channel, so the caller sees a failed
// call and the message names the reason.
//
// Inbound must NOT retry — a handler that has already produced side effects
// cannot be replayed, and [guard.Policy] has no retry field to express
// one with. The served guard makes a stray retry harmless regardless: the service
// implementation still runs exactly once.
func admit(ctx context.Context, ib *inbound.Inbound, service, name string, seqID int32, in, out thrift.TProtocol, next thrift.TProcessorFunction, prop traffic.Propagator) (bool, thrift.TException) {
	var (
		ok     bool
		svcErr thrift.TException
		served bool
	)
	op := observability.NewServerOperation(ctx, prop, service+"."+name)
	// Thrift owns its own rpc.server.* metrics, span and access log; the
	// governance layer keeps its admission signals and stays out of the request
	// family.
	op.Observe = observability.ServerObserve{
		Metric: observability.ServerMetric{Disabled: true},
		Log:    observability.ServerLog{QuietSuccess: true},
	}
	err := ib.Run(ctx, op, func(ctx context.Context) error {
		if served {
			return nil // reentry guard: the service already ran this call
		}
		served = true
		ok, svcErr = next.Process(ctx, seqID, in, out)
		if svcErr != nil {
			return svcErr
		}
		return nil
	})

	if svcErr != nil {
		return ok, svcErr
	}
	if err != nil {
		return false, thrift.NewTApplicationException(thrift.INTERNAL_ERROR, "rejected by inbound governance: "+err.Error())
	}
	return ok, nil
}

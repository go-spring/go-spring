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

// observe.go is the operation declaration of this starter: what one gRPC call
// is, how its signals are named, and which failures are retryable. The
// executor emits the span, metrics and access log; this file only declares.

package StarterGRPCClient

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go.opentelemetry.io/otel/attribute"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// accessTag is the static log tag for the gRPC access log, registered at
// package init because a tag must exist before the framework's first property
// refresh.
var accessTag = log.RegisterAppTag("grpc", "access")

// operation builds the semantic identity of one gRPC call: method is gRPC's
// full method name ("/proto.EchoService/Echo"). The service label is added by
// the caller through [chain.Operation.Service].
func operation(ctx context.Context, prop traffic.Propagator, service, method string) chain.Operation {
	op := chain.NewOperation(ctx, prop)
	op.Service = service
	op.Request.System = "grpc"
	op.Request.Action = method
	op.Observe = chain.Observe{
		Metric: chain.Metric{Name: "rpc.client", Attrs: []attribute.KeyValue{
			attribute.String("rpc.system", "grpc"),
			attribute.String("rpc.method", method),
		}},
		Span: chain.Span{Attrs: []attribute.KeyValue{
			attribute.String("rpc.system", "grpc"),
			attribute.String("rpc.method", method),
		}},
		Log: chain.Log{
			Tag:          accessTag,
			QuietSuccess: true,
			Fields:       []log.Field{log.String("rpc.method", method)},
		},
	}
	return op
}

// callOptions is the outcome declaration shared by every operation:
// Unavailable is the transport class gRPC reports for a call that never landed
// (a dead backend, an evicted endpoint), so it is eligible for governance
// retry when the policy enables retries.
var callOptions = []chain.RunOption{
	chain.RetryOn(func(err error) bool {
		return status.Code(err) == codes.Unavailable
	}),
}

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

package trace

import (
	"context"

	"go-spring.org/cloud/traffic"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// loadTestAttribute is the span attribute marking a request as synthetic load.
const loadTestAttribute = "load_test"

// loadTestProcessor tags every span of a load-test request with load_test=true,
// so synthetic traffic can be told apart from real traffic in traces and metrics.
// The load-test flag is consumed across the framework -- fault injection, every
// entry middleware, the messaging clients -- and this records that fact on the
// span it belongs to.
//
// It asks the [traffic.Propagator] it was built with rather than reading the
// context marker directly: a process that re-bases the convention gets the
// answer of its own convention, and this stays bound to the seam instead of to
// go-spring's default implementation of it.
//
// This is a read, not an action. A propagator carries the flag and never acts
// on it; deciding what a load-test request should DO (shadow table, isolated
// breaker) is the application's business.
type loadTestProcessor struct {
	prop traffic.Propagator
}

// OnStart implements sdktrace.SpanProcessor.
func (p loadTestProcessor) OnStart(parent context.Context, s sdktrace.ReadWriteSpan) {
	if traffic.IsLoadTest(parent, p.prop) {
		s.SetAttributes(attribute.Bool(loadTestAttribute, true))
	}
}

// OnEnd implements sdktrace.SpanProcessor.
func (p loadTestProcessor) OnEnd(sdktrace.ReadOnlySpan) {}

// Shutdown implements sdktrace.SpanProcessor. It holds no resources, so there is
// nothing to release.
func (p loadTestProcessor) Shutdown(context.Context) error { return nil }

// ForceFlush implements sdktrace.SpanProcessor. It holds no resources, so there
// is nothing to flush.
func (p loadTestProcessor) ForceFlush(context.Context) error { return nil }

// NewLoadTestProcessor returns a SpanProcessor that tags load-test spans with
// load_test=true. It asks p, the process's [traffic.Propagator]; a nil p asks
// go-spring's default convention.
//
// The starter registers one on the TracerProvider it builds, through its
// load-test hook bean with the container's propagator injected. It is also
// exported for an application that builds its own TracerProvider: register
// this processor itself, or it silently gets different telemetry from the
// framework's own setup.
func NewLoadTestProcessor(p traffic.Propagator) sdktrace.SpanProcessor {
	if p == nil {
		// DefaultBinding is complete, so this cannot fail.
		p = traffic.NewDefaultPropagator(traffic.DefaultBinding())
	}
	return loadTestProcessor{prop: p}
}

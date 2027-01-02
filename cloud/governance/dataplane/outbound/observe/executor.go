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

package observe

import (
	"context"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
)

// WrapClientExecutor returns an [chain.Executor] that runs next under an
// internal span (system/service/status attributes), the resilience metrics, and
// an access log per call. Pass the system label (e.g. "redis", "gorm", "grpc")
// so calls from several protected clients are distinguishable. next nil means
// this layer is the terminal: the call itself is fn (see [chain.Next]).
//
// The span layer wraps [WrapClientSignals]: everything except the span is the
// same, so a client whose transport already opens the call span composes the
// signals layer alone.
//
// This is an internal composition step, not a client API: a composition root
// layers it over the rest of the chain, so clients get an already-observed
// executor and never wrap one themselves.
//
// The shared instruments are resolved lazily on first use — not at package
// init or at this construction — so an SDK installed after this package's init
// still receives the spans and records. The tracer is not held at all; see
// [callEmitter.startSpan].
func WrapClientExecutor(next chain.Executor, system, service string, m Metrics) chain.Executor {
	return &observingExecutor{
		next:        WrapClientSignals(next, system, service, m),
		callEmitter: &callEmitter{system: system, service: service},
	}
}

// WrapClientSignals returns an [chain.Executor] that runs next and emits the
// call's metrics and access log WITHOUT opening a span. Use it when the
// client's transport already opens the call span (an otelhttp RoundTripper);
// [WrapClientExecutor] would add a second, enclosing span on top of it. The
// metrics, labels and access log are identical to [WrapClientExecutor]; only
// the span and the per-call attributes, timeout and fault events that ride on
// it belong to the transport.
func WrapClientSignals(next chain.Executor, system, service string, m Metrics) chain.Executor {
	return &signalsExecutor{
		next: next,
		callEmitter: &callEmitter{
			system:  system,
			service: service,
			metrics: m,
		},
	}
}

// observingExecutor owns the call span; the metrics and access log come from
// the signals layer beneath it.
type observingExecutor struct {
	next chain.Executor
	*callEmitter
}

// Execute opens the call's span BEFORE handing the call inward — so every span
// the downstream opens (an otelhttp transport, a driver's own) nests under it —
// and closes it once the call returns. The signals layer inside emits after the
// governance loop, so its emit reads the attempts the loop recorded.
func (w *observingExecutor) Execute(ctx context.Context, op chain.Operation, rec *chain.Recorder, fn chain.RoundFunc) error {
	ctx, span := w.startSpan(ctx, op)
	err := chain.Next(w.next, ctx, op, rec, fn)
	w.finishSpan(span, chain.ClassifyStatus(err), err, rec)
	return err
}

func (w *observingExecutor) Close() error {
	if w.next == nil {
		return nil
	}
	return w.next.Close()
}

// signalsExecutor owns the metrics and access log, plus the self-round for a
// terminal call (next nil, no governance loop below to open one).
type signalsExecutor struct {
	next chain.Executor
	*callEmitter
}

// Execute is the single emission point of the call's metrics and access log.
// The slice of the chain is what makes the grains correct: the gauges bracket
// the whole call, and emit runs after the retry loop, so it reads the attempts
// the loop recorded.
func (w *signalsExecutor) Execute(ctx context.Context, op chain.Operation, rec *chain.Recorder, fn chain.RoundFunc) error {
	start := time.Now()
	if w.metrics != nil {
		w.metrics.Inflight(ctx, w.callOf(op, op.Observe.Metric.Attrs), 1)
	}

	// A terminal signals layer has no governance loop below it to open the
	// call's round, so it opens and seals one itself: the fn's produced signals
	// land on it, the same open/seal pair the retry loop runs per attempt.
	var rd *chain.Round
	if w.next == nil {
		rd = rec.NewRound()
		rd.Start = start
	}

	err := chain.Next(w.next, ctx, op, rec, fn)

	if w.metrics != nil {
		w.metrics.Inflight(ctx, w.callOf(op, op.Observe.Metric.Attrs), -1)
	}
	status := chain.ClassifyStatus(err)
	if rd != nil {
		rd.Duration = time.Since(start)
		rd.SetError(err)
	}
	w.emit(ctx, start, status, err, op, rec)
	return err
}

func (w *signalsExecutor) Close() error {
	if w.next == nil {
		return nil
	}
	return w.next.Close()
}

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

package StarterLuohua

import (
	"context"
	"sync"

	obsattrs "go-spring.org/cloud/observability/attrs"
	"go.opentelemetry.io/otel/attribute"
)

// observabilityFields is the configured set of context fields luohua surfaces,
// read live because configuration arrives at module-run time.
var observabilityFields = struct {
	sync.RWMutex
	names []string
}{}

func setObservabilityFields(names []string) {
	observabilityFields.Lock()
	observabilityFields.names = names
	observabilityFields.Unlock()
}

// annotate attaches the configured luohua business context to ctx as span
// attributes, so spans carry it from the point the headers were extracted
// onward. Log fields are not injected here: log lines name their fields at the
// call site, and luohua's own handlers read the values with [carryHeader].
//
// It runs where the values enter the process -- at the end of the propagator's
// Extract, which already has the carrier and has just stored each value in the
// context. That is the one place that needs to know: every span below it, the
// framework's own included, picks the context up for free.
//
// The field name is used verbatim as the span attribute key, so what is
// configured is what appears on the span.
func annotate(ctx context.Context) context.Context {
	observabilityFields.RLock()
	names := observabilityFields.names
	observabilityFields.RUnlock()
	if len(names) == 0 {
		return ctx
	}

	attrs := make([]attribute.KeyValue, 0, len(names))
	for _, name := range names {
		v := carryHeader(ctx, name)
		if v == "" {
			continue
		}
		attrs = append(attrs, attribute.String(name, v))
	}
	if len(attrs) == 0 {
		return ctx
	}
	return obsattrs.WithSpanAttributes(ctx, attrs...)
}

// applyObservability records which business context fields luohua surfaces on
// spans. An empty list leaves them to whatever else is configured.
func applyObservability(c ObservabilityConfig) error {
	setObservabilityFields(c.Fields)
	return nil
}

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
	"sort"
	"sync"

	"go-spring.org/stdlib/flatten"
	"go.opentelemetry.io/otel/propagation"
)

// PropagatorFactory builds a propagator from the configuration storage. It is
// called when the process propagator is assembled, so a propagator derived from
// configuration is built with the configuration in hand instead of reading it
// from package-level state.
type PropagatorFactory func(p flatten.Storage) (propagation.TextMapPropagator, error)

// Text-map propagators are pluggable by name, mirroring the driver-registry
// idiom used for span/meter exporters (RegisterSpanExporter / RegisterMeterExporter):
// the W3C built-ins are registered by the starter's starter.go, and a company can add its own — for
// example a propagator that carries its named business headers (X-Tenant, ...)
// — by calling RegisterPropagator from an init, then listing it in the
// ${spring.observability.trace.propagator} spec (see NewPropagator). Every
// transport (http-client, gin/echo/grpc) extracts/injects through the OTel process
// global, so a propagator registered here rides every inbound and outbound hop
// once it is composed into that global by setupTrace.
var (
	propMu  sync.RWMutex
	propReg = make(map[string]PropagatorFactory)
)

// RegisterPropagator makes a text-map propagator factory available under name.
// It panics on an empty name, a nil factory, or a duplicate — mirroring the
// driver-registry idiom elsewhere, so a mis-wired or duplicate registration
// fails loudly at init. The built-in names "tracecontext" and "baggage" are
// registered by [RegisterDefaults] and must not be re-registered.
func RegisterPropagator(name string, f PropagatorFactory) {
	if name == "" {
		panic("trace: register propagator with empty name")
	}
	if f == nil {
		panic("trace: register nil propagator: " + name)
	}
	propMu.Lock()
	defer propMu.Unlock()
	if _, ok := propReg[name]; ok {
		panic("trace: propagator already registered: " + name)
	}
	propReg[name] = f
}

// RegisterDefaults registers the W3C built-ins under their canonical names. The
// starter calls it from its starter.go, so this package declares no init of its
// own and every registration the starter performs stays readable in one place;
// a caller that uses this package without linking the starter (this package's
// own tests) calls it explicitly.
func RegisterDefaults() {
	RegisterPropagator("tracecontext", func(flatten.Storage) (propagation.TextMapPropagator, error) {
		return propagation.TraceContext{}, nil
	})
	RegisterPropagator("baggage", func(flatten.Storage) (propagation.TextMapPropagator, error) {
		return propagation.Baggage{}, nil
	})
}

func lookupPropagator(name string) (PropagatorFactory, bool) {
	propMu.RLock()
	defer propMu.RUnlock()
	p, ok := propReg[name]
	return p, ok
}

func propagatorNames() []string {
	propMu.RLock()
	defer propMu.RUnlock()
	names := make([]string, 0, len(propReg))
	for n := range propReg {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

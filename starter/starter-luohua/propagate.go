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
	"strings"

	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go.opentelemetry.io/otel/propagation"
)

// propagatorName is the name under which the luohua named-header propagator is
// registered into the starter-otel/trace registry (the G2 seam). It only runs
// once a user composes it into the fleet propagator via
// spring.observability.trace.propagator=w3c,luohua — registering a name nobody
// lists is inert.
const propagatorName = "luohua"

// headerKey is a per-header context key type, so each luohua business header
// (X-Tenant, X-User, ...) lives under its own context slot and never collides
// with other keys.
type headerKey string

// carryHeader is the single place that turns a context into a header value and
// back; the propagator and the log hook agree on this namespace.
func carryHeader(ctx context.Context, name string) string {
	v, _ := ctx.Value(headerKey(name)).(string)
	return v
}

func putCarriedHeader(ctx context.Context, name, value string) context.Context {
	return context.WithValue(ctx, headerKey(name), value)
}

// luohuaPropagator implements propagation.TextMapPropagator for luohua's named
// business headers. It stores each carried value in the context under
// [headerKey] and injects/extracts through the configured header names, so the
// company's vocabulary rides the OTel global propagator across http-client / gin /
// echo / grpc without any per-transport code. The configured headers and the
// fields surfaced as span attributes are fixed at construction from the bound
// config, so the propagator holds no package-level state.
type luohuaPropagator struct {
	headers []string
	fields  []string
}

// newLuohuaPropagator builds the named-header propagator from the configuration
// storage, so the headers it carries and the fields it surfaces are read when
// the process propagator is assembled rather than from package globals.
func newLuohuaPropagator(p flatten.Storage) (propagation.TextMapPropagator, error) {
	var c Config
	if err := conf.Bind(p, &c, "${spring.luohua:=}"); err != nil {
		return nil, err
	}
	return luohuaPropagator{headers: c.Propagate.Headers, fields: c.Observability.Fields}, nil
}

// Inject writes every carried header value from ctx onto carrier.
func (p luohuaPropagator) Inject(ctx context.Context, carrier propagation.TextMapCarrier) {
	for _, name := range p.headers {
		if v := carryHeader(ctx, name); v != "" {
			carrier.Set(name, v)
		}
	}
}

// Extract reads every configured header from carrier into ctx, then attaches
// the ones luohua surfaces to the context as span attributes
// (see [annotate]). Extraction is the point where these values enter the
// process, so it is also the point where the rest of the call tree can be given
// them -- no global hook and no per-instrumentation cooperation.
func (p luohuaPropagator) Extract(ctx context.Context, carrier propagation.TextMapCarrier) context.Context {
	for _, name := range p.headers {
		if v := carrier.Get(name); v != "" {
			ctx = putCarriedHeader(ctx, name, v)
		}
	}
	return annotate(ctx, p.fields)
}

// Fields reports the configured header names, so trace tooling knows what the
// propagator touches.
func (p luohuaPropagator) Fields() []string {
	return p.headers
}

// loadTestPropagator builds luohua's load-test convention when the config
// re-bases the marker, or nil when it leaves go-spring's in place. The key is
// spelled lower-case — gRPC metadata keys must be, and HTTP header names are
// case-insensitive, so the canonicalised spelling is the same name.
func loadTestPropagator(c PropagateConfig) (traffic.Propagator, error) {
	if c.LoadTestHeader == "" {
		return nil, nil
	}
	binding := traffic.DefaultBinding()
	binding.Key = strings.ToLower(c.LoadTestHeader)
	return traffic.NewDefaultPropagator(binding), nil
}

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
	"testing"

	"go-spring.org/cloud/observability/attrs"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
	"go.opentelemetry.io/otel/propagation"
)

// carriedAttr reads one span attribute off ctx, as the SpanProcessor in
// starter-otel would see it.
func carriedAttr(ctx context.Context, key string) (string, bool) {
	for _, a := range attrs.SpanAttributes(ctx) {
		if string(a.Key) == key {
			return a.Value.Emit(), true
		}
	}
	return "", false
}

// TestPropagateRoundTrip verifies the named-header propagator carries a
// configured business header (X-Tenant) across a text-map carrier and back
// into the context.
func TestPropagateRoundTrip(t *testing.T) {
	prop := luohuaPropagator{headers: []string{"X-Tenant"}}

	ctx := putCarriedHeader(context.Background(), "X-Tenant", "acme")
	carrier := propagation.HeaderCarrier(map[string][]string{})
	prop.Inject(ctx, carrier)
	if got := carrier.Get("X-Tenant"); got != "acme" {
		t.Fatalf("Inject: header = %q, want acme", got)
	}

	got := prop.Extract(context.Background(), carrier)
	if v := carryHeader(got, "X-Tenant"); v != "acme" {
		t.Fatalf("Extract: ctx tenant = %q, want acme", v)
	}

	fields := prop.Fields()
	if len(fields) != 1 || fields[0] != "X-Tenant" {
		t.Fatalf("Fields() = %v, want [X-Tenant]", fields)
	}
}

// TestLoadTestPropagatorRebasesTheMarker verifies the G1 seam: configuring a
// load-test header yields luohua's convention — its own HTTP header with the
// metadata key derived lowercase — and leaves go-spring's in place when unset.
func TestLoadTestPropagatorRebasesTheMarker(t *testing.T) {
	const hdr, meta = "X-Luohua-Load", "x-luohua-load"

	p, err := loadTestPropagator(PropagateConfig{LoadTestHeader: hdr})
	if err != nil {
		t.Fatalf("loadTestPropagator: %v", err)
	}
	if p == nil {
		t.Fatal("loadTestPropagator returned nil with a header configured")
	}
	// The wire vocabulary is the propagator's own business, so it is read back
	// through its own outbound seams rather than off an internal field.
	if _, ok := p.(traffic.DefaultPropagator); !ok {
		t.Fatalf("loadTestPropagator returned %T, want go-spring's propagator", p)
	}
	ctx := p.WithKind(context.Background(), traffic.KindLoadTest)
	carrier := propagate.MultiMap{}
	p.Inject(ctx, carrier)
	if got := carrier[meta]; len(got) != 1 || got[0] != "loadtest" {
		t.Fatalf("Inject wrote %v, want %q under %q", got, "loadtest", meta)
	}
	plain, err := loadTestPropagator(PropagateConfig{})
	if err != nil {
		t.Fatalf("loadTestPropagator: %v", err)
	}
	if plain != nil {
		t.Fatal("an unset load-test header must keep go-spring's convention")
	}
}

// TestAnnotateSurfacesCarriedFields verifies luohua's configured business
// fields reach span attributes.
func TestAnnotateSurfacesCarriedFields(t *testing.T) {
	ctx := annotate(putCarriedHeader(context.Background(), "X-Tenant", "acme"), []string{"X-Tenant"})

	if v, ok := carriedAttr(ctx, "X-Tenant"); !ok || v != "acme" {
		t.Fatalf("span attribute X-Tenant = %q (present=%v), want acme", v, ok)
	}
}

// TestAnnotateLeavesUntouchedContextsAlone proves annotate is inert when it has
// nothing configured or nothing carried -- it must not wrap the context, and
// must not invent fields.
func TestAnnotateLeavesUntouchedContextsAlone(t *testing.T) {
	plain := context.Background()
	if got := annotate(plain, nil); got != plain {
		t.Fatal("annotate with nothing configured should return the context unchanged")
	}

	// Configured, but the value never arrived: nothing to attach.
	if got := annotate(plain, []string{"X-Tenant"}); got != plain {
		t.Fatal("annotate with nothing carried should return the context unchanged")
	}
}

// TestApplyObservabilityNoFields proves an empty field list leaves both signals
// untouched, so a deployment that configures nothing gets no extra telemetry.
func TestAnnotateNoFields(t *testing.T) {
	ctx := putCarriedHeader(context.Background(), "X-Tenant", "acme")
	if got := annotate(ctx, nil); got != ctx {
		t.Fatal("annotate with no fields configured should return the context unchanged")
	}
}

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

package StarterS3

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/minio/minio-go/v7"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
	"go.opentelemetry.io/otel/attribute"
)

// TestBucketLookup covers the config-string mapping, including the
// virtual-host alias. Unknown values never reach it: the Config's expr rejects
// them at bind time.
func TestBucketLookup(t *testing.T) {
	cases := map[string]minio.BucketLookupType{
		"auto":         minio.BucketLookupAuto,
		"virtual-host": minio.BucketLookupDNS,
		"dns":          minio.BucketLookupDNS,
		"path":         minio.BucketLookupPath,
	}
	for s, want := range cases {
		assert.That(t, bucketLookup(s)).Equal(want)
	}
}

// testProp is the propagator the tests hand to the operation builder.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// TestDynamicTransportSwap proves the indirection passes through to the base
// transport until Swap installs a replacement, and serves the replacement
// afterwards — the mechanism the wrapper uses to install observe+resilience
// after construction.
func TestDynamicTransportSwap(t *testing.T) {
	var served string
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		served = "base"
		return httptest.NewRecorder().Result(), nil
	})
	swapped := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		served = "swapped"
		return httptest.NewRecorder().Result(), nil
	})

	dyn := NewDynamicTransport(base)

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/bucket/key", nil)
	_, err := dyn.RoundTrip(req)
	assert.Error(t, err).Nil()
	assert.That(t, served).Equal("base")

	dyn.Swap(swapped)
	_, err = dyn.RoundTrip(req)
	assert.Error(t, err).Nil()
	assert.That(t, served).Equal("swapped")
}

// TestDynamicTransportProbeBypass proves the probe's exemption is built into
// the indirection: once the stack is swapped in, an ordinary request goes
// through it and a marked one goes straight to the base.
func TestDynamicTransportProbeBypass(t *testing.T) {
	var served string
	base := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		served = "base"
		return httptest.NewRecorder().Result(), nil
	})
	swapped := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		served = "swapped"
		return httptest.NewRecorder().Result(), nil
	})
	dyn := NewDynamicTransport(base)
	dyn.Swap(swapped)

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/", nil)
	_, _ = dyn.RoundTrip(req)
	assert.That(t, served).Equal("swapped")

	_, _ = dyn.RoundTrip(req.WithContext(context.WithValue(context.Background(), probeKey{}, true)))
	assert.That(t, served).Equal("base")
}

// TestOperationDeclaresIdentity proves operation builds the request's
// operation with the family's vocabulary — the operation the resilience
// round-tripper passes explicitly to the executor at Execute entry. It also pins
// the cardinality fix: the bounded HTTP method is a label (Attrs), the unbounded
// path is detail (Detail, as db.statement).
func TestOperationDeclaresIdentity(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:9000/bucket/key", nil)
	got := operation(context.Background(), testProp, req.Method, req.URL.Path)
	assert.That(t, got.Request.Action).Equal("PUT /bucket/key")
	assert.That(t, got.Observe.Metric.Name).Equal("db.client")
	assert.That(t, got.Observe.Log.Tag).Equal(accessTag)
	assert.That(t, attrString(got.Observe.Metric.Attrs, "db.operation")).Equal("PUT")
	assert.That(t, attrString(got.Observe.Metric.Attrs, "db.system")).Equal("s3")
	assert.That(t, attrString(detailAttrs(got), "db.statement")).Equal("/bucket/key")
}

// attrString returns the string value of key in attrs, or "" when absent.
func attrString(attrs []attribute.KeyValue, key string) string {
	for _, a := range attrs {
		if string(a.Key) == key {
			return a.Value.AsString()
		}
	}
	return ""
}

// roundTripFunc adapts a function to http.RoundTripper for the swap test.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// markRT records that it was reached, then delegates down.
type markRT struct {
	inner http.RoundTripper
	hit   *bool
}

func (m markRT) RoundTrip(r *http.Request) (*http.Response, error) {
	*m.hit = true
	return m.inner.RoundTrip(r)
}

// TestTransportWrapperApplies pins the client-level hook: a wrapper installed
// with SetTransportWrapper becomes the stack swapped into dyn, and it delegates
// down to the stack it was handed.
func TestTransportWrapperApplies(t *testing.T) {
	base := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK}, nil
	})
	swapped := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK}, nil
	})
	dyn := NewDynamicTransport(base)
	c := &Client{transport: swapped, dyn: dyn}

	hit := false
	c.SetTransportWrapper(func(head http.RoundTripper) http.RoundTripper {
		return markRT{inner: head, hit: &hit}
	})

	req, err := http.NewRequest(http.MethodGet, "http://storage.internal/x", nil)
	assert.Error(t, err).Nil()
	resp, err := dyn.RoundTrip(req)
	assert.Error(t, err).Nil()
	assert.Number(t, resp.StatusCode).Equal(http.StatusOK)
	assert.That(t, hit).True()
}

// detailAttrs returns the operation's span attributes that are NOT metric
// labels — the per-call detail the old Call.Detail field held, reconstructed
// from the split destination lists.
func detailAttrs(op chain.Operation) []attribute.KeyValue {
	labeled := make(map[attribute.Key]bool, len(op.Observe.Metric.Attrs))
	for _, a := range op.Observe.Metric.Attrs {
		labeled[a.Key] = true
	}
	var out []attribute.KeyValue
	for _, a := range op.Observe.Span.Attrs {
		if !labeled[a.Key] {
			out = append(out, a)
		}
	}
	return out
}

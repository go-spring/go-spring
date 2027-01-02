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

package resilience

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// peerExec is a terminal executor that stamps peer onto the round, standing in
// for the addressing layer above.
type peerExec struct{ peer chain.Peer }

func (e peerExec) Execute(ctx context.Context, _ chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	return fn(ctx, &chain.Round{Peer: e.peer})
}

func (peerExec) Close() error { return nil }

// captureRT records what the transport under the round-tripper finally dialed.
type captureRT struct {
	urlHost string
	host    string
}

func (c *captureRT) RoundTrip(req *http.Request) (*http.Response, error) {
	c.urlHost, c.host = req.URL.Host, req.Host
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader("")),
	}, nil
}

func TestRoundTripperRoutesAttemptToRoundPeer(t *testing.T) {
	base := &captureRT{}
	peer := chain.NewPeer(discovery.Endpoint{Addr: "10.0.0.2:9200"}, nil)
	rt := NewRoundTripper(base, peerExec{peer: peer}, "svc", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil)

	req, err := http.NewRequest(http.MethodGet, "http://seed:9200/index/_search", nil)
	assert.That(t, err).Nil()
	resp, err := rt.RoundTrip(req)
	assert.That(t, err).Nil()
	_ = resp.Body.Close()

	assert.That(t, base.urlHost).Equal("10.0.0.2:9200")
	assert.That(t, base.host).Equal("10.0.0.2:9200")
	// The original request is reused across attempts and must stay untouched.
	assert.That(t, req.URL.Host).Equal("seed:9200")
	assert.That(t, req.Host).Equal("seed:9200")
}

func TestRoundTripperKeepsHostWithoutPeer(t *testing.T) {
	base := &captureRT{}
	rt := NewRoundTripper(base, peerExec{}, "svc", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil)

	req, err := http.NewRequest(http.MethodGet, "http://seed:9200/index/_search", nil)
	assert.That(t, err).Nil()
	resp, err := rt.RoundTrip(req)
	assert.That(t, err).Nil()
	_ = resp.Body.Close()

	assert.That(t, base.urlHost).Equal("seed:9200")
	assert.That(t, base.host).Equal("seed:9200")
}

// opCaptureExec captures the Operation declared for a call and runs it.
type opCaptureExec struct {
	op chain.Operation
}

func (e *opCaptureExec) Execute(ctx context.Context, op chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	e.op = op
	return fn(ctx, &chain.Round{})
}

func (*opCaptureExec) Close() error { return nil }

// TestRoundTripperDefaultOperationCarriesTrafficMetadata pins the default
// operation: with no callFor, the adapter declares the standard HTTP operation
// through chain.HTTPOp, so the system and traffic class reach governance rules.
func TestRoundTripperDefaultOperationCarriesTrafficMetadata(t *testing.T) {
	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())
	exec := &opCaptureExec{}
	rt := NewRoundTripper(&captureRT{}, exec, "svc", prop, nil)

	req, err := http.NewRequest(http.MethodGet, "http://example.com/items", nil)
	assert.That(t, err).Nil()
	req = req.WithContext(prop.WithKind(req.Context(), traffic.KindLoadTest))
	resp, err := rt.RoundTrip(req)
	assert.That(t, err).Nil()
	_ = resp.Body.Close()

	assert.That(t, exec.op.Service).Equal("svc")
	assert.That(t, exec.op.Request.System).Equal("http")
	assert.That(t, exec.op.Request.Action).Equal("GET /items")
	assert.That(t, exec.op.Request.Metadata["traffic"]).Equal(traffic.KindLoadTest.Label())
}

func TestRoundTripperNilExecIsPassThrough(t *testing.T) {
	base := http.DefaultTransport
	assert.That(t, NewRoundTripper(base, nil, "", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil) == base).True()
}

func TestRoundTripperRetriesOn5xx(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	e := newBuiltin(t, TimeoutRetry{Retry: Retry{MaxRetries: 3}})
	client := &http.Client{Transport: NewRoundTripper(http.DefaultTransport, e, "svc", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil)}

	resp, err := client.Get(srv.URL)
	assert.Error(t, err).Nil()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	_ = resp.Body.Close()
	assert.That(t, atomic.LoadInt32(&hits)).Equal(int32(3))
}

// TestRoundTripperDoesNotRetryOneShotBody proves the one-shot body guard: a
// request whose Body is a stream with GetBody nil consumes its payload on the
// first attempt, so a 5xx is not retried — the call runs once and the status
// error reaches the caller, rather than a second attempt sending an empty body.
func TestRoundTripperDoesNotRetryOneShotBody(t *testing.T) {
	var hits int32
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	e := newBuiltin(t, TimeoutRetry{Retry: Retry{MaxRetries: 3}})
	client := &http.Client{Transport: NewRoundTripper(http.DefaultTransport, e, "svc", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil)}

	// http.NewRequest only synthesizes GetBody for the standard in-memory
	// reader types; an opaque reader is a one-shot stream.
	req, err := http.NewRequest(http.MethodPost, srv.URL, io.NopCloser(strings.NewReader("payload")))
	assert.Error(t, err).Nil()
	assert.That(t, req.GetBody == nil).True()

	_, err = client.Do(req)
	assert.That(t, err != nil).True()
	var se *httpStatusError
	assert.That(t, errors.As(err, &se)).True()
	assert.That(t, atomic.LoadInt32(&hits)).Equal(int32(1))
	assert.That(t, len(bodies)).Equal(1)
	assert.That(t, bodies[0]).Equal("payload")
}

// TestRoundTripperRetriesReplayableBody proves the other half: a body that
// Request.GetBody can rewind is resent in full on every attempt.
func TestRoundTripperRetriesReplayableBody(t *testing.T) {
	var hits int32
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if atomic.LoadInt32(&hits) < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	e := newBuiltin(t, TimeoutRetry{Retry: Retry{MaxRetries: 3}})
	client := &http.Client{Transport: NewRoundTripper(http.DefaultTransport, e, "svc", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil)}

	resp, err := client.Post(srv.URL, "text/plain", strings.NewReader("payload"))
	assert.Error(t, err).Nil()
	assert.That(t, resp.StatusCode).Equal(http.StatusOK)
	_ = resp.Body.Close()
	assert.That(t, atomic.LoadInt32(&hits)).Equal(int32(2))
	assert.That(t, len(bodies)).Equal(2)
	assert.That(t, bodies[0]).Equal("payload")
	assert.That(t, bodies[1]).Equal("payload")
}

// A non-5xx response is an answer, not a fault: 4xx rejects the request and
// 429 asks us to back off, but neither says the unit is unhealthy. Neither may
// trip the breaker.
func TestRoundTripperNon5xxDoesNotTrip(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusTooManyRequests} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
			}))
			defer srv.Close()

			e := newBuiltin(t, BreakerPolicy{ErrorThreshold: 1, OpenDuration: time.Minute})
			client := &http.Client{Transport: NewRoundTripper(http.DefaultTransport, e, "svc", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil)}

			resp, err := client.Get(srv.URL)
			assert.Error(t, err).Nil()
			assert.That(t, resp.StatusCode).Equal(code)
			_ = resp.Body.Close()

			// Still closed: if the status had counted as a failure, this call
			// would come back as ErrCircuitOpen instead of the response.
			resp, err = client.Get(srv.URL)
			assert.Error(t, err).Nil()
			assert.That(t, resp.StatusCode).Equal(code)
			_ = resp.Body.Close()
		})
	}
}

func TestRoundTripperCircuitOpenIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	e := newBuiltin(t, BreakerPolicy{ErrorThreshold: 1, OpenDuration: time.Minute})
	client := &http.Client{Transport: NewRoundTripper(http.DefaultTransport, e, "svc", traffic.NewDefaultPropagator(traffic.DefaultBinding()), nil)}

	_, err := client.Get(srv.URL) // trips the breaker
	assert.Error(t, err).NotNil()
	_, err = client.Get(srv.URL) // now short-circuited
	assert.Error(t, err).Is(chain.ErrCircuitOpen)
}

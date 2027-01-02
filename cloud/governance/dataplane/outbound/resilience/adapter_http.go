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

// adapter_http.go is the HTTP client seam: an [http.RoundTripper] that routes
// each request through an [chain.Executor].

package resilience

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
)

// httpStatusError wraps an HTTP 5xx the adapter treated as a failure. It
// implements [Retryable] so the executor's retry loop retries server errors
// without each adapter reimplementing the classification. A 4xx is never this
// type: it is a definite answer, returned as a normal response. Callers may
// still inspect the status through [errors.As].
type httpStatusError struct {
	status int
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("resilience: upstream returned %d", e.status)
}

// Retryable reports that a server error is eligible for retry. The executor
// still refuses when the call's operation is marked NoRetry (a one-shot
// request body, or a caller-declared non-idempotent write).
func (e *httpStatusError) Retryable() bool { return true }

// NewRoundTripper wraps base so every request flows through exec. It is the
// HTTP seam of the framework and the widest-coverage adapter: any client built
// on *http.Client (oauth2-client, plain REST clients, ...) gains rate limiting,
// circuit breaking and retry by swapping its Transport, with no change to call
// sites. When exec is nil, base is returned unchanged so wiring stays a no-op
// until a policy is configured — the same zero-config opt-in contract as the
// otelhttp transport.
//
// exec carries the service it protects (see [chain.Executor]); service is that
// same label, stated on every operation the transport runs. The adapter supplies
// it because an http.RoundTripper is handed only the request — a layer outside
// the executor (the fault layer) matches on the operation's service and cannot
// borrow it from the executor. A caller that needs different protection for
// different upstreams builds one transport, one executor and one label per
// upstream.
//
// A 5xx response counts as a failure for the breaker and is eligible for retry
// only when the request can be replayed: no body (nil or http.NoBody), or
// Request.GetBody set (as the net/http client arranges for standard body
// types). A request whose body is a non-rewindable stream runs at most one
// round — its operation is marked chain.Operation.NoRetry, because the first
// attempt consumed the body and a retry would send it empty or partial.
// Transport errors always count as failures. The final response or error is
// returned to the caller unchanged.
//
// callFor resolves the [chain.Operation] for a request, so an adapter that knows the
// logical operation — its target and scenario — declares it by derivation. An
// http.RoundTripper is handed only the request, so this derivation is the seam's
// ctx-free way to name a call; a nil callFor falls back to [chain.HTTPOp] over
// the request, with prop supplying the traffic class that operation records.
func NewRoundTripper(base http.RoundTripper, exec chain.Executor, service string,
	prop traffic.Propagator, callFor func(*http.Request) chain.Operation) http.RoundTripper {
	if exec == nil {
		return base
	}
	if base == nil {
		base = http.DefaultTransport.(*http.Transport).Clone()
	}
	return &roundTripper{base: base, exec: exec, service: service, prop: prop, callFor: callFor}
}

type roundTripper struct {
	base    http.RoundTripper
	exec    chain.Executor
	service string // the label exec was built for, stamped onto each operation
	prop    traffic.Propagator
	callFor func(*http.Request) chain.Operation
}

// call resolves the [chain.Operation] for a request: the adapter's callFor when
// it supplied one, else the standard HTTP declaration derived from the request
// itself. Every call declares an identity; a transport that wants a more
// specific one supplies callFor.
func (rt *roundTripper) call(req *http.Request) chain.Operation {
	var op chain.Operation
	if rt.callFor != nil {
		op = rt.callFor(req)
	} else {
		path := ""
		if req.URL != nil {
			path = req.URL.Path
		}
		op = chain.HTTPOp(req.Context(), rt.prop, req.Method, path)
	}
	if op.Service == "" {
		op.Service = rt.service
	}
	return op
}

func (rt *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	op := rt.call(req)
	// A one-shot body cannot be replayed: the first attempt consumes it, so a
	// retry would resend it empty or partial. Marking the operation NoRetry
	// keeps the call at one round whatever the failure classification says.
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		op.NoRetry = true
	}
	// Run is the shared "drive one operation through the executor" body; the
	// closure supplies only what is HTTP-specific.
	return chain.Run(req.Context(), rt.exec, op, func(ctx context.Context, peer chain.Peer) (*http.Response, error) {
		// A copy carrying the attempt's context and, when the round picked a
		// peer, its address: the transport must run under the deadline exec
		// derived for this attempt, and a retry reuses the original request and
		// may land on another peer. Clone (not WithContext/WithURL) so the
		// rewritten *url.URL belongs to this attempt alone.
		attempt := req.Clone(ctx)
		if peer.Addr != "" {
			attempt.URL.Host = peer.Addr
			attempt.Host = peer.Addr
		}
		// Rewind the body for each attempt so retries send the full payload.
		// A request without GetBody never reaches a second attempt (NoRetry
		// above), so its consumed body is never reused.
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			attempt.Body = body
		}
		r, err := rt.base.RoundTrip(attempt)
		if err != nil {
			return nil, err
		}
		if r.StatusCode >= 500 {
			// Drain and close so the connection can be reused before we decide
			// to retry; surface the response as a breaker-tripping failure whose
			// Retryable() == true lets the executor's retry loop decide (NoRetry
			// still stops a one-shot request after this round).
			_, _ = io.Copy(io.Discard, r.Body)
			_ = r.Body.Close()
			return nil, &httpStatusError{status: r.StatusCode}
		}
		return r, nil
	})
}

// Close lets an owner (e.g. a starter's destroy hook) release the underlying
// executor by type-asserting the transport to io.Closer.
func (rt *roundTripper) Close() error { return rt.exec.Close() }

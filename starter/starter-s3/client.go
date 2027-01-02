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

// client.go is the "resource entity" concept of this starter: the Client
// wrapper S3 clients are injected as, its construction ([NewClient]) and
// teardown ([Client.Close]), the resilience service label, and the
// dynamicTransport indirection that lets the resilience transport
// be installed after the raw minio client — whose transport is fixed at
// construction — has been built. The per-request identity is [operation], also
// here — a declaration only — the signals (span, duration metrics, access log) are emitted by the resilience layer.

package StarterS3

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/minio/minio-go/v7"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// s3System is the value the family's db.system label carries for this
// backend — the family's shared vocabulary, not a per-file choice.
const s3System = "s3"

// accessTag is the static log tag for the s3 access log. It is registered here,
// at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("s3", "access")

// Client is the wrapper bean S3 clients are injected as. It embeds the concrete
// *minio.Client, so every method of the raw client promotes unchanged and there
// is no per-method delegation to keep in step. The instrumentation does not
// live on the wrapper at all: the declaration+resilience transport is installed
// on the client's HTTP transport ([operation], wired in [NewClient]), which
// [NewClient] swaps in. The wrapper's whole job is thus to own that transport
// stack and the identity it is scoped by, so it stays a holder rather than a
// re-declaration of the S3 API — plus the one call that must NOT run through
// it, the probe ([Client.Probe]).
//
// The type is exported because the declaration+resilience layers live on the
// client's HTTP transport and because apps inject *Client rather than
// *minio.Client so the assembly (identity + transport) is always this package's.
// [Driver.CreateClient] returns this type too, so a custom driver works with the
// same type the ecosystem sees.
type Client struct {
	// minio.Client is the raw client, embedded so its full S3 surface promotes
	// unchanged. Every promoted call still routes through the client's HTTP
	// transport, so declaration and governance apply uniformly with nothing to
	// re-declare here.
	*minio.Client

	// raw is the ungoverned probe client: a second minio.Client over the SAME
	// base connection pool (never dyn), so Client.Probe bypasses the governed
	// stack by construction without a per-call switch.
	raw *minio.Client

	// dyn is the [DynamicTransport] the driver installed as the client's
	// transport; [NewClient] swaps the declaration+resilience transport into it
	// and [Client.Probe] routes around it. Never nil: a client whose transport
	// is not swappable is a construction error, not an ungoverned client.
	dyn *DynamicTransport

	// exec is the resilience executor protecting requests, built by [NewClient]
	// from the [outbound.Runtime] the container supplied; the runtime is
	// required to carry a resilience.Manager rather than a bare client.
	exec chain.Executor
	// serviceLabel is the resilience service key ("s3:<endpoint>") exec scopes
	// limiter/breaker state by.
	serviceLabel string
	// prop records the process traffic convention on each request's operation,
	// so a rule can match a load-test call like any other dimension.
	prop traffic.Propagator
	// retryWrites is the instance's retry-writes opt-in: when false (default)
	// write requests (PUT/POST/DELETE/PATCH) are marked NoRetry so the
	// governance retry never re-sends them; reads stay retryable.
	retryWrites bool
	// transport is the COMPLETE request stack (the resilience round-tripper
	// over the base transport), swapped into dyn on construction. It is the head
	// a custom layer wraps with [Client.SetTransportWrapper].
	transport http.RoundTripper
}

// SetTransportWrapper installs wrap over the complete request stack from now
// on. wrap is handed the current head and must return a transport that
// delegates down to it — a transport that does not call the inner one would cut
// the request off before governance. It sits OUTSIDE the resilience executor,
// the same place a redis client's interceptors sit: it sees every business
// request, and never the probe.
//
// Build-time only: call it after the client is assembled and before the first
// request.
func (c *Client) SetTransportWrapper(wrap func(http.RoundTripper) http.RoundTripper) {
	c.transport = wrap(c.transport)
	c.dyn.Swap(c.transport)
}

// NewClient builds a complete Client — identity, governance and all — over a
// connected raw client. client must be ready for use — it is normally the
// Driver's product — and dyn must be the [DynamicTransport] that was handed to
// minio at construction time ([NewDynamicTransport]), so the
// declaration+resilience transport can be swapped into it: a client whose HTTP
// transport is not reachable cannot be governed, and that is reported as a
// construction error rather than handed out bare. The pool under the
// indirection is the driver's: when it is the counted [Transport], its live
// accounting is registered with the runtime's pool observer — THE one place
// pool metrics are wired, so a driver cannot forget it; the client releases
// nothing, the observer ends every registration at shutdown (see
// [connpool.Observer]).
//
// runtime carries the container's facilities (see [outbound.Runtime]), and is
// applied HERE so a Client cannot exist half-assembled: there is no Init step,
// no later patching, and nothing the container has to remember to call. A
// hand-built client must supply a [outbound.Runtime] over a
// resilience.Manager: [outbound.Runtime.ExecutorFor] panics without one, so a
// bare client can never silently exist unprotected.
//
// Runtime.ExecutorFor resolves the executor lazily, on each Execute, so the
// call order relative to the runtime's wiring is irrelevant.
func NewClient(client *minio.Client, dyn *DynamicTransport, cfg Config, runtime *outbound.Runtime) (*Client, error) {
	if dyn == nil {
		return nil, errutil.Explain(nil, "s3: client transport is not swappable, the client cannot be governed (pass the NewDynamicTransport given to minio.Options)")
	}
	c := &Client{
		Client:       client,
		dyn:          dyn,
		serviceLabel: label.ServiceLabel("s3", cfg.Endpoint),
		retryWrites:  cfg.RetryWrites,
	}
	raw, err := newMinioClient(cfg, dyn.Base())
	if err != nil {
		return nil, errutil.Explain(err, "s3: create probe client failed for %s", cfg.Endpoint)
	}
	c.raw = raw
	if pt, ok := dyn.Base().(*Transport); ok && runtime.PoolObserver != nil {
		runtime.PoolObserver.RegisterPool(c.serviceLabel, pt.Stats)
	}
	c.exec = runtime.ExecutorFor("s3", c.serviceLabel, nil, cfg.TimeoutRetry)
	c.prop = runtime.Traffic
	c.transport = resilience.NewRoundTripper(dyn.Base(), c.exec, c.serviceLabel, c.prop,
		func(req *http.Request) chain.Operation {
			return operation(req.Context(), c.prop, req.Method, req.URL.Path, c.retryWrites)
		})
	c.dyn.Swap(c.transport)
	return c, nil
}

// Probe runs the client's health check: one ListBuckets on the retained raw
// probe client, straight to the connection pool. It does NOT run the governed
// executor — the exemption is by construction, not by layers agreeing to look
// away: a tight limiter or an open circuit cannot report a live client as dead,
// a fault exercise cannot fail the instance serving it, and probe traffic is
// absent from the family metrics rather than filtered out of them — the same
// road the redis probe takes. What the probe DOES exercise is what a business
// request physically ends on — the pool, the endpoint, the credential pair —
// which is what makes its answer evidence. The ctx's deadline is the caller's:
// the startup probe bounds it by ping-timeout, the runtime health checker by
// its own check-timeout.
func (c *Client) Probe(ctx context.Context) error {
	_, err := c.raw.ListBuckets(ctx)
	return err
}

// Close tears the client down completely: the pool's idle connections
// first, then the resilience executor. The minio client holds no server-side
// session to close. It is the gs destroy method.
func (c *Client) Close() error {
	if pt, ok := c.dyn.Base().(*Transport); ok {
		pt.CloseIdleConnections()
	}
	_ = c.exec.Close()
	return nil
}

// DynamicTransport is a thin http.RoundTripper indirection whose behavior can
// be swapped after construction. minio fixes the transport at construction
// time, so to keep the wrapped transport installable after the raw client is
// built the fixed transport is this indirection and [NewClient] swaps in the
// resilience transport (which builds each request's identity through
// [operation]). Until then requests pass straight through to the base. A
// driver that builds the raw client itself hands this to minio.Options and
// then to [NewClient].
type DynamicTransport struct {
	// base is the connection pool the resilience transport is layered over —
	// and the road the probe takes.
	base http.RoundTripper

	// cur is the active round-tripper: base until [NewClient] swaps the stack
	// in. A pointer, because the active transport is any of several concrete
	// types and the slot is read on every request without a lock.
	cur atomic.Pointer[roundTripperBox]
}

// roundTripperBox holds the interface an atomic.Pointer cannot store directly.
type roundTripperBox struct{ rt http.RoundTripper }

// NewDynamicTransport installs the indirection over base.
func NewDynamicTransport(base http.RoundTripper) *DynamicTransport {
	t := &DynamicTransport{base: base}
	t.cur.Store(&roundTripperBox{rt: base})
	return t
}

// Base returns the transport the indirection was built over — the connection
// pool a driver handed in.
func (t *DynamicTransport) Base() http.RoundTripper { return t.base }

// Swap atomically replaces the active round-tripper.
func (t *DynamicTransport) Swap(rt http.RoundTripper) {
	t.cur.Store(&roundTripperBox{rt: rt})
}

// RoundTrip delegates to the currently-active round-tripper. The probe
// bypasses this indirection by using its own client over base (see
// [Client.Probe]), so the stack above never sees it.
func (t *DynamicTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.cur.Load().rt.RoundTrip(req)
}

// operation is the semantic identity of one S3 HTTP call. The bounded operation
// word is the HTTP method; the open-set path rides in detail, while the span
// Name keeps the descriptive "METHOD /path" form — Name is a span name, not a
// label, so it is the right place for a path to survive. The family's vocabulary
// lives in [wire].
//
// Write methods (PUT/POST/DELETE/PATCH) are marked NoRetry unless the instance
// set retry-writes: a governance retry would re-send a write whose reply was
// lost, which may already have taken effect. Reads (GET/HEAD) stay retryable.
func operation(ctx context.Context, prop traffic.Propagator, method, path string, retryWrites bool) chain.Operation {
	op := chain.DBOp(ctx, prop, s3System, method, path)
	op.Request.Action = method + " " + path
	op.Observe.Log.Tag = accessTag
	if !retryWrites && isWriteMethod(method) {
		op.NoRetry = true
	}
	return op
}

// isWriteMethod reports whether an S3 HTTP method mutates state.
func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPut, http.MethodPost, http.MethodDelete, http.MethodPatch:
		return true
	}
	return false
}

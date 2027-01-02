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
// wrapper Elasticsearch clients are injected as, its construction ([NewClient])
// and teardown ([Client.Close]), the service label, and the
// dynamicTransport indirection that lets the resilience transport
// be installed after the raw client — whose transport is fixed at construction
// — has been built. The request's semantic identity is [operation], also here.

package StarterElasticsearch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// elasticsearchSystem is the value the family's db.system label carries for this
// backend — the family's shared vocabulary, not a per-file choice.
const elasticsearchSystem = "elasticsearch"

// Client is the wrapper bean Elasticsearch clients are injected as. It embeds
// the concrete *elasticsearch.Client, so its whole surface promotes unchanged —
// both the lifecycle/administrative methods (Close, Perform, Metrics, ...) and
// the API tree. There is no per-method delegation to keep in step: the request
// naming does not live on the wrapper at all, but on the client's HTTP transport
// ([operation], wired in [NewClient]), which [NewClient] swaps in. The wrapper's whole job is
// thus to own that transport stack and the
// identity it is scoped by, so it stays a holder rather than a re-declaration of
// the client API.
//
// The API tree (esapi.API) reaches apps through that same promotion. Every
// Elasticsearch operation (Index, Get, Search, Bulk, the Cat/Indices/...
// subtrees, ...) is a func-valued FIELD of that tree, not a method —
// `es.Index.WithDocumentID(...)` only works because Index is a field carrying a
// method-bearing func type. Embedding *elasticsearch.Client promotes it whole;
// there is no separate embedded *esapi.API, which would sit at a shallower depth
// and shadow the promoted tree. Its members route through the client's HTTP
// transport, so promotion exposes no path around the governance (and request
// naming) layers.
//
// The type is exported because the resilience layer lives on the client's
// HTTP transport and because the API tree is the app-facing surface; apps inject
// *Client rather than *elasticsearch.Client. [Driver.CreateClient] returns this
// type too, so a custom driver works with the same type the ecosystem sees.
type Client struct {
	// elasticsearch.Client is the raw client, embedded so its full surface
	// promotes unchanged — the lifecycle/administrative methods and the API tree
	// alike. Every promoted call still routes through the client's HTTP
	// transport, so observation and governance apply uniformly with nothing to
	// re-declare here.
	*elasticsearch.Client

	// dyn is the dynamic transport [DefaultDriver] installed as the client's
	// transport; [NewClient] swaps the resilience transport into it.
	// nil for a custom driver that built the raw client without the indirection.
	dyn *dynamicTransport

	// raw is the ungoverned probe client: a second *elasticsearch.Client over
	// the same base connection pool (never dyn), so HealthCheck bypasses the
	// governed stack by construction. For a custom driver with no dyn it is
	// the embedded client itself (already ungoverned).
	raw *elasticsearch.Client

	// exec is the resilience executor protecting requests, set by [NewClient] from
	// the runtime it is handed. The runtime is required to carry a
	// [resilience.Manager]: [outbound.Runtime.ExecutorFor] panics on a runtime
	// without one rather than leaving the round-tripper unprotected.
	exec chain.Executor
	// serviceLabel is the resilience service key ("elasticsearch:<...>") exec
	// scopes limiter/breaker state by.
	serviceLabel string
	// prop records the process traffic convention on each request's operation,
	// so a rule can match a load-test call like any other dimension.
	prop traffic.Propagator
	// transport is the COMPLETE request stack (the resilience round-tripper
	// over the base transport), swapped into dyn on construction. It is the head
	// a custom layer wraps with [Client.SetTransportWrapper].
	transport http.RoundTripper
	// pool is the instance's own connection pool (see [newPool]), under both
	// the governed stack and the probe client. Nobody else in the process
	// shares it.
	pool *http.Transport
}

// SetTransportWrapper installs wrap over the complete request stack from now
// on. wrap is handed the current head and must return a transport that
// delegates down to it — a transport that does not call the inner one would cut
// the request off before governance.
//
// Build-time only: call it after the client is assembled and before the first
// request. It re-installs the stack, so a client with no swappable transport
// (dyn == nil) simply records it for nothing.
func (c *Client) SetTransportWrapper(wrap func(http.RoundTripper) http.RoundTripper) {
	c.transport = wrap(c.transport)
	c.installTransport()
}

// NewClient builds a Client over a connected raw client, fixing its identity,
// governance and transport stack. client must be ready for use — it is normally
// the Driver's product — and transport must be the [dynamicTransport] that was
// handed to elasticsearch.Config at construction time, so the
// resilience transport can be swapped into it; a custom driver that
// installed no indirection passes anything else (typically nil).
//
// runtime carries the container's facilities (see [outbound.Runtime]), and is
// applied HERE so a Client cannot exist half-assembled: there is no Init step,
// no later patching, and nothing the container has to remember to call. A
// hand-built client must supply a runtime holding a [resilience.Manager]:
// [outbound.Runtime.ExecutorFor] is required, so a nil runtime
// is a construction error — [outbound.Runtime.ExecutorFor] panics — never a
// graceful downgrade to an unprotected client.
//
// The service label falls back across the address fields via the shared
// [label.ServiceLabel] helper, so limiter and breaker state is scoped per
// Elasticsearch cluster rather than per request. Runtime.ExecutorFor resolves
// the executor lazily, on each Execute, so the call order relative to the
// runtime's wiring is irrelevant.
//
// Addressing rides the executor: the picker is a governed [loadbalance.Chain]
// when the entry routes by service-name, a static [loadbalance.Pool] when it
// lists addresses, and nil for a Cloud ID (the library resolves its single
// endpoint itself). Every ROUND then picks its own peer and the round-tripper
// rewrites the request onto it, so a retry lands on another
// node — the same seam the other outbound clients use. Building the picker can
// fail (unknown discovery backend, unresolvable service), which is why this
// constructor reports an error.
//
// For a governed client ([NewClient] sees a [dynamicTransport]) it also builds
// a retained raw [elasticsearch.Client] from cfg over the base pool, with the
// same picker driving addressing but no executor — [HealthCheck] probes through
// it. A custom driver that installed no indirection already has an ungoverned
// client, so that client is kept as the probe road.
func NewClient(ctx context.Context, client *elasticsearch.Client, transport http.RoundTripper, cfg Config, runtime *outbound.Runtime) (*Client, error) {
	c := &Client{
		Client: client,
	}
	// Only the driver's own indirection is swappable; anything else is stored as
	// "no transport stack", so no swap is installed.
	if t, ok := transport.(*dynamicTransport); ok {
		c.dyn = t
	}
	first := ""
	if len(cfg.Addresses) > 0 {
		first = cfg.Addresses[0]
	}
	c.serviceLabel = label.ServiceLabel("elasticsearch", cfg.ServiceName, cfg.CloudID, netutil.RedactURL(first))
	picker, err := pickerFor(ctx, cfg, c.serviceLabel, runtime)
	if err != nil {
		return nil, err
	}
	// The instance's own pool carries both roads. The driver's indirection
	// already sits on the one it built; a custom driver that installed no
	// indirection gets a fresh one here.
	var base *http.Transport
	if c.dyn != nil {
		base = c.dyn.pool
	} else {
		var err error
		base, err = newPool(cfg)
		if err != nil {
			return nil, err
		}
	}
	c.pool = base
	// The probe goes straight to the pool through its own client: same
	// config/auth/TLS, picker-driven addressing, no resilience round-tripper.
	if c.dyn != nil {
		raw, err := elasticsearch.NewClient(newElasticsearchConfig(cfg, &probeTransport{base: base, picker: picker}, false))
		if err != nil {
			return nil, errutil.Explain(err, "elasticsearch: create probe client")
		}
		c.raw = raw
	} else {
		c.raw = client
	}
	c.exec = runtime.ExecutorFor("elasticsearch", c.serviceLabel, picker, cfg.TimeoutRetry)
	c.prop = runtime.Traffic
	// The round-tripper is handed only the request, so this callback is the
	// declaration seam: it builds the operation at Execute entry, which is where
	// the executor reads it. Building it inside the executor would run per
	// attempt; see [operation]. Each round's picked peer is what the attempt
	// dials.
	c.transport = resilience.NewRoundTripper(base, c.exec, c.serviceLabel, c.prop,
		func(req *http.Request) chain.Operation {
			return operation(req.Context(), c.prop, req.Method, req.URL.Path)
		})
	c.installTransport()
	return c, nil
}

// probeTransport is the raw probe's addressing seam, below the raw client's
// auth/TLS transport and above the base connection pool: it picks a peer
// directly from the addressing surface (never the governed executor) and
// rewrites the request onto it, mirroring the redis client's [Client.Probe].
type probeTransport struct {
	base   http.RoundTripper
	picker loadbalance.Picker
}

func (t *probeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.picker == nil {
		return t.base.RoundTrip(req)
	}
	peer, err := t.picker.Pick(req.Context(), balancer.PickInfo{}, nil)
	if err != nil {
		return nil, err
	}
	r := req.Clone(req.Context())
	r.URL.Host = peer.Addr
	r.Host = peer.Addr
	resp, err := t.base.RoundTrip(r)
	peer.Complete(req.Context(), err)
	return resp, err
}

// pickerFor arms the client's endpoint selection, the same seam whether the
// addresses are dynamic or static: with discovery in effect a governed chain is
// registered under the service (every round picks, a retry re-picks excluding
// the peers the call already failed against, outlier suspension applies);
// otherwise a static pool over the configured addresses carries the rounds and
// failover exclusion (a fixed set never suspends). A Cloud ID or an empty
// address list leaves selection to the library: it resolves its single
// endpoint itself and there is nothing for go-spring to choose.
func pickerFor(ctx context.Context, cfg Config, serviceLabel string, runtime *outbound.Runtime) (loadbalance.Picker, error) {
	if runtime.UsesDiscovery(cfg.ServiceName) {
		return runtime.DiscoveryChain(ctx, "elasticsearch", cfg.Discovery, cfg.ServiceName, cfg.Scheme)
	}
	if len(cfg.Addresses) == 0 {
		return nil, nil
	}
	hosts := make([]string, 0, len(cfg.Addresses))
	for _, a := range cfg.Addresses {
		u, err := url.Parse(a)
		if err != nil || u.Host == "" {
			return nil, errutil.Explain(nil, "elasticsearch: address %q has no host", netutil.RedactURL(a))
		}
		hosts = append(hosts, u.Host)
	}
	sp, err := loadbalance.NewStaticPool(serviceLabel, hosts...)
	if err != nil {
		return nil, errutil.Explain(err, "elasticsearch: fixed-address pool")
	}
	return sp, nil
}

// operation is the semantic identity of one Elasticsearch request, seen at the
// HTTP transport as its method and URL path. The bounded operation word is the
// HTTP method; the open-set path rides in detail while the full "METHOD /path"
// names the span. The family's vocabulary lives in [wire].
//
// [NewClient] passes it to [resilience.NewRoundTripper] as the operation
// resolver: a RoundTripper is handed only the request, so this derivation is
// the ctx-free way to declare the call. Every link of the chain then reads the
// operation from the Execute signature rather than from the context.
func operation(ctx context.Context, prop traffic.Propagator, method, path string) chain.Operation {
	op := chain.DBOp(ctx, prop, elasticsearchSystem, method, path)
	op.Request.Action = method + " " + path
	op.Observe.Log.Tag = accessTag
	return op
}

// installTransport (re)installs the client's transport stack onto dyn. It is a
// no-op when dyn is nil: a custom driver that did not install the indirection
// has nothing to swap.
func (c *Client) installTransport() {
	if c.dyn == nil {
		return
	}
	c.dyn.Swap(c.transport)
}

// Close releases the resilience executor and closes the underlying client.
// Discovery runs inside the backend (the loader has no resources), so nothing
// discovery-related is released here. It is the gs destroy method.
func (c *Client) Close() error {
	_ = c.exec.Close()
	c.pool.CloseIdleConnections()
	return c.Client.Close(log.RootFields())
}

// newPool builds the instance's connection pool from the shared settings
// block: net/http's default transport shape, cloned, with the pool knobs
// replaced (the mapping is on [Config.Pool]). It is never the global
// http.DefaultTransport itself: that object is one pool for the whole process,
// so the settings would apply to everybody and the other users' traffic would
// run through this client's ceiling and shutdown. The upstream transport
// clones the default per client for the same reason.
//
// The TLS surface also lives here: [Config.TLS] is mapped onto the pool's
// TLSClientConfig, and [Config.CertificateFingerprint] installs a DialTLSContext
// that pins the peer certificate's SHA-256 digest. The library's own CACert /
// CertificateFingerprint options are not used because it applies them only when
// it owns an *http.Transport, while this starter hands it the swappable
// dynamicTransport over this pool.
func newPool(cfg Config) (*http.Transport, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxConnsPerHost = cfg.Pool.MaxActive
	t.MaxIdleConnsPerHost = idlePerHost(cfg.Pool.MaxIdle)
	if t.DialContext != nil {
		inner := t.DialContext
		t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if rd, has := chain.RoundFrom(ctx); has && rd.ConnectTimeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, rd.ConnectTimeout)
				defer cancel()
			}
			return inner(ctx, network, addr)
		}
	}
	if cfg.CertificateFingerprint != "" {
		fp, err := hex.DecodeString(cfg.CertificateFingerprint)
		if err != nil || len(fp) != sha256.Size {
			return nil, errutil.Explain(nil, "elasticsearch: certificate-fingerprint must be a SHA256 hex digest")
		}
		t.DialTLSContext = fingerprintDialer(fp)
		return t, nil
	}
	tlsCfg, err := cfg.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "elasticsearch: tls")
	}
	if tlsCfg != nil {
		t.TLSClientConfig = tlsCfg
	}
	return t, nil
}

// fingerprintDialer returns a DialTLSContext that completes the TLS handshake
// and accepts the peer only when one of the certificates it presented has the
// SHA-256 digest fp. The handshake skips CA verification because the digest
// pin itself is the verification — the same contract as the library's
// CertificateFingerprint option.
func fingerprintDialer(fp []byte) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if rd, has := chain.RoundFrom(ctx); has && rd.ConnectTimeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, rd.ConnectTimeout)
			defer cancel()
		}
		d := &tls.Dialer{
			NetDialer: &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second},
			Config:    &tls.Config{InsecureSkipVerify: true},
		}
		conn, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		for _, cert := range conn.(*tls.Conn).ConnectionState().PeerCertificates {
			sum := sha256.Sum256(cert.Raw)
			if bytes.Equal(sum[:], fp) {
				return conn, nil
			}
		}
		_ = conn.Close()
		return nil, fmt.Errorf("elasticsearch: certificate fingerprint mismatch, provided: %x", fp)
	}
}

// idlePerHost maps the shared idle depth onto net/http's knob: 0 parks
// nothing, which net/http writes as -1 (no idle connection kept), as in the
// s3 starter.
func idlePerHost(maxIdle int) int {
	if maxIdle == 0 {
		return -1
	}
	return maxIdle
}

// dynamicTransport is a thin http.RoundTripper indirection whose behavior can
// be swapped after construction. elasticsearch fixes the transport at
// construction time, so to keep resilience hot-swappable the fixed transport is
// this indirection and [Client.installTransport] swaps in the
// resilience transport. Until then it passes straight through to the
// instance's pool.
//
// The slot is guarded by a RWMutex rather than an atomic.Value because the
// active round-tripper can be any of several distinct concrete types (the
// pool's *http.Transport, the resilience round-tripper), and atomic.Value
// requires every stored value to have the same concrete type.
type dynamicTransport struct {
	// pool is the instance's own connection pool, the base under whichever
	// round-tripper is active.
	pool *http.Transport
	mu   sync.RWMutex
	cur  http.RoundTripper
}

func newDynamicTransport(pool *http.Transport) *dynamicTransport {
	return &dynamicTransport{pool: pool, cur: pool}
}

// Swap atomically replaces the active round-tripper.
func (t *dynamicTransport) Swap(rt http.RoundTripper) {
	t.mu.Lock()
	t.cur = rt
	t.mu.Unlock()
}

// RoundTrip delegates to the currently-active round-tripper.
func (t *dynamicTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.RLock()
	rt := t.cur
	t.mu.RUnlock()
	return rt.RoundTrip(req)
}

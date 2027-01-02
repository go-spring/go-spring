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

// proxy.go is the proxy-mode seam of this starter: the [gocql.AddressTranslator]
// installed when [Config.Proxy] says the configured entry fronts the cluster
// rather than being a node of it.

package StarterCassandra

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gocql/gocql"
	"go-spring.org/cloud/discovery"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// proxyEntry resolves the address every discovered node is rewritten to. It is
// evaluated on every Translate call — i.e. on gocql's topology refresh — so the
// entry is live: a DNS switch or a discovery snapshot change converges without
// rebuilding the session. The two constructors below are the two sources.
type proxyEntry func(ctx context.Context) (entryAddr, error)

// entryAddr is one resolved proxy address.
type entryAddr struct {
	ip   net.IP
	port int
}

// proxyTranslator rewrites every address gocql learns through gossip
// (system.local and system.peers) to the configured proxy entry. The address
// gocql discovered is intentionally ignored: behind a proxy those are the
// cluster's internal addresses, which the application cannot reach.
//
// The ring keys hosts by host ID (gocql's ring), so N translated hosts stay N
// selectable nodes even though they share one address; selection follows the
// driver's HostSelectionPolicy (token-aware with a RoundRobin fallback by
// default). Only the physical
// address collapses; a transparent L4 proxy forwards each connection to a node
// of its choosing, which costs the selected node's data locality but never
// correctness.
//
// [proxyTranslator] implements [gocql.AddressTranslator].
type proxyTranslator struct {
	entry proxyEntry
	// timeout bounds one resolution. Translate has no context of its own, and
	// runs while gocql rebuilds host metadata, so the wait must be short and
	// never block a statement.
	timeout time.Duration
	// last is the last successful resolution. Translate cannot return an
	// error, so a failed lookup falls back to this rather than handing the
	// driver a dead address.
	last atomic.Pointer[entryAddr]
}

var _ gocql.AddressTranslator = (*proxyTranslator)(nil)

// newProxyTranslator resolves entry once at construction — a proxy that does
// not resolve is a boot error — and keeps resolving it on every Translate.
func newProxyTranslator(ctx context.Context, entry proxyEntry, timeout time.Duration) (*proxyTranslator, error) {
	a, err := entry(ctx)
	if err != nil {
		return nil, errutil.Explain(err, "cassandra: proxy entry does not resolve")
	}
	t := &proxyTranslator{entry: entry, timeout: timeout}
	t.last.Store(&a)
	return t, nil
}

// Translate implements gocql.AddressTranslator: every discovered address maps
// to the current proxy entry, with the proxy's own port rather than the node's.
func (t *proxyTranslator) Translate(net.IP, int) (net.IP, int) {
	ctx, cancel := context.WithTimeout(log.RootFields(), t.timeout)
	defer cancel()
	if a, err := t.entry(ctx); err == nil {
		t.last.Store(&a)
	}
	last := t.last.Load()
	return last.ip, last.port
}

// staticProxyEntry resolves a configured entry "host[:port]".
//
// A literal IP is a constant: no lookup, no cache, no context needed — the
// common VIP case never touches the network here. A name is resolved on a TTL
// cache ([nameEntry]) sized by Config.ProxyDNSTTL: Translate reads the cached
// address and only a stale entry triggers one lookup, so one topology refresh
// costs at most one query even for an N-node ring. ttl 0 disables the cache and
// re-resolves on every translation.
func staticProxyEntry(entry string, defaultPort int, ttl time.Duration) (proxyEntry, error) {
	host, port, err := splitProxyEntry(entry, defaultPort)
	if err != nil {
		return nil, errutil.Explain(err, "cassandra: invalid proxy entry %q", entry)
	}
	if ip := net.ParseIP(host); ip != nil {
		a := entryAddr{ip: ip, port: port}
		return func(context.Context) (entryAddr, error) { return a, nil }, nil
	}
	e := &nameEntry{host: host, port: port, ttl: ttl, lookup: lookupProxy}
	return e.resolve, nil
}

// dnsNegativeTTL is how long a failed lookup keeps serving the last good
// address. A DNS outage would otherwise make one topology refresh pay one
// lookup, up to the resolve timeout each, per discovered host.
const dnsNegativeTTL = time.Second

// nameEntry is the TTL cache behind a named static entry. It holds the lock
// across a lookup, which serializes concurrent Translate calls: gocql calls
// per host, and one refresh must not fan out into N DNS queries. A failed
// lookup is remembered for [dnsNegativeTTL], serving the last good address
// instead of retrying per host (only when caching is enabled, ttl > 0).
type nameEntry struct {
	host   string
	port   int
	ttl    time.Duration
	lookup func(ctx context.Context, host string) (net.IP, error)

	mu      sync.Mutex
	last    entryAddr
	expires time.Time
}

// resolve returns the cached address until ttl expires, then re-resolves once.
func (e *nameEntry) resolve(ctx context.Context) (entryAddr, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ttl > 0 && !e.expires.IsZero() && time.Now().Before(e.expires) {
		return e.last, nil
	}
	ip, err := e.lookup(ctx, e.host)
	if err != nil {
		// Serve the last good address for a moment instead of letting every
		// host of one refresh retry a failing lookup.
		if e.ttl > 0 && !e.expires.IsZero() {
			e.expires = time.Now().Add(dnsNegativeTTL)
		}
		return entryAddr{}, err
	}
	e.last = entryAddr{ip: ip, port: e.port}
	e.expires = time.Now().Add(e.ttl)
	return e.last, nil
}

// discoveryProxyEntry resolves the entry through the entry's discovery backend
// on every call: the snapshot is an in-memory read, and taking it here is what
// makes a runtime endpoint change reach the driver. A snapshot that no longer
// yields exactly one eligible endpoint is an error — Translate then keeps the
// last good address rather than collapsing the proxy identity.
func discoveryProxyEntry(resolve discovery.Resolver, defaultPort int) proxyEntry {
	return func(ctx context.Context) (entryAddr, error) {
		eps, err := resolve(ctx)
		if err != nil {
			return entryAddr{}, err
		}
		var entry discovery.Endpoint
		n := 0
		for _, ep := range eps {
			if !ep.Disabled {
				entry = ep
				n++
			}
		}
		if n != 1 {
			return entryAddr{}, errutil.Explain(nil, "cassandra: proxy mode needs exactly one discovered endpoint, got %d", n)
		}
		host, port, err := splitProxyEntry(entry.Addr, defaultPort)
		if err != nil {
			return entryAddr{}, err
		}
		return resolveEntryHost(ctx, host, port)
	}
}

// resolveEntryHost turns a host and port into a dialable address, resolving a
// name and preferring IPv4 so a name that answers with both families lands on
// the family most Cassandra deployments serve.
func resolveEntryHost(ctx context.Context, host string, port int) (entryAddr, error) {
	if ip := net.ParseIP(host); ip != nil {
		return entryAddr{ip: ip, port: port}, nil
	}
	ip, err := lookupProxy(ctx, host)
	if err != nil {
		return entryAddr{}, err
	}
	return entryAddr{ip: ip, port: port}, nil
}

// lookupProxy resolves host, preferring an IPv4 address so a name that answers
// with both families lands on the family most Cassandra deployments serve.
func lookupProxy(ctx context.Context, host string) (net.IP, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, errutil.Explain(nil, "no addresses returned")
	}
	for _, a := range addrs {
		if a.IP.To4() != nil {
			return a.IP, nil
		}
	}
	return addrs[0].IP, nil
}

// splitProxyEntry splits a proxy entry into host and port, defaulting to
// defaultPort (Config.Port) when the entry omits it.
func splitProxyEntry(entry string, defaultPort int) (string, int, error) {
	host, portStr, err := net.SplitHostPort(entry)
	if err != nil {
		// No port, or a bare IPv6 literal ("::1"), which SplitHostPort
		// rejects with "too many colons". gocql treats the whole contact
		// point as the host in either case, so mirror it: an address without
		// a port (a name, or a bracketed/bare IP) takes the default port.
		var addrErr *net.AddrError
		missingPort := errors.As(err, &addrErr) && strings.Contains(addrErr.Err, "missing port")
		if host = strings.Trim(entry, "[]"); host != "" && (missingPort || net.ParseIP(host) != nil) {
			return host, defaultPort, nil
		}
		return "", 0, err
	}
	if host == "" {
		return "", 0, errutil.Explain(nil, "empty host")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return "", 0, errutil.Explain(err, "invalid port %q", portStr)
	}
	if port <= 0 || port > 65535 {
		return "", 0, errutil.Explain(nil, "port out of range: %d", port)
	}
	return host, port, nil
}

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

package StarterCassandra

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/assert"
)

// TestProxyBinding pins the key and its cross-field rules through the real
// conf.Bind path: the flag binds as a plain boolean, and conf.Bind calls
// [Config.Validate].
func TestProxyBinding(t *testing.T) {
	m, err := bindInstances(map[string]string{
		"spring.cassandra.main.hosts[0]": "proxy:9042",
		"spring.cassandra.main.proxy":    "true",
	})
	assert.Error(t, err).Nil()
	assert.That(t, m["main"].Proxy).Equal(true)

	// Proxy mode rewrites every discovered address to ONE entry; two entries
	// have no single target.
	_, err = bindInstances(map[string]string{
		"spring.cassandra.main.hosts[0]": "a:9042",
		"spring.cassandra.main.hosts[1]": "b:9042",
		"spring.cassandra.main.proxy":    "true",
	})
	assert.Error(t, err).NotNil()

	// Direct mode is the omission default and never validates hosts count.
	m, err = bindInstances(map[string]string{
		"spring.cassandra.main.hosts[0]": "a:9042",
		"spring.cassandra.main.hosts[1]": "b:9042",
	})
	assert.Error(t, err).Nil()
	assert.That(t, m["main"].Proxy).Equal(false)

	// A service-name entry needs no hosts: its contact points come from
	// discovery, and the resolved count is checked at construction.
	m, err = bindInstances(map[string]string{
		"spring.cassandra.main.service-name": "cassandra",
		"spring.cassandra.main.discovery":    "static",
		"spring.cassandra.main.proxy":        "true",
	})
	assert.Error(t, err).Nil()
	assert.That(t, m["main"].ServiceName).Equal("cassandra")
	assert.That(t, m["main"].Proxy).Equal(true)

	// At least one address source is required.
	_, err = bindInstances(map[string]string{
		"spring.cassandra.main.keyspace": "ks",
	})
	assert.Error(t, err).NotNil()

	// The resolution knobs bind; 0 TTL (no cache) and a positive timeout are
	// legal, a zero timeout is not.
	m, err = bindInstances(map[string]string{
		"spring.cassandra.main.hosts[0]":              "proxy:9042",
		"spring.cassandra.main.proxy-dns-ttl":         "0s",
		"spring.cassandra.main.proxy-resolve-timeout": "2s",
	})
	assert.Error(t, err).Nil()
	assert.That(t, m["main"].ProxyDNSTTL).Equal(time.Duration(0))
	assert.That(t, m["main"].ProxyResolveTimeout).Equal(2 * time.Second)

	_, err = bindInstances(map[string]string{
		"spring.cassandra.main.hosts[0]":              "proxy:9042",
		"spring.cassandra.main.proxy-resolve-timeout": "0s",
	})
	assert.Error(t, err).NotNil()
}

// TestSplitProxyEntry covers the entry grammar: port defaults the way gocql
// defaults a contact point's, and malformed entries fail at construction.
func TestSplitProxyEntry(t *testing.T) {
	host, port, err := splitProxyEntry("127.0.0.1:9043", 9042)
	assert.Error(t, err).Nil()
	assert.That(t, host).Equal("127.0.0.1")
	assert.That(t, port).Equal(9043)

	host, port, err = splitProxyEntry("proxy.internal", 9999)
	assert.Error(t, err).Nil()
	assert.That(t, host).Equal("proxy.internal")
	assert.That(t, port).Equal(9999) // the omitted port follows Config.Port, not a constant

	host, port, err = splitProxyEntry("[::1]:9043", 9042)
	assert.Error(t, err).Nil()
	assert.That(t, host).Equal("::1")
	assert.That(t, port).Equal(9043)

	// A bare IPv6 literal has no port and makes SplitHostPort fail with "too
	// many colons"; gocql accepts it as a contact point, so proxy mode must too.
	host, port, err = splitProxyEntry("::1", 9042)
	assert.Error(t, err).Nil()
	assert.That(t, host).Equal("::1")
	assert.That(t, port).Equal(9042)

	_, _, err = splitProxyEntry("proxy.internal:notaport", 9042)
	assert.Error(t, err).NotNil()

	_, _, err = splitProxyEntry("proxy.internal:70000", 9042)
	assert.Error(t, err).NotNil()

	_, _, err = splitProxyEntry(":9042", 9042)
	assert.Error(t, err).NotNil()
}

// TestProxyTranslatorRewrite pins the translation contract: whatever address
// gocql discovered is replaced by the proxy's resolved address and the proxy's
// port, never the node's.
func TestProxyTranslatorRewrite(t *testing.T) {
	entry, err := staticProxyEntry("localhost:9043", 9042, 30*time.Second)
	assert.Error(t, err).Nil()
	tr, err := newProxyTranslator(context.Background(), entry, time.Second)
	assert.Error(t, err).Nil()

	ip, port := tr.Translate(net.ParseIP("10.1.2.3"), 9042)
	assert.That(t, ip.Equal(net.ParseIP("127.0.0.1"))).Equal(true)
	assert.That(t, port).Equal(9043)

	// A different discovered node collapses onto the same entry.
	ip, port = tr.Translate(net.ParseIP("10.1.2.4"), 9042)
	assert.That(t, ip.Equal(net.ParseIP("127.0.0.1"))).Equal(true)
	assert.That(t, port).Equal(9043)
}

// TestNewProxyTranslatorRejectsUnresolvable pins the fail-fast boundary: a
// proxy entry that cannot resolve is a construction error, not a runtime
// surprise on the first statement.
func TestNewProxyTranslatorRejectsUnresolvable(t *testing.T) {
	entry, err := staticProxyEntry("does-not-exist.invalid:9042", 9042, 30*time.Second)
	assert.Error(t, err).Nil()
	_, err = newProxyTranslator(context.Background(), entry, time.Second)
	assert.Error(t, err).NotNil()
}

// TestStaticProxyEntryLiteralIPNeedsNoLookup pins the VIP fast path: a literal
// IP is a constant, so even an already-cancelled context resolves it — there
// is no lookup on this path at all.
func TestStaticProxyEntryLiteralIPNeedsNoLookup(t *testing.T) {
	entry, err := staticProxyEntry("10.9.0.1:9043", 9042, 30*time.Second)
	assert.Error(t, err).Nil()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a, err := entry(ctx)
	assert.Error(t, err).Nil()
	assert.That(t, a.ip.Equal(net.ParseIP("10.9.0.1"))).Equal(true)
	assert.That(t, a.port).Equal(9043)
}

// TestNameEntryCachesLookup pins the TTL cache: gocql calls Translate once per
// discovered host per refresh, so repeated calls within the TTL must not fan
// out into repeated DNS queries. Only a stale entry re-resolves.
func TestNameEntryCachesLookup(t *testing.T) {
	calls := 0
	e := &nameEntry{
		host: "proxy.internal",
		port: 9042,
		ttl:  time.Minute,
		lookup: func(context.Context, string) (net.IP, error) {
			calls++
			return net.ParseIP("10.9.0.1"), nil
		},
	}

	for i := 0; i < 5; i++ {
		a, err := e.resolve(context.Background())
		assert.Error(t, err).Nil()
		assert.That(t, a.ip.Equal(net.ParseIP("10.9.0.1"))).Equal(true)
	}
	assert.That(t, calls).Equal(1)

	// Expire the entry: the next call re-resolves exactly once more.
	e.expires = time.Now().Add(-time.Second)
	_, err := e.resolve(context.Background())
	assert.Error(t, err).Nil()
	assert.That(t, calls).Equal(2)
}

// TestNameEntryZeroTTLDisablesCache pins the 0 escape hatch: Config.ProxyDNSTTL
// 0 means every translation re-resolves, for deployments that want DNS changes
// to take effect as fast as a refresh allows.
func TestNameEntryZeroTTLDisablesCache(t *testing.T) {
	calls := 0
	e := &nameEntry{
		host: "proxy.internal",
		port: 9042,
		ttl:  0,
		lookup: func(context.Context, string) (net.IP, error) {
			calls++
			return net.ParseIP("10.9.0.1"), nil
		},
	}
	for i := 0; i < 3; i++ {
		_, err := e.resolve(context.Background())
		assert.Error(t, err).Nil()
	}
	assert.That(t, calls).Equal(3)
}

// TestPortBinding pins the port default: it is a configuration value (handed
// to gocql and used for entries without an explicit port), not a constant, and
// it is range-checked at bind time.
func TestPortBinding(t *testing.T) {
	m, err := bindInstances(map[string]string{
		"spring.cassandra.main.hosts[0]": "proxy",
		"spring.cassandra.main.port":     "19042",
	})
	assert.Error(t, err).Nil()
	assert.That(t, m["main"].Port).Equal(19042)

	_, err = bindInstances(map[string]string{
		"spring.cassandra.main.hosts[0]": "proxy",
		"spring.cassandra.main.port":     "70000",
	})
	assert.Error(t, err).NotNil()
}

// TestNameEntryNegativeCache pins the outage behavior: a failed lookup keeps
// serving the last good address for a moment instead of letting every host of
// one topology refresh retry (and block on) the failing lookup.
func TestNameEntryNegativeCache(t *testing.T) {
	calls := 0
	fail := false
	e := &nameEntry{
		host: "proxy.internal",
		port: 9042,
		ttl:  time.Minute,
		lookup: func(context.Context, string) (net.IP, error) {
			calls++
			if fail {
				return nil, errors.New("dns down")
			}
			return net.ParseIP("10.9.0.1"), nil
		},
	}

	_, err := e.resolve(context.Background())
	assert.Error(t, err).Nil()

	// Expire the positive entry, then make the lookup fail: the refresh fails
	// and opens the negative window.
	e.expires = time.Now().Add(-time.Second)
	fail = true
	_, err = e.resolve(context.Background())
	assert.Error(t, err).NotNil()

	// Within the negative window the last good address is served without a
	// lookup; only one host paid the failing query.
	a, err := e.resolve(context.Background())
	assert.Error(t, err).Nil()
	assert.That(t, a.ip.Equal(net.ParseIP("10.9.0.1"))).Equal(true)
	assert.That(t, calls).Equal(2)
}

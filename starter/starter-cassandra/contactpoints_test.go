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
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/stdlib/testing/assert"
)

// fakeDiscovery is a static discovery backend: the snapshot it returns is the
// one the test wrote, so the assertions pin contactPoints' own filtering rather
// than a backend's.
type fakeDiscovery struct{ eps []discovery.Endpoint }

func (f fakeDiscovery) Resolve(context.Context, string) ([]discovery.Endpoint, error) {
	return f.eps, nil
}

// discoveryRuntime builds the smallest runtime contactPoints reads: the
// directory it resolves through. UsesDiscovery needs nothing else.
func discoveryRuntime(t *testing.T, eps ...discovery.Endpoint) *outbound.Runtime {
	t.Helper()
	mgr := discovery.NewManager(map[string]discovery.Discovery{
		"static": fakeDiscovery{eps: eps},
	})
	return &outbound.Runtime{Directory: mgr}
}

// TestContactPointsStatic pins the direct arm: without a service-name the
// configured Hosts are the contact points, verbatim.
func TestContactPointsStatic(t *testing.T) {
	hosts, _, err := contactPoints(context.Background(), Config{
		Hosts: []string{"10.0.0.1:9042", "10.0.0.2:9042"},
	}, discoveryRuntime(t))
	assert.Error(t, err).Nil()
	assert.That(t, hosts).Equal([]string{"10.0.0.1:9042", "10.0.0.2:9042"})
}

// TestContactPointsDiscovery pins the discovery arm: the service-name resolves
// through the cited backend, disabled endpoints are dropped, and Hosts (a
// leftover of a shared config) never reaches the session.
func TestContactPointsDiscovery(t *testing.T) {
	rt := discoveryRuntime(t,
		discovery.Endpoint{Addr: "10.1.0.1:9042", Healthy: true},
		discovery.Endpoint{Addr: "10.1.0.2:9042", Disabled: true},
		discovery.Endpoint{Addr: "10.1.0.3:9042"},
	)
	hosts, _, err := contactPoints(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "cassandra", Discovery: "static"},
		Hosts:      []string{"leftover:9042"},
	}, rt)
	assert.Error(t, err).Nil()
	assert.That(t, hosts).Equal([]string{"10.1.0.1:9042", "10.1.0.3:9042"})
}

// TestContactPointsDiscoveryFails pins the construction-time errors: an entry
// routing by service-name must cite a backend that exists, and the service must
// resolve to at least one endpoint that may receive traffic.
func TestContactPointsDiscoveryFails(t *testing.T) {
	rt := discoveryRuntime(t)

	_, _, err := contactPoints(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "cassandra"},
	}, rt)
	assert.Error(t, err).NotNil()

	_, _, err = contactPoints(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "cassandra", Discovery: "missing"},
	}, rt)
	assert.Error(t, err).NotNil()

	// The backend resolves, but every endpoint is disabled.
	rt = discoveryRuntime(t, discovery.Endpoint{Addr: "10.1.0.1:9042", Disabled: true})
	_, _, err = contactPoints(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "cassandra", Discovery: "static"},
	}, rt)
	assert.Error(t, err).NotNil()
	// The failure names the service, not a hosts-list fix: discovery owns the
	// addresses here.
	assert.That(t, strings.Contains(err.Error(), "resolved no eligible endpoint")).True()
}

// TestContactPointsProxy pins the proxy invariant on the RESOLVED set: the
// translator rewrites every discovered node to one entry, so discovery must
// yield exactly one (a VIP/DNS name fronting several proxies).
func TestContactPointsProxy(t *testing.T) {
	single := discoveryRuntime(t, discovery.Endpoint{Addr: "proxy:9042"})
	hosts, _, err := contactPoints(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "cassandra", Discovery: "static"},
		Proxy:      true,
	}, single)
	assert.Error(t, err).Nil()
	assert.That(t, hosts).Equal([]string{"proxy:9042"})

	several := discoveryRuntime(t,
		discovery.Endpoint{Addr: "proxy-1:9042"},
		discovery.Endpoint{Addr: "proxy-2:9042"},
	)
	_, _, err = contactPoints(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "cassandra", Discovery: "static"},
		Proxy:      true,
	}, several)
	assert.Error(t, err).NotNil()
}

// TestDiscoveryProxyEntryFollowsSnapshot pins the live seam: the translator
// re-reads the discovery snapshot on every Translate, so an endpoint change
// reaches the driver through gocql's topology refresh without a session rebuild.
// A snapshot that stops yielding exactly one endpoint keeps the last good
// address instead of collapsing the proxy identity.
func TestDiscoveryProxyEntryFollowsSnapshot(t *testing.T) {
	var current atomic.Value
	current.Store([]discovery.Endpoint{{Addr: "10.1.0.1:9042"}})
	resolve := func(context.Context) ([]discovery.Endpoint, error) {
		return current.Load().([]discovery.Endpoint), nil
	}
	tr, err := newProxyTranslator(context.Background(), discoveryProxyEntry(resolve, 9042), time.Second)
	assert.Error(t, err).Nil()

	ip, port := tr.Translate(net.ParseIP("10.0.0.1"), 9042)
	assert.That(t, ip.Equal(net.ParseIP("10.1.0.1"))).Equal(true)
	assert.That(t, port).Equal(9042)

	// The snapshot moves: the next Translate follows it.
	current.Store([]discovery.Endpoint{{Addr: "10.1.0.9:9043"}})
	ip, port = tr.Translate(net.ParseIP("10.0.0.1"), 9042)
	assert.That(t, ip.Equal(net.ParseIP("10.1.0.9"))).Equal(true)
	assert.That(t, port).Equal(9043)

	// A bad snapshot (two entries) is not a new destination: keep last good.
	current.Store([]discovery.Endpoint{{Addr: "a:9042"}, {Addr: "b:9042"}})
	ip, port = tr.Translate(net.ParseIP("10.0.0.1"), 9042)
	assert.That(t, ip.Equal(net.ParseIP("10.1.0.9"))).Equal(true)
	assert.That(t, port).Equal(9043)
}

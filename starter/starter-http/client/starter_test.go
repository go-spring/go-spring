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

package StarterHTTPClient

import (
	"context"
	"testing"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewRoute_ResolvesDiscoveryLabel pins the entry's ${discovery} label -> the
// directory the center carries: a cited label that names no backend fails loud
// (naming the label and what IS registered), and a known one assembles.
func TestNewRoute_ResolvesDiscoveryLabel(t *testing.T) {
	disc := discovery.NewManager(map[string]discovery.Discovery{
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1}),
	})
	lb := newLbManager()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	center := &outbound.Runtime{
		Resilience:  res,
		LoadBalance: lb,
		ClientFault: clientfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		Directory:   disc,
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), center.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}

	_, err = newRoute(context.Background(), "x", Config{ServiceName: "user-svc", Discovery: "nope"}, DefaultDriver{}, center, nil)
	assert.Error(t, err).Matches("no such backend")
	assert.String(t, err.Error()).Contains("default") // the registered labels are reported

	rt, err := newRoute(context.Background(), "x", Config{ServiceName: "user-svc", Discovery: "default"}, DefaultDriver{}, center, nil)
	assert.That(t, err).Nil()
	assert.That(t, rt).NotNil()
	_ = rt.Close()
}

// The governance service label follows the routing identity: http:<service-name>
// whenever service-name is set (it is what routes the entry), http:<addr> only
// for an addr-only entry — so client.resilience.services scoped to the label
// keep matching the entry whichever arm serves it.
func TestServiceLabelFollowsRoutingIdentity(t *testing.T) {
	assert.That(t, Config{ServiceName: "user-svc", Discovery: "nacos"}.toTransportConfig(nil).Service).
		Equal("http:user-svc")
	assert.That(t, Config{Addr: "10.0.0.1:8080", ServiceName: "user-svc"}.toTransportConfig(nil).Service).
		Equal("http:user-svc")
	// Only an entry with no service-name at all falls back to its address.
	assert.That(t, Config{Addr: "10.0.0.1:8080"}.toTransportConfig(nil).Service).
		Equal("http:10.0.0.1:8080")
}

func TestValidateAddressingModes(t *testing.T) {
	assert.Error(t, Config{}.Validate()).NotNil()
	// Which one routes — and therefore whether discovery is required — is
	// decided at the addressing arm (mesh-aware), not by this pure check.
	assert.Error(t, Config{ServiceName: "svc"}.Validate()).Nil()
	assert.Error(t, Config{Addr: "10.0.0.1:8080"}.Validate()).Nil()
	assert.Error(t, Config{Addr: "10.0.0.1:8080", ServiceName: "svc"}.Validate()).Nil()
	assert.Error(t, Config{ServiceName: "svc", Discovery: "nacos"}.Validate()).Nil()
}

// The rule is enforced by the binder, not by a hand call: an entry with neither
// addr nor service-name does not bind, so it is stopped before any bean is
// built.
func TestValidateRunsAtBind(t *testing.T) {
	bind := func(data map[string]string) error {
		return conf.BindEach(flatten.WithoutMapKeys(flatten.NewProperties(data), "spring.http-client", []string{"default-driver"}), "${spring.http-client}",
			func(name string, c Config) error { return nil })
	}
	assert.Error(t, bind(map[string]string{"spring.http-client.main.oauth2": "idp"})).NotNil()
	assert.Error(t, bind(map[string]string{"spring.http-client.main.addr": "http://localhost"})).Nil()
}

// With addr and service-name both bound, service-name routes: it is handed to
// NewTransport as the discovery target and addr rides along unused — the
// family-wide precedence (discovery.Addressing). NewTransport picks the arm
// through outbound.Runtime.UsesDiscovery, so mesh mode still ends up dialing
// addr.
func TestBothSetHandsServiceNameToTransport(t *testing.T) {
	cfg := Config{Addr: "10.0.0.1:8080", ServiceName: "svc"}.toTransportConfig(nil)
	assert.That(t, cfg.Addr).Equal("10.0.0.1:8080")
	assert.That(t, cfg.ServiceName).Equal("svc")
	assert.That(t, cfg.Service).Equal("http:svc")
}

// The dispatch key follows the routing identity too: service-name when set —
// the Target a generated client declares for a discovered entry — else addr.
func TestRouteKeyPrefersServiceName(t *testing.T) {
	assert.That(t, routeKey(Config{Addr: "10.0.0.1:8080", ServiceName: "svc"})).Equal("svc")
	assert.That(t, routeKey(Config{Addr: "10.0.0.1:8080"})).Equal("10.0.0.1:8080")
}

// The bound tls.* block is handed to NewTransport verbatim; the TLS surface
// itself is built there (covered by transport_test.go).
func TestTLSConfigPassthrough(t *testing.T) {
	c := Config{Addr: "10.0.0.1:8080", TLS: security.TLSConfig{Enabled: true, ServerName: "svc.internal"}}
	cfg := c.toTransportConfig(nil)
	assert.That(t, cfg.TLS.ServerName).Equal("svc.internal")
}

// newLbManager builds a manager over the built-in strategies alone — the
// load-balancing authority the container would build with no factory bean
// contributed. The constructor cannot fail for that input.
func newLbManager() *loadbalance.Manager {
	obs, err := loadbalance.NewOTelObserver()
	if err != nil {
		panic(err) // the built-in factory cannot fail to register its instruments
	}
	return loadbalance.NewManager(loadbalance.NewFactory([]loadbalance.Provider{loadbalance.NewBuiltinProvider()}), obs, loadbalance.ManagerConfig{})
}

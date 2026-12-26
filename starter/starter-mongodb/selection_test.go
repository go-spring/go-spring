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

package StarterMongoDB

import (
	"context"
	"testing"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/stdlib/testing/assert"
)

// pickChain builds the construction-seam output under test: service-name routing
// against a static backend holding one live instance. Scheme is left unset, so
// the lookup is not narrowed by transport and the plain endpoint below matches.
func pickChain(t *testing.T, mgr *loadbalance.Manager) (*loadbalance.Chain, Config) {
	t.Helper()
	c := Config{Addressing: discovery.Addressing{ServiceName: "orders", Discovery: "orders"}}
	backend := discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "127.0.0.1:27017", Healthy: true, Weight: 1})
	chain, err := newPickChain(context.Background(), c, mustRuntime(t, mgr, map[string]discovery.Discovery{"orders": backend}))
	assert.Error(t, err).Nil()
	if chain == nil {
		t.Fatal("service-name set with a backend bean should build a discovery chain")
	}
	return chain, c
}

// TestNewPickChainRebuildsFromScratch covers this starter's half of endpoint
// selection: the chain is registered under the service's governance label as it
// is built, the base generation serves before any rule arrives, and a rule that
// moves the label's selection REBUILDS the chain — a new pool, not the old one
// retuned.
func TestNewPickChainRebuildsFromScratch(t *testing.T) {
	mgr := mustLbManager(t)
	chain, c := pickChain(t, mgr)

	// The base generation: round-robin, suspension disabled, live instance picked.
	assert.That(t, chain.Selection()).Equal(loadbalance.Selection{Balancer: balancer.RoundRobin})
	pick, err := chain.Pick(context.Background(), balancer.PickInfo{}, nil)
	assert.Error(t, err).Nil()
	assert.That(t, pick.Endpoint.Addr).Equal("127.0.0.1:27017")

	// A push that targets THIS service's governance label moves the chain...
	moved := loadbalance.Selection{Balancer: balancer.LeastConn, RequestFailures: 3, SuspendDuration: time.Minute}
	mgr.Apply(context.Background(), loadbalance.Settings{Rules: []loadbalance.Rule{
		{Service: serviceLabel(c), Selection: moved},
	}})

	assert.That(t, chain.Selection().Balancer).Equal(balancer.LeastConn)
	assert.Number(t, chain.Selection().RequestFailures).Equal(3)

	// ...while a push for another label leaves it alone, even though the document
	// as a whole changed.
	mgr.Apply(context.Background(), loadbalance.Settings{Rules: []loadbalance.Rule{
		{Service: serviceLabel(c), Selection: moved},
		{Service: "mongodb:other", Selection: loadbalance.Selection{Balancer: balancer.Weighted}},
	}})
	assert.That(t, chain.Selection().Balancer).Equal(balancer.LeastConn)
}

// TestNewPickChainUnarmedManagerIsPassThrough pins the "governance off" case: an
// unarmed manager (no rules in the process) leaves the chain on its base
// configuration, and it still serves.
func TestNewPickChainUnarmedManagerIsPassThrough(t *testing.T) {
	chain, _ := pickChain(t, mustLbManager(t))

	assert.That(t, chain.Selection()).Equal(loadbalance.Selection{Balancer: balancer.RoundRobin})

	pick, err := chain.Pick(context.Background(), balancer.PickInfo{}, nil)
	assert.Error(t, err).Nil()
	assert.That(t, pick.Endpoint.Addr).Equal("127.0.0.1:27017")
}

// TestNewPickChainMissingBackendFails pins the loud failure: a service-name with
// no discovery backend cited by the ${discovery} label is a construction error,
// not a silently direct dial.
func TestNewPickChainMissingBackendFails(t *testing.T) {
	c := Config{Addressing: discovery.Addressing{ServiceName: "orders"}}
	_, err := newPickChain(context.Background(), c, mustRuntime(t, mustLbManager(t), nil))
	assert.Error(t, err).NotNil()
}

// mustRuntime builds the outbound runtime the construction seam reads: the
// load-balancing authority and a directory holding backends under their names.
func mustRuntime(t *testing.T, mgr *loadbalance.Manager, backends map[string]discovery.Discovery) *outbound.Runtime {
	t.Helper()
	return &outbound.Runtime{LoadBalance: mgr, Directory: discovery.NewManager(backends)}
}

// mustLbManager builds the load-balancing authority the test's runtime needs.
func mustLbManager(t *testing.T) *loadbalance.Manager {
	t.Helper()
	obs, err := loadbalance.NewOTelObserver()
	if err != nil {
		t.Fatal(err)
	}
	return loadbalance.NewManager(loadbalance.NewFactory([]loadbalance.Provider{loadbalance.NewBuiltinProvider()}), obs, loadbalance.ManagerConfig{})
}

func TestServiceLabelRedactsURI(t *testing.T) {
	c := Config{URI: "mongodb://u:secret@127.0.0.1:27017/db"}
	assert.String(t, serviceLabel(c)).Equal("mongodb:mongodb://u:xxxxx@127.0.0.1:27017/db")
}

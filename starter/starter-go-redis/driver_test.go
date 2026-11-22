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

package StarterGoRedis

import (
	"context"
	"testing"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound/admission"

	"github.com/redis/go-redis/v9"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	admissionplane "go-spring.org/cloud/governance/controlplane/admission"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	balancer "go-spring.org/cloud/loadbalance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// testCenter builds a runtime over res and lb with an unarmed fault
// injector and an empty document: everything a driver reads, with no wiring.
func testCenter(t *testing.T, resClient *resilience.Manager, lb *loadbalance.Manager) *governance.Runtime {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	adm, err := admission.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	poolObs, err := connpool.NewOTelObserver()
	if err != nil {
		t.Fatal(err)
	}
	ctr := &governance.Runtime{
		Resilience:   resClient,
		PoolObserver: poolObs,
		LoadBalance:  lb,
		Admission:    adm,
		ClientFault:  clientfault.NewManager(),
		ServerFault:  serverfault.NewManager(),
		Directory:    discovery.NewManager(nil),
		Traffic:      traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), ctr.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	if _, err := admissionplane.NewCenter(context.Background(), ctr.Admission, source.NewPushSource(admission.Settings{})); err != nil {
		t.Fatal(err)
	}
	return ctr
}

// poolDriver is a stand-in for a company Driver whose topology needs an
// endpoint-selection chain: it builds one over its endpoint source, hands it to
// NewClient along with the governance bundle, and returns the family client — exactly
// as the Driver contract asks. This test exists to pin that a chain built by a
// driver is governed from construction (it registers itself, see
// [loadbalance.Manager.Chain]) and that CreateClient needs no binding step.
type poolDriver struct {
	endpoints []discovery.Endpoint
	// returned records the chain the driver handed over, so the test can assert
	// governance landed on THAT chain rather than on some other.
	returned *loadbalance.Chain
}

func (d *poolDriver) CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*gredis.Client, error) {
	src := func(context.Context) ([]discovery.Endpoint, error) { return d.endpoints, nil }
	chain, cerr := runtime.LoadBalance.Chain(ctx, src, serviceLabel(c))
	if cerr != nil {
		return nil, cerr
	}
	d.returned = chain
	// A real *redis.Client is not needed: this driver builds no dialer.
	raw := redis.NewClient(&redis.Options{Addr: "127.0.0.1:0"})
	label := serviceLabel(c)
	return gredis.NewClient(runtime, gredis.ClientConfig{
		System:  "redis",
		Service: label,
		Picker:  d.returned,
	}, &terminal{raw: raw}), nil
}

// TestDriverChainIsGovernedFromConstruction pins the split the Driver interface
// encodes: the driver builds the chain over its own endpoint source and hands it
// over — that build IS the governance registration, so one rule reaches the
// chain the driver returned without CreateClient doing anything. A driver that
// builds a chain must get governance for free, and one that builds none must not
// be forced to care.
func TestDriverChainIsGovernedFromConstruction(t *testing.T) {
	drv := &poolDriver{endpoints: []discovery.Endpoint{
		{Addr: "10.0.0.1:6379", Healthy: true},
		{Addr: "10.0.0.2:6379", Healthy: true},
	}}

	// The manager is applied to the bundle the driver receives; a chain built
	// against an unarmed manager is rebuilt when the manager goes live — standing
	// in for a center that pushes later.
	mgr := mustLbManager(t)
	cfg := Config{Addr: "10.0.0.1:6379"}
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	resMgr, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	w, err := drv.CreateClient(context.Background(), cfg,
		testCenter(t, resMgr, mgr))
	assert.Error(t, err).Nil()

	// The rule gives this service a strategy the chain was not built with, and
	// targets the very label the driver registered under.
	mgr.Apply(context.Background(), loadbalance.Settings{Rules: []loadbalance.Rule{{
		Service: serviceLabel(cfg),
		Selection: loadbalance.Selection{
			Balancer:               balancer.ConsistentHash,
			ConsistentHashReplicas: 100,
			RequestFailures:        3,
			SuspendDuration:        time.Second,
		},
	}}})

	// The rule landed on the chain the driver returned, as a rebuild — a fresh
	// generation, not the base one retuned.
	assert.That(t, drv.returned).NotNil()
	assert.That(t, drv.returned.Selection().Balancer).Equal(balancer.ConsistentHash)
	assert.Number(t, drv.returned.Selection().RequestFailures).Equal(3)
	// Destroy still releases the client.
	assert.Error(t, w.Close()).Nil()
}

// TestDriverChainNilIsFine pins the other half: a driver whose topology needs
// no pick chain yields a static pool and CreateClient builds the client anyway — no nil
// dereference, no forced governance awareness.
func TestDriverChainNilIsFine(t *testing.T) {
	lb := mustLbManager(t)
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	resMgr, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	w, err := DefaultDriver{}.CreateClient(context.Background(),
		Config{Addr: "10.0.0.1:6379"}, testCenter(t, resMgr, lb))
	assert.Error(t, err).Nil()
	assert.That(t, w != nil).True()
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

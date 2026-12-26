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

package StarterGormPostgreSQL

import (
	"context"
	"testing"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/testing/assert"
)

// testCenter is the runtime Open requires to assemble a DB: a
// resilience manager with no rules — enough for the pool-sizing lookup, with no
// governance document to serve.
func testCenter(t *testing.T) *outbound.Runtime {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	ctr := &outbound.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		ClientFault: clientfault.NewManager(),
		Directory:   discovery.NewManager(nil),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), ctr.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	return ctr
}

// TestBuildPlainDSN is the regression test for the plain-DSN (non-discovery)
// open path. Previously newClient only opened the gorm.DB inside the discovery
// branch, leaving db nil in plain-DSN mode and panicking when applying the pool
// to a nil receiver. With the fix the plain-DSN branch builds its own dialector,
// so building the dialector must succeed without panic; with the default
// ping=false the open stays lazy and an explicit Ping surfaces the error.
func TestBuildPlainDSN(t *testing.T) {
	c := Config{
		// Port 1 on loopback is closed, so the explicit Ping below fails.
		Host:     "127.0.0.1",
		Port:     "1",
		User:     "nobody",
		Password: "nope",
		DB:       "nodb",
		SSLMode:  "disable",
	}
	c.PingTimeout = 500 * time.Millisecond

	spec, err := build(context.Background(), c, nil)
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	if spec.Dialector == nil {
		t.Fatal("expected a non-nil dialector in plain-DSN mode")
	}

	// With ping=false the open does not connect, so it returns a complete
	// client; an explicit Ping hits the unreachable postgres.
	client, err := gormcore.Open(spec, testCenter(t))
	assert.Error(t, err).Nil("open without ping")
	if client == nil {
		t.Fatal("expected a client when ping is off")
	}
	defer func() { _ = client.Destroy() }()
	if err := gormcore.Ping(context.Background(), client.DB); err == nil {
		t.Fatal("expected a connection error when pinging unreachable postgres")
	}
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

// TestBuildDiscoverySpec pins the discovery wiring: the client is seeded with a
// live endpoint and armed with a per-endpoint opener, so gormcore can route each
// governed round to the peer that round picked.
func TestBuildDiscoverySpec(t *testing.T) {
	ctr := testCenter(t)
	ctr.Directory = discovery.NewManager(map[string]discovery.Discovery{
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "10.0.0.7:5432", Healthy: true}),
	})
	c := Config{User: "u", Password: "p", DB: "test"}
	c.ServiceName = "pg-cluster"
	c.Discovery = "default"

	spec, err := build(context.Background(), c, ctr)
	assert.Error(t, err).Nil("discovery build")
	assert.That(t, spec.SeedAddr).Equal("10.0.0.7:5432")
	assert.That(t, spec.OpenEndpoint != nil).Equal(true)
	assert.That(t, spec.Picker != nil).Equal(true)
	assert.That(t, spec.Resolver != nil).Equal(true)

	db, err := spec.OpenEndpoint("10.0.0.8:5432")
	assert.Error(t, err).Nil("open endpoint")
	assert.That(t, db != nil).Equal(true)
	_ = db.Close()
}

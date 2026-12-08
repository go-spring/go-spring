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

package StarterGormClickHouse

import (
	"context"
	"strings"
	"testing"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	admissionplane "go-spring.org/cloud/governance/controlplane/admission"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/testing/assert"
)

// testCenter is the runtime Open requires to assemble a DB: a
// resilience manager with no rules — enough for the pool-sizing lookup, with no
// governance document to serve.
func testCenter(t *testing.T) *governance.Runtime {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	fact2, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	adm, err := admission.NewManager(fact2)
	if err != nil {
		t.Fatal(err)
	}
	ctr := &governance.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		Admission:   adm,
		ClientFault: clientfault.NewManager(),
		ServerFault: serverfault.NewManager(),
		Directory:   discovery.NewManager(nil),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), ctr.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	if _, err := admissionplane.NewCenter(context.Background(), ctr.Admission, source.NewPushSource(admission.Settings{})); err != nil {
		t.Fatal(err)
	}
	return ctr
}

// No ClickHouse server is reachable from unit tests, so these tests pin the
// driver assembly: the URL-style DSN, the build validation and TLS path, the
// native-driver branch (TLS enabled forces clickhouse.New over the plain DSN),
// fail-fast open against a closed port, and the conditional bean registration.

func TestDSN(t *testing.T) {
	c := Config{User: "default", Password: "", Addr: "127.0.0.1:9000", DB: "default"}
	if got, want := c.DSN(), "clickhouse://default:@127.0.0.1:9000/default"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	c.DialTimeout = 2 * time.Second
	c.ReadTimeout = 30 * time.Second
	got := c.DSN()
	if !strings.Contains(got, "dial_timeout=2s") || !strings.Contains(got, "read_timeout=30s") {
		t.Fatalf("dsn %q must carry the timeouts", got)
	}
}

func TestBuild(t *testing.T) {
	// Neither addr nor service-name: rejected up front.
	if _, err := build(context.Background(), Config{}, nil); err == nil {
		t.Fatal("build must require addr or service-name")
	}

	c := Config{Addr: "127.0.0.1:9000", User: "default", DB: "default"}
	c.PingTimeout = 500 * time.Millisecond

	// Plain path: DSN dialector, pool settings flow through.
	spec, err := build(context.Background(), c, nil)
	assert.Error(t, err).Nil("build")
	if spec.Dialector == nil || spec.Dialector.Name() != "clickhouse" {
		t.Fatalf("plain build must return a clickhouse dialector: %v", spec.Dialector)
	}
	if spec.Pool.PingTimeout != 500*time.Millisecond {
		t.Fatalf("pool settings must flow from Config to Spec: %+v", spec.Pool)
	}

	// TLS path: a broken CA must fail the build before any dial.
	c.TLS.Enabled = true
	c.TLS.CAFile = "/nonexistent/ca.pem"
	if _, err := build(context.Background(), c, nil); err == nil {
		t.Fatal("build must fail on an unreadable CA file")
	}
	c.TLS.CAFile = ""

	// Closed port: the open must fail fast, returning a nil client.
	spec, err = build(context.Background(), c, nil)
	assert.Error(t, err).Nil("build")
	client, err := gormcore.Open(spec.Dialector, spec.Pool, gormcore.Options{Engine: "clickhouse", Center: testCenter(t)})
	if err == nil {
		_ = client.Destroy()
		t.Fatal("expected a connection error for a closed port")
	}
	if client != nil {
		t.Fatalf("expected nil client on failure, got %v", client)
	}
}

// TestClickhouseNotTriggered proves the conditional wiring: with no
// spring.gorm entries the starter registers nothing and the app starts.
func TestClickhouseNotTriggered(t *testing.T) {
	gs.Web(false).RunTest(t, func(s *struct {
		DBs  []*gormcore.DB      `autowire:""`
		Inds []*health.Indicator `autowire:""`
	}) {
		if len(s.DBs) != 0 || len(s.Inds) != 0 {
			t.Fatalf("starter must stay dormant without config, got %d DB / %d indicators", len(s.DBs), len(s.Inds))
		}
	})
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
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "10.0.0.7:9000", Healthy: true}),
	})
	c := Config{User: "u", Password: "p", DB: "test"}
	c.ServiceName = "ch-cluster"
	c.Discovery = "default"

	spec, err := build(context.Background(), c, ctr)
	assert.Error(t, err).Nil("discovery build")
	assert.That(t, spec.SeedAddr).Equal("10.0.0.7:9000")
	assert.That(t, spec.OpenEndpoint != nil).Equal(true)
	assert.That(t, spec.Picker != nil).Equal(true)
	assert.That(t, spec.Resolver != nil).Equal(true)

	db, err := spec.OpenEndpoint("10.0.0.8:9000")
	assert.Error(t, err).Nil("open endpoint")
	assert.That(t, db != nil).Equal(true)
	_ = db.Close()
}

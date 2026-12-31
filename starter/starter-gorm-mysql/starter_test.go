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

package StarterGormMySQL

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound"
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

// No MySQL server is reachable from unit tests, so these tests pin the driver
// assembly: DSN construction, the build validation/TLS paths, fail-fast open
// against a closed port (connection error, not a hang or panic), and the
// conditional bean registration.

func TestDSN(t *testing.T) {
	t.Run("minimal", func(t *testing.T) {
		c := Config{User: "u", Password: "p", Addr: "127.0.0.1:3306", DB: "test"}
		got := c.DSN()
		want := "u:p@tcp(127.0.0.1:3306)/test"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})

	t.Run("db name escaped", func(t *testing.T) {
		c := Config{User: "u", Password: "p", Addr: "127.0.0.1:3306", DB: "a/b%c"}
		got := c.DSN()
		want := "u:p@tcp(127.0.0.1:3306)/a%2Fb%25c"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})

	t.Run("explicit network", func(t *testing.T) {
		c := Config{User: "u", Password: "p", Network: "unix", Addr: "/tmp/mysql.sock", DB: "test"}
		if got := c.DSN(); !strings.HasPrefix(got, "u:p@unix(/tmp/mysql.sock)/test") {
			t.Fatalf("unix network must be honored: %q", got)
		}
	})

	t.Run("all options", func(t *testing.T) {
		c := Config{
			User: "u", Password: "p", Addr: "h:3306", DB: "test",
			Charset: "utf8mb4", ParseTime: true, Location: "Asia/Shanghai",
			Timeout: time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second,
		}
		c.tlsParam = "gstls_1"
		for _, want := range []string{
			"charset=utf8mb4", "parseTime=true", "loc=Asia%2FShanghai",
			"timeout=1s", "readTimeout=2s", "writeTimeout=3s", "tls=gstls_1",
		} {
			if !strings.Contains(c.DSN(), want) {
				t.Fatalf("dsn %q must contain %q", c.DSN(), want)
			}
		}
	})
}

func TestBuildValidation(t *testing.T) {
	// Neither addr nor service-name: rejected at binding before anything registers.
	if err := (Config{User: "u", Password: "p", DB: "test"}).Validate(); err == nil {
		t.Fatal("Validate must require addr or service-name")
	}

	// A broken TLS config must fail the build, not leak into a bad DSN.
	c := Config{User: "u", Password: "p", Addr: "127.0.0.1:3306", DB: "test"}
	c.TLS.Enabled = true
	c.TLS.CAFile = "/nonexistent/ca.pem"
	if _, err := build(context.Background(), c, nil); err == nil {
		t.Fatal("build must fail on an unreadable CA file")
	}
}

func TestBuildPlainSpec(t *testing.T) {
	c := Config{User: "u", Password: "p", Addr: "127.0.0.1:3306", DB: "test"}
	c.PingTimeout = 500 * time.Millisecond

	spec, err := build(context.Background(), c, nil)
	assert.Error(t, err).Nil("build")
	if spec.Dialector == nil {
		t.Fatal("plain-addr build must return a dialector")
	}
	if spec.Pool.PingTimeout != 500*time.Millisecond {
		t.Fatalf("pool settings must flow from Config to Spec: %+v", spec.Pool)
	}

	// Port 1 on loopback is closed: with ping=false the open does not connect,
	// so it returns a complete client; an explicit Ping hits the closed port.
	client, err := gormcore.Open(spec, testCenter(t))
	assert.Error(t, err).Nil("open without ping")
	if client == nil {
		t.Fatal("expected a client when ping is off")
	}
	defer func() { _ = client.Close() }()
	if err := gormcore.Ping(context.Background(), client.DB); err == nil {
		t.Fatal("expected a connection error when pinging a closed port")
	}
}

// TestMysqlNotTriggered proves the conditional wiring: with no spring.gorm
// entries the starter registers nothing and the app starts.
func TestMysqlNotTriggered(t *testing.T) {
	gs.RunTest(t, func(s *struct {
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
// tlsRegistered reports whether the driver would find the TLS config called
// name when it opens a connection. ParseDSN only stores the name; the lookup
// happens when a connector is built.
func tlsRegistered(name string) bool {
	cfg, err := mysql.ParseDSN("tcp(127.0.0.1:3306)/?tls=" + name)
	if err != nil {
		return false
	}
	_, err = mysql.NewConnector(cfg)
	return err == nil
}

// TestBuildTLSRegistration pins where build registers its TLS config: a spec
// hands exactly one closer to the DB, which removes the entry, and a build
// that fails after the config was built leaves no entry behind.
func TestBuildTLSRegistration(t *testing.T) {
	ctr := testCenter(t)
	ctr.Directory = discovery.NewManager(map[string]discovery.Discovery{
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "10.0.0.7:3306", Healthy: true}),
	})
	c := Config{User: "u", Password: "p", DB: "test"}
	c.ServiceName = "mysql-cluster"
	c.Discovery = "default"
	c.TLS.Enabled = true

	spec, err := build(context.Background(), c, ctr)
	assert.Error(t, err).Nil("discovery build with TLS")
	name := fmt.Sprintf("gstls_%d", tlsSeq.Load())
	assert.That(t, tlsRegistered(name)).Equal(true)
	assert.Number(t, len(spec.Closers)).Equal(1)
	db, err := spec.Discovery.OpenEndpoint("10.0.0.8:3306")
	assert.Error(t, err).Nil("open endpoint while the config is registered")
	_ = db.Close()
	for _, closeFn := range spec.Closers {
		closeFn()
	}
	assert.That(t, tlsRegistered(name)).Equal(false)

	// Parsing the seed DSN is the one step after the registration that can
	// fail. A seed address the DSN grammar cannot hold makes it fail; the
	// registration must be undone. A fresh runtime: one service maps to one client.
	ctr = testCenter(t)
	ctr.Directory = discovery.NewManager(map[string]discovery.Discovery{
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "a@b", Healthy: true}),
	})
	c.Discovery = "default"
	_, err = build(context.Background(), c, ctr)
	assert.Error(t, err).NotNil()
	assert.String(t, err.Error()).Contains("parse seed DSN")
	assert.That(t, tlsRegistered(fmt.Sprintf("gstls_%d", tlsSeq.Load()))).Equal(false)
}

func TestBuildDiscoverySpec(t *testing.T) {
	ctr := testCenter(t)
	ctr.Directory = discovery.NewManager(map[string]discovery.Discovery{
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "10.0.0.7:3306", Healthy: true}),
	})
	c := Config{User: "u", Password: "p", DB: "test"}
	c.ServiceName = "mysql-cluster"
	c.Discovery = "default"

	spec, err := build(context.Background(), c, ctr)
	assert.Error(t, err).Nil("discovery build")
	assert.That(t, spec.Discovery).NotNil()
	assert.That(t, spec.Discovery.SeedAddr).Equal("10.0.0.7:3306")

	db, err := spec.Discovery.OpenEndpoint("10.0.0.8:3306")
	assert.Error(t, err).Nil("open endpoint")
	assert.That(t, db != nil).Equal(true)
	_ = db.Close()
}

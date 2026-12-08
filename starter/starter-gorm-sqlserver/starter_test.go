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

package StarterGormSQLServer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/microsoft/go-mssqldb/msdsn"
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

// No SQL Server is reachable from unit tests, so these tests pin the driver
// assembly: the URL-style DSN (including the TLS parameter mapping), the build
// validation, fail-fast open against a closed port, and the conditional bean
// registration.

func TestDSN(t *testing.T) {
	t.Run("minimal", func(t *testing.T) {
		c := Config{User: "sa", Password: "p@ss", Host: "127.0.0.1", Port: "1433", DB: "master"}
		got := c.DSN()
		want := "sqlserver://sa:p%40ss@127.0.0.1:1433?database=master"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})

	t.Run("timeouts and tls", func(t *testing.T) {
		c := Config{User: "sa", Password: "p", Host: "h", Port: "1433", DB: "master",
			DialTimeout: 2 * time.Second, ConnectTimeout: 5 * time.Second}
		c.TLS.Enabled = true
		c.TLS.InsecureSkipVerify = true
		c.TLS.CAFile = "/ca.pem"
		c.TLS.ServerName = "db.internal"
		got := c.DSN()
		for _, want := range []string{
			"dial+timeout=2", "connection+timeout=5",
			"encrypt=true", "TrustServerCertificate=true", "certificate=%2Fca.pem",
			"hostNameInCertificate=db.internal",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("dsn %q must contain %q", got, want)
			}
		}
	})

	// Every TLS key is nested under enabled: with TLS off no TLS parameter may
	// leak into the DSN, server-name included.
	t.Run("tls keys stay under enabled", func(t *testing.T) {
		c := Config{User: "sa", Password: "p", Host: "h", Port: "1433", DB: "master"}
		c.TLS.CAFile = "/ca.pem"
		c.TLS.ServerName = "db.internal"
		got := c.DSN()
		for _, unwanted := range []string{"encrypt", "certificate", "hostNameInCertificate"} {
			if strings.Contains(got, unwanted) {
				t.Fatalf("dsn %q must not contain %q while tls.enabled=false", got, unwanted)
			}
		}
	})
}

// TestDSNTLSLandsOnTheDriver pins the TLS keys against the driver's own parser
// rather than against the DSN string: msdsn ignores parameters it does not
// know, so a misspelled or unbound key is indistinguishable from "the DSN
// cannot express it" unless the parse result is asserted. In particular
// hostNameInCertificate must set HostInCertificateProvided, or the driver
// overwrites ServerName with the (possibly dummy) host at dial time — the
// discovery case, where the resolved address is not the certificate's name.
func TestDSNTLSLandsOnTheDriver(t *testing.T) {
	// Any .pem path reads back fine: the driver only reads the bytes and feeds
	// them to AppendCertsFromPEM, which is content-agnostic here.
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, []byte("-----BEGIN CERTIFICATE-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := Config{User: "sa", Password: "p", Host: "0.0.0.0", Port: "0", DB: "master"}
	c.TLS.Enabled = true
	c.TLS.CAFile = caFile
	c.TLS.ServerName = "db.internal"

	cfg, err := msdsn.Parse(c.DSN())
	assert.Error(t, err).Nil("msdsn.Parse")
	if cfg.TLSConfig == nil {
		t.Fatal("tls.enabled=true must yield a TLSConfig from the driver's parser")
	}
	if cfg.TLSConfig.ServerName != "db.internal" {
		t.Fatalf("tls.server-name must reach tls.Config.ServerName, got %q", cfg.TLSConfig.ServerName)
	}
	if !cfg.HostInCertificateProvided {
		t.Fatal("tls.server-name must set HostInCertificateProvided, else the driver rewrites ServerName to the host")
	}
	if cfg.TLSConfig.RootCAs == nil {
		t.Fatal("tls.ca-file must populate RootCAs")
	}
}

func TestBuild(t *testing.T) {
	// Neither host nor service-name: rejected up front.
	if _, err := build(context.Background(), Config{User: "sa", Password: "p", DB: "master"}, nil); err == nil {
		t.Fatal("build must require host or service-name")
	}

	c := Config{User: "sa", Password: "p", Host: "127.0.0.1", Port: "1", DB: "master"}
	c.PingTimeout = 500 * time.Millisecond
	spec, err := build(context.Background(), c, nil)
	assert.Error(t, err).Nil("build")
	if spec.Dialector == nil {
		t.Fatal("plain-host build must return a dialector")
	}
	if spec.Pool.PingTimeout != 500*time.Millisecond {
		t.Fatalf("pool settings must flow from Config to Spec: %+v", spec.Pool)
	}

	// Port 1 on loopback is closed: the open must fail fast (dial timeout
	// bounded by PingTimeout), returning a nil client rather than hanging.
	client, err := gormcore.Open(spec.Dialector, spec.Pool, gormcore.Options{Engine: "microsoft.sql_server", Center: testCenter(t)})
	if err == nil {
		_ = client.Destroy()
		t.Fatal("expected a connection error for a closed port")
	}
	if client != nil {
		t.Fatalf("expected nil client on failure, got %v", client)
	}
}

// TestSqlserverNotTriggered proves the conditional wiring: with no
// spring.gorm entries the starter registers nothing and the app starts.
func TestSqlserverNotTriggered(t *testing.T) {
	gs.Web(false).RunTest(t, func(s *struct {
		DBs  []*gormcore.DB      `autowire:""`
		Inds []*health.Indicator `autowire:""`
	}) {
		if len(s.DBs) != 0 || len(s.Inds) != 0 {
			t.Fatalf("starter must stay dormant without config, got %d DB / %d indicators", len(s.DBs), len(s.Inds))
		}
	})
}

// TestDSNTimeoutSubSecond proves sub-second dial/connect timeouts round up to
// 1s instead of truncating to 0 (which the driver reads as "no timeout").
func TestDSNTimeoutSubSecond(t *testing.T) {
	c := Config{User: "u", Password: "p", Host: "h", Port: "1433", DB: "d"}
	c.DialTimeout = 300 * time.Millisecond
	c.ConnectTimeout = 500 * time.Millisecond
	got := c.DSN()
	if !strings.Contains(got, "dial+timeout=1") {
		t.Fatalf("dsn %q must round 300ms up to dial+timeout=1", got)
	}
	if !strings.Contains(got, "connection+timeout=1") {
		t.Fatalf("dsn %q must round 500ms up to connection+timeout=1", got)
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
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "10.0.0.7:1433", Healthy: true}),
	})
	c := Config{User: "u", Password: "p", DB: "test"}
	c.ServiceName = "mssql-cluster"
	c.Discovery = "default"

	spec, err := build(context.Background(), c, ctr)
	assert.Error(t, err).Nil("discovery build")
	assert.That(t, spec.SeedAddr).Equal("10.0.0.7:1433")
	assert.That(t, spec.OpenEndpoint != nil).Equal(true)
	assert.That(t, spec.Picker != nil).Equal(true)
	assert.That(t, spec.Resolver != nil).Equal(true)

	db, err := spec.OpenEndpoint("10.0.0.8:1433")
	assert.Error(t, err).Nil("open endpoint")
	assert.That(t, db != nil).Equal(true)
	_ = db.Close()
}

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

package StarterAsynq

import (
	"context"
	"strings"
	"testing"

	"github.com/hibiken/asynq"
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
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriverPlain builds the plain RedisConnOpt: addr/user/pass/db map
// through unchanged, and TLS is not enabled.

// testCenter bundles unarmed authorities into the runtime the client
// takes, so a container-less test still exercises the real injection path.
func testCenter() *governance.Runtime {
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		panic(err)
	}
	fact2, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		panic(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		panic(err)
	}
	adm, err := admission.NewManager(fact2)
	if err != nil {
		panic(err)
	}
	obs, err := loadbalance.NewOTelObserver()
	if err != nil {
		panic(err)
	}
	lbMgr := loadbalance.NewManager(loadbalance.NewFactory([]loadbalance.Provider{loadbalance.NewBuiltinProvider()}), obs, loadbalance.ManagerConfig{})
	ctr := &governance.Runtime{
		Resilience:  res,
		LoadBalance: lbMgr,
		Admission:   adm,
		ClientFault: clientfault.NewManager(),
		ServerFault: serverfault.NewManager(),
		Directory:   discovery.NewManager(nil),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), ctr.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		panic(err)
	}
	if _, err := admissionplane.NewCenter(context.Background(), ctr.Admission, source.NewPushSource(admission.Settings{})); err != nil {
		panic(err)
	}
	return ctr
}

func TestDefaultDriverPlain(t *testing.T) {
	d := DefaultDriver{}
	opt, err := d.RedisConnOpt(context.Background(), Config{
		Addr: "127.0.0.1:6379", Username: "u", Password: "p", DB: 2,
	})
	assert.Error(t, err).Nil()
	ro := opt.(asynq.RedisClientOpt)
	assert.That(t, ro.Addr).Equal("127.0.0.1:6379")
	assert.That(t, ro.Username).Equal("u")
	assert.That(t, ro.Password).Equal("p")
	assert.That(t, ro.DB).Equal(2)
	assert.That(t, ro.TLSConfig == nil).True()
}

// TestConfigDefaults pins the server opt-in: the worker role is off unless
// explicitly enabled.
func TestConfigDefaults(t *testing.T) {
	var c Config
	assert.That(t, c.Server.Enabled).False()
	assert.That(t, c.Concurrency).Equal(0) // zero value; asynq default is 10 at runtime
}

// fakeDriver is a Driver stub recording that it was used.
type fakeDriver struct{ called bool }

func (f *fakeDriver) RedisConnOpt(ctx context.Context, c Config) (asynq.RedisConnOpt, error) {
	f.called = true
	return asynq.RedisClientOpt{Addr: "fake:" + c.Addr}, nil
}

// TestNewClientThroughDrivers pins that the ctor dispatches to whichever Driver
// it is handed: the bundled DefaultDriver assembles the client, and so does an
// application's own Driver, used as-is.
func TestNewClientThroughDrivers(t *testing.T) {
	cp := &gs.ContextProvider{Context: context.Background()}

	// The bundled DefaultDriver assembles the client.
	c, err := newClient(cp, Config{Addr: "127.0.0.1:6379"}, DefaultDriver{}, testCenter(), nil)
	assert.Error(t, err).Nil()
	_ = c.Close()

	// An application's own Driver is used as-is.
	fd := &fakeDriver{}
	c, err = newClient(cp, Config{Addr: "127.0.0.1:6379"}, fd, testCenter(), nil)
	assert.Error(t, err).Nil()
	_ = c.Close()
	assert.That(t, fd.called).True()
}

// TestOwnDriverMustBeNamed pins that an application's own Driver bean does not
// displace the bundled default: the starter registers [DefaultDriver]
// unconditionally, so with both in the container an entry that leaves
// ${driver} empty is ambiguous and fails — naming the candidates — until the
// entry says which one to use. The worker Server is enabled so the entry has a
// root bean for the graph-only Validate pass to reach it through.
func TestOwnDriverMustBeNamed(t *testing.T) {
	err := gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.asynq.cache.addr", "127.0.0.1:6379")
		app.Property("spring.asynq.cache.server.enabled", "true")
		app.Provide(func() Driver { return &fakeDriver{} }).Name("corp")
	}).Validate()
	if err == nil {
		t.Fatal("expected an ambiguity error with two Driver beans and an empty ${driver}")
	}
	if !strings.Contains(err.Error(), "found 2 beans") {
		t.Fatalf("expected the error to name the two candidates, got: %v", err)
	}
}

// TestDriverBeanNamedSelection proves the per-instance ${driver} key selects a
// Driver bean by NAME: with two Driver beans in the container, the entry cites
// one and the client bean is assembled through exactly that one.
func TestDriverBeanNamedSelection(t *testing.T) {
	var first, second fakeDriver
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.asynq.cache.addr", "127.0.0.1:6379")
		app.Property("spring.asynq.cache.driver", "corp")
		app.Provide(func() Driver { return &first }).Name("plain")
		app.Provide(func() Driver { return &second }).Name("corp")
	}).RunTest(t, func(ts *struct {
		Client *Client `autowire:"cache"`
	}) {
		if ts.Client == nil {
			t.Fatal("expected a wired client")
		}
		if first.called || !second.called {
			t.Fatalf("expected the client to go through the named driver only: plain=%v corp=%v", first.called, second.called)
		}
	})
}

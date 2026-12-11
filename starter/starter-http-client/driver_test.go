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
	"net/http"
	"strings"
	"testing"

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
)

// TestDefaultDriverAssembles proves the bundled DefaultDriver builds a working
// transport. Building it needs no live server — it only assembles the
// RoundTripper.
func TestDefaultDriverAssembles(t *testing.T) {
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
	runtime := &governance.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		Admission:   adm,
		ClientFault: clientfault.NewManager(),
		ServerFault: serverfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		Directory:   discovery.NewManager(nil),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), runtime.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	if _, err := admissionplane.NewCenter(context.Background(), runtime.Admission, source.NewPushSource(admission.Settings{})); err != nil {
		t.Fatal(err)
	}
	rt, _, err := assembleTransport(nil, "x", Config{Addr: "10.0.0.1:8080"}, nil, DefaultDriver{}, runtime, nil)
	if err != nil {
		t.Fatalf("assembleTransport with DefaultDriver failed: %v", err)
	}
	if rt == nil {
		t.Fatal("expected a transport from DefaultDriver")
	}
}

// recordingDriver is the "ADD to the default" shape; it delegates to
// DefaultDriver and records that it was the active assembly driver.
type recordingDriver struct {
	DefaultDriver
	called bool
	// backend records the discovery backend handed to CreateTransport, so a test
	// can prove the starter wiring resolves the ${discovery} label and passes it
	// to a custom driver (rather than keeping it private to DefaultDriver).
	backend discovery.Discovery
	// center records the runtime handed to CreateTransport, so a
	// test can prove the container's authority reaches a custom driver as an
	// argument (the bean, not a package-level seam).
	runtime *governance.Runtime
}

func (d *recordingDriver) CreateTransport(ctx context.Context, name string, c Config, backend discovery.Discovery, runtime *governance.Runtime, prop traffic.Propagator) (http.RoundTripper, func() error, error) {
	d.called = true
	d.backend = backend
	d.runtime = runtime
	return d.DefaultDriver.CreateTransport(ctx, name, c, backend, runtime, prop)
}

// TestCustomDriverUsed proves the Driver assembleTransport is handed is the one
// it dispatches through, whichever Driver the entry selected.
func TestCustomDriverUsed(t *testing.T) {
	drv := &recordingDriver{}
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
	runtime := &governance.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		Admission:   adm,
		ClientFault: clientfault.NewManager(),
		ServerFault: serverfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		Directory:   discovery.NewManager(nil),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), runtime.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	if _, err := admissionplane.NewCenter(context.Background(), runtime.Admission, source.NewPushSource(admission.Settings{})); err != nil {
		t.Fatal(err)
	}
	rt, _, err := assembleTransport(nil, "x", Config{Addr: "10.0.0.1:8080"}, nil, drv, runtime, nil)
	if err != nil {
		t.Fatalf("assembleTransport failed: %v", err)
	}
	if rt == nil {
		t.Fatal("expected a transport")
	}
	if !drv.called {
		t.Fatal("expected assembleTransport to dispatch through the provided Driver bean")
	}
}

// stubDiscovery is a minimal named discovery backend bean for wiring tests.
type stubDiscovery struct{}

func (stubDiscovery) Resolve(context.Context, string) ([]discovery.Endpoint, error) {
	return nil, nil
}

// TestCustomDriverReceivesResolvedBackend proves the ${discovery} label is
// resolved by the starter wiring and handed to a custom Driver as an argument:
// the backend bean is reachable from outside StarterHTTPClient, not hidden in a
// private field of Config.
func TestCustomDriverReceivesResolvedBackend(t *testing.T) {
	nacos, consul := &stubDiscovery{}, &stubDiscovery{}
	var drv recordingDriver
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.demo.service-name", "user-svc")
		app.Property("spring.http-client.demo.discovery", "nacos")
		app.Property("spring.http-client.demo.driver", "corp")
		app.Provide(func() discovery.Discovery { return nacos }).Name("nacos")
		app.Provide(func() discovery.Discovery { return consul }).Name("consul")
		app.Provide(func() Driver { return &drv }).Name("corp")
	}).RunTest(t, func(ts *struct {
		DT *dispatchTransport `autowire:""`
	}) {
		if ts.DT == nil {
			t.Fatal("expected a wired dispatch transport")
		}
		// The label picks among several backends: the driver must get the one the
		// entry cites, not merely some backend.
		if drv.backend != discovery.Discovery(nacos) {
			t.Fatalf("expected the driver to receive the bean the label cites, got %#v", drv.backend)
		}
	})
}

// TestCustomDriverReceivesGovernanceBeans proves the governance authorities are
// container beans threaded INTO the driver as arguments, so no package-level seam
// sits between them: the driver sees exactly the instance the container holds.
//
// The test does NOT register those beans itself. Importing this starter blank-
// imports the runtime, which registers them — so a container already
// holds one *resilience.Manager / *clientfault.Manager, and providing another would
// be a duplicate. The assertion is therefore identity with what another
// injection resolves, which is the same claim.
func TestCustomDriverReceivesGovernanceBeans(t *testing.T) {
	var drv recordingDriver
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.demo.addr", "10.0.0.1:8080")
		app.Property("spring.http-client.demo.driver", "corp")
		app.Provide(func() Driver { return &drv }).Name("corp")
	}).RunTest(t, func(ts *struct {
		DT  *dispatchTransport   `autowire:""`
		Mgr *resilience.Manager  `autowire:""`
		Inj *clientfault.Manager `autowire:""`
	}) {
		if ts.DT == nil {
			t.Fatal("expected a wired dispatch transport")
		}
		got := drv.runtime.Resilience
		if got == nil || ts.Mgr == nil {
			t.Fatalf("expected a resilience authority in both places, got drv=%p injected=%p", got, ts.Mgr)
		}
		if got != ts.Mgr {
			t.Fatalf("the driver must receive the container's resilience authority, got %p want %p", got, ts.Mgr)
		}
		if drv.runtime.ClientFault == nil || drv.runtime.ClientFault != ts.Inj {
			t.Fatalf("the driver must receive the container's fault injector, got %p want %p", drv.runtime.ClientFault, ts.Inj)
		}
	})
}

// TestOwnDriverMustBeNamed pins that an application's own Driver bean does not
// displace the bundled default: the starter registers [DefaultDriver]
// unconditionally, so with both in the container an entry that leaves
// ${driver} empty is ambiguous and fails — naming the candidates — until the
// entry says which one to use.
func TestOwnDriverMustBeNamed(t *testing.T) {
	err := gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.demo.addr", "10.0.0.1:8080")
		app.Provide(func() Driver { return &recordingDriver{} }).Name("corp")
	}).Validate()
	if err == nil {
		t.Fatal("expected an ambiguity error with two Driver beans and an empty ${driver}")
	}
	if !strings.Contains(err.Error(), "found 2 beans") {
		t.Fatalf("expected the error to name the two candidates, got: %v", err)
	}
}

// TestDriverBeanNamedSelection proves the per-entry
// ${spring.http-client.<name>.driver} key selects a Driver bean by
// NAME: with two Driver beans in the container, the entry cites one and its
// transport is assembled through exactly that one.
func TestDriverBeanNamedSelection(t *testing.T) {
	var first, second recordingDriver
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.demo.addr", "10.0.0.1:8080")
		app.Property("spring.http-client.demo.driver", "corp")
		app.Provide(func() Driver { return &first }).Name("plain")
		app.Provide(func() Driver { return &second }).Name("corp")
	}).RunTest(t, func(ts *struct {
		DT *dispatchTransport `autowire:""`
	}) {
		if ts.DT == nil {
			t.Fatal("expected a wired dispatch transport")
		}
		if first.called || !second.called {
			t.Fatalf("expected the transports to go through the named driver only: plain=%v corp=%v", first.called, second.called)
		}
	})
}

// TestDriverSelectionIsPerEntry proves two entries may cite different Driver
// beans: driver selection is per entry, not process-wide.
func TestDriverSelectionIsPerEntry(t *testing.T) {
	var first, second recordingDriver
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.one.addr", "10.0.0.1:8080")
		app.Property("spring.http-client.one.driver", "plain")
		app.Property("spring.http-client.two.addr", "10.0.0.2:8080")
		app.Property("spring.http-client.two.driver", "corp")
		app.Provide(func() Driver { return &first }).Name("plain")
		app.Provide(func() Driver { return &second }).Name("corp")
	}).RunTest(t, func(ts *struct {
		DT *dispatchTransport `autowire:""`
	}) {
		if ts.DT == nil {
			t.Fatal("expected a wired dispatch transport")
		}
		if !first.called || !second.called {
			t.Fatalf("expected both named drivers to assemble their own entry: plain=%v corp=%v", first.called, second.called)
		}
	})
}

// TestDuplicateTargetsRejected proves two entries claiming the same target fail
// wiring instead of one silently shadowing the other.
func TestDuplicateTargetsRejected(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.one.addr", "10.0.0.1:8080")
		app.Property("spring.http-client.two.addr", "10.0.0.1:8080")
	}).RunTest(t, func(ts *struct {
		DT *dispatchTransport `autowire:"?"`
	}) {
		if ts.DT != nil {
			t.Fatal("expected the duplicate target to fail wiring")
		}
	})
}

// TestReservedLookingNamesAreLegalInstanceNames pins that instance names are not
// a reserved namespace: an entry may be named "driver", "default" or
// "instances", because the entry name is the key segment and the fields live
// beneath it.
func TestReservedLookingNamesAreLegalInstanceNames(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.http-client.driver.addr", "10.0.0.9:80")
		app.Property("spring.http-client.default.addr", "10.0.0.7:80")
		app.Property("spring.http-client.instances.addr", "10.0.0.6:80")
	}).RunTest(t, func(ts *struct {
		DT *dispatchTransport `autowire:""`
	}) {
		if ts.DT == nil {
			t.Fatal("expected a wired dispatch transport")
		}
		for _, addr := range []string{"10.0.0.9:80", "10.0.0.7:80", "10.0.0.6:80"} {
			if _, err := ts.DT.transport(addr); err != nil {
				t.Fatalf("instance %s was not registered: %v", addr, err)
			}
		}
	})
}

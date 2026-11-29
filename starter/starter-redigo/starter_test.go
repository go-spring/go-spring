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

package StarterRedigo

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// recordingDriver is a custom Driver that records each CreateClient call, so a
// test can assert newClient actually dispatched through it rather than the
// bundled DefaultDriver.
type recordingDriver struct {
	called bool
}

func (d *recordingDriver) CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*gredis.Client, error) {
	d.called = true
	return DefaultDriver{}.CreateClient(ctx, c, runtime)
}

// TestDriverBeanDefault proves the bundled DefaultDriver registers as the
// DEFAULT Driver bean (OnMissingBean), so newClient always receives one — under
// gs the Driver is never nil. The redigo pool dials lazily, so creating the
// pool bean (NewClient) needs no live redis.
func TestDriverBeanDefault(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.redis.cache.backend", "redigo")
		app.Property("spring.redis.cache.addr", "127.0.0.1:6379")
	}).RunTest(t, func(ts *struct {
		Client *gredis.Client `autowire:"cache"`
		Driver Driver         `autowire:""`
	}) {
		if ts.Client == nil {
			t.Fatal("expected a wired pool via the default Driver bean")
		}
		switch ts.Driver.(type) {
		case DefaultDriver, *DefaultDriver:
		default:
			t.Fatalf("default Driver bean = %T, want DefaultDriver", ts.Driver)
		}
	})
}

// TestDriverBeanOverrideReachesPool proves an application-provided Driver bean
// takes precedence over the default (OnMissingBean) and is injected into
// newClient when a pool instance is assembled.
func TestDriverBeanOverrideReachesPool(t *testing.T) {
	driver := &recordingDriver{}
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.redis.cache.backend", "redigo")
		app.Property("spring.redis.cache.addr", "127.0.0.1:6379")
		app.Provide(func() Driver { return driver })
	}).RunTest(t, func(ts *struct {
		Client *gredis.Client `autowire:"cache"`
	}) {
		if ts.Client == nil {
			t.Fatal("expected a wired pool")
		}
		if !driver.called {
			t.Fatal("expected newClient to dispatch through the overriding Driver bean")
		}
	})
}

// TestDriverBeanNamedSelection proves the per-instance ${driver} key selects a
// Driver bean by NAME: with two Driver beans in the container, the entry cites
// one and the pool is assembled through exactly that one.
func TestDriverBeanNamedSelection(t *testing.T) {
	var first, second recordingDriver
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.redis.cache.backend", "redigo")
		app.Property("spring.redis.cache.addr", "127.0.0.1:6379")
		app.Property("spring.redis.cache.driver", "corp")
		app.Provide(func() Driver { return &first }).Name("plain")
		app.Provide(func() Driver { return &second }).Name("corp")
	}).RunTest(t, func(ts *struct {
		Client *gredis.Client `autowire:"cache"`
	}) {
		if ts.Client == nil {
			t.Fatal("expected a wired pool")
		}
		if first.called || !second.called {
			t.Fatalf("expected the pool to go through the named driver only: plain=%v corp=%v", first.called, second.called)
		}
	})
}

// captureDriver records the discovery backend each CreateClient resolved, so
// tests can assert which backend label an entry named. The driver resolves the
// label itself from the runtime's directory — the same act [DefaultDriver.CreateClient]
// performs.
type captureDriver struct {
	got discovery.Discovery
}

func (d *captureDriver) CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*gredis.Client, error) {
	d.got, _ = runtime.Directory.Get(c.Discovery)
	return DefaultDriver{}.CreateClient(ctx, c, runtime)
}

// TestDiscoveryFromEntry pins the per-entry citation: the instance's own
// ${discovery} label names the backend bean, and there is no family-wide
// fallback the entry could inherit one from.
func TestDiscoveryFromEntry(t *testing.T) {
	backend := discovery.NewStaticDiscovery()
	captured := &captureDriver{}
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.redis.cache.backend", "redigo")
		app.Property("spring.redis.cache.service-name", "cache-svc")
		app.Property("spring.redis.cache.discovery", "consul.main")
		app.Provide(func() discovery.Discovery { return backend }).Name("consul.main")
		app.Provide(func() Driver { return captured })
	}).RunTest(t, func(ts *struct {
		Client *gredis.Client `autowire:"cache"`
	}) {
		if ts.Client == nil {
			t.Fatal("expected a wired pool")
		}
	})
	if captured.got != backend {
		t.Fatalf("expected the entry's ${discovery} backend, got %v", captured.got)
	}
}

// failingDriver reports a construction failure: once the required fields pass,
// the work is the driver's, so the stub's sentinel arriving proves validation
// let it through.
type failingDriver struct{ err error }

func (d failingDriver) CreateClient(context.Context, Config, *governance.Runtime) (*gredis.Client, error) {
	return nil, d.err
}

// TestNewClientValidation pins the constructor's required-field contract: a
// client is addressed either by a fixed addr or by a service name, and nothing
// else is mandatory.
func TestNewClientValidation(t *testing.T) {
	ctx := &gs.ContextProvider{Context: context.Background()}
	driverErr := errors.New("driver stub")

	tests := []struct {
		name         string
		cfg          Config
		wantAddrFail bool
	}{
		{
			name: "with addr",
			cfg:  Config{Addr: "127.0.0.1:6379"},
		},
		{
			name: "with service-name only",
			cfg:  Config{Addressing: discovery.Addressing{ServiceName: "my-redis"}},
		},
		{
			name:         "with neither addr nor service-name",
			cfg:          Config{},
			wantAddrFail: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newClient(ctx, tt.cfg, failingDriver{driverErr}, nil)
			if tt.wantAddrFail {
				assert.Error(t, err).Matches("addr")
				return
			}
			// Validation passed: the stub's error is what surfaced.
			assert.Error(t, err).Is(driverErr)
		})
	}
}

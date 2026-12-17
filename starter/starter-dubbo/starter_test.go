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

package StarterDubbo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// testInstance builds the process-level instance the client and server tests
// need. A test binary serves at most once: dubbo-go exports its internal
// services into process-global maps, so a second Serve on the same protocol
// fails.
func testInstance(t *testing.T) *dubbo.Instance {
	t.Helper()
	ins, err := dubbo.NewInstance(dubbo.WithName("test"))
	assert.That(t, err).Nil()
	return ins
}

// writeNativeConfig writes a dubbogo.yaml into a temp dir and returns its path.
func writeNativeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dubbogo.yaml")
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()
	return path
}

// TestNewInstanceBundleKeepsEffectiveOptions: the bundle must expose the
// options dubbo-go initialized rather than a re-parse of the file. Servers read
// their provider defaults from it, so a nil or file-only copy would silently
// drop provider config that dubbo-go applied during initialization.
func TestNewInstanceBundleKeepsEffectiveOptions(t *testing.T) {
	path := writeNativeConfig(t, `dubbo:
  application:
    name: test-bundle
  provider:
    filter: gate
`)
	b, err := newInstanceBundle(GlobalConfig{ConfigFile: path})
	assert.That(t, err).Nil()
	if b.opts == nil {
		t.Fatal("newInstanceBundle did not capture the effective options")
	}
	if b.opts.Provider == nil || b.opts.Provider.Filter != "gate" {
		t.Fatalf("effective provider = %+v, want filter gate", b.opts.Provider)
	}
}

// TestNewClient: the client is built from the instance without connecting, so
// a consumer-only process gets its client bean at wiring time and the first
// network contact is the reference Dial.
func TestNewClient(t *testing.T) {
	cli, err := newClient(testInstance(t))
	assert.That(t, err).Nil()
	assert.That(t, cli).NotNil()
}

// TestNewClientUninitialized: newClient reports a broken instance as a
// construction error naming the step, instead of panicking on it.
func TestNewClientUninitialized(t *testing.T) {
	_, err := newClient(nil)
	assert.Error(t, err).Matches("dubbo: create client")
}

// TestServerBeanDefaultDriver: with no Driver bean of its own the application
// gets the bundled DefaultDriver — the entry wires, and the server that comes
// up registers no service.
func TestServerBeanDefaultDriver(t *testing.T) {
	path := writeNativeConfig(t, "dubbo:\n  application:\n    name: wiring\n")
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.dubbo.global.config-file", path)
		app.Property("spring.dubbo.server.api.addr", "127.0.0.1:20000")
		app.Property("spring.dubbo.server.api.protocol", "tri")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanAmbiguousDriver: once the application contributes its own
// Driver, an empty ${driver} is an ambiguity error naming the candidates.
func TestServerBeanAmbiguousDriver(t *testing.T) {
	path := writeNativeConfig(t, "dubbo:\n  application:\n    name: wiring\n")
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.dubbo.global.config-file", path)
		app.Property("spring.dubbo.server.api.addr", "127.0.0.1:20000")
		app.Property("spring.dubbo.server.api.protocol", "tri")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("dubbo.driver")
}

// TestServerBeanNamedDriver: an entry's ${driver} key names the bean it uses;
// the family-level default-driver reaches every entry without a key of its
// own; naming a bean that does not exist fails loud.
func TestServerBeanNamedDriver(t *testing.T) {
	path := writeNativeConfig(t, "dubbo:\n  application:\n    name: wiring\n")
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.dubbo.global.config-file", path)
		app.Property("spring.dubbo.server.default-driver", "corp")
		app.Property("spring.dubbo.server.api.addr", "127.0.0.1:20000")
		app.Property("spring.dubbo.server.api.protocol", "tri")
		app.Provide(func() Driver { return customDriver{} }).Name("corp")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.dubbo.global.config-file", path)
		app.Property("spring.dubbo.server.api.addr", "127.0.0.1:20000")
		app.Property("spring.dubbo.server.api.protocol", "tri")
		app.Property("spring.dubbo.server.api.driver", "missing")
		app.Provide(func() Driver { return customDriver{} }).Name("corp")
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

type customDriver struct{}

func (customDriver) CreateServer(_ context.Context, name string, c ServerConfig) (*Server, error) {
	return &Server{name: name, addr: c.Addr}, nil
}

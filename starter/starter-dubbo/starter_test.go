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
	"os"
	"path/filepath"
	"testing"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/server"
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

// TestServerBeanRequiresRegisterFunc: a configured entry with no RegisterFunc
// bean is a wiring error. The starter no longer skips such a server silently.
func TestServerBeanRequiresRegisterFunc(t *testing.T) {
	path := writeNativeConfig(t, "dubbo:\n  application:\n    name: wiring\n")
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.dubbo.global.config-file", path)
		app.Property("spring.dubbo.server.api.addr", "127.0.0.1:20000")
		app.Property("spring.dubbo.server.api.protocol", "tri")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestServerBeanWired: with a RegisterFunc bean the entry produces one server
// bean, so a process that configures servers and registers services wires.
func TestServerBeanWired(t *testing.T) {
	path := writeNativeConfig(t, "dubbo:\n  application:\n    name: wiring\n")
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.dubbo.global.config-file", path)
		app.Property("spring.dubbo.server.api.addr", "127.0.0.1:20000")
		app.Property("spring.dubbo.server.api.protocol", "tri")
		app.Provide(func() RegisterFunc {
			return func(string, *server.Server) error { return nil }
		})
	}).Validate()
	assert.That(t, err).Nil()
}

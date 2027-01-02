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
	"errors"
	"os"
	"path/filepath"
	"testing"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"go-spring.org/cloud/governance/dataplane/inbound"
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

// TestShutdownConfigDisablesInternalSignal: the starter forces dubbo-go's
// internal signal handler off, overriding the file's setting, while keeping
// the file's other shutdown tuning.
func TestShutdownConfigDisablesInternalSignal(t *testing.T) {
	path := writeNativeConfig(t, `dubbo:
  application:
    name: test-shutdown
  shutdown:
    timeout: 90s
    step-timeout: 5s
    internal-signal: true
`)
	b, err := newInstanceBundle(GlobalConfig{ConfigFile: path})
	assert.That(t, err).Nil()
	sd := b.shutdownConfig()
	if sd.InternalSignal == nil || *sd.InternalSignal {
		t.Fatal("shutdownConfig must turn InternalSignal off")
	}
	assert.String(t, sd.Timeout).Equal("90s")
	assert.String(t, sd.StepTimeout).Equal("5s")

	defaulted, err := newInstanceBundle(GlobalConfig{ConfigFile: writeNativeConfig(t, "dubbo:\n  application:\n    name: test-default\n")})
	assert.That(t, err).Nil()
	if got := defaulted.shutdownConfig().InternalSignal; got == nil || *got {
		t.Fatal("default shutdown config must also turn InternalSignal off")
	}
}

// TestNewClient: the client is built from the instance without connecting, so
// a consumer-only process gets its client bean at wiring time and the first
// network contact is the reference Dial.
func TestNewClient(t *testing.T) {
	cli, err := newClient(&instanceBundle{ins: testInstance(t)})
	assert.That(t, err).Nil()
	assert.That(t, cli).NotNil()
}

// TestNewClientUninitialized: newClient reports a broken instance as a
// construction error naming the step, instead of panicking on it.
func TestNewClientUninitialized(t *testing.T) {
	_, err := newClient(nil)
	assert.Error(t, err).Matches("dubbo: create client")
}

// TestNewServer checks that the Server bean receives the entry's name and
// config, that the result is a ServerStarter carrying both, and that a nil
// instance or an error from the bean is reported.
func TestNewServer(t *testing.T) {
	var gotName, gotAddr string
	bean := serverFunc(func(_ context.Context, name string, config ServerConfig, _ *inbound.Runtime) (*Instance, error) {
		gotName, gotAddr = name, config.Addr
		return &Instance{}, nil
	})
	got, err := newServer(context.Background(), "api", ServerConfig{Addr: "127.0.0.1:8000", Protocol: "tri"}, bean, nil)
	assert.That(t, err).Nil()
	starter, ok := got.(*ServerStarter)
	assert.That(t, ok).True()
	assert.String(t, starter.name).Equal("api")
	assert.That(t, starter.instance).NotNil()
	assert.String(t, gotName).Equal("api")
	assert.String(t, gotAddr).Equal("127.0.0.1:8000")

	nilBean := serverFunc(func(_ context.Context, _ string, _ ServerConfig, _ *inbound.Runtime) (*Instance, error) {
		return nil, nil
	})
	_, err = newServer(context.Background(), "api", ServerConfig{}, nilBean, nil)
	assert.Error(t, err).Matches("nil instance")

	failingBean := serverFunc(func(_ context.Context, _ string, _ ServerConfig, _ *inbound.Runtime) (*Instance, error) {
		return nil, errors.New("boom")
	})
	_, err = newServer(context.Background(), "api", ServerConfig{}, failingBean, nil)
	assert.Error(t, err).Matches("boom")
}

// serverFunc adapts a function to the Server interface for tests.
type serverFunc func(ctx context.Context, name string, config ServerConfig, runtime *inbound.Runtime) (*Instance, error)

func (f serverFunc) Build(ctx context.Context, name string, config ServerConfig, runtime *inbound.Runtime) (*Instance, error) {
	return f(ctx, name, config, runtime)
}

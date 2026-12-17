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

package StarterTRPC

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// yamlFile writes a minimal trpc_go.yaml and returns its path.
func yamlFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "trpc_go.yaml")
	assert.That(t, os.WriteFile(p, []byte(greetYaml), 0o600)).Nil()
	return p
}

// TestServerRequiresDriverKey: a process that sets no spring.trpc.driver is
// not a server — no server bean is created even though the family is
// configured — so a process that only calls tRPC services can load the file
// through SetupFunc alone.
func TestServerRequiresDriverKey(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerWithDriverKey: naming the driver key makes the process a server;
// with no Driver bean of its own the application gets the bundled default.
func TestServerWithDriverKey(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Property("spring.trpc.driver", "trpc.driver")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerAmbiguousDriver: once the application contributes its own Driver,
// an empty ${driver} would be ambiguous — but an empty key is no server at
// all, so naming the bean is the only way to serve.
func TestServerAmbiguousDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Property("spring.trpc.driver", "missing")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("missing")

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Property("spring.trpc.driver", "api")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestFrameworkOnlyWithoutDriverKey: a SetupFunc process gets the framework
// bean; naming a driver key hands the file to the server instead, so no
// framework bean is created beside it.
func TestFrameworkOnlyWithoutDriverKey(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Provide(func() SetupFunc { return func() error { return nil } })
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Property("spring.trpc.driver", "api")
		app.Provide(func() SetupFunc { return func() error { return nil } })
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.That(t, err).Nil()
}

type customDriver struct{}

func (customDriver) CreateServer(ctx context.Context, _ string, c Config) (*Server, error) {
	return DefaultDriver{}.CreateServer(ctx, "", c)
}

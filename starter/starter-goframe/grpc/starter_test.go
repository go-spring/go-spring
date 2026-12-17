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

package StarterGoFrameGRPC

import (
	"context"
	"testing"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestServerBeanDefaultDriver: with no Driver bean of its own the application
// gets the bundled DefaultDriver — the entry wires, and the server that comes
// up carries no route. This is the documented difference from the client
// families: a server has a standard assembly, and an empty one is visible (a
// port that answers 404) rather than silent.
func TestServerBeanDefaultDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanAmbiguousDriver: once the application contributes its own
// Driver, an entry with an empty ${driver} is an ambiguity error naming the
// candidates — the starter never picks one. The entry must name its bean, or
// the family's default-driver does once for every entry.
func TestServerBeanAmbiguousDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
		app.Provide(func() Driver { return customDriver{} }).Name("api")
	}).Validate()
	assert.Error(t, err).Matches("goframe-grpc.driver")
}

// TestServerBeanNamedDriver: an entry's ${driver} key names the bean it uses,
// so two named drivers coexist without ambiguity — and naming a bean that
// does not exist fails loud.
func TestServerBeanNamedDriver(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-grpc.api.driver", "apiDriver")
		app.Provide(func() Driver { return customDriver{} }).Name("apiDriver")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-grpc.api.driver", "missing")
		app.Provide(func() Driver { return customDriver{} }).Name("apiDriver")
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

// TestServerBeanDefaultDriverKey: the family-level spring.goframe-grpc.default-driver
// is not an entry (it is hidden from the binder) and reaches every entry as
// its driver; an entry's own driver key still wins over it.
func TestServerBeanDefaultDriverKey(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.default-driver", "corp")
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-grpc.admin.addr", "127.0.0.1:0")
		app.Property("spring.goframe-grpc.admin.driver", "apiDriver")
		app.Provide(func() Driver { return customDriver{} }).Name("corp")
		app.Provide(func() Driver { return customDriver{} }).Name("apiDriver")
	}).Validate()
	assert.That(t, err).Nil()

	// Only the family key, no entry: no server bean at all and no bind error.
	err = gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.default-driver", "corp")
	}).Validate()
	assert.That(t, err).Nil()
}

type customDriver struct{}

func (customDriver) CreateServer(context.Context, string, Config) (*Server, error) {
	return DefaultDriver{}.CreateServer(context.Background(), "", Config{})
}

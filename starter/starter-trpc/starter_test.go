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
	"errors"
	"testing"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// serverUser is a bean that injects the gs.Server tagged "trpc": it resolves
// only when the server bean exists.
type serverUser struct{}

func newServerUser(gs.Server) *serverUser { return &serverUser{} }

// TestServerBeanNamed checks that a process with spring.trpc configured and
// a Server bean named "trpc" is a server: validation passes and the server
// bean exists for whoever injects it.
func TestServerBeanNamed(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Provide(func() Server { return serverFunc(newEmptyInstance) }).Name("trpc")
		app.Provide(newServerUser, gs.TagArg("trpc"))
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanMissing checks that a Server bean under another name does not
// serve the process: validation fails naming the bean it looked for.
func TestServerBeanMissing(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Provide(func() Server { return serverFunc(newEmptyInstance) }).Name("other")
	}).Validate()
	assert.Error(t, err).Matches("trpc")
}

// TestNoServerWithoutServerBean checks that a process with spring.trpc
// configured and no Server bean is not a server: validation passes, and no
// gs.Server tagged "trpc" can be injected.
func TestNoServerWithoutServerBean(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Provide(newServerUser, gs.TagArg("trpc"))
	}).Validate()
	assert.Error(t, err).Matches(`cannot find bean for tag "trpc"`)
}

// TestFrameworkOnlyWithoutServerBean checks that a SetupFunc with no Server
// bean validates and creates no server bean.
func TestFrameworkOnlyWithoutServerBean(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Provide(func() SetupFunc { return func() error { return nil } })
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Provide(func() SetupFunc { return func() error { return nil } })
		app.Provide(newServerUser, gs.TagArg("trpc"))
	}).Validate()
	assert.Error(t, err).Matches(`cannot find bean for tag "trpc"`)
}

// TestServerAndFrameworkBothPresent reports what gs does when a process
// carries both a Server bean and a SetupFunc: the Server bean wins, the
// framework bean stands back and the server bean exists.
func TestServerAndFrameworkBothPresent(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t))
		app.Provide(func() Server { return serverFunc(newEmptyInstance) }).Name("trpc")
		app.Provide(newServerUser, gs.TagArg("trpc"))
		app.Provide(func() SetupFunc { return func() error { return nil } })
	}).Validate()
	assert.That(t, err).Nil()
}

// TestNewServer checks that the Server bean receives the family name and
// config, that the result is a ServerStarter carrying both, and that a nil
// instance or an error from the bean is reported.
func TestNewServer(t *testing.T) {
	var gotName, gotConf string
	bean := serverFunc(func(_ context.Context, name string, config Config, _ *inbound.Runtime) (*Instance, error) {
		gotName, gotConf = name, config.Conf
		return &Instance{}, nil
	})
	got, err := newServer(&gs.ContextProvider{Context: context.Background()}, Config{Conf: "trpc_go.yaml"}, bean, nil)
	assert.That(t, err).Nil()
	starter, ok := got.(*ServerStarter)
	assert.That(t, ok).True()
	assert.String(t, starter.name).Equal("trpc")
	assert.String(t, starter.conf).Equal("trpc_go.yaml")
	assert.That(t, starter.instance).NotNil()
	assert.String(t, gotName).Equal("trpc")
	assert.String(t, gotConf).Equal("trpc_go.yaml")

	nilBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, nil
	})
	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{}, nilBean, nil)
	assert.Error(t, err).Matches("nil instance")

	failingBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, errors.New("boom")
	})
	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{}, failingBean, nil)
	assert.Error(t, err).Matches("boom")
}

// serverFunc adapts a function to the Server interface for tests.
type serverFunc func(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)

func (f serverFunc) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
	return f(ctx, name, config, runtime)
}

// newEmptyInstance is a serverFunc body that builds the standard assembly.
func newEmptyInstance(_ context.Context, _ string, config Config, _ *inbound.Runtime) (*Instance, error) {
	return NewInstance(config)
}

// yamlFile writes a minimal trpc_go.yaml and returns its path.
func yamlFile(t *testing.T) string {
	t.Helper()
	return writeYaml(t, greetYaml).Conf
}

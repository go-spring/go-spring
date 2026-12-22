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
	"path/filepath"
	"testing"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"trpc.group/trpc-go/trpc-go/client"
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
	assert.Error(t, err).Matches(`argument 0: the bean trpc\(\S+\) of type gs_app\.Server is registered but disabled by condition OnBean\(selector=\{Type:StarterTRPC\.Server\}\), and no bean of type StarterTRPC\.Server is registered; satisfy the condition`)
}

// TestFrameworkLoadsFileWithoutServerBean checks that a process with no
// Server bean still has its file loaded by the module: the client backend
// the file names is registered once validation — which runs the module —
// returns.
func TestFrameworkLoadsFileWithoutServerBean(t *testing.T) {
	callee := "trpc.test.CallsOnly"
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", yamlFile(t, `
client:
  service:
    - callee: `+callee+`
      target: ip://127.0.0.1:1
      timeout: 800
`))
	}).Validate()
	assert.That(t, err).Nil()
	backend := client.DefaultClientConfig()[callee]
	assert.That(t, backend != nil).True()
	assert.Number(t, backend.Timeout).Equal(800)
}

// TestModuleFailsOnBadFile checks that a file that cannot be loaded fails
// the module, naming the file, before any bean is built.
func TestModuleFailsOnBadFile(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.trpc.conf", filepath.Join(t.TempDir(), "absent.yaml"))
	}).Validate()
	assert.Error(t, err).Matches("trpc: load")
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
func newEmptyInstance(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
	return NewInstance()
}

// yamlFile writes a trpc_go.yaml — greetYaml, or body when given — and
// returns its path.
func yamlFile(t *testing.T, body ...string) string {
	t.Helper()
	if len(body) == 0 {
		body = []string{greetYaml}
	}
	return writeYaml(t, body[0]).Conf
}

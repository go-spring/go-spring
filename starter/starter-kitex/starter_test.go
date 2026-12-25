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

package StarterKitex

import (
	"context"
	"errors"
	"testing"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestNoKitexConfigNoBeans: a process with no kitex configuration gets no
// server bean, so nothing is bound and nothing fails.
func TestNoKitexConfigNoBeans(t *testing.T) {
	err := gs.Configure(func(gs.App) {}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanBound: a configured family requires the addr key, so a block
// without it fails validation.
func TestServerBeanBound(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		// The module activates on the family prefix; name alone is enough to
		// activate it and leave addr missing.
		app.Property("spring.kitex.name", "echo")
	}).Validate()
	assert.Error(t, err).Matches("addr")
}

// TestServerBeanNamed checks that the server is built through the Server bean
// named "kitex".
func TestServerBeanNamed(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Provide(func() Server { return serverFunc(newEmptyInstance) }).Name("kitex")
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanMissing checks that a process with no Server bean named
// "kitex" fails validation; a bean under another name does not count.
func TestServerBeanMissing(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kitex.addr", "127.0.0.1:0")
		app.Provide(func() Server { return serverFunc(newEmptyInstance) }).Name("other")
	}).Validate()
	assert.Error(t, err).Matches("kitex")
}

// TestNewServer checks that the Server bean receives the family name and the
// config, that the result is a ServerStarter carrying both, and that a nil
// instance or an error from the bean is reported.
func TestNewServer(t *testing.T) {
	var gotName, gotAddr string
	bean := serverFunc(func(_ context.Context, name string, config Config, _ *inbound.Runtime) (*Instance, error) {
		gotName, gotAddr = name, config.Addr
		return &Instance{}, nil
	})
	got, err := newServer(&gs.ContextProvider{Context: context.Background()}, Config{Addr: ":8000"}, bean, nil)
	assert.That(t, err).Nil()
	starter, ok := got.(*ServerStarter)
	assert.That(t, ok).True()
	assert.String(t, starter.name).Equal("kitex")
	assert.That(t, starter.instance).NotNil()
	assert.String(t, gotName).Equal("kitex")
	assert.String(t, gotAddr).Equal(":8000")

	nilBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, nil
	})
	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{Addr: ":8000"}, nilBean, nil)
	assert.Error(t, err).Matches("nil instance")

	failingBean := serverFunc(func(_ context.Context, _ string, _ Config, _ *inbound.Runtime) (*Instance, error) {
		return nil, errors.New("boom")
	})
	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{Addr: ":8000"}, failingBean, nil)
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

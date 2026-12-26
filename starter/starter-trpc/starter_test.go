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

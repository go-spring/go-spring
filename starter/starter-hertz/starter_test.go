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

package StarterHertz

import (
	"testing"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestServerBeanRequiresRegisterFunc: a configured entry with no RegisterFunc
// bean is a wiring error. The starter does not skip such a server silently.
func TestServerBeanRequiresRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.hertz.api.addr", "127.0.0.1:8000")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestServerBeanWired: with a RegisterFunc bean the entry produces one server
// bean, so a process that configures servers and registers routes wires.
func TestServerBeanWired(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.hertz.api.addr", "127.0.0.1:8000")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanNamedRegisterFunc: an entry's ${register-func} key names the
// bean it uses, so two named beans coexist without ambiguity — and naming a
// bean that does not exist fails loud.
func TestServerBeanNamedRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.hertz.api.addr", "127.0.0.1:0")
		app.Property("spring.hertz.api.register-func", "apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.hertz.api.addr", "127.0.0.1:0")
		app.Property("spring.hertz.api.register-func", "missing")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

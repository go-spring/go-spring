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

package StarterOAuth2ResourceServer

import (
	"testing"

	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
)

// TestEntryRegistersValidator pins the wiring: an entry becomes a
// security.TokenValidator bean named after the entry, so callers inject the
// seam rather than the concrete type.
func TestEntryRegistersValidator(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.security.oauth2.resource.jwt.api.secret", "topsecret")
	}).RunTest(t, func(ts *struct {
		Validator security.TokenValidator `autowire:"api"`
	}) {
		if ts.Validator == nil {
			t.Fatal(`expected a security.TokenValidator bean named "api"`)
		}
	})
}

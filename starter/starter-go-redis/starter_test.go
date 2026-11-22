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

package StarterGoRedis

import (
	"testing"

	"go-spring.org/spring/gs"
)

// TestDefaultDriverBean pins the wiring invariant: the starter always
// contributes a Driver bean — the bundled [DefaultDriver], registered under
// OnMissingBean — so the instance constructor requires one instead of falling
// back on a nil injection.
func TestDefaultDriverBean(t *testing.T) {
	gs.RunTest(t, func(ts *struct {
		D Driver `autowire:""`
	}) {
		// gs stores the constructor's value as a pointer to the concrete type.
		switch ts.D.(type) {
		case DefaultDriver, *DefaultDriver:
		default:
			t.Fatalf("default Driver bean = %T, want DefaultDriver", ts.D)
		}
	})
}

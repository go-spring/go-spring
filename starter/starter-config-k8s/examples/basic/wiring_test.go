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

package main

import (
	"os"
	"testing"

	"go-spring.org/spring/gs"
)

// TestWiring verifies the application's bean graph without constructing beans
// or starting servers: missing dependencies, cycles and bad configuration keys
// fail here in milliseconds instead of in a docker-backed smoke run.
func TestWiring(t *testing.T) {
	if err := gs.Validate(); err != nil {
		t.Fatal(err)
	}
}

// TestPoolMatchesFileExample keeps the pool shared by the config-center
// examples a single owner: pool.go must stay byte-identical to the file
// example's copy, and poolflow.go (where present) to the apollo example's.
// Edit the canonical copy and re-sync rather than drifting locally.
func TestPoolMatchesFileExample(t *testing.T) {
	for _, f := range []string{"pool.go", "poolflow.go"} {
		if _, err := os.Stat(f); err != nil {
			continue
		}
		canonical := map[string]string{
			"pool.go":     "../../starter-config-file/examples/basic/conf/app.properties/pool.go",
			"poolflow.go": "../../starter-config-apollo/examples/basic/conf/app.properties/poolflow.go",
		}[f]
		if f == canonical {
			continue
		}
		want, err := os.ReadFile(canonical)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from %s; copy the canonical file over", f, canonical)
		}
	}
}

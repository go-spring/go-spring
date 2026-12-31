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

package gs_util

import (
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

func TestTopologicalSort(t *testing.T) {

	t.Run("empty list", func(t *testing.T) {
		sorted, err := TopologicalSort[string](nil, nil)
		assert.That(t, err).Nil()
		assert.That(t, sorted).Equal([]string{})
	})

	t.Run("single element", func(t *testing.T) {
		before := func(string) []string { return nil }
		sorted, err := TopologicalSort([]string{"A"}, before)
		assert.That(t, err).Nil()
		assert.That(t, sorted).Equal([]string{"A"})
	})

	t.Run("independent elements", func(t *testing.T) {
		// A、B、C
		before := func(string) []string { return nil }
		sorted, err := TopologicalSort([]string{"A", "B", "C"}, before)
		assert.That(t, err).Nil()
		assert.That(t, sorted).Equal([]string{"A", "B", "C"})
	})

	t.Run("linear dependency", func(t *testing.T) {
		// A -> B -> C
		before := func(current string) []string {
			switch current {
			case "A":
				return []string{"B"}
			case "B":
				return []string{"C"}
			}
			return nil
		}
		sorted, err := TopologicalSort([]string{"A", "B", "C"}, before)
		assert.That(t, err).Nil()
		assert.That(t, sorted).Equal([]string{"C", "B", "A"})
	})

	t.Run("multiple dependencies", func(t *testing.T) {
		// A -> B&C, B -> C
		before := func(current string) []string {
			switch current {
			case "A":
				return []string{"B", "C"}
			case "B":
				return []string{"C"}
			}
			return nil
		}
		sorted, err := TopologicalSort([]string{"A", "B", "C"}, before)
		assert.That(t, err).Nil()
		assert.That(t, sorted).Equal([]string{"C", "B", "A"})
	})

	t.Run("cycle", func(t *testing.T) {
		// A -> B -> C -> A
		before := func(current string) []string {
			switch current {
			case "A":
				return []string{"B"}
			case "B":
				return []string{"C"}
			case "C":
				return []string{"A"} // cycle
			}
			return nil
		}
		_, err := TopologicalSort([]string{"A", "B", "C"}, before)
		assert.Error(t, err).Matches("dependency cycle detected: C depends on A")
	})

	t.Run("dependency outside items is skipped", func(t *testing.T) {
		// A depends on B, but only A is in the list: B is silently skipped.
		before := func(current string) []string {
			if current == "A" {
				return []string{"B"}
			}
			return nil
		}
		sorted, err := TopologicalSort([]string{"A"}, before)
		assert.That(t, err).Nil()
		assert.That(t, sorted).Equal([]string{"A"})
	})
}

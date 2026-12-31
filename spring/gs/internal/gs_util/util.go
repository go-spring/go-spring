/*
 * Copyright 2024 The Go-Spring Authors.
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
	"go-spring.org/stdlib/errutil"
)

// TopologicalSort returns items ordered so every dependency appears before
// the item that depends on it. Independent items keep their input order.
// before reports the items item depends on; dependencies absent from items are
// ignored, and a dependency cycle is reported as an error.
func TopologicalSort[T comparable](items []T, before func(T) []T) ([]T, error) {
	inItems := make(map[T]struct{}, len(items))
	for _, item := range items {
		inItems[item] = struct{}{}
	}
	sorted := make([]T, 0, len(items))
	visiting := make(map[T]bool)
	visited := make(map[T]bool)
	var visit func(current T) error
	visit = func(current T) error {
		if visited[current] {
			return nil
		}
		visiting[current] = true
		if before != nil {
			for _, dep := range before(current) {
				if visiting[dep] {
					return errutil.Explain(nil, "dependency cycle detected: %v depends on %v", current, dep)
				}
				if _, ok := inItems[dep]; !ok || visited[dep] {
					continue
				}
				if err := visit(dep); err != nil {
					return err
				}
			}
		}
		visiting[current] = false
		visited[current] = true
		sorted = append(sorted, current)
		return nil
	}
	for _, item := range items {
		if err := visit(item); err != nil {
			return nil, err
		}
	}
	return sorted, nil
}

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
	"container/list"

	"go-spring.org/stdlib/errutil"
)

// GetBeforeItems is a function type that returns the list of items the given
// current item depends on (those must be processed before the current item).
type GetBeforeItems func(items *list.List, current any) *list.List

// TopologicalSort returns the items ordered so every dependency appears before
// the item that depends on it. Independent items keep their input order.
// Dependencies absent from items are ignored, and a dependency cycle is
// reported as an error.
func TopologicalSort(items *list.List, fn GetBeforeItems) (*list.List, error) {
	inItems := make(map[any]struct{}, items.Len())
	for e := items.Front(); e != nil; e = e.Next() {
		inItems[e.Value] = struct{}{}
	}
	sorted := list.New()
	visiting := make(map[any]bool)
	visited := make(map[any]bool)
	var visit func(current any) error
	visit = func(current any) error {
		if visited[current] {
			return nil
		}
		visiting[current] = true
		for e := fn(items, current).Front(); e != nil; e = e.Next() {
			dep := e.Value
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
		visiting[current] = false
		visited[current] = true
		sorted.PushBack(current)
		return nil
	}
	for e := items.Front(); e != nil; e = e.Next() {
		if err := visit(e.Value); err != nil {
			return nil, err
		}
	}
	return sorted, nil
}

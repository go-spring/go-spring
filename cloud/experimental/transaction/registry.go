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

package transaction

import "sync"

// Registry maps a logical method name to the ordered items that make up its
// transaction. It is the explicit, no-reflection equivalent of Java's
// @GlobalTransactional declaration: business code registers a method's steps (or
// TCC participants) once at wiring time, and the Global* decorator looks them up
// by the method name. It is safe for concurrent use.
type Registry[T any] struct {
	mu    sync.RWMutex
	items map[string][]T
}

// NewRegistry returns an empty registry.
func NewRegistry[T any]() *Registry[T] {
	return &Registry[T]{items: make(map[string][]T)}
}

// Register associates method with items, replacing any previous registration for
// the same method. items is copied so later caller mutations do not alias the
// registry.
func (r *Registry[T]) Register(method string, items ...T) {
	cp := append([]T(nil), items...)
	r.mu.Lock()
	if r.items == nil {
		r.items = make(map[string][]T)
	}
	r.items[method] = cp
	r.mu.Unlock()
}

// Lookup returns the items registered for method and whether any were found.
func (r *Registry[T]) Lookup(method string) ([]T, bool) {
	r.mu.RLock()
	items, ok := r.items[method]
	r.mu.RUnlock()
	return items, ok
}

// StepRegistry maps a logical method name to the ordered [Step]s that make up
// its Saga.
type StepRegistry = Registry[Step]

// NewStepRegistry returns an empty Saga step registry.
func NewStepRegistry() *StepRegistry { return NewRegistry[Step]() }

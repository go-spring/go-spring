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

// Package gs_lazy defines the dependency-injection slot: a typed placeholder a
// constructor parameter or field receives during wiring, which the injector
// fills once every bean is wired.
//
// It exists for dependencies that cannot exist when their consumer is
// constructed — e.g. a store whose backend is a client whose own governance
// depends on that store. Because a slot is a TYPE, it works on constructor
// parameters as well as fields; its type argument must be a bean type.
//
// A slot is a HANDLE, not the value: constructors receive it by value, so all
// copies share one cell for the fill to be visible to every copy. The injector
// allocates the cell when it records the slot ([Value.Alloc]) and fills it after
// wiring ([Value.Set]). [Lazy.Get] is a plain read and must not run before then
// — never from an Init callback, which runs before the slots are filled.
// [Lazy.IsSet] reports whether the fill has happened, for diagnostics and for
// consumers that must not act before it (e.g. infrastructure reached while
// wiring is still running).
package gs_lazy

import "reflect"

// valueType is the interface a slot's pointer implements.
var valueType = reflect.TypeFor[Value]()

// IsLazy reports whether t is a slot — a [Lazy] instantiation or a type
// embedding one (whose pointer inherits Type/Alloc/Set). It is used where only
// the type is known, before any value exists.
func IsLazy(t reflect.Type) bool {
	return t != nil && reflect.PointerTo(t).Implements(valueType)
}

// Value is the injector's contract for a slot: the bean type it resolves to, the
// cell allocation that lets value copies share the result, and the fill. Users
// never implement or call it.
type Value interface {
	// Type is the bean type the slot resolves to — the slot's type argument.
	Type() reflect.Type
	// Alloc allocates the shared cell, idempotently. It must run before the slot
	// is copied into a constructor, so that copy and the original reach the same
	// cell.
	Alloc()
	// Set stores the resolved bean in the cell. The injector calls it once, after
	// [Value.Alloc].
	Set(v reflect.Value)
}

// cell is the state a slot resolves to. It lives behind a pointer so that every
// value copy of [Lazy] reaches the same state; set records that the fill
// happened, which is what [Lazy.IsSet] reports.
type cell[T any] struct {
	v   T
	set bool
}

// Lazy is a bean slot: a handle whose bean is resolved after wiring instead of
// during it. Because the slot is passed to constructors by value, the handle
// holds the shared state by pointer (see [cell]) rather than the value itself.
// Declare the value type (`Lazy[T]`, never `*Lazy[T]`): the pointer is what
// implements [Value].
type Lazy[T any] struct{ c *cell[T] }

// Type implements [Value].
func (l Lazy[T]) Type() reflect.Type { return reflect.TypeFor[T]() }

// Alloc implements [Value].
func (l *Lazy[T]) Alloc() {
	if l.c == nil {
		l.c = new(cell[T])
	}
}

// Set implements [Value]; [Lazy.Alloc] has allocated the cell.
func (l *Lazy[T]) Set(v reflect.Value) {
	reflect.ValueOf(&l.c.v).Elem().Set(v)
	l.c.set = true
}

// IsSet reports whether the injector has filled the slot yet. Use it where a
// call that may arrive early must be told apart from a filled slot — e.g.
// asserting in a test that a slot is still empty while wiring is in progress,
// or skipping work that needs the value before it exists. A slot whose target
// was missing but nullable still reports true after resolution, even though Get
// returns the zero value.
func (l Lazy[T]) IsSet() bool { return l.c != nil && l.c.set }

// Get returns the resolved bean. It is a plain read: the injector filled the
// slot before the application started. A hand-built zero slot — one the injector
// never saw — reads as T's zero value.
func (l Lazy[T]) Get() T {
	if l.c == nil {
		var zero T
		return zero
	}
	return l.c.v
}

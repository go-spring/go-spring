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

package gs_lazy

import (
	"reflect"
	"testing"

	"go-spring.org/stdlib/testing/assert"
	"go-spring.org/stdlib/typeutil"
)

type slotTarget struct{ N int }

// TestLazySlot pins the slot's local contract: allocation alone is not a fill,
// IsSet tracks the injector's fill (a zero value included), copies share the
// cell, and the type argument must be a bean type.
func TestLazySlot(t *testing.T) {
	t.Run("not set", func(t *testing.T) {
		var l Lazy[*slotTarget]
		assert.That(t, l.IsSet()).False()
		assert.That(t, l.Get()).Equal((*slotTarget)(nil))
		l.Alloc() // allocating the cell is not filling it
		assert.That(t, l.IsSet()).False()
	})

	t.Run("set", func(t *testing.T) {
		var l Lazy[*slotTarget]
		l.Alloc()
		v := &slotTarget{N: 1}
		l.Set(reflect.ValueOf(v))
		assert.That(t, l.IsSet()).True()
		assert.That(t, l.Get()).Equal(v)
	})

	t.Run("copies share the state", func(t *testing.T) {
		var l Lazy[int]
		l.Alloc()
		cp := l
		l.Set(reflect.ValueOf(7))
		assert.That(t, cp.IsSet()).True()
		assert.That(t, cp.Get()).Equal(7)
	})

	t.Run("target must be a bean type", func(t *testing.T) {
		var okSlot Lazy[*slotTarget]
		assert.That(t, typeutil.IsBeanType(okSlot.Type())).True()
		var ifaceSlot Lazy[error]
		assert.That(t, typeutil.IsBeanType(ifaceSlot.Type())).True()
		var bad Lazy[int]
		assert.That(t, typeutil.IsBeanType(bad.Type())).False()
		var slice Lazy[[]slotTarget]
		assert.That(t, typeutil.IsBeanType(slice.Type())).False()
	})

	t.Run("zero value still counts as set", func(t *testing.T) {
		var l Lazy[*slotTarget]
		l.Alloc()
		l.Set(reflect.Zero(l.Type()))
		assert.That(t, l.IsSet()).True()
		assert.That(t, l.Get()).Equal((*slotTarget)(nil))
	})
}

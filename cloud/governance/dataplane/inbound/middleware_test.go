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

package inbound

import (
	"context"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// TestChainOutermostFirst proves the composition order: the first middleware
// wraps the rest, so it enters first and leaves last.
func TestChainOutermostFirst(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next Handler) Handler {
			return func(ctx context.Context) error {
				order = append(order, name+">")
				err := next(ctx)
				order = append(order, "<"+name)
				return err
			}
		}
	}
	h := Handler(func(context.Context) error {
		order = append(order, "h")
		return nil
	})

	assert.Error(t, Chain(h, mw("a"), mw("b"))(context.Background())).Nil()
	assert.Slice(t, order).Equal([]string{"a>", "b>", "h", "<b", "<a"})
}

// TestChainEmptyIsIdentity proves Chain(h) returns h unchanged.
func TestChainEmptyIsIdentity(t *testing.T) {
	called := false
	h := Handler(func(context.Context) error {
		called = true
		return nil
	})

	assert.Error(t, Chain(h)(context.Background())).Nil()
	assert.That(t, called).True()
}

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

package messaging

import (
	"context"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// TestChainOutermostFirst proves the composition order matches the HTTP Chain:
// the first middleware wraps the rest, so it enters first and leaves last.
func TestChainOutermostFirst(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next Handler) Handler {
			return HandlerFunc(func(ctx context.Context, topic string, msg *Message) error {
				order = append(order, name+">")
				err := next.Handle(ctx, topic, msg)
				order = append(order, "<"+name)
				return err
			})
		}
	}
	h := HandlerFunc(func(context.Context, string, *Message) error {
		order = append(order, "h")
		return nil
	})

	assert.Error(t, Chain(mw("a"), mw("b"))(h).Handle(context.Background(), "s", &Message{})).Nil()
	assert.Slice(t, order).Equal([]string{"a>", "b>", "h", "<b", "<a"})
}

// TestChainEmptyIsIdentity proves Chain() with no middlewares returns the
// handler unchanged.
func TestChainEmptyIsIdentity(t *testing.T) {
	called := false
	h := HandlerFunc(func(context.Context, string, *Message) error {
		called = true
		return nil
	})

	assert.Error(t, Chain()(h).Handle(context.Background(), "s", &Message{})).Nil()
	assert.That(t, called).True()
}

// TestWrapNilIsIdentity proves a nil middleware leaves the handler untouched:
// every starter passes its optional bean through Wrap without a nil branch.
func TestWrapNilIsIdentity(t *testing.T) {
	called := false
	h := HandlerFunc(func(context.Context, string, *Message) error {
		called = true
		return nil
	})

	assert.Error(t, Wrap(h, nil).Handle(context.Background(), "s", &Message{})).Nil()
	assert.That(t, called).True()
}

// TestWrapApplies proves a non-nil middleware wraps the handler.
func TestWrapApplies(t *testing.T) {
	var order []string
	mw := func(next Handler) Handler {
		return HandlerFunc(func(ctx context.Context, topic string, msg *Message) error {
			order = append(order, "mw")
			return next.Handle(ctx, topic, msg)
		})
	}
	h := HandlerFunc(func(context.Context, string, *Message) error {
		order = append(order, "h")
		return nil
	})

	assert.Error(t, Wrap(h, mw).Handle(context.Background(), "s", &Message{})).Nil()
	assert.Slice(t, order).Equal([]string{"mw", "h"})
}

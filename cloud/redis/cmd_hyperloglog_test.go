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

package redis

import (
	"context"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// TestPFAdd pins the elements after the key.
func TestPFAdd(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).PFAdd(context.Background(), "hll", "a", "b").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"PFADD", "hll", "a", "b"})
}

// TestPFCount pins the key list.
func TestPFCount(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	_, err := newTypedClient(term).PFCount(context.Background(), "h1", "h2").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"PFCOUNT", "h1", "h2"})
}

// TestPFMerge pins the destination-then-sources order.
func TestPFMerge(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	_, err := newTypedClient(term).PFMerge(context.Background(), "dst", "s1", "s2").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"PFMERGE", "dst", "s1", "s2"})
}

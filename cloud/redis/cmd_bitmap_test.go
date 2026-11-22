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

// TestBitCount pins the paired range node and the 7.0 BYTE/BIT suffix position.
func TestBitCount(t *testing.T) {
	term := &replyTerm{reply: int64(0)}
	_, err := newTypedClient(term).BitCount(context.Background(), "k").Range(0, -1).Bit().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BITCOUNT", "k", int64(0), int64(-1), "BIT"})
}

// TestBitPos pins the single-start node, the paired Range node, and the 7.0
// BYTE/BIT suffix position.
func TestBitPos(t *testing.T) {
	term := &replyTerm{reply: int64(0)}
	_, err := newTypedClient(term).BitPos(context.Background(), "k", 1).Start(0).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BITPOS", "k", int64(1), int64(0)})

	term = &replyTerm{reply: int64(0)}
	_, err = newTypedClient(term).BitPos(context.Background(), "k", 1).Range(0, 8).Byte().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BITPOS", "k", int64(1), int64(0), int64(8), "BYTE"})
}

// TestBitField pins the operation nodes and the OVERFLOW word.
func TestBitField(t *testing.T) {
	term := &replyTerm{reply: []any{int64(1), nil}}
	_, err := newTypedClient(term).BitField(context.Background(), "k").
		Get("u8", OffsetAt(0)).Set("u8", OffsetBy(1), 5).Overflow(Fail).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"BITFIELD", "k", "GET", "u8", int64(0), "SET", "u8", "#1", int64(5), "OVERFLOW", "FAIL",
	})
}

// TestBitFieldRo pins the read-only command word.
func TestBitFieldRo(t *testing.T) {
	term := &replyTerm{reply: []any{int64(1)}}
	_, err := newTypedClient(term).BitFieldRo(context.Background(), "k").Get("u8", OffsetAt(0)).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BITFIELD_RO", "k", "GET", "u8", int64(0)})
}

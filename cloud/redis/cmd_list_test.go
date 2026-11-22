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

// TestLPos pins LPOS's command word — the bug this replaces sent LPOP.
func TestLPos(t *testing.T) {
	term := &replyTerm{reply: int64(0)}
	_, err := newTypedClient(term).LPos(context.Background(), "k", "v").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"LPOS", "k", "v"})
}

// TestLPosN pins the committed COUNT coming right after the element, with the
// optional RANK/MAXLEN words after it.
func TestLPosN(t *testing.T) {
	term := &replyTerm{reply: []any{int64(0)}}
	_, err := newTypedClient(term).LPosN(context.Background(), "k", "v", 2).Rank(1).MaxLen(100).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"LPOS", "k", "v", "COUNT", int64(2), "RANK", int64(1), "MAXLEN", int64(100)})
}

// TestLMove pins LMOVE's two mandatory sides in source-then-destination order.
func TestLMove(t *testing.T) {
	term := &replyTerm{reply: "v"}
	_, err := newTypedClient(term).LMove(context.Background(), "src", "dst", Left, Right).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"LMOVE", "src", "dst", "LEFT", "RIGHT"})
}

// TestLMPop pins numkeys, the side word and the COUNT node.
func TestLMPop(t *testing.T) {
	term := &replyTerm{reply: []any{"b", []any{"v"}}}
	ki, err := newTypedClient(term).LMPop(context.Background(), Left, "a", "b").Count(1).Result()
	assert.Error(t, err).Nil()
	assert.That(t, ki).Equal(KeyItems{Key: "b", Items: []string{"v"}})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"LMPOP", 2, "a", "b", "LEFT", "COUNT", int64(1),
	})
}

// TestBLMPop pins the timeout first and the side after the keys.
func TestBLMPop(t *testing.T) {
	term := &replyTerm{reply: []any{"a", []any{"v"}}}
	_, err := newTypedClient(term).BLMPop(context.Background(), 1.5, Right, "a").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BLMPOP", 1.5, 1, "a", "RIGHT"})
}

// TestBLPop pins the keys-then-timeout order and the [key, value] reply.
func TestBLPop(t *testing.T) {
	term := &replyTerm{reply: []any{"a", "v"}}
	kv, err := newTypedClient(term).BLPop(context.Background(), 1.5, "a", "b").Result()
	assert.Error(t, err).Nil()
	assert.That(t, kv).Equal(KeyValue{Key: "a", Value: "v"})
	assert.Slice(t, term.argv[0]).Equal([]any{"BLPOP", "a", "b", 1.5})
}

// TestBRPop pins BRPOP's command word and argument order.
func TestBRPop(t *testing.T) {
	term := &replyTerm{reply: []any{"a", "v"}}
	_, err := newTypedClient(term).BRPop(context.Background(), 1.5, "a").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BRPOP", "a", 1.5})
}

// TestBRPopLPush pins the trailing timeout.
func TestBRPopLPush(t *testing.T) {
	term := &replyTerm{reply: "v"}
	_, err := newTypedClient(term).BRPopLPush(context.Background(), "s", "d", 1.5).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BRPOPLPUSH", "s", "d", 1.5})
}

// TestBLMove pins the mandatory sides followed by the timeout.
func TestBLMove(t *testing.T) {
	term := &replyTerm{reply: "v"}
	_, err := newTypedClient(term).BLMove(context.Background(), "s", "d", Left, Right, 1.5).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BLMOVE", "s", "d", "LEFT", "RIGHT", 1.5})
}

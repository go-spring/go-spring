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

// TestSetConditions pins the Redis 8.0 IF* condition nodes.
func TestSetConditions(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	_, err := newTypedClient(term).Set(context.Background(), "k", "v").IfEq("old").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"SET", "k", "v", "IFEQ", "old"})

	term = &replyTerm{reply: "OK"}
	_, err = newTypedClient(term).Set(context.Background(), "k", "v").IfDne("digest").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"SET", "k", "v", "IFDNE", "digest"})
}

// TestLCS pins the plain and LEN forms.
func TestLCS(t *testing.T) {
	term := &replyTerm{reply: "abc"}
	v, err := newTypedClient(term).LCS(context.Background(), "a", "b").Result()
	assert.Error(t, err).Nil()
	assert.String(t, v).Equal("abc")

	term = &replyTerm{reply: int64(3)}
	n, err := newTypedClient(term).LCSLen(context.Background(), "a", "b").Result()
	assert.Error(t, err).Nil()
	assert.That(t, n).Equal(int64(3))
	assert.Slice(t, term.argv[0]).Equal([]any{"LCS", "a", "b", "LEN"})
}

// TestSubstr pins the legacy alias.
func TestSubstr(t *testing.T) {
	term := &replyTerm{reply: "bc"}
	_, err := newTypedClient(term).Substr(context.Background(), "k", 1, 2).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"SUBSTR", "k", int64(1), int64(2)})
}

// TestMSetEX pins the filled numkeys and the appended options.
func TestMSetEX(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	_, err := newTypedClient(term).MSetEX(context.Background(), "a", 1, "b", 2).Nx().KeepTTL().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"MSETEX", 2, "a", 1, "b", 2, "NX", "KEEPTTL",
	})
}

// TestDigest pins the Redis 8.4 digest command.
func TestDigest(t *testing.T) {
	term := &replyTerm{reply: "abcdef"}
	_, err := newTypedClient(term).Digest(context.Background(), "k").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"DIGEST", "k"})
}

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

// TestCopy pins COPY's option placement after both keys.
func TestCopy(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).Copy(context.Background(), "s", "d").Db(1).Replace().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"COPY", "s", "d", "DB", int64(1), "REPLACE"})
}

// TestUnlink pins UNLINK's variadic key list.
func TestUnlink(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).Unlink(context.Background(), "a", "b").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"UNLINK", "a", "b"})
}

// TestExpireTime pins the second-granularity command word.
func TestExpireTime(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).ExpireTime(context.Background(), "a").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"EXPIRETIME", "a"})
}

// TestPExpireTime pins the millisecond-granularity command word.
func TestPExpireTime(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).PExpireTime(context.Background(), "a").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"PEXPIRETIME", "a"})
}

// TestRandomKey pins that RANDOMKEY sends no arguments.
func TestRandomKey(t *testing.T) {
	term := &replyTerm{reply: "k"}
	_, err := newTypedClient(term).RandomKey(context.Background()).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"RANDOMKEY"})
}

// TestMove pins the destination database argument.
func TestMove(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).Move(context.Background(), "k", 1).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"MOVE", "k", int64(1)})
}

// TestObjectSubcommands pins the OBJECT subcommand words.
func TestObjectSubcommands(t *testing.T) {
	term := &replyTerm{replies: []any{"listpack", int64(1), int64(2), int64(3), []any{"ENCODING"}}}
	c := newTypedClient(term)

	_, err := c.ObjectEncoding(context.Background(), "k").Result()
	assert.Error(t, err).Nil()
	_, err = c.ObjectIdleTime(context.Background(), "k").Result()
	assert.Error(t, err).Nil()
	_, err = c.ObjectFreq(context.Background(), "k").Result()
	assert.Error(t, err).Nil()
	_, err = c.ObjectRefCount(context.Background(), "k").Result()
	assert.Error(t, err).Nil()
	_, err = c.ObjectHelp(context.Background()).Result()
	assert.Error(t, err).Nil()

	assert.Slice(t, term.argv[0]).Equal([]any{"OBJECT", "ENCODING", "k"})
	assert.Slice(t, term.argv[1]).Equal([]any{"OBJECT", "IDLETIME", "k"})
	assert.Slice(t, term.argv[2]).Equal([]any{"OBJECT", "FREQ", "k"})
	assert.Slice(t, term.argv[3]).Equal([]any{"OBJECT", "REFCOUNT", "k"})
	assert.Slice(t, term.argv[4]).Equal([]any{"OBJECT", "HELP"})
}

// TestRestore pins the option order after the payload.
func TestRestore(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	_, err := newTypedClient(term).Restore(context.Background(), "k", 0, "payload").
		Replace().Absttl().IdleTime(5).Freq(3).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"RESTORE", "k", int64(0), "payload", "REPLACE", "ABSTTL",
		"IDLETIME", int64(5), "FREQ", int64(3),
	})
}

// TestMigrate pins the option words after the timeout.
func TestMigrate(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	// Keys returns the plain command, so it is the terminal node: the chain
	// reads in wire order and nothing can follow KEYS.
	_, err := newTypedClient(term).Migrate(context.Background(), "host", 6379, "", 0, 1000).
		Copy().Replace().Keys("k1", "k2").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"MIGRATE", "host", int64(6379), "", int64(0), int64(1000),
		"COPY", "REPLACE", "KEYS", "k1", "k2",
	})
}

// TestScan pins the cursor plus MATCH/COUNT/TYPE.
func TestScan(t *testing.T) {
	term := &replyTerm{reply: []any{"7", []any{"k1", "k2"}}}
	sr, err := newTypedClient(term).Scan(context.Background(), 0).Match("k*").Count(10).Type("string").Result()
	assert.Error(t, err).Nil()
	assert.That(t, sr).Equal(ScanResult{Cursor: 7, Keys: []string{"k1", "k2"}})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"SCAN", uint64(0), "MATCH", "k*", "COUNT", int64(10), "TYPE", "string",
	})
}

// TestSort pins SORT's option nodes.
func TestSort(t *testing.T) {
	term := &replyTerm{reply: []any{"a", "b"}}
	_, err := newTypedClient(term).Sort(context.Background(), "k").
		By("w_*").Limit(0, 10).Get("#").Desc().Alpha().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"SORT", "k", "BY", "w_*", "LIMIT", int64(0), int64(10),
		"GET", "#", "DESC", "ALPHA",
	})
}

// TestSortRo pins the read-only command word.
func TestSortRo(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).SortRo(context.Background(), "k").Asc().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"SORT_RO", "k", "ASC"})
}

// TestSortStore pins STORE's placement and the integer reply.
func TestSortStore(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	n, err := newTypedClient(term).SortStore(context.Background()).From("k").To("d").By("w_*").Result()
	assert.Error(t, err).Nil()
	assert.That(t, n).Equal(int64(2))
	assert.Slice(t, term.argv[0]).Equal([]any{"SORT", "k", "STORE", "d", "BY", "w_*"})
}

// TestWait pins WAIT and WAITAOF's argument order and reply shape.
func TestWait(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	_, err := newTypedClient(term).Wait(context.Background(), 2, 100).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"WAIT", int64(2), int64(100)})

	term = &replyTerm{reply: []any{int64(1), int64(2)}}
	acks, err := newTypedClient(term).WaitAof(context.Background(), 1, 2, 100).Result()
	assert.Error(t, err).Nil()
	assert.That(t, acks).Equal([]int64{1, 2})
	assert.Slice(t, term.argv[0]).Equal([]any{"WAITAOF", int64(1), int64(2), int64(100)})
}

// TestDelex pins the Redis 8.4 conditional delete.
func TestDelex(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).Delex(context.Background(), "k").IfEq("v").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"DELEX", "k", "IFEQ", "v"})
}

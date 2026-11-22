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

// TestHMSet pins the legacy alias's command word and pair order.
func TestHMSet(t *testing.T) {
	term := &replyTerm{reply: "OK"}
	_, err := newTypedClient(term).HMSet(context.Background(), "k", "f", "v").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"HMSET", "k", "f", "v"})
}

// TestHRandField pins the three reply shapes of HRANDFIELD.
func TestHRandField(t *testing.T) {
	term := &replyTerm{reply: "f"}
	_, err := newTypedClient(term).HRandField(context.Background(), "k").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"HRANDFIELD", "k"})

	term = &replyTerm{reply: []any{"f1", "f2"}}
	_, err = newTypedClient(term).HRandFieldN(context.Background(), "k", 2).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"HRANDFIELD", "k", int64(2)})

	term = &replyTerm{reply: []any{"f1", "v1", "f2", "v2"}}
	kvs, err := newTypedClient(term).HRandFieldWithValues(context.Background(), "k", 2).Result()
	assert.Error(t, err).Nil()
	assert.That(t, len(kvs)).Equal(2)
	assert.That(t, kvs[1]).Equal(KeyValue{Key: "f2", Value: "v2"})
	assert.Slice(t, term.argv[0]).Equal([]any{"HRANDFIELD", "k", int64(2), "WITHVALUES"})
}

// TestHScan pins HSCAN's options including the 7.4 NOVALUES.
func TestHScan(t *testing.T) {
	term := &replyTerm{reply: []any{"0", []any{"f1", "f2"}}}
	sr, err := newTypedClient(term).HScan(context.Background(), "k", 0).Match("f*").Count(10).NoValues().Result()
	assert.Error(t, err).Nil()
	assert.That(t, sr.Cursor).Equal(uint64(0))
	assert.That(t, sr.Keys).Equal([]string{"f1", "f2"})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"HSCAN", "k", uint64(0), "MATCH", "f*", "COUNT", int64(10), "NOVALUES",
	})
}

// TestHExpire pins the flags spliced between the TTL and FIELDS.
func TestHExpire(t *testing.T) {
	term := &replyTerm{reply: []any{int64(1), int64(2)}}
	res, err := newTypedClient(term).HExpire(context.Background(), "k", 60).Nx().Gt().Fields("a", "b").Result()
	assert.Error(t, err).Nil()
	assert.That(t, res).Equal([]int64{1, 2})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"HEXPIRE", "k", int64(60), "NX", "GT", "FIELDS", 2, "a", "b",
	})
}

// TestHashFieldTTL pins the no-option field TTL commands.
func TestHashFieldTTL(t *testing.T) {
	term := &replyTerm{reply: []any{int64(1)}}
	c := newTypedClient(term)
	for _, call := range []func() ([]int64, error){
		func() ([]int64, error) { return c.HPExpire(context.Background(), "k", 10).Fields("a").Result() },
		func() ([]int64, error) { return c.HExpireAt(context.Background(), "k", 10).Fields("a").Result() },
		func() ([]int64, error) { return c.HPExpireAt(context.Background(), "k", 10).Fields("a").Result() },
		func() ([]int64, error) { return c.HPersist(context.Background(), "k", "a").Result() },
		func() ([]int64, error) { return c.HTTL(context.Background(), "k", "a").Result() },
		func() ([]int64, error) { return c.HPTTL(context.Background(), "k", "a").Result() },
		func() ([]int64, error) { return c.HExpireTime(context.Background(), "k", "a").Result() },
		func() ([]int64, error) { return c.HPExpireTime(context.Background(), "k", "a").Result() },
	} {
		_, err := call()
		assert.Error(t, err).Nil()
	}
	assert.Slice(t, term.argv[0]).Equal([]any{"HPEXPIRE", "k", int64(10), "FIELDS", 1, "a"})
	assert.Slice(t, term.argv[7]).Equal([]any{"HPEXPIRETIME", "k", "FIELDS", 1, "a"})
}

// TestHGetDel pins the FIELDS envelope.
func TestHGetDel(t *testing.T) {
	term := &replyTerm{reply: []any{"v", nil}}
	vals, err := newTypedClient(term).HGetDel(context.Background(), "k", "a", "b").Result()
	assert.Error(t, err).Nil()
	assert.That(t, len(vals)).Equal(2)
	assert.Slice(t, term.argv[0]).Equal([]any{"HGETDEL", "k", "FIELDS", 2, "a", "b"})
}

// TestHGetEx pins the expiry node landing before FIELDS.
func TestHGetEx(t *testing.T) {
	term := &replyTerm{reply: []any{"v"}}
	_, err := newTypedClient(term).HGetEx(context.Background(), "k").Ex(10).Fields("a").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"HGETEX", "k", "EX", int64(10), "FIELDS", 1, "a"})
}

// TestHSetEx pins the FNX/expiry nodes before FIELDS and the field count.
func TestHSetEx(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).HSetEx(context.Background(), "k").Fnx().Ex(10).Fields("a", 1, "b", 2).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"HSETEX", "k", "FNX", "EX", int64(10), "FIELDS", 2, "a", 1, "b", 2,
	})
}

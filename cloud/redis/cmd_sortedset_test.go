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

// TestZAddFlags pins that ZADD's flags land before the score/member pairs,
// where the command requires them, in call order.
func TestZAddFlags(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).ZAdd(context.Background(), "k").Nx().Ch().Add(1, "m").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZADD", "k", "NX", "CH", 1.0, "m"})
}

// TestZAddIncr pins the option-then-INCR-then-score/member order and the
// float64 answer.
func TestZAddIncr(t *testing.T) {
	term := &replyTerm{reply: "2.5"}
	n, err := newTypedClient(term).ZAddIncr(context.Background(), "k").Nx().Add(2.5, "m").Result()
	assert.Error(t, err).Nil()
	assert.That(t, n).Equal(2.5)
	assert.Slice(t, term.argv[0]).Equal([]any{"ZADD", "k", "NX", "INCR", 2.5, "m"})
}

// TestZRangeOptions pins REV and the paired LIMIT node.
func TestZRangeOptions(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).ZRange(context.Background(), "k", 0, -1).Rev().Limit(0, 5).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZRANGE", "k", int64(0), int64(-1), "REV", "LIMIT", int64(0), int64(5)})
}

// TestZRangeByScoreWithScores pins the WITHSCORES suffix and the LIMIT node on
// the by-score range.
func TestZRangeByScoreWithScores(t *testing.T) {
	term := &replyTerm{reply: []any{"m", "1.5"}}
	zs, err := newTypedClient(term).ZRangeByScoreWithScores(context.Background(), "k").Min("0").Max("10").Limit(0, 10).Result()
	assert.Error(t, err).Nil()
	assert.That(t, zs[0].Score).Equal(1.5)
	assert.Slice(t, term.argv[0]).Equal([]any{
		"ZRANGEBYSCORE", "k", "0", "10", "WITHSCORES", "LIMIT", int64(0), int64(10),
	})
}

// TestZRevRangeByLex pins that the reverse lex range sends max before min.
func TestZRevRangeByLex(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).ZRevRangeByLex(context.Background(), "k").Max("+inf").Min("-inf").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZREVRANGEBYLEX", "k", "+inf", "-inf"})
}

// TestZRevRangeByScore pins that the reverse score range sends max before min.
func TestZRevRangeByScore(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).ZRevRangeByScore(context.Background(), "k").Max("10").Min("0").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZREVRANGEBYSCORE", "k", "10", "0"})
}

// TestZRevRangeWithScores pins that a WITHSCORES reply scans into []ZItem.
func TestZRevRangeWithScores(t *testing.T) {
	term := &replyTerm{reply: []any{"m", "1.5"}}
	zs, err := newTypedClient(term).ZRevRangeWithScores(context.Background(), "k", 0, -1).Result()
	assert.Error(t, err).Nil()
	assert.That(t, len(zs)).Equal(1)
	assert.That(t, zs[0].Member).Equal("m")
	assert.That(t, zs[0].Score).Equal(1.5)
}

// TestZInterOptions pins the filled numkeys and the WEIGHTS/AGGREGATE nodes.
func TestZInterOptions(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).ZInter(context.Background(), []string{"a", "b"}).Weights(1, 2).Aggregate(Max).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"ZINTER", 2, "a", "b", "WEIGHTS", 1.0, 2.0, "AGGREGATE", "MAX",
	})
}

// TestZUnionWithScoresOptions pins numkeys plus WITHSCORES followed by the
// chainable option words.
func TestZUnionWithScoresOptions(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).ZUnionWithScores(context.Background(), []string{"a", "b"}).Weights(1).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"ZUNION", 2, "a", "b", "WITHSCORES", "WEIGHTS", 1.0,
	})
}

// TestZPopCount pins the optional count as a node after the key.
func TestZPopCount(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).ZPopMax(context.Background(), "k").Count(3).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZPOPMAX", "k", int64(3)})

	term = &replyTerm{reply: []any{}}
	_, err = newTypedClient(term).ZPopMin(context.Background(), "k").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZPOPMIN", "k"})
}

// TestZInterStore pins the destination/numkeys order and the option nodes.
func TestZInterStore(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	n, err := newTypedClient(term).ZInterStore(context.Background(), "d", []string{"a", "b"}).Weights(1, 2).Result()
	assert.Error(t, err).Nil()
	assert.That(t, n).Equal(int64(2))
	assert.Slice(t, term.argv[0]).Equal([]any{
		"ZINTERSTORE", "d", 2, "a", "b", "WEIGHTS", 1.0, 2.0,
	})
}

// TestZDiffStore pins the destination/numkeys order.
func TestZDiffStore(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).ZDiffStore(context.Background(), "d", []string{"a", "b"}).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZDIFFSTORE", "d", 2, "a", "b"})
}

// TestZInterCard pins numkeys and the LIMIT node.
func TestZInterCard(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).ZInterCard(context.Background(), []string{"a", "b"}).Limit(5).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZINTERCARD", 2, "a", "b", "LIMIT", int64(5)})
}

// TestZRangeStore pins the REV/LIMIT nodes after the bounds.
func TestZRangeStore(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	_, err := newTypedClient(term).ZRangeStore(context.Background()).To("d").From("s").Index(0, -1).Rev().Limit(0, 5).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"ZRANGESTORE", "d", "s", int64(0), int64(-1), "REV", "LIMIT", int64(0), int64(5),
	})
}

// TestZRangeStoreByScore pins the mode word after the bounds.
func TestZRangeStoreByScore(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).ZRangeStore(context.Background()).To("d").From("s").ByScore("0", "10").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZRANGESTORE", "d", "s", "0", "10", "BYSCORE"})
}

// TestZRangeStoreByLex pins the BYLEX mode word.
func TestZRangeStoreByLex(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).ZRangeStore(context.Background()).To("d").From("s").ByLex("[a", "[z").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZRANGESTORE", "d", "s", "[a", "[z", "BYLEX"})
}

// TestZScan pins the cursor and the scored-member reply shape.
func TestZScan(t *testing.T) {
	term := &replyTerm{reply: []any{"0", []any{"m", "1.5"}}}
	zr, err := newTypedClient(term).ZScan(context.Background(), "k", 0).Match("m*").Count(10).Result()
	assert.Error(t, err).Nil()
	assert.That(t, zr.Cursor).Equal(uint64(0))
	assert.That(t, zr.Items).Equal([]ZItem{{Member: "m", Score: 1.5}})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"ZSCAN", "k", uint64(0), "MATCH", "m*", "COUNT", int64(10),
	})
}

// TestZMPop pins numkeys, the MIN/MAX side and the COUNT node.
func TestZMPop(t *testing.T) {
	term := &replyTerm{reply: []any{"a", []any{"m", "1.5"}}}
	kz, err := newTypedClient(term).ZMPop(context.Background(), PopMin, []string{"a"}).Count(1).Result()
	assert.Error(t, err).Nil()
	assert.That(t, kz).Equal(KeyZItems{Key: "a", Items: []ZItem{{Member: "m", Score: 1.5}}})
	assert.Slice(t, term.argv[0]).Equal([]any{"ZMPOP", 1, "a", "MIN", "COUNT", int64(1)})
}

// TestBZMPop pins the timeout first and the side after the keys.
func TestBZMPop(t *testing.T) {
	term := &replyTerm{reply: []any{"a", []any{"m", "1.5"}}}
	_, err := newTypedClient(term).BZMPop(context.Background(), 1.5, PopMax, []string{"a"}).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BZMPOP", 1.5, 1, "a", "MAX"})
}

// TestBZPopMax pins the keys-then-timeout order and the [key, member, score]
// reply.
func TestBZPopMax(t *testing.T) {
	term := &replyTerm{reply: []any{"a", "m", "1.5"}}
	kz, err := newTypedClient(term).BZPopMax(context.Background(), 1.5, "a").Result()
	assert.Error(t, err).Nil()
	assert.That(t, kz).Equal(KeyZItem{Key: "a", Item: ZItem{Member: "m", Score: 1.5}})
	assert.Slice(t, term.argv[0]).Equal([]any{"BZPOPMAX", "a", 1.5})

	term = &replyTerm{reply: []any{"a", "m", "1.5"}}
	_, err = newTypedClient(term).BZPopMin(context.Background(), 1.5, "a").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"BZPOPMIN", "a", 1.5})
}

// TestZRangeByScore pins the forward Min/Max order plus LIMIT.
func TestZRangeByScore(t *testing.T) {
	term := &replyTerm{reply: []any{}}
	_, err := newTypedClient(term).ZRangeByScore(context.Background(), "k").Min("0").Max("10").Limit(0, 5).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"ZRANGEBYSCORE", "k", "0", "10", "LIMIT", int64(0), int64(5),
	})
}

// TestZRevRangeByScoreWithScores pins the high-to-low bounds and WITHSCORES
// landing after them.
func TestZRevRangeByScoreWithScores(t *testing.T) {
	term := &replyTerm{reply: []any{"m", "1.5"}}
	zs, err := newTypedClient(term).ZRevRangeByScoreWithScores(context.Background(), "k").Max("10").Min("0").Result()
	assert.Error(t, err).Nil()
	assert.That(t, zs[0].Score).Equal(1.5)
	assert.Slice(t, term.argv[0]).Equal([]any{"ZREVRANGEBYSCORE", "k", "10", "0", "WITHSCORES"})
}

// TestZBounds pins the Min/Max nodes on the int64 bounded commands.
func TestZBounds(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	_, err := newTypedClient(term).ZCount(context.Background(), "k").Min("0").Max("10").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZCOUNT", "k", "0", "10"})

	term = &replyTerm{reply: int64(1)}
	_, err = newTypedClient(term).ZRemRangeByScore(context.Background(), "k").Min("-inf").Max("(5").Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{"ZREMRANGEBYSCORE", "k", "-inf", "(5"})
}

// TestZRankWithScore pins ZRANK WITHSCORE and its RankScore reply shape.
func TestZRankWithScore(t *testing.T) {
	term := &replyTerm{reply: []any{int64(3), "2.5"}}
	rs, err := newTypedClient(term).ZRankWithScore(context.Background(), "k", "m").Result()
	assert.Error(t, err).Nil()
	assert.That(t, rs).Equal(RankScore{Rank: 3, Score: 2.5})
	assert.Slice(t, term.argv[0]).Equal([]any{"ZRANK", "k", "m", "WITHSCORE"})
}

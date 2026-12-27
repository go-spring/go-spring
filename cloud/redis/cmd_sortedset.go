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

// Sorted-set commands over the family client: the typed, chainable surface ported from
// the lvan100/redis design. Each method builds a [Cmd] through its [Commands]'s
// sink — the client executes on [Cmd.Result], a pipeline queues for its next
// Flush; [Cmd.Result] scans the reply into the typed value (see cmd.go).

package redis

import "context"

// Aggregate is how ZINTER/ZUNION combine the scores of a member present in
// more than one input set.
type Aggregate string

const (
	Sum Aggregate = "SUM"
	Min Aggregate = "MIN"
	Max Aggregate = "MAX"
)

// PopSide picks which end ZMPOP/BZMPOP pop from.
type PopSide string

const (
	PopMin PopSide = "MIN"
	PopMax PopSide = "MAX"
)

// CmdZAdd is the chainable form of ZADD: the chain emits the command's words
// in wire order — flags first, then score/member pairs through Add.
type CmdZAdd[T any] struct{ *Cmd[T] }

func (c CmdZAdd[T]) Nx() CmdZAdd[T] { c.opt("NX"); return c }
func (c CmdZAdd[T]) Xx() CmdZAdd[T] { c.opt("XX"); return c }
func (c CmdZAdd[T]) Gt() CmdZAdd[T] { c.opt("GT"); return c }
func (c CmdZAdd[T]) Lt() CmdZAdd[T] { c.opt("LT"); return c }
func (c CmdZAdd[T]) Ch() CmdZAdd[T] { c.opt("CH"); return c }

// Add appends one score/member pair. It is the required payload, so a ZADD
// without at least one Add is incomplete.
func (c CmdZAdd[T]) Add(score float64, member any) CmdZAdd[T] {
	c.opt(score, member)
	return c
}

// CmdZAddIncr is the chainable form of ZADD ... INCR: the flags still come
// first, and Add emits the INCR marker together with its score/member pair.
type CmdZAddIncr struct{ *Cmd[float64] }

func (c CmdZAddIncr) Nx() CmdZAddIncr { c.opt("NX"); return c }
func (c CmdZAddIncr) Xx() CmdZAddIncr { c.opt("XX"); return c }
func (c CmdZAddIncr) Gt() CmdZAddIncr { c.opt("GT"); return c }
func (c CmdZAddIncr) Lt() CmdZAddIncr { c.opt("LT"); return c }
func (c CmdZAddIncr) Ch() CmdZAddIncr { c.opt("CH"); return c }

func (c CmdZAddIncr) Add(score float64, member any) CmdZAddIncr {
	c.opt("INCR", score, member)
	return c
}

// CmdZSetOp is the chainable form of ZINTER/ZUNION/ZINTERSTORE/ZUNIONSTORE:
// WEIGHTS and AGGREGATE.
type CmdZSetOp[T any] struct{ *Cmd[T] }

func (c CmdZSetOp[T]) Weights(weights ...float64) CmdZSetOp[T] {
	args := make([]any, 0, len(weights)+1)
	args = append(args, "WEIGHTS")
	for _, w := range weights {
		args = append(args, w)
	}
	c.opt(args...)
	return c
}

func (c CmdZSetOp[T]) Aggregate(a Aggregate) CmdZSetOp[T] { c.opt("AGGREGATE", string(a)); return c }

// CmdZPop is the chainable form of ZPOPMAX/ZPOPMIN: the optional count is a
// node, since both forms answer the same []ZItem shape.
type CmdZPop struct{ *Cmd[[]ZItem] }

func (c CmdZPop) Count(v int64) CmdZPop { c.opt(v); return c }

// CmdZRange is the chainable form of the index range: REV and LIMIT.
type CmdZRange[T any] struct{ *Cmd[T] }

func (c CmdZRange[T]) Rev() CmdZRange[T] { c.opt("REV"); return c }

func (c CmdZRange[T]) Limit(offset, count int64) CmdZRange[T] {
	c.opt("LIMIT", offset, count)
	return c
}

// CmdZRangeByScore is the chainable form of the score/lex bounded ranges.
// Min and Max name the two bounds at the call site; the reverse entries take
// them high-to-low, matching the command (Max then Min).
type CmdZRangeByScore[T any] struct{ *Cmd[T] }

func (c CmdZRangeByScore[T]) Min(v string) CmdZRangeByScore[T] { c.opt(v); return c }
func (c CmdZRangeByScore[T]) Max(v string) CmdZRangeByScore[T] { c.opt(v); return c }

func (c CmdZRangeByScore[T]) Limit(offset, count int64) CmdZRangeByScore[T] {
	c.opt("LIMIT", offset, count)
	return c
}

// CmdZRangeByScoreWithScores is [CmdZRangeByScore]'s WITHSCORES counterpart.
// The mode word can only follow the two bounds, so it is appended once both
// Min and Max are set — whichever order the command addresses them in.
type CmdZRangeByScoreWithScores[T any] struct {
	*Cmd[T]
	bounds int
}

func (c CmdZRangeByScoreWithScores[T]) Min(v string) CmdZRangeByScoreWithScores[T] {
	return c.bound(v)
}

func (c CmdZRangeByScoreWithScores[T]) Max(v string) CmdZRangeByScoreWithScores[T] {
	return c.bound(v)
}

func (c CmdZRangeByScoreWithScores[T]) bound(v string) CmdZRangeByScoreWithScores[T] {
	c.opt(v)
	c.bounds++
	if c.bounds == 2 {
		c.opt("WITHSCORES")
	}
	return c
}

func (c CmdZRangeByScoreWithScores[T]) Limit(offset, count int64) CmdZRangeByScoreWithScores[T] {
	c.opt("LIMIT", offset, count)
	return c
}

// CmdZBounds is the chainable form of the int64-answering bounded commands
// (ZCOUNT, ZLEXCOUNT, ZREMRANGEBYSCORE, ZREMRANGEBYLEX): Min then Max.
type CmdZBounds struct{ *Cmd[int64] }

func (c CmdZBounds) Min(v string) CmdZBounds { c.opt(v); return c }
func (c CmdZBounds) Max(v string) CmdZBounds { c.opt(v); return c }

// CmdZInterCard is the chainable form of ZINTERCARD: Limit caps the counting
// work.
type CmdZInterCard struct{ *Cmd[int64] }

func (c CmdZInterCard) Limit(n int64) CmdZInterCard { c.opt("LIMIT", n); return c }

// CmdZRangeStore is the chainable form of ZRANGESTORE. To and From name the
// destination and source keys; exactly one of Index/ByScore/ByLex supplies the
// bounds and the mode word together.
type CmdZRangeStore struct{ *Cmd[int64] }

func (c CmdZRangeStore) To(destination string) CmdZRangeStore {
	c.WithWriteKeyPos(len(c.Args()))
	c.opt(destination)
	return c
}
func (c CmdZRangeStore) From(src string) CmdZRangeStore {
	c.WithKeyPos(len(c.Args()))
	c.opt(src)
	return c
}

func (c CmdZRangeStore) Index(start, stop int64) CmdZRangeStore {
	c.opt(start, stop)
	return c
}

// ByScore takes the score bounds low-to-high and appends the BYSCORE mode.
func (c CmdZRangeStore) ByScore(min, max string) CmdZRangeStore {
	c.opt(min, max, "BYSCORE")
	return c
}

// ByLex takes the lexicographic bounds low-to-high and appends the BYLEX mode.
func (c CmdZRangeStore) ByLex(min, max string) CmdZRangeStore {
	c.opt(min, max, "BYLEX")
	return c
}

func (c CmdZRangeStore) Rev() CmdZRangeStore { c.opt("REV"); return c }

func (c CmdZRangeStore) Limit(offset, count int64) CmdZRangeStore {
	c.opt("LIMIT", offset, count)
	return c
}

// CmdZScan is the chainable form of ZSCAN: MATCH and COUNT shape the walk.
type CmdZScan struct{ *Cmd[ZScanResult] }

func (c CmdZScan) Match(pattern string) CmdZScan { c.opt("MATCH", pattern); return c }
func (c CmdZScan) Count(n int64) CmdZScan        { c.opt("COUNT", n); return c }

// CmdZMPop is the chainable form of ZMPOP/BZMPOP: Count caps how many members
// are popped.
type CmdZMPop struct{ *Cmd[KeyZItems] }

func (c CmdZMPop) Count(n int64) CmdZMPop { c.opt("COUNT", n); return c }

// zsetArgs builds "numkeys key ..." from the key slice.
func zsetArgs(keys []string) []any {
	out := make([]any, 0, len(keys)+1)
	out = append(out, len(keys))
	for _, key := range keys {
		out = append(out, key)
	}
	return out
}

// ZAdd starts a ZADD: chain the optional flags, then one Add per score/member
// pair. The INCR form answers the new score rather than a count, so it has its
// own entry: [Commands.ZAddIncr].
func (x Commands) ZAdd(ctx context.Context, key string) *CmdZAdd[int64] {
	c := x.newCmd("ZADD", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdZAdd[int64]{Cmd: NewCmd[int64](ctx, c)}
}

// ZAddIncr starts a ZADD ... INCR and answers the new score; a condition that
// prevented the increment is a miss ([ErrNil]).
func (x Commands) ZAddIncr(ctx context.Context, key string) *CmdZAddIncr {
	c := x.newCmd("ZADD", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdZAddIncr{Cmd: NewCmd[float64](ctx, c)}
}

func (x Commands) ZCard(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("ZCARD", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// ZCount counts the members with scores between the Min and Max nodes.
func (x Commands) ZCount(ctx context.Context, key string) *CmdZBounds {
	c := x.newCmd("ZCOUNT", key)
	c.keyPos = keyPosFirst
	return &CmdZBounds{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) ZDiff(ctx context.Context, keys ...string) *Cmd[[]string] {
	c := x.newCmd("ZDIFF", zsetArgs(keys)...)
	c.keyPos = KeyPosRange(1, 1+len(keys))
	return NewCmd[[]string](ctx, c)
}

func (x Commands) ZDiffWithScores(ctx context.Context, keys ...string) *Cmd[[]ZItem] {
	argv := zsetArgs(keys)
	argv = append(argv, "WITHSCORES")
	c := x.newCmd("ZDIFF", argv...)
	c.keyPos = KeyPosRange(1, 1+len(keys))
	return NewCmd[[]ZItem](ctx, c)
}

// ZDiffStore stores the difference in dest.
func (x Commands) ZDiffStore(ctx context.Context, dest string, keys []string) *Cmd[int64] {
	argv := append([]any{dest}, zsetArgs(keys)...)
	c := x.newCmd("ZDIFFSTORE", argv...)
	c.keyPos = KeyPosStore(2 + len(keys))
	c.writeKeyPos = KeyPosAt(0)
	return NewCmd[int64](ctx, c)
}

func (x Commands) ZIncrBy(ctx context.Context, key string, increment float64, member string) *Cmd[float64] {
	c := x.newCmd("ZINCRBY", key, increment, member)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[float64](ctx, c)
}

// ZInter takes the keys as a slice and fills in numkeys; Weights and Aggregate
// are the optional chainable nodes.
func (x Commands) ZInter(ctx context.Context, keys []string) *CmdZSetOp[[]string] {
	c := x.newCmd("ZINTER", zsetArgs(keys)...)
	c.keyPos = KeyPosRange(1, 1+len(keys))
	return &CmdZSetOp[[]string]{Cmd: NewCmd[[]string](ctx, c)}
}

// ZInterCard counts the intersection's cardinality; Limit caps the work.
func (x Commands) ZInterCard(ctx context.Context, keys []string) *CmdZInterCard {
	c := x.newCmd("ZINTERCARD", zsetArgs(keys)...)
	c.keyPos = KeyPosRange(1, 1+len(keys))
	return &CmdZInterCard{Cmd: NewCmd[int64](ctx, c)}
}

// ZInterStore stores the intersection in dest; Weights and Aggregate are the
// optional nodes.
func (x Commands) ZInterStore(ctx context.Context, dest string, keys []string) *CmdZSetOp[int64] {
	argv := append([]any{dest}, zsetArgs(keys)...)
	c := x.newCmd("ZINTERSTORE", argv...)
	c.keyPos = KeyPosStore(2 + len(keys))
	c.writeKeyPos = KeyPosAt(0)
	return &CmdZSetOp[int64]{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) ZInterWithScores(ctx context.Context, keys []string) *CmdZSetOp[[]ZItem] {
	argv := zsetArgs(keys)
	argv = append(argv, "WITHSCORES")
	c := x.newCmd("ZINTER", argv...)
	c.keyPos = KeyPosRange(1, 1+len(keys))
	return &CmdZSetOp[[]ZItem]{Cmd: NewCmd[[]ZItem](ctx, c)}
}

// ZLexCount counts the members with lexicographic bounds between Min and Max.
func (x Commands) ZLexCount(ctx context.Context, key string) *CmdZBounds {
	c := x.newCmd("ZLEXCOUNT", key)
	c.keyPos = keyPosFirst
	return &CmdZBounds{Cmd: NewCmd[int64](ctx, c)}
}

// ZMScore returns the scores of members in key. A missing member scans to 0,
// indistinguishable from a member whose score really is 0.
func (x Commands) ZMScore(ctx context.Context, key string, members ...string) *Cmd[[]float64] {
	args := []any{key}
	for _, member := range members {
		args = append(args, member)
	}
	c := x.newCmd("ZMSCORE", args...)
	c.keyPos = keyPosFirst
	return NewCmd[[]float64](ctx, c)
}

// ZMPop pops from the first non-empty sorted set among keys.
func (x Commands) ZMPop(ctx context.Context, side PopSide, keys []string) *CmdZMPop {
	argv := zsetArgs(keys)
	argv = append(argv, string(side))
	c := x.newCmd("ZMPOP", argv...)
	c.keyPos = KeyPosRange(1, len(argv)-1)
	c.writeKeyPos = KeyPosRange(1, len(argv)-1)
	return &CmdZMPop{Cmd: NewCmd[KeyZItems](ctx, c)}
}

func (x Commands) ZPopMax(ctx context.Context, key string) *CmdZPop {
	c := x.newCmd("ZPOPMAX", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdZPop{Cmd: NewCmd[[]ZItem](ctx, c)}
}

func (x Commands) ZPopMin(ctx context.Context, key string) *CmdZPop {
	c := x.newCmd("ZPOPMIN", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdZPop{Cmd: NewCmd[[]ZItem](ctx, c)}
}

func (x Commands) ZRandMember(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("ZRANDMEMBER", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

// ZRandMemberN takes a NEGATIVE count to allow repeated members.
func (x Commands) ZRandMemberN(ctx context.Context, key string, count int64) *Cmd[[]string] {
	c := x.newCmd("ZRANDMEMBER", key, count)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) ZRandMemberWithScores(ctx context.Context, key string, count int64) *Cmd[[]ZItem] {
	c := x.newCmd("ZRANDMEMBER", key, count, "WITHSCORES")
	c.keyPos = keyPosFirst
	return NewCmd[[]ZItem](ctx, c)
}

// ZRange is the INDEX form: start/stop are positions. Score or lexicographic
// bounds are not int64, so they are not expressible here — use
// [Commands.ZRangeByScore] / [Commands.ZRangeByLex] for those.
func (x Commands) ZRange(ctx context.Context, key string, start, stop int64) *CmdZRange[[]string] {
	c := x.newCmd("ZRANGE", key, start, stop)
	c.keyPos = keyPosFirst
	return &CmdZRange[[]string]{Cmd: NewCmd[[]string](ctx, c)}
}

// ZRangeByLex takes lexicographic bounds through Min and Max ("[" inclusive,
// "(" exclusive). It answers members only — the lex range ignores scores.
func (x Commands) ZRangeByLex(ctx context.Context, key string) *CmdZRangeByScore[[]string] {
	c := x.newCmd("ZRANGEBYLEX", key)
	c.keyPos = keyPosFirst
	return &CmdZRangeByScore[[]string]{Cmd: NewCmd[[]string](ctx, c)}
}

// ZRangeByScore takes score bounds as strings — "(" prefixes an exclusive
// bound, and "-inf"/"+inf" are accepted.
func (x Commands) ZRangeByScore(ctx context.Context, key string) *CmdZRangeByScore[[]string] {
	c := x.newCmd("ZRANGEBYSCORE", key)
	c.keyPos = keyPosFirst
	return &CmdZRangeByScore[[]string]{Cmd: NewCmd[[]string](ctx, c)}
}

// ZRangeByScoreWithScores is [Commands.ZRangeByScore] with WITHSCORES.
func (x Commands) ZRangeByScoreWithScores(ctx context.Context, key string) *CmdZRangeByScoreWithScores[[]ZItem] {
	c := x.newCmd("ZRANGEBYSCORE", key)
	c.keyPos = keyPosFirst
	return &CmdZRangeByScoreWithScores[[]ZItem]{Cmd: NewCmd[[]ZItem](ctx, c)}
}

// ZRangeStore starts a ZRANGESTORE: name the destination and source with To
// and From, then pick the range with Index, ByScore or ByLex.
func (x Commands) ZRangeStore(ctx context.Context) *CmdZRangeStore {
	c := x.newCmd("ZRANGESTORE")
	return &CmdZRangeStore{Cmd: NewCmd[int64](ctx, c)}
}

// ZRangeWithScores is [Commands.ZRange]'s WITHSCORES counterpart — same index
// bounds, same limit on BYSCORE/BYLEX (use the [ZItem] variants of the
// dedicated by-score/by-lex methods instead).
func (x Commands) ZRangeWithScores(ctx context.Context, key string, start, stop int64) *CmdZRange[[]ZItem] {
	c := x.newCmd("ZRANGE", key, start, stop, "WITHSCORES")
	c.keyPos = keyPosFirst
	return &CmdZRange[[]ZItem]{Cmd: NewCmd[[]ZItem](ctx, c)}
}

func (x Commands) ZRank(ctx context.Context, key, member string) *Cmd[int64] {
	c := x.newCmd("ZRANK", key, member)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// ZRankWithScore is ZRANK with the WITHSCORE option, answering the rank and
// the member's score together.
func (x Commands) ZRankWithScore(ctx context.Context, key, member string) *Cmd[RankScore] {
	c := x.newCmd("ZRANK", key, member, "WITHSCORE")
	c.keyPos = keyPosFirst
	return NewCmd[RankScore](ctx, c)
}

func (x Commands) ZRem(ctx context.Context, key string, members ...any) *Cmd[int64] {
	args := []any{key}
	for _, member := range members {
		args = append(args, member)
	}
	c := x.newCmd("ZREM", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// ZRemRangeByLex removes the members with lexicographic bounds between Min
// and Max.
func (x Commands) ZRemRangeByLex(ctx context.Context, key string) *CmdZBounds {
	c := x.newCmd("ZREMRANGEBYLEX", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdZBounds{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) ZRemRangeByRank(ctx context.Context, key string, start, stop int64) *Cmd[int64] {
	c := x.newCmd("ZREMRANGEBYRANK", key, start, stop)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// ZRemRangeByScore removes the members with scores between Min and Max.
func (x Commands) ZRemRangeByScore(ctx context.Context, key string) *CmdZBounds {
	c := x.newCmd("ZREMRANGEBYSCORE", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdZBounds{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) ZRevRange(ctx context.Context, key string, start, stop int64) *Cmd[[]string] {
	c := x.newCmd("ZREVRANGE", key, start, stop)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

// ZRevRangeByLex addresses its bounds high-to-low: call Max before Min, the
// opposite order from [Commands.ZRangeByLex].
func (x Commands) ZRevRangeByLex(ctx context.Context, key string) *CmdZRangeByScore[[]string] {
	c := x.newCmd("ZREVRANGEBYLEX", key)
	c.keyPos = keyPosFirst
	return &CmdZRangeByScore[[]string]{Cmd: NewCmd[[]string](ctx, c)}
}

// ZRevRangeByScore takes Max before Min, like [Commands.ZRevRangeByLex].
func (x Commands) ZRevRangeByScore(ctx context.Context, key string) *CmdZRangeByScore[[]string] {
	c := x.newCmd("ZREVRANGEBYSCORE", key)
	c.keyPos = keyPosFirst
	return &CmdZRangeByScore[[]string]{Cmd: NewCmd[[]string](ctx, c)}
}

// ZRevRangeByScoreWithScores takes Max before Min, like
// [Commands.ZRevRangeByScore].
func (x Commands) ZRevRangeByScoreWithScores(ctx context.Context, key string) *CmdZRangeByScoreWithScores[[]ZItem] {
	c := x.newCmd("ZREVRANGEBYSCORE", key)
	c.keyPos = keyPosFirst
	return &CmdZRangeByScoreWithScores[[]ZItem]{Cmd: NewCmd[[]ZItem](ctx, c)}
}

func (x Commands) ZRevRangeWithScores(ctx context.Context, key string, start, stop int64) *Cmd[[]ZItem] {
	c := x.newCmd("ZREVRANGE", key, start, stop, "WITHSCORES")
	c.keyPos = keyPosFirst
	return NewCmd[[]ZItem](ctx, c)
}

func (x Commands) ZRevRank(ctx context.Context, key, member string) *Cmd[int64] {
	c := x.newCmd("ZREVRANK", key, member)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// ZRevRankWithScore is ZREVRANK with the WITHSCORE option, answering the rank
// and the member's score together.
func (x Commands) ZRevRankWithScore(ctx context.Context, key, member string) *Cmd[RankScore] {
	c := x.newCmd("ZREVRANK", key, member, "WITHSCORE")
	c.keyPos = keyPosFirst
	return NewCmd[RankScore](ctx, c)
}

func (x Commands) ZScan(ctx context.Context, key string, cursor uint64) *CmdZScan {
	c := x.newCmd("ZSCAN", key, cursor)
	c.keyPos = keyPosFirst
	return &CmdZScan{Cmd: NewCmd[ZScanResult](ctx, c)}
}

func (x Commands) ZScore(ctx context.Context, key, member string) *Cmd[float64] {
	c := x.newCmd("ZSCORE", key, member)
	c.keyPos = keyPosFirst
	return NewCmd[float64](ctx, c)
}

// ZUnion takes the keys as a slice and fills in numkeys; Weights and Aggregate
// are the optional chainable nodes.
func (x Commands) ZUnion(ctx context.Context, keys []string) *CmdZSetOp[[]string] {
	c := x.newCmd("ZUNION", zsetArgs(keys)...)
	c.keyPos = KeyPosRange(1, 1+len(keys))
	return &CmdZSetOp[[]string]{Cmd: NewCmd[[]string](ctx, c)}
}

func (x Commands) ZUnionStore(ctx context.Context, dest string, keys []string) *CmdZSetOp[int64] {
	argv := append([]any{dest}, zsetArgs(keys)...)
	c := x.newCmd("ZUNIONSTORE", argv...)
	c.keyPos = KeyPosStore(2 + len(keys))
	c.writeKeyPos = KeyPosAt(0)
	return &CmdZSetOp[int64]{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) ZUnionWithScores(ctx context.Context, keys []string) *CmdZSetOp[[]ZItem] {
	argv := zsetArgs(keys)
	argv = append(argv, "WITHSCORES")
	c := x.newCmd("ZUNION", argv...)
	c.keyPos = KeyPosRange(1, 1+len(keys))
	return &CmdZSetOp[[]ZItem]{Cmd: NewCmd[[]ZItem](ctx, c)}
}

// BZMPop is the blocking ZMPop; timeout is in SECONDS.
func (x Commands) BZMPop(ctx context.Context, timeout float64, side PopSide, keys []string) *CmdZMPop {
	argv := append([]any{timeout}, zsetArgs(keys)...)
	argv = append(argv, string(side))
	c := x.newCmd("BZMPOP", argv...)
	c.keyPos = KeyPosRange(2, len(argv)-1)
	c.writeKeyPos = KeyPosRange(2, len(argv)-1)
	return &CmdZMPop{Cmd: NewCmd[KeyZItems](ctx, c)}
}

// BZPopMax blocks until a sorted set among keys has a member, answering
// [key, member, score]; a timeout is a miss ([ErrNil]).
func (x Commands) BZPopMax(ctx context.Context, timeout float64, keys ...string) *Cmd[KeyZItem] {
	args := make([]any, 0, len(keys)+1)
	for _, key := range keys {
		args = append(args, key)
	}
	args = append(args, timeout)
	c := x.newCmd("BZPOPMAX", args...)
	c.keyPos = KeyPosRange(0, len(args)-1)
	c.writeKeyPos = KeyPosRange(0, len(args)-1)
	return NewCmd[KeyZItem](ctx, c)
}

// BZPopMin is [Commands.BZPopMax]'s low-end counterpart.
func (x Commands) BZPopMin(ctx context.Context, timeout float64, keys ...string) *Cmd[KeyZItem] {
	args := make([]any, 0, len(keys)+1)
	for _, key := range keys {
		args = append(args, key)
	}
	args = append(args, timeout)
	c := x.newCmd("BZPOPMIN", args...)
	c.keyPos = KeyPosRange(0, len(args)-1)
	c.writeKeyPos = KeyPosRange(0, len(args)-1)
	return NewCmd[KeyZItem](ctx, c)
}

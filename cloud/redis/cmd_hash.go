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

// Hash commands over the family client: the typed, chainable surface ported from
// the lvan100/redis design. Each method builds a [Cmd] through its [Commands]'s
// sink — the client executes on [Cmd.Result], a pipeline queues for its next
// Flush; [Cmd.Result] scans the reply into the typed value (see cmd.go).

package redis

import "context"

// CmdHScan is the chainable form of HSCAN: MATCH/COUNT filter the walk,
// NoValues (Redis 7.4) asks for field names only.
type CmdHScan struct{ *Cmd[ScanResult] }

func (c CmdHScan) Match(pattern string) CmdHScan { c.opt("MATCH", pattern); return c }
func (c CmdHScan) Count(n int64) CmdHScan        { c.opt("COUNT", n); return c }
func (c CmdHScan) NoValues() CmdHScan            { c.opt("NOVALUES"); return c }

// CmdHashExpire is the chainable form of the per-field TTL setters: the chain
// emits the command's words in wire order — flags first, then Fields.
type CmdHashExpire struct{ *Cmd[[]int64] }

func (c CmdHashExpire) Nx() CmdHashExpire { c.opt("NX"); return c }
func (c CmdHashExpire) Xx() CmdHashExpire { c.opt("XX"); return c }
func (c CmdHashExpire) Gt() CmdHashExpire { c.opt("GT"); return c }
func (c CmdHashExpire) Lt() CmdHashExpire { c.opt("LT"); return c }

// Fields appends the FIELDS envelope with the required field list.
func (c CmdHashExpire) Fields(fields ...string) CmdHashExpire {
	c.opt(fieldsArgs(fields)...)
	return c
}

// CmdHGetEx is the chainable form of HGETEX (Redis 8.0): at most one
// expiration node, then Fields.
type CmdHGetEx struct{ *Cmd[[]any] }

func (c CmdHGetEx) Ex(sec int64) CmdHGetEx  { c.opt("EX", sec); return c }
func (c CmdHGetEx) Px(ms int64) CmdHGetEx   { c.opt("PX", ms); return c }
func (c CmdHGetEx) ExAt(ts int64) CmdHGetEx { c.opt("EXAT", ts); return c }
func (c CmdHGetEx) PxAt(ts int64) CmdHGetEx { c.opt("PXAT", ts); return c }
func (c CmdHGetEx) Persist() CmdHGetEx      { c.opt("PERSIST"); return c }

func (c CmdHGetEx) Fields(fields ...string) CmdHGetEx {
	c.opt(fieldsArgs(fields)...)
	return c
}

// CmdHSetEx is the chainable form of HSETEX (Redis 8.0): FNX/FXX gate the
// write, one expiration node applies to the fields, then Fields.
type CmdHSetEx struct{ *Cmd[int64] }

func (c CmdHSetEx) Fnx() CmdHSetEx          { c.opt("FNX"); return c }
func (c CmdHSetEx) Fxx() CmdHSetEx          { c.opt("FXX"); return c }
func (c CmdHSetEx) Ex(sec int64) CmdHSetEx  { c.opt("EX", sec); return c }
func (c CmdHSetEx) Px(ms int64) CmdHSetEx   { c.opt("PX", ms); return c }
func (c CmdHSetEx) ExAt(ts int64) CmdHSetEx { c.opt("EXAT", ts); return c }
func (c CmdHSetEx) PxAt(ts int64) CmdHSetEx { c.opt("PXAT", ts); return c }
func (c CmdHSetEx) KeepTTL() CmdHSetEx      { c.opt("KEEPTTL"); return c }

// Fields appends the FIELDS envelope with alternating field/value pairs; the
// count is filled in from the pairs.
func (c CmdHSetEx) Fields(pairs ...any) CmdHSetEx {
	args := make([]any, 0, len(pairs)+2)
	args = append(args, "FIELDS", len(pairs)/2)
	args = append(args, pairs...)
	c.opt(args...)
	return c
}

// fieldsArgs builds "FIELDS numfields field ...".
func fieldsArgs(fields []string) []any {
	out := make([]any, 0, len(fields)+2)
	out = append(out, "FIELDS", len(fields))
	for _, field := range fields {
		out = append(out, field)
	}
	return out
}

func (x Commands) HDel(ctx context.Context, key string, fields ...string) *Cmd[int64] {
	args := []any{key}
	for _, field := range fields {
		args = append(args, field)
	}
	c := x.newCmd("HDEL", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) HExists(ctx context.Context, key, field string) *Cmd[int64] {
	c := x.newCmd("HEXISTS", key, field)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// HExpire sets a TTL on hash fields in SECONDS; each field answers one of
// -2 (no field), 0 (condition not met), 1 (set), 2 (deleted).
func (x Commands) HExpire(ctx context.Context, key string, seconds int64) *CmdHashExpire {
	return x.hashExpire(ctx, "HEXPIRE", key, seconds)
}

// HExpireAt sets a TTL on hash fields at a UNIX timestamp in SECONDS.
func (x Commands) HExpireAt(ctx context.Context, key string, unixSeconds int64) *CmdHashExpire {
	return x.hashExpire(ctx, "HEXPIREAT", key, unixSeconds)
}

// HExpireTime reports each field's absolute expiration in SECONDS.
func (x Commands) HExpireTime(ctx context.Context, key string, fields ...string) *Cmd[[]int64] {
	c := x.newCmd("HEXPIRETIME", append([]any{key}, fieldsArgs(fields)...)...)
	c.keyPos = keyPosFirst
	return NewCmd[[]int64](ctx, c)
}

func (x Commands) HGet(ctx context.Context, key string, field string) *Cmd[string] {
	c := x.newCmd("HGET", key, field)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) HGetAll(ctx context.Context, key string) *Cmd[map[string]string] {
	c := x.newCmd("HGETALL", key)
	c.keyPos = keyPosFirst
	return NewCmd[map[string]string](ctx, c)
}

// HGetDel answers each field's value and deletes it (Redis 8.0); a missing
// field yields nil in its slot.
func (x Commands) HGetDel(ctx context.Context, key string, fields ...string) *Cmd[[]any] {
	c := x.newCmd("HGETDEL", append([]any{key}, fieldsArgs(fields)...)...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[[]any](ctx, c)
}

// HGetEx answers every requested field's value, optionally (re)setting their
// TTL (Redis 8.0).
func (x Commands) HGetEx(ctx context.Context, key string) *CmdHGetEx {
	c := x.newCmd("HGETEX", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdHGetEx{Cmd: NewCmd[[]any](ctx, c)}
}

func (x Commands) HIncrBy(ctx context.Context, key, field string, incr int64) *Cmd[int64] {
	c := x.newCmd("HINCRBY", key, field, incr)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) HIncrByFloat(ctx context.Context, key, field string, incr float64) *Cmd[float64] {
	c := x.newCmd("HINCRBYFLOAT", key, field, incr)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[float64](ctx, c)
}

func (x Commands) HKeys(ctx context.Context, key string) *Cmd[[]string] {
	c := x.newCmd("HKEYS", key)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) HLen(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("HLEN", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) HMGet(ctx context.Context, key string, fields ...string) *Cmd[[]any] {
	args := []any{key}
	for _, field := range fields {
		args = append(args, field)
	}
	c := x.newCmd("HMGET", args...)
	c.keyPos = keyPosFirst
	return NewCmd[[]any](ctx, c)
}

// HMSet is the legacy alias of [Commands.HSet], kept for compatibility.
func (x Commands) HMSet(ctx context.Context, key string, pairs ...any) *Cmd[string] {
	c := x.newCmd("HMSET", append([]any{key}, pairs...)...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

// HPExpire sets a TTL on hash fields in MILLISECONDS.
func (x Commands) HPExpire(ctx context.Context, key string, milliseconds int64) *CmdHashExpire {
	return x.hashExpire(ctx, "HPEXPIRE", key, milliseconds)
}

// HPExpireAt sets a TTL on hash fields at a UNIX timestamp in MILLISECONDS.
func (x Commands) HPExpireAt(ctx context.Context, key string, unixMilliseconds int64) *CmdHashExpire {
	return x.hashExpire(ctx, "HPEXPIREAT", key, unixMilliseconds)
}

// HPExpireTime reports each field's absolute expiration in MILLISECONDS.
func (x Commands) HPExpireTime(ctx context.Context, key string, fields ...string) *Cmd[[]int64] {
	c := x.newCmd("HPEXPIRETIME", append([]any{key}, fieldsArgs(fields)...)...)
	c.keyPos = keyPosFirst
	return NewCmd[[]int64](ctx, c)
}

// HPersist removes the TTL from hash fields, answering the same per-field
// codes as [Commands.HExpire].
func (x Commands) HPersist(ctx context.Context, key string, fields ...string) *Cmd[[]int64] {
	c := x.newCmd("HPERSIST", append([]any{key}, fieldsArgs(fields)...)...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[[]int64](ctx, c)
}

// HPTTL reports each field's remaining TTL in MILLISECONDS.
func (x Commands) HPTTL(ctx context.Context, key string, fields ...string) *Cmd[[]int64] {
	c := x.newCmd("HPTTL", append([]any{key}, fieldsArgs(fields)...)...)
	c.keyPos = keyPosFirst
	return NewCmd[[]int64](ctx, c)
}

// HRandField answers one random field; the counted forms answer []string or
// []KeyValue, so they are separate entries.
func (x Commands) HRandField(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("HRANDFIELD", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

// HRandFieldN takes a NEGATIVE count to allow repeated fields.
func (x Commands) HRandFieldN(ctx context.Context, key string, count int64) *Cmd[[]string] {
	c := x.newCmd("HRANDFIELD", key, count)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) HRandFieldWithValues(ctx context.Context, key string, count int64) *Cmd[[]KeyValue] {
	c := x.newCmd("HRANDFIELD", key, count, "WITHVALUES")
	c.keyPos = keyPosFirst
	return NewCmd[[]KeyValue](ctx, c)
}

func (x Commands) HScan(ctx context.Context, key string, cursor uint64) *CmdHScan {
	c := x.newCmd("HSCAN", key, cursor)
	c.keyPos = keyPosFirst
	return &CmdHScan{Cmd: NewCmd[ScanResult](ctx, c)}
}

// HSet takes field/value pairs verbatim; an odd count is a protocol error the
// server reports.
func (x Commands) HSet(ctx context.Context, key string, args ...any) *Cmd[int64] {
	c := x.newCmd("HSET", append([]any{key}, args...)...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// HSetEx sets alternating field/value pairs (Redis 8.0), optionally with one
// shared expiration; the field count is filled in.
func (x Commands) HSetEx(ctx context.Context, key string) *CmdHSetEx {
	c := x.newCmd("HSETEX", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdHSetEx{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) HSetNX(ctx context.Context, key, field string, value any) *Cmd[int64] {
	c := x.newCmd("HSETNX", key, field, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) HStrLen(ctx context.Context, key, field string) *Cmd[int64] {
	c := x.newCmd("HSTRLEN", key, field)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// HTTL reports each field's remaining TTL in SECONDS: -2 no field, -1 no TTL.
func (x Commands) HTTL(ctx context.Context, key string, fields ...string) *Cmd[[]int64] {
	c := x.newCmd("HTTL", append([]any{key}, fieldsArgs(fields)...)...)
	c.keyPos = keyPosFirst
	return NewCmd[[]int64](ctx, c)
}

func (x Commands) HVals(ctx context.Context, key string) *Cmd[[]string] {
	c := x.newCmd("HVALS", key)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) hashExpire(ctx context.Context, cmd, key string, t int64) *CmdHashExpire {
	c := x.newCmd(cmd, key, t)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdHashExpire{Cmd: NewCmd[[]int64](ctx, c)}
}

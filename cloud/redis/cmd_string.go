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

// String commands over the family client: the typed, chainable surface ported from
// the lvan100/redis design. Each method builds a [Cmd] through its [Commands]'s
// sink — the client executes on [Cmd.Result], a pipeline queues for its next
// Flush; [Cmd.Result] scans the reply into the typed value (see cmd.go).

package redis

import "context"

// CmdGet is the chainable form: option methods append to the argv, [Cmd.Result] executes.
// Ex is SECONDS, Px MILLISECONDS; ExAt/PxAt are UNIX timestamps in seconds and
// milliseconds respectively.
type CmdGet struct{ *Cmd[string] }

func (c CmdGet) Ex(sec int64) CmdGet  { c.opt("EX", sec); return c }
func (c CmdGet) Px(ms int64) CmdGet   { c.opt("PX", ms); return c }
func (c CmdGet) ExAt(ts int64) CmdGet { c.opt("EXAT", ts); return c }
func (c CmdGet) PxAt(ts int64) CmdGet { c.opt("PXAT", ts); return c }
func (c CmdGet) Persist() CmdGet      { c.opt("PERSIST"); return c }

// CmdSet is the chainable form: option methods append to the argv, [Cmd.Result] executes.
// Ex is SECONDS, Px MILLISECONDS; ExAt/PxAt are UNIX timestamps in seconds and
// milliseconds respectively. Nx/Xx gate the write, KeepTTL keeps the existing
// TTL, and Get returns the previous value (the plain SET reply is "OK").
type CmdSet struct{ *Cmd[string] }

func (c CmdSet) Ex(sec int64) CmdSet  { c.opt("EX", sec); return c }
func (c CmdSet) Px(ms int64) CmdSet   { c.opt("PX", ms); return c }
func (c CmdSet) ExAt(ts int64) CmdSet { c.opt("EXAT", ts); return c }
func (c CmdSet) PxAt(ts int64) CmdSet { c.opt("PXAT", ts); return c }
func (c CmdSet) Nx() CmdSet           { c.opt("NX"); return c }
func (c CmdSet) Xx() CmdSet           { c.opt("XX"); return c }
func (c CmdSet) KeepTTL() CmdSet      { c.opt("KEEPTTL"); return c }
func (c CmdSet) Get() CmdSet          { c.opt("GET"); return c }

// The IF* conditions (Redis 8.0) gate the write on the current value or its
// digest; they are alternatives to Nx/Xx.
func (c CmdSet) IfEq(v any) CmdSet          { c.opt("IFEQ", v); return c }
func (c CmdSet) IfNe(v any) CmdSet          { c.opt("IFNE", v); return c }
func (c CmdSet) IfDeq(digest string) CmdSet { c.opt("IFDEQ", digest); return c }
func (c CmdSet) IfDne(digest string) CmdSet { c.opt("IFDNE", digest); return c }

// CmdMSetEX is the chainable form of MSETEX (Redis 8.4): NX/XX gate the
// write, the EX/PX/EXAT/PXAT nodes set one shared expiration.
type CmdMSetEX struct{ *Cmd[string] }

func (c CmdMSetEX) Nx() CmdMSetEX           { c.opt("NX"); return c }
func (c CmdMSetEX) Xx() CmdMSetEX           { c.opt("XX"); return c }
func (c CmdMSetEX) Ex(sec int64) CmdMSetEX  { c.opt("EX", sec); return c }
func (c CmdMSetEX) Px(ms int64) CmdMSetEX   { c.opt("PX", ms); return c }
func (c CmdMSetEX) ExAt(ts int64) CmdMSetEX { c.opt("EXAT", ts); return c }
func (c CmdMSetEX) PxAt(ts int64) CmdMSetEX { c.opt("PXAT", ts); return c }
func (c CmdMSetEX) KeepTTL() CmdMSetEX      { c.opt("KEEPTTL"); return c }

func (x Commands) Append(ctx context.Context, key, value string) *Cmd[int64] {
	c := x.newCmd("APPEND", key, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) Decr(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("DECR", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) DecrBy(ctx context.Context, key string, decrement int64) *Cmd[int64] {
	c := x.newCmd("DECRBY", key, decrement)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// Digest answers the hexadecimal hash digest of the key's value (Redis 8.4),
// the same digest the IFDEQ/IFDNE conditions compare against.
func (x Commands) Digest(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("DIGEST", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) Get(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("GET", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) GetDel(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("GETDEL", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) GetEx(ctx context.Context, key string) *CmdGet {
	c := x.newCmd("GETEX", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdGet{Cmd: NewCmd[string](ctx, c)}
}

func (x Commands) GetRange(ctx context.Context, key string, start, end int64) *Cmd[string] {
	c := x.newCmd("GETRANGE", key, start, end)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) GetSet(ctx context.Context, key string, value any) *Cmd[string] {
	c := x.newCmd("GETSET", key, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) Incr(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("INCR", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) IncrBy(ctx context.Context, key string, value int64) *Cmd[int64] {
	c := x.newCmd("INCRBY", key, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) IncrByFloat(ctx context.Context, key string, value float64) *Cmd[float64] {
	c := x.newCmd("INCRBYFLOAT", key, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[float64](ctx, c)
}

// LCS answers the longest common subsequence of two keys as a string. The LEN
// and IDX forms answer different shapes, so they have their own entry:
// [Commands.LCSLen].
func (x Commands) LCS(ctx context.Context, key1, key2 string) *Cmd[string] {
	c := x.newCmd("LCS", key1, key2)
	c.keyPos = keyPosFirstTwo
	return NewCmd[string](ctx, c)
}

// LCSLen is LCS with LEN: the length of the common subsequence.
func (x Commands) LCSLen(ctx context.Context, key1, key2 string) *Cmd[int64] {
	c := x.newCmd("LCS", key1, key2, "LEN")
	c.keyPos = keyPosFirstTwo
	return NewCmd[int64](ctx, c)
}

func (x Commands) MGet(ctx context.Context, keys ...string) *Cmd[[]any] {
	args := make([]any, 0, len(keys))
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("MGET", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[[]any](ctx, c)
}

// MSet takes alternating key/value pairs verbatim; an odd count is a protocol
// error the server reports.
func (x Commands) MSet(ctx context.Context, args ...any) *Cmd[string] {
	c := x.newCmd("MSET", args...)
	c.keyPos = KeyPosEvery(len(args), 0, 2)
	c.writeKeyPos = KeyPosEvery(len(args), 0, 2)
	return NewCmd[string](ctx, c)
}

// MSetEX atomically sets alternating key/value pairs with one shared
// expiration (Redis 8.4); the number of keys is filled in.
func (x Commands) MSetEX(ctx context.Context, pairs ...any) *CmdMSetEX {
	argv := make([]any, 0, len(pairs)+1)
	argv = append(argv, len(pairs)/2)
	argv = append(argv, pairs...)
	c := x.newCmd("MSETEX", argv...)
	c.keyPos = KeyPosEvery(len(argv), 1, 2)
	c.writeKeyPos = KeyPosEvery(len(argv), 1, 2)
	return &CmdMSetEX{Cmd: NewCmd[string](ctx, c)}
}

// MSetNX takes alternating key/value pairs verbatim; an odd count is a
// protocol error the server reports.
func (x Commands) MSetNX(ctx context.Context, args ...any) *Cmd[int64] {
	c := x.newCmd("MSETNX", args...)
	c.keyPos = KeyPosEvery(len(args), 0, 2)
	c.writeKeyPos = KeyPosEvery(len(args), 0, 2)
	return NewCmd[int64](ctx, c)
}

// PSetEX sets value with a MILLISECOND TTL; see [Commands.SetEX] for seconds.
// NOTE: the Go parameter order is (key, value, expire), unlike the command's
// documented "PSETEX key milliseconds value" — the value comes first here.
func (x Commands) PSetEX(ctx context.Context, key string, value any, expire int64) *Cmd[string] {
	c := x.newCmd("PSETEX", key, expire, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) Set(ctx context.Context, key string, value any) *CmdSet {
	c := x.newCmd("SET", key, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdSet{Cmd: NewCmd[string](ctx, c)}
}

// SetEX sets value with a SECOND TTL; see [Commands.PSetEX] for milliseconds.
// NOTE: the Go parameter order is (key, value, expire), unlike the command's
// documented "SETEX key seconds value" — the value comes first here.
func (x Commands) SetEX(ctx context.Context, key string, value any, expire int64) *Cmd[string] {
	c := x.newCmd("SETEX", key, expire, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) SetNX(ctx context.Context, key string, value any) *Cmd[int64] {
	c := x.newCmd("SETNX", key, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) SetRange(ctx context.Context, key string, offset int64, value string) *Cmd[int64] {
	c := x.newCmd("SETRANGE", key, offset, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) StrLen(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("STRLEN", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// Substr is the legacy alias of [Commands.GetRange], kept for compatibility.
func (x Commands) Substr(ctx context.Context, key string, start, end int64) *Cmd[string] {
	c := x.newCmd("SUBSTR", key, start, end)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

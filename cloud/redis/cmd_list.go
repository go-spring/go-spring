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

// List commands over the family client: the typed, chainable surface ported from
// the lvan100/redis design. Each method builds a [Cmd] through its [Commands]'s
// sink — the client executes on [Cmd.Result], a pipeline queues for its next
// Flush; [Cmd.Result] scans the reply into the typed value (see cmd.go).

package redis

import "context"

// Side is one end of a list — the source/target vocabulary LMOVE requires for
// both ends.
type Side string

const (
	Left  Side = "LEFT"
	Right Side = "RIGHT"
)

// CmdLPos is the chainable form: option methods append to the argv, [Cmd.Result] executes.
// It answers the first match, so COUNT is not available (see [CmdLPosN]).
type CmdLPos struct{ *Cmd[int64] }

func (c CmdLPos) Rank(v int64) CmdLPos   { c.opt("RANK", v); return c }
func (c CmdLPos) MaxLen(v int64) CmdLPos { c.opt("MAXLEN", v); return c }

// CmdLPosN is the chainable form: option methods append to the argv, [Cmd.Result] executes.
// COUNT is fixed by the constructor — it is what makes the reply a slice — so
// it is not offered again as an option (a second COUNT is a syntax error).
type CmdLPosN struct{ *Cmd[[]int64] }

func (c CmdLPosN) Rank(v int64) CmdLPosN   { c.opt("RANK", v); return c }
func (c CmdLPosN) MaxLen(v int64) CmdLPosN { c.opt("MAXLEN", v); return c }

// CmdLMPop is the chainable form of LMPOP/BLMPOP: Count caps how many
// elements are popped.
type CmdLMPop struct{ *Cmd[KeyItems] }

func (c CmdLMPop) Count(n int64) CmdLMPop { c.opt("COUNT", n); return c }

func (x Commands) LIndex(ctx context.Context, key string, index int64) *Cmd[string] {
	c := x.newCmd("LINDEX", key, index)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) LInsertBefore(ctx context.Context, key string, pivot, value any) *Cmd[int64] {
	c := x.newCmd("LINSERT", key, "BEFORE", pivot, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) LInsertAfter(ctx context.Context, key string, pivot, value any) *Cmd[int64] {
	c := x.newCmd("LINSERT", key, "AFTER", pivot, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) LLen(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("LLEN", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// LMove takes both sides explicitly: LMOVE source destination LEFT|RIGHT
// LEFT|RIGHT has no default for either end, so leaving one out is a caller
// bug the type system can catch.
func (x Commands) LMove(ctx context.Context, source, destination string, from, to Side) *Cmd[string] {
	c := x.newCmd("LMOVE", source, destination, string(from), string(to))
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[string](ctx, c)
}

func (x Commands) LPop(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("LPOP", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) LPopN(ctx context.Context, key string, count int64) *Cmd[[]string] {
	c := x.newCmd("LPOP", key, count)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) LPos(ctx context.Context, key string, value any) *CmdLPos {
	c := x.newCmd("LPOS", key, value)
	c.keyPos = keyPosFirst
	return &CmdLPos{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) LPosN(ctx context.Context, key string, value any, count int64) *CmdLPosN {
	c := x.newCmd("LPOS", key, value, "COUNT", count)
	c.keyPos = keyPosFirst
	return &CmdLPosN{Cmd: NewCmd[[]int64](ctx, c)}
}

func (x Commands) LPush(ctx context.Context, key string, values ...any) *Cmd[int64] {
	args := []any{key}
	for _, value := range values {
		args = append(args, value)
	}
	c := x.newCmd("LPUSH", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) LPushX(ctx context.Context, key string, values ...any) *Cmd[int64] {
	args := []any{key}
	for _, value := range values {
		args = append(args, value)
	}
	c := x.newCmd("LPUSHX", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) LRange(ctx context.Context, key string, start, stop int64) *Cmd[[]string] {
	c := x.newCmd("LRANGE", key, start, stop)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) LRem(ctx context.Context, key string, count int64, value any) *Cmd[int64] {
	c := x.newCmd("LREM", key, count, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) LSet(ctx context.Context, key string, index int64, value any) *Cmd[string] {
	c := x.newCmd("LSET", key, index, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) LTrim(ctx context.Context, key string, start, stop int64) *Cmd[string] {
	c := x.newCmd("LTRIM", key, start, stop)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) RPop(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("RPOP", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) RPopN(ctx context.Context, key string, count int64) *Cmd[[]string] {
	c := x.newCmd("RPOP", key, count)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) RPopLPush(ctx context.Context, source, destination string) *Cmd[string] {
	c := x.newCmd("RPOPLPUSH", source, destination)
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[string](ctx, c)
}

func (x Commands) RPush(ctx context.Context, key string, values ...any) *Cmd[int64] {
	args := []any{key}
	for _, value := range values {
		args = append(args, value)
	}
	c := x.newCmd("RPUSH", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) RPushX(ctx context.Context, key string, values ...any) *Cmd[int64] {
	args := []any{key}
	for _, value := range values {
		args = append(args, value)
	}
	c := x.newCmd("RPUSHX", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// LMPop pops from the first non-empty list among keys, answering the key it
// took from and the elements (nil when every list is empty).
func (x Commands) LMPop(ctx context.Context, side Side, keys ...string) *CmdLMPop {
	args := make([]any, 0, len(keys)+2)
	args = append(args, len(keys))
	for _, key := range keys {
		args = append(args, key)
	}
	args = append(args, string(side))
	c := x.newCmd("LMPOP", args...)
	c.keyPos = KeyPosRange(1, len(args)-1)
	c.writeKeyPos = KeyPosRange(1, len(args)-1)
	return &CmdLMPop{Cmd: NewCmd[KeyItems](ctx, c)}
}

// BLMPop is the blocking LMPOP: timeout is in SECONDS (a fraction is allowed
// since 6.0).
func (x Commands) BLMPop(ctx context.Context, timeout float64, side Side, keys ...string) *CmdLMPop {
	args := make([]any, 0, len(keys)+3)
	args = append(args, timeout, len(keys))
	for _, key := range keys {
		args = append(args, key)
	}
	args = append(args, string(side))
	c := x.newCmd("BLMPOP", args...)
	c.keyPos = KeyPosRange(2, len(args)-1)
	c.writeKeyPos = KeyPosRange(2, len(args)-1)
	return &CmdLMPop{Cmd: NewCmd[KeyItems](ctx, c)}
}

// BLPop blocks until a list among keys has an element, answering its
// [key, value]; a timeout is a miss ([ErrNil]). timeout is in SECONDS.
func (x Commands) BLPop(ctx context.Context, timeout float64, keys ...string) *Cmd[KeyValue] {
	args := make([]any, 0, len(keys)+1)
	for _, key := range keys {
		args = append(args, key)
	}
	args = append(args, timeout)
	c := x.newCmd("BLPOP", args...)
	c.keyPos = KeyPosRange(0, len(args)-1)
	c.writeKeyPos = KeyPosRange(0, len(args)-1)
	return NewCmd[KeyValue](ctx, c)
}

// BRPop is [Commands.BLPop]'s right-end counterpart.
func (x Commands) BRPop(ctx context.Context, timeout float64, keys ...string) *Cmd[KeyValue] {
	args := make([]any, 0, len(keys)+1)
	for _, key := range keys {
		args = append(args, key)
	}
	args = append(args, timeout)
	c := x.newCmd("BRPOP", args...)
	c.keyPos = KeyPosRange(0, len(args)-1)
	c.writeKeyPos = KeyPosRange(0, len(args)-1)
	return NewCmd[KeyValue](ctx, c)
}

// BRPopLPush blocks until source has an element, moves it to destination and
// answers it; a timeout is a miss ([ErrNil]).
func (x Commands) BRPopLPush(ctx context.Context, source, destination string, timeout float64) *Cmd[string] {
	c := x.newCmd("BRPOPLPUSH", source, destination, timeout)
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[string](ctx, c)
}

// BLMove is the blocking [Commands.LMove]; timeout is in SECONDS.
func (x Commands) BLMove(ctx context.Context, source, destination string, from, to Side, timeout float64) *Cmd[string] {
	c := x.newCmd("BLMOVE", source, destination, string(from), string(to), timeout)
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[string](ctx, c)
}

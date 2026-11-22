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

// Set commands over the family client: the typed, chainable surface ported from
// the lvan100/redis design. Each method builds a [Cmd] through its [Commands]'s
// sink — the client executes on [Cmd.Result], a pipeline queues for its next
// Flush; [Cmd.Result] scans the reply into the typed value (see cmd.go).

package redis

import "context"

// CmdSInterCard is the chainable form: option methods append to the argv, [Cmd.Result] executes.
type CmdSInterCard struct{ *Cmd[int64] }

func (c CmdSInterCard) Limit(v int64) CmdSInterCard { c.opt("LIMIT", v); return c }

// CmdSScan is the chainable form of SSCAN: MATCH and COUNT shape the walk.
type CmdSScan struct{ *Cmd[ScanResult] }

func (c CmdSScan) Match(pattern string) CmdSScan { c.opt("MATCH", pattern); return c }
func (c CmdSScan) Count(n int64) CmdSScan        { c.opt("COUNT", n); return c }

func (x Commands) SAdd(ctx context.Context, key string, members ...any) *Cmd[int64] {
	c := x.newCmd("SADD", append([]any{key}, members...)...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) SCard(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("SCARD", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) SDiff(ctx context.Context, keys ...string) *Cmd[[]string] {
	var args []any
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("SDIFF", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[[]string](ctx, c)
}

func (x Commands) SDiffStore(ctx context.Context, destination string, keys ...string) *Cmd[int64] {
	args := []any{destination}
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("SDIFFSTORE", args...)
	c.keyPos = KeyPosAll(1 + len(keys))
	c.writeKeyPos = KeyPosAt(0)
	return NewCmd[int64](ctx, c)
}

func (x Commands) SInter(ctx context.Context, keys ...string) *Cmd[[]string] {
	var args []any
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("SINTER", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[[]string](ctx, c)
}

// SInterCard counts the intersection's cardinality; Limit caps the counting
// work (0 tells the server to count all, which is also what omitting LIMIT
// means).
func (x Commands) SInterCard(ctx context.Context, keys ...string) *CmdSInterCard {
	args := []any{len(keys)}
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("SINTERCARD", args...)
	c.keyPos = KeyPosRange(1, len(args))
	return &CmdSInterCard{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) SInterStore(ctx context.Context, destination string, keys ...string) *Cmd[int64] {
	args := []any{destination}
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("SINTERSTORE", args...)
	c.keyPos = KeyPosAll(1 + len(keys))
	c.writeKeyPos = KeyPosAt(0)
	return NewCmd[int64](ctx, c)
}

func (x Commands) SIsMember(ctx context.Context, key string, member any) *Cmd[int64] {
	c := x.newCmd("SISMEMBER", key, member)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) SMembers(ctx context.Context, key string) *Cmd[[]string] {
	c := x.newCmd("SMEMBERS", key)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) SMIsMember(ctx context.Context, key string, members ...any) *Cmd[[]int64] {
	args := []any{key}
	for _, member := range members {
		args = append(args, member)
	}
	c := x.newCmd("SMISMEMBER", args...)
	c.keyPos = keyPosFirst
	return NewCmd[[]int64](ctx, c)
}

func (x Commands) SMove(ctx context.Context, source, destination string, member any) *Cmd[int64] {
	c := x.newCmd("SMOVE", source, destination, member)
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

func (x Commands) SPop(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("SPOP", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) SPopN(ctx context.Context, key string, count int64) *Cmd[[]string] {
	c := x.newCmd("SPOP", key, count)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) SRandMember(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("SRANDMEMBER", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) SRandMemberN(ctx context.Context, key string, count int64) *Cmd[[]string] {
	c := x.newCmd("SRANDMEMBER", key, count)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

func (x Commands) SRem(ctx context.Context, key string, members ...any) *Cmd[int64] {
	args := []any{key}
	for _, member := range members {
		args = append(args, member)
	}
	c := x.newCmd("SREM", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) SUnion(ctx context.Context, keys ...string) *Cmd[[]string] {
	var args []any
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("SUNION", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[[]string](ctx, c)
}

func (x Commands) SUnionStore(ctx context.Context, destination string, keys ...string) *Cmd[int64] {
	args := []any{destination}
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("SUNIONSTORE", args...)
	c.keyPos = KeyPosAll(1 + len(keys))
	c.writeKeyPos = KeyPosAt(0)
	return NewCmd[int64](ctx, c)
}

func (x Commands) SScan(ctx context.Context, key string, cursor uint64) *CmdSScan {
	c := x.newCmd("SSCAN", key, cursor)
	c.keyPos = keyPosFirst
	return &CmdSScan{Cmd: NewCmd[ScanResult](ctx, c)}
}

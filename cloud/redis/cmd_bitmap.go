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

// Bitmap commands over the family client: the typed, chainable surface ported from
// the lvan100/redis design. Each method builds a [Cmd] through its [Commands]'s
// sink — the client executes on [Cmd.Result], a pipeline queues for its next
// Flush; [Cmd.Result] scans the reply into the typed value (see cmd.go).

package redis

import (
	"context"
	"strconv"
)

// CmdBitCount is the chainable form: option methods append to the argv, [Cmd.Result] executes.
// Range takes the two bounds together (the command accepts them only as a
// pair); Byte (the default) or Bit picks their unit.
type CmdBitCount struct{ *Cmd[int64] }

func (c CmdBitCount) Range(start, end int64) CmdBitCount { c.opt(start, end); return c }
func (c CmdBitCount) Byte() CmdBitCount                  { c.opt("BYTE"); return c }
func (c CmdBitCount) Bit() CmdBitCount                   { c.opt("BIT"); return c }

// CmdBitPos is the chainable form: option methods append to the argv, [Cmd.Result] executes.
// Start bounds the scan from one offset; Range takes the two bounds together,
// as the command accepts an end only alongside a start. Byte (the default) or
// Bit picks the unit.
type CmdBitPos struct{ *Cmd[int64] }

func (c CmdBitPos) Range(start, end int64) CmdBitPos { c.opt(start, end); return c }
func (c CmdBitPos) Start(v int64) CmdBitPos          { c.opt(v); return c }
func (c CmdBitPos) Byte() CmdBitPos                  { c.opt("BYTE"); return c }
func (c CmdBitPos) Bit() CmdBitPos                   { c.opt("BIT"); return c }

// OverflowMode is what BITFIELD does when a SET/INCRBY overflows its width.
type OverflowMode string

const (
	Wrap OverflowMode = "WRAP"
	Sat  OverflowMode = "SAT"
	Fail OverflowMode = "FAIL"
)

// BitFieldOffset is where a BITFIELD operation starts: either an absolute bit
// position ([OffsetAt]) or a multiple of the encoding width ([OffsetBy], the
// "#n" spelling). The zero value is bit offset 0.
type BitFieldOffset struct{ token any }

// OffsetAt is an absolute bit offset.
func OffsetAt(bit int64) BitFieldOffset {
	return BitFieldOffset{token: bit}
}

// OffsetBy is offset-by-n-field-widths: BITFIELD's "#n" spelling.
func OffsetBy(widths int64) BitFieldOffset {
	return BitFieldOffset{token: "#" + strconv.FormatInt(widths, 10)}
}

func (o BitFieldOffset) arg() any {
	if o.token == nil {
		return int64(0)
	}
	return o.token
}

// CmdBitField is the chainable form of BITFIELD. The answer holds one element
// per operation, nil where the value did not fit under FAIL.
type CmdBitField struct{ *Cmd[[]any] }

func (c CmdBitField) Get(encoding string, offset BitFieldOffset) CmdBitField {
	c.opt("GET", encoding, offset.arg())
	return c
}

func (c CmdBitField) Set(encoding string, offset BitFieldOffset, value int64) CmdBitField {
	c.opt("SET", encoding, offset.arg(), value)
	return c
}

func (c CmdBitField) IncrBy(encoding string, offset BitFieldOffset, increment int64) CmdBitField {
	c.opt("INCRBY", encoding, offset.arg(), increment)
	return c
}

func (c CmdBitField) Overflow(mode OverflowMode) CmdBitField {
	c.opt("OVERFLOW", string(mode))
	return c
}

// CmdBitFieldRo is the read-only BITFIELD: only GET operations are legal.
type CmdBitFieldRo struct{ *Cmd[[]any] }

func (c CmdBitFieldRo) Get(encoding string, offset BitFieldOffset) CmdBitFieldRo {
	c.opt("GET", encoding, offset.arg())
	return c
}

func (x Commands) BitCount(ctx context.Context, key string) *CmdBitCount {
	c := x.newCmd("BITCOUNT", key)
	c.keyPos = keyPosFirst
	return &CmdBitCount{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) BitAnd(ctx context.Context, destKey string, keys ...string) *Cmd[int64] {
	args := []any{"AND", destKey}
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("BITOP", args...)
	c.keyPos = KeyPosRange(1, len(args))
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

func (x Commands) BitOr(ctx context.Context, destKey string, keys ...string) *Cmd[int64] {
	args := []any{"OR", destKey}
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("BITOP", args...)
	c.keyPos = KeyPosRange(1, len(args))
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

func (x Commands) BitXor(ctx context.Context, destKey string, keys ...string) *Cmd[int64] {
	args := []any{"XOR", destKey}
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("BITOP", args...)
	c.keyPos = KeyPosRange(1, len(args))
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

func (x Commands) BitNot(ctx context.Context, destKey string, key string) *Cmd[int64] {
	args := []any{"NOT", destKey, key}
	c := x.newCmd("BITOP", args...)
	c.keyPos = KeyPosRange(1, len(args))
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

func (x Commands) BitField(ctx context.Context, key string) *CmdBitField {
	c := x.newCmd("BITFIELD", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdBitField{Cmd: NewCmd[[]any](ctx, c)}
}

func (x Commands) BitFieldRo(ctx context.Context, key string) *CmdBitFieldRo {
	c := x.newCmd("BITFIELD_RO", key)
	c.keyPos = keyPosFirst
	return &CmdBitFieldRo{Cmd: NewCmd[[]any](ctx, c)}
}

func (x Commands) BitPos(ctx context.Context, key string, bit int64) *CmdBitPos {
	c := x.newCmd("BITPOS", key, bit)
	c.keyPos = keyPosFirst
	return &CmdBitPos{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) GetBit(ctx context.Context, key string, offset int64) *Cmd[int64] {
	c := x.newCmd("GETBIT", key, offset)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) SetBit(ctx context.Context, key string, offset int64, value int64) *Cmd[int64] {
	c := x.newCmd("SETBIT", key, offset, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

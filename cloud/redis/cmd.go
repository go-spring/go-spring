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

// cmd.go is the machinery behind the per-family command files (cmd_string.go,
// cmd_hash.go, ...): the reply types those files answer in (ZItem, ScanResult,
// ...), the KeyPos* key-position vocabulary, the generic [Cmd] — a built
// command awaiting execution — and [Scan], the generic reply converter.
// Generics replace the per-type replier zoo the source design needed: one
// [Cmd] type covers every reply shape, and the compiler proves the scan at
// the call site.

package redis

import (
	"context"
	"fmt"
	"strconv"
)

// ZItem is one sorted-set member with its score.
type ZItem struct {
	Member any
	Score  float64
}

// RankScore is a sorted-set rank paired with that member's score — the reply
// of ZRANK/ZREVRANK with the WITHSCORE option.
type RankScore struct {
	Rank  int64
	Score float64
}

// KeyValue is a key paired with one value: BLPOP/BRPOP's [key, value] answer,
// and HRANDFIELD ... WITHVALUES' field/value shape.
type KeyValue struct {
	Key   string
	Value string
}

// KeyItems is a key paired with its elements: LMPOP/BLMPOP's
// [key, [element ...]] answer.
type KeyItems struct {
	Key   string
	Items []string
}

// KeyZItem is a key paired with one member/score: BZPOPMAX/BZPOPMIN's
// [key, member, score] answer.
type KeyZItem struct {
	Key  string
	Item ZItem
}

// KeyZItems is a key paired with scored members: ZMPOP/BZMPOP's
// [key, [member, score, ...]] answer.
type KeyZItems struct {
	Key   string
	Items []ZItem
}

// ScanResult is the cursor/elements pair that SCAN, HSCAN and SSCAN answer. The
// cursor is an opaque unsigned value: pass 0 to start and stop when it comes
// back 0.
type ScanResult struct {
	Cursor uint64
	Keys   []string
}

// ZScanResult is ZSCAN's cursor/scored-members pair.
type ZScanResult struct {
	Cursor uint64
	Items  []ZItem
}

// GeoPos is one member's longitude/latitude position; GEOPOS answers nil for a
// member that does not exist.
type GeoPos struct {
	Lon float64
	Lat float64
}

// GeoLocation is one GEOSEARCH result carrying every detail: member,
// distance, geohash and position.
type GeoLocation struct {
	Member string
	Dist   float64
	Hash   int64
	Lon    float64
	Lat    float64
}

// Shared key sets for the fixed-arity commands. They are READ-ONLY: a command
// that grows its keys must use its own slice, never append to these.
var (
	keyPosFirst    = []int{0}    // one leading key: GET, SET, HGET, ...
	keyPosFirstTwo = []int{0, 1} // two leading keys: RENAME, LCS, COPY, ...
)

// The KeyPos* builders describe an argv's key positions for
// [CmdBase.WithKeyPos] / [CmdBase.WithWriteKeyPos] — the vocabulary the typed
// surface uses internally and a caller of [Client.NewCommand] uses for a
// command the typed surface does not cover.

// KeyPosAt returns a key set with the given positions — for irregular
// commands whose keys are not a run from zero.
func KeyPosAt(pos ...int) []int { return pos }

// KeyPosAll marks every one of the first n arguments — the "all variadic keys"
// shape: MGET, DEL, EXISTS, SINTER, ...
func KeyPosAll(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// KeyPosEvery marks every step-th argument among the first n, from start — the
// alternating key/value shape: MSET (step 2 from 0), MSETEX (step 2 from 1).
func KeyPosEvery(n, start, step int) []int {
	var out []int
	for i := start; i < n; i += step {
		out = append(out, i)
	}
	return out
}

// KeyPosRange marks the positions lo..hi-1 — the "keys sit between these
// bounds" shape: BLMPOP (after a timeout and a numkeys word).
func KeyPosRange(lo, hi int) []int {
	out := make([]int, 0, hi-lo)
	for i := lo; i < hi; i++ {
		out = append(out, i)
	}
	return out
}

// KeyPosStore marks a destination at 0 and the source keys that follow a
// numkeys word: argv = [dest, numkeys, key...].
func KeyPosStore(n int) []int {
	out := make([]int, 1, n)
	out[0] = 0
	for i := 2; i < n; i++ {
		out = append(out, i)
	}
	return out
}

// Commands is the typed command surface: the 200+ command methods (Get, Set,
// ZAdd, ...) live HERE, once, built around newCmd. The client embeds it
// (its commands run through the client's resolver on Result); a pipeline
// embeds it too (its commands queue for the next Flush) — one registration,
// two hosts.
//
// Two conventions hold across the surface:
//   - Integer replies are int64. Commands whose reply is a 0/1 outcome
//     (HEXISTS, SISMEMBER, SMOVE, SETNX, RENAMENX, ...) return that int64
//     verbatim rather than a bool; callers test it against 0.
//   - Multi-value arguments (MSET, MSETNX, HSET, ZADD) are taken verbatim as
//     alternating pairs/words; an odd or short list is reported by the server,
//     not rejected here.
type Commands struct {
	// newCmd creates a command's carrier and registers it with its host in one
	// step: a client returns its shared executor, a pipeline queues the carrier
	// and returns no executor (its Flush fills the answer). It is how one typed
	// command surface ([Commands]) serves both paths without duplication.
	newCmd func(cmd string, args ...any) *CmdBase
}

// CmdBase is a command's untyped whole: the words and the answer slot. It is
// the ONE carrier through the whole family — built by the typed command
// methods, routed by the interceptors and the governed cores, filled by the
// terminal that executes it (single) or by the batch that runs it (pipelined),
// and read typed by [Cmd.Result].
//
// The build ctx is deliberately NOT here: it rides the typed shell ([Cmd]) and
// Result hands it to the resolver explicitly. Only the deferred single-command
// path needs it — a pipeline runs on [Pipeline.Flush]'s ctx — and the untyped
// carrier is shared by both paths, so it must not carry state one of them never
// reads.
type CmdBase struct {
	cmd  string // the command word
	args []any  // the words after it
	// keyPos are the argument positions that are keys, declared by the same
	// code that builds args so the two cannot drift. nil when the command has
	// no key (PING, FLUSHDB, ...). Shared slices (keyPosFirst, ...) are
	// read-only; a command that grows its key set (MIGRATE ... KEYS,
	// SORT ... STORE) starts from nil or a private slice and appends each
	// position with [CmdBase.WithKeyPos] / [CmdBase.WithWriteKeyPos] as it
	// appends the corresponding argument.
	keyPos []int
	// writeKeyPos are the argument positions of the keys a command may leave
	// data on — its destination for SINTERSTORE/RENAME, all its keys for
	// SET/MSET, nil for a read or a command that keeps no key (DEL). A
	// post-execution policy (a TTL cap, a reaper) acts on exactly these.
	writeKeyPos []int
	// handle runs the command and fills its answer — the client's governed
	// chain for a single command, a stub answering [ErrPipelineNotFlushed]
	// for a pipeline command until its Flush fills the base.
	handle func(ctx context.Context, b *CmdBase)
	reply  any   // the raw reply, once answered
	err    error // the answer's error, once answered
	done   bool
}

// Cmd returns the command word.
func (b *CmdBase) Cmd() string { return b.cmd }

// Args returns the words after the command, for inspection and for the
// terminal to send. It is read-only: a layer that needs to change a word goes
// through [CmdBase.SetArg] rather than mutating the returned slice.
func (b *CmdBase) Args() []any { return b.args }

// SetArg replaces the word at position i — the positional rewrite a key
// prefix/suffix uses: walk [CmdBase.KeyPos] and set each. i must be a
// valid argument position. The command word itself is NOT writable: changing
// which operation a command is would silently turn one call into another.
//
// It rewrites in place, so the argv's length and the key positions stay valid
// and nothing is allocated.
func (b *CmdBase) SetArg(i int, v any) { b.args[i] = v }

// opt appends raw option words — the machinery behind the chainable option
// methods (Ex, Nx, Start, ...).
func (b *CmdBase) opt(v ...any) {
	b.args = append(b.args, v...)
}

// WithKeyPos declares argument positions that are keys — what a key-rewriting
// layer sees through [CmdBase.KeyPos]. It ACCUMULATES: a second call adds
// positions to the first's, and the positions live in a slice the carrier
// owns (the caller's slice is never aliased).
func (b *CmdBase) WithKeyPos(pos ...int) *CmdBase {
	b.keyPos = append(b.keyPos, pos...)
	return b
}

// WithWriteKeyPos declares the argument positions of the keys the command may
// leave data on — what a TTL or reaper policy sees through
// [CmdBase.WriteKeyPos]. A command that keeps no key omits it. A write key is
// also a key: the positions join [CmdBase.KeyPos] too. Like WithKeyPos it
// accumulates.
func (b *CmdBase) WithWriteKeyPos(pos ...int) *CmdBase {
	b.keyPos = append(b.keyPos, pos...)
	b.writeKeyPos = append(b.writeKeyPos, pos...)
	return b
}

// KeyPos returns the argument positions that are keys, or nil when the
// command has none. It is read-only for the same reason as [CmdBase.Args].
//
// Pattern arguments are NOT key positions: KEYS, SCAN/HSCAN/SSCAN/ZSCAN MATCH,
// and SORT BY/GET take globs, so a layer that rewrites keys does not rewrite
// them (doing so would need glob semantics, not a key prefix).
func (b *CmdBase) KeyPos() []int { return b.keyPos }

// WriteKeyPos returns the argument positions of the keys a command may
// leave data on — what a post-execution policy (a TTL cap, a reaper) should
// act on. It is nil for a read command.
func (b *CmdBase) WriteKeyPos() []int { return b.writeKeyPos }

// SetResult stores the command's answer — the terminal's fill on a single
// command, the batch's fill on a pipelined one, or a short-circuiting
// layer's canned answer.
func (b *CmdBase) SetResult(v any, err error) {
	b.reply, b.err, b.done = v, err, true
}

// Result ensures the command holds an answer and returns the raw pair. A
// client-built command runs its resolver — the full governed chain — on ctx; a
// pipeline-built command answers [ErrPipelineNotFlushed] until its Flush ran
// (the stub its [Pipeline.NewCommand] installed fills that).
// The typed reader is [Cmd.Result].
func (b *CmdBase) Result(ctx context.Context) (any, error) {
	if !b.done {
		b.handle(ctx, b)
	}
	return b.reply, b.err
}

// Cmd is a built command awaiting its answer: the typed shell over
// [CmdBase]. The typed command methods (Get, Set, ZAdd, ...) build one;
// chainable option methods (Ex, Nx, ...) append to its argv; [Cmd.Result]
// produces the reply — for a client-built command by executing it through
// the client's FULL governed chain (interceptors, identity, executor,
// addressing), for a pipeline-built one by reading the answer its Flush
// brought back.
//
// A Cmd is a single-answer slot: Result runs exactly one execution (a policy
// retry re-runs the terminal inside that one execution, never the
// interceptors) and further calls replay the same answer.
type Cmd[T any] struct {
	*CmdBase
	// ctx is the ctx the command was built with. It lives on the typed shell,
	// not on [CmdBase]: Result hands it to the resolver explicitly, so only the
	// deferred single-command path reads it.
	ctx context.Context
}

// NewCmd wraps a carrier into the typed shell. Pair it with
// [Client.NewCommand] for a typed command outside the typed surface:
//
//	v, err := redis.NewCmd[string](ctx, c.NewCommand("GET", "k")).Result()
//
// The carrier's own [CmdBase.Result] runs it; NewCmd adds only the typed scan
// and the build ctx.
func NewCmd[T any](ctx context.Context, b *CmdBase) *Cmd[T] {
	return &Cmd[T]{CmdBase: b, ctx: ctx}
}

// Result produces the command's answer, scanning the reply [CmdBase.Result]
// produced into T. A client-built command runs on the ctx it was built with,
// which Result hands to the resolver explicitly.
// On the single-command path a miss surfaces as [ErrNil] (see [CmdBase.Result]); in
// a batch it is a nil reply and scans to T's zero value instead (see
// [Pipeline.Flush]). Every other error passes through verbatim.
func (c *Cmd[T]) Result() (T, error) {
	return Scan[T](c.CmdBase.Result(c.ctx))
}

// Scan converts a redis reply into T, folding in a preceding error. Passing
// [CmdBase.Result]'s pair straight in is the intended use:
//
//	v, err := redis.Scan[string](c.NewCommand("GET", "k").Result(ctx))
//
// The drivers hand back a small set of shapes (string and []byte for bulk —
// redigo hands bulk replies back as []byte, a bare/test terminal may use string;
// int64 for integers; float64;
// []any for arrays), and Scan accepts either spelling for every target. A nil
// reply scans into T's zero value.
func Scan[T any](v any, err error) (T, error) {
	var zero T
	if err != nil {
		return zero, err
	}
	if v == nil {
		return zero, nil
	}
	switch any(zero).(type) {
	case string:
		s, err := scanString(v)
		return any(s).(T), err
	case []byte:
		if b, ok := v.([]byte); ok {
			return any(b).(T), nil
		}
		s, err := scanString(v)
		return any([]byte(s)).(T), err
	case int64:
		n, err := scanInt64(v)
		return any(n).(T), err
	case int:
		n, err := scanInt64(v)
		return any(int(n)).(T), err
	case float64:
		f, err := scanFloat64(v)
		return any(f).(T), err
	case bool:
		b, err := scanBool(v)
		return any(b).(T), err
	case []any:
		s, ok := v.([]any)
		if !ok {
			return zero, scanErr(v, "[]any")
		}
		return any(s).(T), nil
	case []string:
		s, err := scanSlice(v, scanString)
		return any(s).(T), err
	case []int64:
		s, err := scanSlice(v, scanInt64)
		return any(s).(T), err
	case []float64:
		s, err := scanSlice(v, scanFloat64)
		return any(s).(T), err
	case map[string]string:
		pairs, ok := v.([]any)
		if !ok {
			return zero, scanErr(v, "map[string]string")
		}
		if len(pairs)%2 != 0 {
			return zero, fmt.Errorf("redis: odd flat map reply (%d)", len(pairs))
		}
		m := make(map[string]string, len(pairs)/2)
		for i := 0; i < len(pairs); i += 2 {
			k, err := scanString(pairs[i])
			if err != nil {
				return zero, err
			}
			val, err := scanString(pairs[i+1])
			if err != nil {
				return zero, err
			}
			m[k] = val
		}
		return any(m).(T), nil
	case []ZItem:
		s, err := scanZItems(v)
		return any(s).(T), err
	case RankScore:
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return zero, scanErr(v, "RankScore")
		}
		rank, err := scanInt64(pair[0])
		if err != nil {
			return zero, err
		}
		score, err := scanFloat64(pair[1])
		if err != nil {
			return zero, err
		}
		return any(RankScore{Rank: rank, Score: score}).(T), nil
	case KeyValue:
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return zero, scanErr(v, "KeyValue")
		}
		k, err := scanString(pair[0])
		if err != nil {
			return zero, err
		}
		val, err := scanString(pair[1])
		if err != nil {
			return zero, err
		}
		return any(KeyValue{Key: k, Value: val}).(T), nil
	case []KeyValue:
		pairs, ok := v.([]any)
		if !ok || len(pairs)%2 != 0 {
			return zero, scanErr(v, "[]KeyValue")
		}
		out := make([]KeyValue, len(pairs)/2)
		for i := range out {
			k, err := scanString(pairs[i*2])
			if err != nil {
				return zero, err
			}
			val, err := scanString(pairs[i*2+1])
			if err != nil {
				return zero, err
			}
			out[i] = KeyValue{Key: k, Value: val}
		}
		return any(out).(T), nil
	case KeyItems:
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return zero, scanErr(v, "KeyItems")
		}
		k, err := scanString(pair[0])
		if err != nil {
			return zero, err
		}
		items, err := scanSlice(pair[1], scanString)
		if err != nil {
			return zero, err
		}
		return any(KeyItems{Key: k, Items: items}).(T), nil
	case KeyZItem:
		arr, ok := v.([]any)
		if !ok || len(arr) != 3 {
			return zero, scanErr(v, "KeyZItem")
		}
		k, err := scanString(arr[0])
		if err != nil {
			return zero, err
		}
		score, err := scanFloat64(arr[2])
		if err != nil {
			return zero, err
		}
		return any(KeyZItem{Key: k, Item: ZItem{Member: arr[1], Score: score}}).(T), nil
	case KeyZItems:
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return zero, scanErr(v, "KeyZItems")
		}
		k, err := scanString(pair[0])
		if err != nil {
			return zero, err
		}
		items, err := scanZItems(pair[1])
		if err != nil {
			return zero, err
		}
		return any(KeyZItems{Key: k, Items: items}).(T), nil
	case ScanResult:
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return zero, scanErr(v, "ScanResult")
		}
		cursor, err := scanUint64(pair[0])
		if err != nil {
			return zero, err
		}
		keys, err := scanSlice(pair[1], scanString)
		if err != nil {
			return zero, err
		}
		return any(ScanResult{Cursor: cursor, Keys: keys}).(T), nil
	case ZScanResult:
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return zero, scanErr(v, "ZScanResult")
		}
		cursor, err := scanUint64(pair[0])
		if err != nil {
			return zero, err
		}
		items, err := scanZItems(pair[1])
		if err != nil {
			return zero, err
		}
		return any(ZScanResult{Cursor: cursor, Items: items}).(T), nil
	case []GeoLocation:
		arr, ok := v.([]any)
		if !ok {
			return zero, scanErr(v, "[]GeoLocation")
		}
		out := make([]GeoLocation, len(arr))
		for i, e := range arr {
			parts, ok := e.([]any)
			if !ok || len(parts) != 4 {
				return zero, scanErr(e, "GeoLocation")
			}
			member, err := scanString(parts[0])
			if err != nil {
				return zero, err
			}
			dist, err := scanFloat64(parts[1])
			if err != nil {
				return zero, err
			}
			hash, err := scanInt64(parts[2])
			if err != nil {
				return zero, err
			}
			coord, ok := parts[3].([]any)
			if !ok || len(coord) != 2 {
				return zero, scanErr(parts[3], "coordinate pair")
			}
			lon, err := scanFloat64(coord[0])
			if err != nil {
				return zero, err
			}
			lat, err := scanFloat64(coord[1])
			if err != nil {
				return zero, err
			}
			out[i] = GeoLocation{Member: member, Dist: dist, Hash: hash, Lon: lon, Lat: lat}
		}
		return any(out).(T), nil
	case []*GeoPos:
		arr, ok := v.([]any)
		if !ok {
			return zero, scanErr(v, "[]*GeoPos")
		}
		out := make([]*GeoPos, len(arr))
		for i, e := range arr {
			if e == nil {
				continue
			}
			pair, ok := e.([]any)
			if !ok || len(pair) != 2 {
				return zero, scanErr(e, "GeoPos")
			}
			lon, err := scanFloat64(pair[0])
			if err != nil {
				return zero, err
			}
			lat, err := scanFloat64(pair[1])
			if err != nil {
				return zero, err
			}
			out[i] = &GeoPos{Lon: lon, Lat: lat}
		}
		return any(out).(T), nil
	default:
		return zero, scanErr(v, fmt.Sprintf("%T", zero))
	}
}

// scanZItems converts a flat [member, score, ...] array into scored items.
func scanZItems(v any) ([]ZItem, error) {
	pairs, ok := v.([]any)
	if !ok {
		return nil, scanErr(v, "zset pairs")
	}
	if len(pairs)%2 != 0 {
		return nil, fmt.Errorf("redis: odd flat zset reply (%d)", len(pairs))
	}
	items := make([]ZItem, len(pairs)/2)
	for i := range items {
		score, err := scanFloat64(pairs[i*2+1])
		if err != nil {
			return nil, err
		}
		items[i] = ZItem{Member: pairs[i*2], Score: score}
	}
	return items, nil
}

// scanSlice converts an array reply element-wise with the given converter.
func scanSlice[E any](v any, conv func(any) (E, error)) ([]E, error) {
	arr, ok := v.([]any)
	if !ok {
		return nil, scanErr(v, "array")
	}
	out := make([]E, len(arr))
	for i, e := range arr {
		val, err := conv(e)
		if err != nil {
			return nil, err
		}
		out[i] = val
	}
	return out, nil
}

// scanString accepts either bulk spelling.
func scanString(v any) (string, error) {
	switch r := v.(type) {
	case nil:
		return "", nil
	case string:
		return r, nil
	case []byte:
		return string(r), nil
	default:
		return "", scanErr(v, "string")
	}
}

// scanInt64 accepts an integer reply in any driver's spelling, including the
// numeric-string form (INCRBYFLOAT replies arrive as strings; some drivers
// deliver integers that way too).
func scanInt64(v any) (int64, error) {
	switch r := v.(type) {
	case nil:
		return 0, nil
	case int64:
		return r, nil
	case int:
		return int64(r), nil
	case float64:
		return int64(r), nil
	case string:
		return strconv.ParseInt(r, 10, 64)
	case []byte:
		return strconv.ParseInt(string(r), 10, 64)
	default:
		return 0, scanErr(v, "int64")
	}
}

// scanUint64 accepts an unsigned cursor reply in any spelling.
func scanUint64(v any) (uint64, error) {
	switch r := v.(type) {
	case nil:
		return 0, nil
	case uint64:
		return r, nil
	case int64:
		return uint64(r), nil
	case int:
		return uint64(r), nil
	case string:
		return strconv.ParseUint(r, 10, 64)
	case []byte:
		return strconv.ParseUint(string(r), 10, 64)
	default:
		return 0, scanErr(v, "uint64")
	}
}

// scanFloat64 accepts a float reply in any spelling.
func scanFloat64(v any) (float64, error) {
	switch r := v.(type) {
	case nil:
		return 0, nil
	case float64:
		return r, nil
	case int64:
		return float64(r), nil
	case int:
		return float64(r), nil
	case string:
		return strconv.ParseFloat(r, 64)
	case []byte:
		return strconv.ParseFloat(string(r), 64)
	default:
		return 0, scanErr(v, "float64")
	}
}

// scanBool reads a boolean-ish reply as a bool: the SETNX-style 1/0 integer,
// or SET's "OK" bulk string.
func scanBool(v any) (bool, error) {
	switch r := v.(type) {
	case nil:
		return false, nil
	case bool:
		return r, nil
	case int64:
		return r != 0, nil
	case int:
		return r != 0, nil
	case string:
		return r == "OK" || r == "1", nil
	case []byte:
		s := string(r)
		return s == "OK" || s == "1", nil
	default:
		return false, scanErr(v, "bool")
	}
}

// scanErr names a reply that cannot be the target type.
func scanErr(v any, want string) error {
	return fmt.Errorf("redis: reply %T is not %s", v, want)
}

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

// Key commands over the family client: the typed, chainable surface ported from
// the lvan100/redis design. Each method builds a [Cmd] through its [Commands]'s
// sink — the client executes on [Cmd.Result], a pipeline queues for its next
// Flush; [Cmd.Result] scans the reply into the typed value (see cmd.go).

package redis

import "context"

// CmdCopy is the chainable form: option methods append to the argv, [Cmd.Result] executes.
type CmdCopy struct{ *Cmd[int64] }

func (c CmdCopy) Db(v int64) CmdCopy { c.opt("DB", v); return c }
func (c CmdCopy) Replace() CmdCopy   { c.opt("REPLACE"); return c }

// CmdExpire is the chainable form shared by the four expiration setters
// (EXPIRE/PEXPIRE/EXPIREAT/PEXPIREAT): the same option set and the same
// int64 reply — the commands differ only in their word, which the carrier
// holds.
type CmdExpire struct{ *Cmd[int64] }

func (c CmdExpire) Nx() CmdExpire { c.opt("NX"); return c }
func (c CmdExpire) Xx() CmdExpire { c.opt("XX"); return c }
func (c CmdExpire) Gt() CmdExpire { c.opt("GT"); return c }
func (c CmdExpire) Lt() CmdExpire { c.opt("LT"); return c }

// CmdRestore is the chainable form of RESTORE.
type CmdRestore struct{ *Cmd[string] }

func (c CmdRestore) Replace() CmdRestore           { c.opt("REPLACE"); return c }
func (c CmdRestore) Absttl() CmdRestore            { c.opt("ABSTTL"); return c }
func (c CmdRestore) IdleTime(sec int64) CmdRestore { c.opt("IDLETIME", sec); return c }
func (c CmdRestore) Freq(freq int64) CmdRestore    { c.opt("FREQ", freq); return c }

// CmdMigrate is the chainable form of MIGRATE. KEYS consumes every remaining
// argument on the wire, so it returns the plain command: the type system makes
// it the last node you can chain.
type CmdMigrate struct{ *Cmd[string] }

func (c CmdMigrate) Copy() CmdMigrate                { c.opt("COPY"); return c }
func (c CmdMigrate) Replace() CmdMigrate             { c.opt("REPLACE"); return c }
func (c CmdMigrate) Auth(password string) CmdMigrate { c.opt("AUTH", password); return c }
func (c CmdMigrate) Auth2(user, password string) CmdMigrate {
	c.opt("AUTH2", user, password)
	return c
}

func (c CmdMigrate) Keys(keys ...string) *Cmd[string] {
	c.opt("KEYS")
	for _, k := range keys {
		c.WithKeyPos(len(c.Args()))
		c.opt(k)
	}
	return c.Cmd
}

// CmdScan is the chainable form of SCAN: MATCH and COUNT shape the walk, TYPE
// (6.0) narrows it to one type.
type CmdScan struct{ *Cmd[ScanResult] }

func (c CmdScan) Match(pattern string) CmdScan { c.opt("MATCH", pattern); return c }
func (c CmdScan) Count(n int64) CmdScan        { c.opt("COUNT", n); return c }
func (c CmdScan) Type(typ string) CmdScan      { c.opt("TYPE", typ); return c }

// CmdSort is the chainable form of SORT and SORT_RO: BY and GET may repeat,
// LIMIT takes its pair together, ASC/DESC/ALPHA are independent.
type CmdSort struct{ *Cmd[[]string] }

func (c CmdSort) By(pattern string) CmdSort  { c.opt("BY", pattern); return c }
func (c CmdSort) Get(pattern string) CmdSort { c.opt("GET", pattern); return c }
func (c CmdSort) Limit(offset, count int64) CmdSort {
	c.opt("LIMIT", offset, count)
	return c
}
func (c CmdSort) Asc() CmdSort   { c.opt("ASC"); return c }
func (c CmdSort) Desc() CmdSort  { c.opt("DESC"); return c }
func (c CmdSort) Alpha() CmdSort { c.opt("ALPHA"); return c }

// CmdSortStore is the chainable form of SORT ... STORE; the reply is the
// number of elements written, which is why it is a separate entry. From names
// the sorted key and To the destination.
type CmdSortStore struct{ *Cmd[int64] }

func (c CmdSortStore) From(key string) CmdSortStore {
	c.WithKeyPos(len(c.Args()))
	c.opt(key)
	return c
}
func (c CmdSortStore) To(dest string) CmdSortStore {
	c.opt("STORE")
	c.WithWriteKeyPos(len(c.Args()))
	c.opt(dest)
	return c
}
func (c CmdSortStore) By(pattern string) CmdSortStore  { c.opt("BY", pattern); return c }
func (c CmdSortStore) Get(pattern string) CmdSortStore { c.opt("GET", pattern); return c }
func (c CmdSortStore) Limit(offset, count int64) CmdSortStore {
	c.opt("LIMIT", offset, count)
	return c
}
func (c CmdSortStore) Asc() CmdSortStore   { c.opt("ASC"); return c }
func (c CmdSortStore) Desc() CmdSortStore  { c.opt("DESC"); return c }
func (c CmdSortStore) Alpha() CmdSortStore { c.opt("ALPHA"); return c }

// CmdDelex is the chainable form of DELEX (Redis 8.4): the IF* conditions
// gate the deletion on the current value or its digest.
type CmdDelex struct{ *Cmd[int64] }

func (c CmdDelex) IfEq(v any) CmdDelex          { c.opt("IFEQ", v); return c }
func (c CmdDelex) IfNe(v any) CmdDelex          { c.opt("IFNE", v); return c }
func (c CmdDelex) IfDeq(digest string) CmdDelex { c.opt("IFDEQ", digest); return c }
func (c CmdDelex) IfDne(digest string) CmdDelex { c.opt("IFDNE", digest); return c }

// Copy duplicates source to destination; Db selects the destination database
// and Replace overwrites an existing key.
func (x Commands) Copy(ctx context.Context, source, destination string) *CmdCopy {
	c := x.newCmd("COPY", source, destination)
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return &CmdCopy{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) Del(ctx context.Context, keys ...string) *Cmd[int64] {
	var args []any
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("DEL", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[int64](ctx, c)
}

// Delex removes key only when the condition holds (Redis 8.4).
func (x Commands) Delex(ctx context.Context, key string) *CmdDelex {
	c := x.newCmd("DELEX", key)
	c.keyPos = keyPosFirst
	return &CmdDelex{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) Dump(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("DUMP", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

func (x Commands) Exists(ctx context.Context, keys ...string) *Cmd[int64] {
	var args []any
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("EXISTS", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[int64](ctx, c)
}

// Expire sets a TTL in SECONDS; for millisecond precision use [Commands.PExpire].
func (x Commands) Expire(ctx context.Context, key string, expire int64) *CmdExpire {
	c := x.newCmd("EXPIRE", key, expire)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdExpire{Cmd: NewCmd[int64](ctx, c)}
}

// ExpireAt sets a TTL at a UNIX timestamp in SECONDS; see [Commands.PExpireAt]
// for milliseconds.
func (x Commands) ExpireAt(ctx context.Context, key string, expireAt int64) *CmdExpire {
	c := x.newCmd("EXPIREAT", key, expireAt)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdExpire{Cmd: NewCmd[int64](ctx, c)}
}

// ExpireTime reports the key's absolute expiration as a UNIX timestamp in
// SECONDS, -1 when it has no TTL, -2 when it does not exist.
func (x Commands) ExpireTime(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("EXPIRETIME", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) Keys(ctx context.Context, pattern string) *Cmd[[]string] {
	c := x.newCmd("KEYS", pattern)
	return NewCmd[[]string](ctx, c)
}

// Migrate atomically moves key (or the KEYS given) to another instance.
func (x Commands) Migrate(ctx context.Context, host string, port int64, key string, destinationDB, timeout int64) *CmdMigrate {
	c := x.newCmd("MIGRATE", host, port, key, destinationDB, timeout)
	c.keyPos = KeyPosAt(2)
	return &CmdMigrate{Cmd: NewCmd[string](ctx, c)}
}

// Move moves key to another logical database.
func (x Commands) Move(ctx context.Context, key string, db int64) *Cmd[int64] {
	c := x.newCmd("MOVE", key, db)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// The OBJECT subcommands each answer a different shape, so each has its own
// entry.
func (x Commands) ObjectEncoding(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("OBJECT", "ENCODING", key)
	c.keyPos = KeyPosAt(1)
	return NewCmd[string](ctx, c)
}

func (x Commands) ObjectIdleTime(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("OBJECT", "IDLETIME", key)
	c.keyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

func (x Commands) ObjectFreq(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("OBJECT", "FREQ", key)
	c.keyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

func (x Commands) ObjectRefCount(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("OBJECT", "REFCOUNT", key)
	c.keyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

// ObjectHelp lists the OBJECT subcommands and their arity.
func (x Commands) ObjectHelp(ctx context.Context) *Cmd[[]string] {
	c := x.newCmd("OBJECT", "HELP")
	return NewCmd[[]string](ctx, c)
}

func (x Commands) Persist(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("PERSIST", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// PExpire sets a TTL in MILLISECONDS; for second precision use [Commands.Expire].
func (x Commands) PExpire(ctx context.Context, key string, expire int64) *CmdExpire {
	c := x.newCmd("PEXPIRE", key, expire)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdExpire{Cmd: NewCmd[int64](ctx, c)}
}

// PExpireAt sets a TTL at a UNIX timestamp in MILLISECONDS; see
// [Commands.ExpireAt] for seconds.
func (x Commands) PExpireAt(ctx context.Context, key string, expireAt int64) *CmdExpire {
	c := x.newCmd("PEXPIREAT", key, expireAt)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdExpire{Cmd: NewCmd[int64](ctx, c)}
}

// PExpireTime reports the key's absolute expiration as a UNIX timestamp in
// MILLISECONDS, -1 when it has no TTL, -2 when it does not exist.
func (x Commands) PExpireTime(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("PEXPIRETIME", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// PTTL reports the remaining TTL in MILLISECONDS, -1 when it has no TTL, -2
// when it does not exist.
func (x Commands) PTTL(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("PTTL", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) RandomKey(ctx context.Context) *Cmd[string] {
	c := x.newCmd("RANDOMKEY")
	return NewCmd[string](ctx, c)
}

func (x Commands) Rename(ctx context.Context, key, newKey string) *Cmd[string] {
	c := x.newCmd("RENAME", key, newKey)
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[string](ctx, c)
}

func (x Commands) RenameNX(ctx context.Context, key, newKey string) *Cmd[int64] {
	c := x.newCmd("RENAMENX", key, newKey)
	c.keyPos = keyPosFirstTwo
	c.writeKeyPos = KeyPosAt(1)
	return NewCmd[int64](ctx, c)
}

// Restore creates key from a DUMP payload; ttl is in MILLISECONDS (0 keeps
// the key persistent).
func (x Commands) Restore(ctx context.Context, key string, ttl int64, value any) *CmdRestore {
	c := x.newCmd("RESTORE", key, ttl, value)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdRestore{Cmd: NewCmd[string](ctx, c)}
}

// Scan walks the keyspace; pass the previous result's Cursor, starting at 0,
// until it comes back as 0.
func (x Commands) Scan(ctx context.Context, cursor uint64) *CmdScan {
	return &CmdScan{Cmd: NewCmd[ScanResult](ctx, x.newCmd("SCAN", cursor))}
}

// Sort answers the elements in sorted order (numeric unless Alpha).
func (x Commands) Sort(ctx context.Context, key string) *CmdSort {
	c := x.newCmd("SORT", key)
	c.keyPos = keyPosFirst
	return &CmdSort{Cmd: NewCmd[[]string](ctx, c)}
}

// SortRo is the read-only SORT variant, safe on replicas.
func (x Commands) SortRo(ctx context.Context, key string) *CmdSort {
	c := x.newCmd("SORT_RO", key)
	c.keyPos = keyPosFirst
	return &CmdSort{Cmd: NewCmd[[]string](ctx, c)}
}

func (x Commands) SortStore(ctx context.Context) *CmdSortStore {
	c := x.newCmd("SORT")
	return &CmdSortStore{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) Touch(ctx context.Context, keys ...string) *Cmd[int64] {
	var args []any
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("TOUCH", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[int64](ctx, c)
}

// TTL reports the remaining TTL in SECONDS, -1 when it has no TTL, -2 when it
// does not exist.
func (x Commands) TTL(ctx context.Context, key string) *Cmd[int64] {
	c := x.newCmd("TTL", key)
	c.keyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

func (x Commands) Type(ctx context.Context, key string) *Cmd[string] {
	c := x.newCmd("TYPE", key)
	c.keyPos = keyPosFirst
	return NewCmd[string](ctx, c)
}

// Unlink removes keys like [Commands.Del] but reclaims their memory on a
// background thread instead of in the command.
func (x Commands) Unlink(ctx context.Context, keys ...string) *Cmd[int64] {
	var args []any
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("UNLINK", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[int64](ctx, c)
}

// Wait blocks until numreplicas replicas acknowledged the writes, answering
// how many did.
func (x Commands) Wait(ctx context.Context, numReplicas, timeout int64) *Cmd[int64] {
	c := x.newCmd("WAIT", numReplicas, timeout)
	return NewCmd[int64](ctx, c)
}

// WaitAof answers [local, replicas]: the fsync acknowledgements of the local
// and remote AOFs (Redis 7.2).
func (x Commands) WaitAof(ctx context.Context, numLocal, numReplicas, timeout int64) *Cmd[[]int64] {
	c := x.newCmd("WAITAOF", numLocal, numReplicas, timeout)
	return NewCmd[[]int64](ctx, c)
}

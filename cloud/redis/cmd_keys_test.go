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
	"slices"
	"testing"
)

// checkKeys asserts a command declares exactly want as its key positions and
// that every position addresses an existing argument.
func checkKeys(t *testing.T, name string, b *CmdBase, want ...int) {
	t.Helper()
	got := b.KeyPos()
	if !slices.Equal(got, want) {
		t.Fatalf("%s keys = %v, want %v (args=%v)", name, got, want, b.Args())
	}
	for _, i := range got {
		if i < 0 || i >= len(b.Args()) {
			t.Fatalf("%s key index %d out of range for %d args", name, i, len(b.Args()))
		}
	}
}

func TestKeySetHelpers(t *testing.T) {
	check := func(name string, got, want []int) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}
	check("KeyPosAll(0)", KeyPosAll(0), []int{})
	check("KeyPosAll(3)", KeyPosAll(3), []int{0, 1, 2})
	check("KeyPosEvery(6,0,2)", KeyPosEvery(6, 0, 2), []int{0, 2, 4})
	check("KeyPosEvery(6,1,2)", KeyPosEvery(6, 1, 2), []int{1, 3, 5})
	check("KeyPosAt(2,4)", KeyPosAt(2, 4), []int{2, 4})
	check("keyPosFirst", keyPosFirst, []int{0})
	check("keyPosFirstTwo", keyPosFirstTwo, []int{0, 1})
}

// TestKeySets_CommandsDeclareKeys pins the key positions of one representative
// per shape: single key, all-variadic, alternating pairs, leading pair, single
// leading key over trailing non-keys, and the two irregular builders.
func TestKeySets_CommandsDeclareKeys(t *testing.T) {
	c := newTypedClient(&replyTerm{reply: "OK"})
	ctx := context.Background()

	checkKeys(t, "GET", c.Get(ctx, "k").CmdBase, 0)
	checkKeys(t, "MGET", c.MGet(ctx, "a", "b", "c").CmdBase, 0, 1, 2)
	checkKeys(t, "MSET", c.MSet(ctx, "a", 1, "b", 2).CmdBase, 0, 2)
	checkKeys(t, "RENAME", c.Rename(ctx, "a", "b").CmdBase, 0, 1)
	checkKeys(t, "HSET", c.HSet(ctx, "h", "f", 1, "g", 2).CmdBase, 0)

	// MIGRATE host port key db timeout: the key rides at index 2; KEYS
	// appends its keys at the tail. A fresh builder per case — the chainable
	// methods mutate the command they are called on.
	checkKeys(t, "MIGRATE", c.Migrate(ctx, "host", 6379, "k", 0, 1000).CmdBase, 2)
	checkKeys(t, "MIGRATE KEYS", c.Migrate(ctx, "host", 6379, "k", 0, 1000).Keys("x", "y").CmdBase, 2, 6, 7)

	// SORT ... STORE: the source key and the destination are declared as the
	// chainable builder appends them.
	checkKeys(t, "SORT", c.SortStore(ctx).CmdBase)
	checkKeys(t, "SORT FROM", c.SortStore(ctx).From("k").CmdBase, 0)
	checkKeys(t, "SORT FROM STORE", c.SortStore(ctx).From("k").To("d").CmdBase, 0, 2)

	// A command with no key declares none.
	checkKeys(t, "RANDOMKEY", c.RandomKey(ctx).CmdBase)
}

// TestKeySets_TrickyLayouts covers commands whose keys are not simply the
// leading argument: an operator word first (BITOP), a numkeys word (LMPOP,
// ZUNIONSTORE, MSETEX), a trailing timeout/side (BLPOP, BZMPOP), OBJECT's
// subcommand word, and the builders that append keys in a chain.
func TestKeySets_TrickyLayouts(t *testing.T) {
	c := newTypedClient(&replyTerm{reply: "OK"})
	ctx := context.Background()

	checkKeys(t, "BITOP AND", c.BitAnd(ctx, "dest", "a", "b").CmdBase, 1, 2, 3)
	checkKeys(t, "LMPOP", c.LMPop(ctx, Right, "a", "b").CmdBase, 1, 2)
	checkKeys(t, "BLMPOP", c.BLMPop(ctx, 0, Right, "a", "b").CmdBase, 2, 3)
	checkKeys(t, "BLPOP", c.BLPop(ctx, 0, "a", "b").CmdBase, 0, 1)
	checkKeys(t, "SINTERCARD", c.SInterCard(ctx, "a", "b").CmdBase, 1, 2)
	checkKeys(t, "ZINTERCARD", c.ZInterCard(ctx, []string{"a", "b"}).CmdBase, 1, 2)
	checkKeys(t, "ZUNIONSTORE", c.ZUnionStore(ctx, "d", []string{"a", "b"}).CmdBase, 0, 2, 3)
	checkKeys(t, "ZDIFFSTORE", c.ZDiffStore(ctx, "d", []string{"a"}).CmdBase, 0, 2)
	checkKeys(t, "BZMPOP", c.BZMPop(ctx, 0, PopMin, []string{"a", "b"}).CmdBase, 2, 3)
	checkKeys(t, "BZPOPMAX", c.BZPopMax(ctx, 0, "a", "b").CmdBase, 0, 1)
	checkKeys(t, "MSETEX", c.MSetEX(ctx, "a", 1, "b", 2).CmdBase, 1, 3)
	checkKeys(t, "MSETNX", c.MSetNX(ctx, "a", 1, "b", 2).CmdBase, 0, 2)
	checkKeys(t, "PFMERGE", c.PFMerge(ctx, "d", "a", "b").CmdBase, 0, 1, 2)
	checkKeys(t, "OBJECT", c.ObjectEncoding(ctx, "k").CmdBase, 1)
	checkKeys(t, "GEOSEARCHSTORE", c.GeoSearchStore(ctx).To("d").Source("s").CmdBase, 0, 1)
	checkKeys(t, "ZRANGESTORE", c.ZRangeStore(ctx).To("d").From("s").Index(0, 1).CmdBase, 0, 1)

	// Other multi-key and dest+source shapes.
	checkKeys(t, "COPY", c.Copy(ctx, "s", "d").CmdBase, 0, 1)
	checkKeys(t, "RENAMENX", c.RenameNX(ctx, "a", "b").CmdBase, 0, 1)
	checkKeys(t, "LMOVE", c.LMove(ctx, "s", "d", Left, Right).CmdBase, 0, 1)
	checkKeys(t, "DEL", c.Del(ctx, "a", "b", "c").CmdBase, 0, 1, 2)
	checkKeys(t, "UNLINK", c.Unlink(ctx, "a", "b").CmdBase, 0, 1)
	checkKeys(t, "SDIFFSTORE", c.SDiffStore(ctx, "d", "a", "b").CmdBase, 0, 1, 2)
	checkKeys(t, "PFCOUNT", c.PFCount(ctx, "a", "b").CmdBase, 0, 1)
	checkKeys(t, "HDEL", c.HDel(ctx, "h", "f1", "f2").CmdBase, 0)
}

// TestWriteKeyPos pins which keys a write command may leave data on:
// all its keys by default, the destination only for store/move commands, and
// none for commands that delete or move the key away.
func TestWriteKeyPos(t *testing.T) {
	c := newTypedClient(&replyTerm{reply: "OK"})
	ctx := context.Background()

	if got := c.Get(ctx, "k").WriteKeyPos(); got != nil {
		t.Fatalf("GET write keys = %v, want nil (read)", got)
	}

	cases := []struct {
		name string
		b    *CmdBase
		want []int
	}{
		{"SET", c.Set(ctx, "k", "v").CmdBase, []int{0}},
		{"HDEL", c.HDel(ctx, "h", "f1", "f2").CmdBase, []int{0}},
		{"GETEX", c.GetEx(ctx, "k").CmdBase, []int{0}},        // modifies TTL, so it "writes"
		{"GETDEL", c.GetDel(ctx, "k").CmdBase, nil},           // deletes the key: nothing to cap
		{"DEL", c.Del(ctx, "a", "b").CmdBase, nil},            // declared none
		{"RENAME", c.Rename(ctx, "a", "b").CmdBase, []int{1}}, // destination only
		{"COPY", c.Copy(ctx, "a", "b").CmdBase, []int{1}},
		{"BITAND", c.BitAnd(ctx, "d", "a", "b").CmdBase, []int{1}},
		{"PFMERGE", c.PFMerge(ctx, "d", "a", "b").CmdBase, []int{0}},
		{"ZUNIONSTORE", c.ZUnionStore(ctx, "d", []string{"a", "b"}).CmdBase, []int{0}},
		{"GEOSEARCHSTORE", c.GeoSearchStore(ctx).To("d").Source("s").CmdBase, []int{0}},
		{"ZRANGESTORE", c.ZRangeStore(ctx).To("d").From("s").Index(0, 1).CmdBase, []int{0}},
		{"SORT STORE", c.SortStore(ctx).From("k").To("d").CmdBase, []int{2}},
	}
	for _, tc := range cases {
		if got := tc.b.WriteKeyPos(); !slices.Equal(got, tc.want) {
			t.Fatalf("%s write keys = %v, want %v (args=%v)", tc.name, got, tc.want, tc.b.Args())
		}
	}
}

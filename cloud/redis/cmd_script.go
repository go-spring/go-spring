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
	"crypto/sha1"
	"encoding/hex"
	"strings"
)

// scriptSHA returns the SHA1 hex Redis uses as a script's identity.
func scriptSHA(script string) string {
	sum := sha1.Sum([]byte(script))
	return hex.EncodeToString(sum[:])
}

// Eval runs a Lua script on the single-command path: it sends EVALSHA, falls
// back to EVAL (which caches the script on the server) when the server answers
// NOSCRIPT, and scans the reply into T like any typed command. keys declare the
// script's KEYS; args are its ARGV. It takes a [Client] rather than sitting on
// [Commands] because the fallback issues a second command, which a pipeline
// cannot do; run scripts on a client, not a pipeline.
func Eval[T any](ctx context.Context, c *Client, script string, keys []string, args ...any) *Cmd[T] {
	argv := func(first any) []any {
		out := make([]any, 0, 2+len(keys)+len(args))
		out = append(out, first, len(keys))
		for _, k := range keys {
			out = append(out, k)
		}
		out = append(out, args...)
		return out
	}
	keyPos := KeyPosRange(2, 2+len(keys))

	base := c.NewCommand("EVALSHA", argv(scriptSHA(script))...).WithKeyPos(keyPos...)
	run := base.handle
	base.handle = func(ctx context.Context, b *CmdBase) {
		run(ctx, b)
		if b.err == nil || !strings.Contains(b.err.Error(), "NOSCRIPT") {
			return
		}
		fallback := c.NewCommand("EVAL", argv(script)...).WithKeyPos(keyPos...)
		fallback.handle(ctx, fallback)
		b.SetResult(fallback.reply, fallback.err)
	}
	return NewCmd[T](ctx, base)
}

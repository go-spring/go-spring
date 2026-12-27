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

// HyperLogLog commands over the family client: the typed, chainable surface
// ported from the lvan100/redis design. Approximate cardinality with a fixed,
// tiny memory footprint.

package redis

import "context"

// PFAdd adds elements to the HyperLogLog; the answer is 1 when at least one
// register changed.
func (x Commands) PFAdd(ctx context.Context, key string, elements ...any) *Cmd[int64] {
	args := []any{key}
	args = append(args, elements...)
	c := x.newCmd("PFADD", args...)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return NewCmd[int64](ctx, c)
}

// PFCount estimates the cardinality of the union of the given keys.
func (x Commands) PFCount(ctx context.Context, keys ...string) *Cmd[int64] {
	args := make([]any, 0, len(keys))
	for _, key := range keys {
		args = append(args, key)
	}
	c := x.newCmd("PFCOUNT", args...)
	c.keyPos = KeyPosAll(len(keys))
	return NewCmd[int64](ctx, c)
}

// PFMerge merges the sources into destination.
func (x Commands) PFMerge(ctx context.Context, destination string, sources ...string) *Cmd[string] {
	args := []any{destination}
	for _, source := range sources {
		args = append(args, source)
	}
	c := x.newCmd("PFMERGE", args...)
	c.keyPos = KeyPosAll(1 + len(sources))
	c.writeKeyPos = KeyPosAt(0)
	return NewCmd[string](ctx, c)
}

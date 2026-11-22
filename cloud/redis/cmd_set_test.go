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
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// TestSScan pins the cursor plus MATCH/COUNT options.
func TestSScan(t *testing.T) {
	term := &replyTerm{reply: []any{"0", []any{"m1", "m2"}}}
	sr, err := newTypedClient(term).SScan(context.Background(), "k", 0).Match("m*").Count(10).Result()
	assert.Error(t, err).Nil()
	assert.That(t, sr).Equal(ScanResult{Cursor: 0, Keys: []string{"m1", "m2"}})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"SSCAN", "k", uint64(0), "MATCH", "m*", "COUNT", int64(10),
	})
}

// TestSInterCard pins numkeys first and LIMIT last.
func TestSInterCard(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	n, err := newTypedClient(term).SInterCard(context.Background(), "a", "b").Limit(10).Result()
	assert.Error(t, err).Nil()
	assert.That(t, n).Equal(int64(2))
	assert.Slice(t, term.argv[0]).Equal([]any{"SINTERCARD", 2, "a", "b", "LIMIT", int64(10)})
}

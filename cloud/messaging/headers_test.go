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

package messaging

import (
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

func TestNewMessageIDUniqueAndShaped(t *testing.T) {
	seen := make(map[string]struct{}, 1000)
	for range 1000 {
		id := NewMessageID()
		assert.String(t, id).Length(32)
		_, dup := seen[id]
		assert.That(t, dup).False()
		seen[id] = struct{}{}
	}
}

func TestEnsureMessageID(t *testing.T) {
	m := &Message{}
	EnsureMessageID(m)
	id1 := m.Header(HeaderMessageID)
	assert.That(t, id1 != "").True()

	// An existing id is never overwritten.
	m.SetHeader(HeaderMessageID, "my-own-id")
	EnsureMessageID(m)
	assert.String(t, m.Header(HeaderMessageID)).Equal("my-own-id")
}

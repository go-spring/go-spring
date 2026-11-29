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
	"go-spring.org/stdlib/randutil"
)

// HeaderMessageID is the message's unique id, set by the producer (see
// [NewMessageID]). At-least-once delivery makes consumer-side de-duplication a
// production must; a stable id is what it keys on. It is an ordinary header:
// every driver preserves it through a round-trip, and no driver maps it onto a
// broker-native id.
const HeaderMessageID = "message-id"

// NewMessageID returns a fresh unique message id for [HeaderMessageID]:
// 32 hex characters from 16 random bytes. It is not a UUID — it only has to
// be unique enough to key de-duplication.
func NewMessageID() string { return randutil.Hex(16) }

// EnsureMessageID stamps a fresh [NewMessageID] onto msg when its
// [HeaderMessageID] is empty, leaving an existing id untouched. Publishers call
// it before sending so every envelope carries a dedup key by default; a caller
// that owns the id (or deduplicates on a business key instead) just sets the
// header first and this is a no-op.
func EnsureMessageID(msg *Message) {
	if msg.Header(HeaderMessageID) == "" {
		msg.SetHeader(HeaderMessageID, NewMessageID())
	}
}

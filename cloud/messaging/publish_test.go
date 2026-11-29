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
	"context"
	"testing"

	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

func nopTerminal(context.Context, string, *Message) error { return nil }

// TestEnsureIDStampsMessage proves the EnsureID layer hydrates an id-less
// envelope before the terminal sees it.
func TestEnsureIDStampsMessage(t *testing.T) {
	msg := &Message{}
	assert.Error(t, PublishChain(nopTerminal, EnsureID)(context.Background(), "d", msg)).Nil()
	assert.That(t, msg.Header(HeaderMessageID) != "").True()
}

// TestLoadTestInjectsOnlyUnderLoad proves the marker reaches the envelope headers
// under synthetic load and is absent for real traffic.
func TestLoadTestInjectsOnlyUnderLoad(t *testing.T) {
	prop := traffic.NewDefaultPropagator(traffic.DefaultBinding())

	var normal *Message
	real := PublishChain(func(_ context.Context, _ string, msg *Message) error {
		normal = msg
		return nil
	}, LoadTest(prop))
	assert.Error(t, real(context.Background(), "d", &Message{})).Nil()
	assert.That(t, len(normal.Headers)).Equal(0)

	var shadowed *Message
	load := PublishChain(func(_ context.Context, _ string, msg *Message) error {
		shadowed = msg
		return nil
	}, LoadTest(prop))
	ctx := prop.WithKind(context.Background(), traffic.KindLoadTest)
	assert.Error(t, load(ctx, "d", &Message{})).Nil()
	assert.That(t, len(shadowed.Headers) > 0).True()
}

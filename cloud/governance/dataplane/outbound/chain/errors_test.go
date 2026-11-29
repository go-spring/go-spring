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

package chain

import (
	"errors"
	"fmt"
	"net"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

func TestConnectErrorPreservesTheOriginal(t *testing.T) {
	inner := errors.New("refused")
	wrapped := ConnectError(inner)
	assert.That(t, errors.Is(wrapped, inner)).True()
	assert.That(t, wrapped.Error()).Equal("refused")
	// nil in is NOT nil out by design: ConnectError is the failure path's marker,
	// and a caller that runs it on a success path gets a loud non-nil error
	// rather than a silent pass-through.
	assert.That(t, ConnectError(nil)).NotNil()
}

// TestAnswerErrorPreservesTheOriginal pins the answer marker's contract: the
// protocol's own error travels through Unwrap, the mark survives wrapping by an
// outer layer, nil stays loud (it is a failure-path marker), and an unmarked
// error is never mistaken for one.
func TestAnswerErrorPreservesTheOriginal(t *testing.T) {
	inner := errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")
	wrapped := AnswerError(inner)
	assert.That(t, errors.Is(wrapped, inner)).True()
	assert.That(t, wrapped.Error()).Equal(inner.Error())
	assert.That(t, IsAnswerError(wrapped)).True()
	assert.That(t, IsAnswerError(fmt.Errorf("pipeline: %w", wrapped))).True()
	assert.That(t, AnswerError(nil)).NotNil()
	assert.That(t, IsAnswerError(errors.New("boom"))).False()
	assert.That(t, IsAnswerError(nil)).False()
}

// TestIsNetError pins the transport class: a net.Error — direct or wrapped —
// is retry-eligible; a server's error reply and an ordinary error are not, and
// neither is nil.
func TestIsNetError(t *testing.T) {
	assert.That(t, IsNetError(&net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")})).True()
	assert.That(t, IsNetError(errors.New("WRONGTYPE"))).False()
	assert.That(t, IsNetError(nil)).False()
}

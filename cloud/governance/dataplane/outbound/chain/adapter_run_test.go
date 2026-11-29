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
	"context"
	"errors"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// captureExecutor records the error the rounds settle with, so a test can see
// what the chain's own layers would have counted.
type captureExecutor struct{ got error }

func (e *captureExecutor) Execute(ctx context.Context, _ Operation, _ *Recorder, fn RoundFunc) error {
	e.got = fn(ctx, nil)
	return e.got
}

func (e *captureExecutor) Close() error { return nil }

// TestAnswerIfStampsTheVerdict pins [AnswerIf]: a matched error is marked as a
// verdict before the chain sees it, so the caller keeps the error while the
// health layers read it as no evidence.
func TestAnswerIfStampsTheVerdict(t *testing.T) {
	verdict := errors.New("WRONGTYPE")
	exec := &captureExecutor{}
	_, err := Run(context.Background(), exec, Operation{},
		func(context.Context, Peer) (struct{}, error) { return struct{}{}, verdict },
		AnswerIf(func(err error) bool { return errors.Is(err, verdict) }))

	assert.Error(t, err).Is(verdict)          // the caller still sees the error
	assert.That(t, IsAnswerError(err)).True() // ...marked as a verdict
	assert.That(t, IsAnswerError(exec.got)).True("the chain settles on the mark, not the raw error")
}

// TestAnswerIfLeavesOtherErrorsAlone pins that the option is a filter, not a
// blanket rewrite: an unmatched failure keeps its identity and stays a fault.
func TestAnswerIfLeavesOtherErrorsAlone(t *testing.T) {
	boom := errors.New("boom")
	exec := &captureExecutor{}
	_, err := Run(context.Background(), exec, Operation{},
		func(context.Context, Peer) (struct{}, error) { return struct{}{}, boom },
		AnswerIf(func(error) bool { return false }))

	assert.Error(t, err).Is(boom)
	assert.That(t, IsAnswerError(exec.got)).False()
}

// TestAnswerErrorIsNotRestamped pins idempotence: a terminal that already
// marked its error is not wrapped a second time.
func TestAnswerErrorIsNotRestamped(t *testing.T) {
	marked := AnswerError(errors.New("WRONGTYPE"))
	exec := &captureExecutor{}
	_, err := Run(context.Background(), exec, Operation{},
		func(context.Context, Peer) (struct{}, error) { return struct{}{}, marked },
		AnswerIf(func(error) bool { return true }))

	assert.Error(t, err).Is(marked)
}

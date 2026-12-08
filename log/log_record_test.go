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

package log

import (
	"context"
	"strings"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// testEnabledTag is registered at package init, before any test can refresh
// the logging config.
var testEnabledTag = RegisterTag("_test_enabled")

// TestTagEnabledFollowsConfiguredLogger pins the seam adapters use for a
// source library's Enabled check: it answers from the tag's configured level
// range, so a library can skip formatting when the level is off.
func TestTagEnabledFollowsConfiguredLogger(t *testing.T) {
	cap := &captureLogger{LoggerBase: LoggerBase{
		Level: LevelRange{MinLevel: ErrorLevel, MaxLevel: MaxLevel},
	}}
	testEnabledTag.logger.Store(&loggerValue{cap})
	t.Cleanup(testEnabledTag.reset)

	assert.That(t, testEnabledTag.Enabled(ErrorLevel)).True()
	assert.That(t, testEnabledTag.Enabled(InfoLevel)).False()
}

// TestRecordAtUsesExplicitCallerCoordinates pins the adapter emit seam: the
// file/line handed in are the ones recorded — no frame-skip arithmetic — and
// the fields are recorded in the order given.
func TestRecordAtUsesExplicitCallerCoordinates(t *testing.T) {
	cap := withCapture(t, TraceLevel)

	RecordAt(context.Background(), InfoLevel, testSlogTag, "pkg/adapter.go", 42,
		Msg("hello"), Int("n", 1))

	assert.Number(t, len(cap.events)).Equal(1)
	ev := cap.events[0]
	assert.That(t, ev.level).Equal(InfoLevel)
	assert.String(t, ev.file).Equal("pkg/adapter.go")
	assert.Number(t, ev.line).Equal(42)

	line := cap.lines[0]
	if !strings.Contains(line, "msg=hello") || !strings.Contains(line, "n=1") {
		t.Fatalf("line wrong: %s", line)
	}
}

// TestRecordAtCarriesContext pins that the seam keeps the caller's context:
// context-derived fields such as trace_id still reach the record.
func TestRecordAtCarriesContext(t *testing.T) {
	old := StringFromContext
	StringFromContext = func(context.Context) string { return "trace-id" }
	t.Cleanup(func() { StringFromContext = old })

	cap := withCapture(t, TraceLevel)

	RecordAt(context.Background(), InfoLevel, testSlogTag, "pkg/adapter.go", 1, Msg("x"))

	assert.String(t, cap.events[0].ctxString).Equal("trace-id")
}

// TestRecordAtHonorsTheTagLevel pins that the seam filters like every other
// entry point, so an adapter cannot bypass the tag's configured level.
func TestRecordAtHonorsTheTagLevel(t *testing.T) {
	cap := withCapture(t, ErrorLevel)

	RecordAt(context.Background(), InfoLevel, testSlogTag, "pkg/adapter.go", 1, Msg("dropped"))
	assert.Number(t, len(cap.events)).Equal(0)

	RecordAt(context.Background(), ErrorLevel, testSlogTag, "pkg/adapter.go", 2, Msg("kept"))
	assert.Number(t, len(cap.events)).Equal(1)
}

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
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// testSlogTag is registered at package init, before any test can refresh the
// logging config (RegisterTag panics after that).
var testSlogTag = RegisterTag("_test_slog")

// captureLogger renders each event with the text layout and keeps the line, so
// assertions see the fields exactly as a real appender would.
type captureLogger struct {
	LoggerBase
	lines  []string
	events []capturedEvent
}

type capturedEvent struct {
	level     Level
	tag       string
	file      string
	line      int
	ctxString string
}

func (c *captureLogger) Start() error { return nil }
func (c *captureLogger) Stop()        {}

func (c *captureLogger) Append(e *Event) {
	var buf bytes.Buffer
	WriteEvent(&buf, e, &TextLayout{})
	c.lines = append(c.lines, buf.String())
	c.events = append(c.events, capturedEvent{
		level: e.Level, tag: e.Tag, file: e.File, line: e.Line, ctxString: e.CtxString,
	})
	e.Reset()
}

// withCapture installs a capture logger on the test tag and restores the tag
// afterwards.
func withCapture(t *testing.T, minLevel Level) *captureLogger {
	t.Helper()
	cap := &captureLogger{LoggerBase: LoggerBase{
		Level: LevelRange{MinLevel: minLevel, MaxLevel: MaxLevel},
	}}
	testSlogTag.logger.Store(&loggerValue{cap})
	t.Cleanup(testSlogTag.reset)
	return cap
}

func TestSlogHandlerFieldsAndLevel(t *testing.T) {
	cap := withCapture(t, TraceLevel)
	logger := slog.New(SlogHandler(testSlogTag))

	logger.Info("hello", "k", "v", "n", 42, "ok", true,
		slog.Group("http", "method", "GET"))

	assert.Number(t, len(cap.events)).Equal(1)
	ev := cap.events[0]
	assert.That(t, ev.level).Equal(InfoLevel)
	assert.That(t, ev.tag).Equal(testSlogTag.tag)
	assert.That(t, strings.Contains(ev.file, "slog_test.go")).True()
	assert.That(t, ev.line > 0).True()

	line := cap.lines[0]
	for _, want := range []string{"[INFO]", "msg=hello", "k=v", "n=42", "ok=true", "http.method=GET"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line missing %q: %s", want, line)
		}
	}
}

func TestSlogLevelMapping(t *testing.T) {
	cases := []struct {
		in   slog.Level
		want Level
	}{
		{slog.LevelDebug - 4, TraceLevel},
		{slog.LevelDebug, DebugLevel},
		{slog.LevelInfo, InfoLevel},
		{slog.LevelWarn, WarnLevel},
		{slog.LevelError, ErrorLevel},
		{slog.LevelError + 4, ErrorLevel},
	}
	for _, c := range cases {
		assert.That(t, defaultSlogLevel(c.in)).Equal(c.want)
	}
}

func TestSlogHandlerFiltersByTagLevel(t *testing.T) {
	cap := withCapture(t, ErrorLevel)
	logger := slog.New(SlogHandler(testSlogTag))

	logger.Info("dropped")
	assert.Number(t, len(cap.events)).Equal(0)

	logger.Error("kept")
	assert.Number(t, len(cap.events)).Equal(1)
}

func TestSlogHandlerWithAttrsAndGroup(t *testing.T) {
	cap := withCapture(t, TraceLevel)
	logger := slog.New(SlogHandler(testSlogTag))

	logger.With("app", "demo").WithGroup("http").Info("req",
		"method", "GET", slog.Group("h", "k", "v"))

	line := cap.lines[0]
	for _, want := range []string{"app=demo", "http.method=GET", "http.h.k=v"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line missing %q: %s", want, line)
		}
	}
}

func TestSlogGroupSeparatorOption(t *testing.T) {
	cap := withCapture(t, TraceLevel)
	logger := slog.New(SlogHandler(testSlogTag, SlogGroupSeparator("_")))

	logger.Info("req", slog.Group("http", "method", "GET"))

	if line := cap.lines[0]; !strings.Contains(line, "http_method=GET") {
		t.Fatalf("custom separator not applied: %s", line)
	}
}

func TestSlogHandlerErrorAttr(t *testing.T) {
	cap := withCapture(t, TraceLevel)
	logger := slog.New(SlogHandler(testSlogTag))

	logger.Error("failed", "error", errors.New("boom"))

	if line := cap.lines[0]; !strings.Contains(line, "error=boom") {
		t.Fatalf("error attr not mapped: %s", line)
	}
}

func TestSlogHandlerContextFields(t *testing.T) {
	cap := withCapture(t, TraceLevel)

	oldString, oldFields := StringFromContext, FieldsFromContext
	StringFromContext = func(context.Context) string { return "trace-1" }
	FieldsFromContext = func(context.Context) []Field { return []Field{String("span_id", "s1")} }
	t.Cleanup(func() { StringFromContext, FieldsFromContext = oldString, oldFields })

	logger := slog.New(SlogHandler(testSlogTag))
	logger.InfoContext(context.Background(), "hello")

	ev := cap.events[0]
	assert.That(t, ev.ctxString).Equal("trace-1")
	if line := cap.lines[0]; !strings.Contains(line, "span_id=s1") {
		t.Fatalf("context fields not injected: %s", line)
	}
}

func TestSlogHandlerRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { SlogHandler(nil) }, "tag cannot be nil")
}

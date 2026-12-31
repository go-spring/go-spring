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

package logradapter_test

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"go-spring.org/log"
	logradapter "go-spring.org/log/adapters/logr"
	"go-spring.org/stdlib/testing/assert"
)

// Tags are registered at package init, before TestMain refreshes the config.
var (
	testTag      = log.RegisterTag("_test_logr")
	testErrorTag = log.RegisterTag("_test_logr_err")
)

// event is what the capture appender keeps; the gs Event itself is pooled and
// must not be retained.
type event struct {
	level log.Level
	file  string
	line  int
	text  string
}

var (
	mu       sync.Mutex
	captured []event
)

// captureAppender is the gs-side sink: the adapter's output is asserted on
// what the pipeline actually received.
type captureAppender struct {
	log.AppenderBase
}

func (a *captureAppender) Start() error { return nil }
func (a *captureAppender) Stop()        {}

func (a *captureAppender) ConcurrentSafe() bool { return true }

func (a *captureAppender) Append(e *log.Event) {
	var buf bytes.Buffer
	log.WriteEvent(&buf, e, a.Layout)
	mu.Lock()
	captured = append(captured, event{
		level: e.Level, file: e.File, line: e.Line, text: buf.String(),
	})
	mu.Unlock()
}

func init() {
	log.RegisterPlugin[captureAppender]("LogrCaptureAppender")
}

func TestMain(m *testing.M) {
	err := log.RefreshConfig(map[string]string{
		"appender.capture.type":        "LogrCaptureAppender",
		"logger.trace.type":            "Logger",
		"logger.trace.level":           "trace",
		"logger.trace.tag":             "_test_logr",
		"logger.trace.appenderRef.ref": "capture",
		"logger.error.type":            "Logger",
		"logger.error.level":           "error",
		"logger.error.tag":             "_test_logr_err",
		"logger.error.appenderRef.ref": "capture",
	})
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// skipWithoutCaller skips caller assertions when the process disabled caller
// attribution (GS_LOGGER_CALLER_TYPE=none), which is a supported configuration.
func skipWithoutCaller(t *testing.T) {
	t.Helper()
	if os.Getenv("GS_LOGGER_CALLER_TYPE") == "none" {
		t.Skip("caller attribution disabled by GS_LOGGER_CALLER_TYPE=none")
	}
}

// assertCallerAttributesTo pins that the record was attributed to file.
func assertCallerAttributesTo(t *testing.T, ev event, file string) {
	t.Helper()
	if !strings.HasSuffix(ev.file, file) || ev.line <= 0 {
		t.Fatalf("caller not attributed to %s: %s:%d", file, ev.file, ev.line)
	}
}

func takeEvents(t *testing.T) []event {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	out := captured
	captured = nil
	return out
}

// TestInfoAndError pins the basic mapping: the message, fields and error of
// both entry points reach the pipeline at the right level.
func TestInfoAndError(t *testing.T) {
	logger := logradapter.Logger(testTag)

	logger.Info("hello", "k", "v")
	logger.Error(errors.New("boom"), "failed")

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(2)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
	assert.That(t, events[1].level).Equal(log.ErrorLevel)

	if line := events[0].text; !strings.Contains(line, "msg=hello") || !strings.Contains(line, "k=v") {
		t.Fatalf("info line wrong: %s", line)
	}
	if line := events[1].text; !strings.Contains(line, "error=boom") {
		t.Fatalf("error line wrong: %s", line)
	}
}

// TestDefaultLevel pins the exported verbosity mapping.
func TestDefaultLevel(t *testing.T) {
	cases := map[int]log.Level{
		-1: log.InfoLevel,
		0:  log.InfoLevel,
		1:  log.DebugLevel,
		2:  log.TraceLevel,
	}
	for level, want := range cases {
		assert.That(t, logradapter.DefaultLevel(level)).Equal(want)
	}
}

// TestVerbosityMapping pins the V-level mapping: V(0) → INFO, V(1) → DEBUG,
// higher → TRACE.
func TestVerbosityMapping(t *testing.T) {
	logger := logradapter.Logger(testTag)

	logger.V(0).Info("v0")
	logger.V(1).Info("v1")
	logger.V(2).Info("v2")

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(3)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
	assert.That(t, events[1].level).Equal(log.DebugLevel)
	assert.That(t, events[2].level).Equal(log.TraceLevel)
}

// TestWithValuesAndName pins that values and the name reach the record.
func TestWithValuesAndName(t *testing.T) {
	logger := logradapter.Logger(testTag).WithValues("app", "demo").WithName("k8s")

	logger.Info("hello")

	line := takeEvents(t)[0].text
	for _, want := range []string{"app=demo", "logger=k8s"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestFiltersByTagLevel pins that the tag configuration is the only filter.
func TestFiltersByTagLevel(t *testing.T) {
	logger := logradapter.Logger(testErrorTag)

	logger.Info("dropped")
	assert.Number(t, len(takeEvents(t))).Equal(0)

	logger.Error(errors.New("boom"), "kept")
	assert.Number(t, len(takeEvents(t))).Equal(1)
}

// TestErrorWithoutError pins that Error may be called with a nil error: the
// message is still recorded, without an error field.
func TestErrorWithoutError(t *testing.T) {
	logger := logradapter.Logger(testTag)

	logger.Error(nil, "boom")

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.ErrorLevel)
	if line := events[0].text; !strings.Contains(line, "msg=boom") || strings.Contains(line, "error=") {
		t.Fatalf("line wrong: %s", line)
	}
}

// TestValueRendering pins the value conversions: Marshaler, error under a
// non-error key, duration and time.
func TestValueRendering(t *testing.T) {
	logger := logradapter.Logger(testTag)

	logger.Info("values",
		"d", 1500*time.Millisecond,
		"t", time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
		"e", errors.New("boom"),
		"m", marshaler{},
	)

	line := takeEvents(t)[0].text
	for _, want := range []string{"d=1.5s", "t=2024-01-02T03:04:05Z", "e=boom", "m=marshalled"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

type marshaler struct{}

func (marshaler) MarshalLog() any { return "marshalled" }

// TestMalformedKeySkipped pins that a pair whose key is not a string is
// skipped, while later well-formed pairs still land.
func TestMalformedKeySkipped(t *testing.T) {
	logger := logradapter.Logger(testTag)

	logger.Info("hello", 42, "v", "k", "ok")

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "k=ok") {
		t.Fatalf("well-formed pair lost: %s", line)
	}
	if strings.Contains(line, "42") {
		t.Fatalf("malformed pair leaked: %s", line)
	}
}

// TestCaller pins that a direct call is attributed to the test.
func TestCaller(t *testing.T) {
	skipWithoutCaller(t)
	logger := logradapter.Logger(testTag)

	logger.Info("hello")

	assertCallerAttributesTo(t, takeEvents(t)[0], "logr_test.go")
}

// TestCallerWithCallDepth pins the CallDepth contract: without an offset the
// helper is attributed, WithCallDepth(1) skips it back to the caller.
func TestCallerWithCallDepth(t *testing.T) {
	skipWithoutCaller(t)
	logger := logradapter.Logger(testTag)

	logThroughHelper(logger)
	assertCallerAttributesTo(t, takeEvents(t)[0], "logr_helper_test.go")

	logThroughHelper(logger.WithCallDepth(1))
	assertCallerAttributesTo(t, takeEvents(t)[0], "logr_test.go")
}

// TestRejectsNilTag pins the constructor boundary.
func TestRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { logradapter.Logger(nil) }, "tag cannot be nil")
}

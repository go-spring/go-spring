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

package logrusadapter_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"go-spring.org/log"
	logrusadapter "go-spring.org/log/adapters/logrus"
	"go-spring.org/stdlib/testing/assert"
)

// Tags are registered at package init, before TestMain refreshes the config.
var (
	testTag      = log.RegisterTag("_test_logrs")
	testErrorTag = log.RegisterTag("_test_logrs_err")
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
	log.RegisterPlugin[captureAppender]("LogrusCaptureAppender")
}

func TestMain(m *testing.M) {
	err := log.RefreshConfig(map[string]string{
		"appender.capture.type":        "LogrusCaptureAppender",
		"logger.trace.type":            "Logger",
		"logger.trace.level":           "trace",
		"logger.trace.tag":             "_test_logrs",
		"logger.trace.appenderRef.ref": "capture",
		"logger.error.type":            "Logger",
		"logger.error.level":           "error",
		"logger.error.tag":             "_test_logrs_err",
		"logger.error.appenderRef.ref": "capture",
	})
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func newLogger(tag *log.Tag) *logrus.Logger {
	logger := logrus.New()
	logger.SetLevel(logrus.TraceLevel) // logrus filters before the hook
	logger.Out = os.Stderr             // the gs appender is the sink under test
	logger.AddHook(logrusadapter.Hook(tag))
	return logger
}

func takeEvents(t *testing.T) []event {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	out := captured
	captured = nil
	return out
}

// TestDefaultLevel pins the exported level mapping.
func TestDefaultLevel(t *testing.T) {
	cases := map[logrus.Level]log.Level{
		logrus.TraceLevel: log.TraceLevel,
		logrus.DebugLevel: log.DebugLevel,
		logrus.InfoLevel:  log.InfoLevel,
		logrus.WarnLevel:  log.WarnLevel,
		logrus.ErrorLevel: log.ErrorLevel,
		logrus.PanicLevel: log.PanicLevel,
		logrus.FatalLevel: log.FatalLevel,
	}
	for lvl, want := range cases {
		assert.That(t, logrusadapter.DefaultLevel(lvl)).Equal(want)
	}
}

// TestInfoAndError pins the basic mapping: the message, fields and error of
// both entry points reach the pipeline at the right level.
func TestInfoAndError(t *testing.T) {
	logger := newLogger(testTag)

	logger.WithField("k", "v").Info("hello")
	logger.WithError(errors.New("boom")).Error("failed")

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

// TestLevelMapping pins every level that can be produced through the logger.
func TestLevelMapping(t *testing.T) {
	logger := newLogger(testTag)

	logger.Trace("trace")
	logger.Debug("debug")
	logger.Info("info")
	logger.Warn("warn")
	logger.Error("error")

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(5)
	assert.That(t, events[0].level).Equal(log.TraceLevel)
	assert.That(t, events[1].level).Equal(log.DebugLevel)
	assert.That(t, events[2].level).Equal(log.InfoLevel)
	assert.That(t, events[3].level).Equal(log.WarnLevel)
	assert.That(t, events[4].level).Equal(log.ErrorLevel)
}

// TestPanicAndFatalLevels pins the two terminal levels through Fire directly,
// since going through the logger would panic or exit.
func TestPanicAndFatalLevels(t *testing.T) {
	h := logrusadapter.Hook(testTag)

	if err := h.Fire(&logrus.Entry{Level: logrus.PanicLevel, Message: "panic"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Fire(&logrus.Entry{Level: logrus.FatalLevel, Message: "fatal"}); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(2)
	assert.That(t, events[0].level).Equal(log.PanicLevel)
	assert.That(t, events[1].level).Equal(log.FatalLevel)
}

// TestValueConversion pins the value conversions: typed fields, duration and
// error under a non-error key.
func TestValueConversion(t *testing.T) {
	logger := newLogger(testTag)

	logger.WithFields(logrus.Fields{
		"b": true,
		"n": 7,
		"d": 1500 * time.Millisecond,
		"e": errors.New("boom"),
	}).Info("types")

	line := takeEvents(t)[0].text
	for _, want := range []string{"b=true", "n=7", "d=1.5s", "e=boom"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestFiltersByTagLevel pins that the tag configuration is the only filter.
func TestFiltersByTagLevel(t *testing.T) {
	logger := newLogger(testErrorTag)

	logger.Info("dropped")
	assert.Number(t, len(takeEvents(t))).Equal(0)

	logger.Error("kept")
	assert.Number(t, len(takeEvents(t))).Equal(1)
}

// TestCaller pins that the caller logrus resolves is forwarded.
func TestCaller(t *testing.T) {
	logger := newLogger(testTag)
	logger.SetReportCaller(true)

	logger.Info("hello")

	ev := takeEvents(t)[0]
	if !strings.Contains(ev.file, "logrus_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
	}
}

type ctxKey struct{}

// TestEntryContextPreserved pins that the entry's context reaches the gs
// pipeline, so context-derived fields (trace_id) are injected.
func TestEntryContextPreserved(t *testing.T) {
	old := log.FieldsFromContext
	log.FieldsFromContext = func(ctx context.Context) []log.Field {
		if v, ok := ctx.Value(ctxKey{}).(string); ok {
			return []log.Field{log.String("trace_id", v)}
		}
		return nil
	}
	t.Cleanup(func() { log.FieldsFromContext = old })

	logger := newLogger(testTag)
	ctx := context.WithValue(context.Background(), ctxKey{}, "tid")
	logger.WithContext(ctx).Info("with ctx")

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "trace_id=tid") {
		t.Fatalf("context field lost: %s", line)
	}
}

// TestNilContextUsesBackground pins the fallback for entries created without
// WithContext: the pipeline never sees a nil context.
func TestNilContextUsesBackground(t *testing.T) {
	old := log.FieldsFromContext
	sawNil := false
	log.FieldsFromContext = func(ctx context.Context) []log.Field {
		sawNil = ctx == nil
		return nil
	}
	t.Cleanup(func() { log.FieldsFromContext = old })

	h := logrusadapter.Hook(testTag)
	if err := h.Fire(&logrus.Entry{Level: logrus.InfoLevel, Message: "bare"}); err != nil {
		t.Fatal(err)
	}
	takeEvents(t)

	if sawNil {
		t.Fatal("hook received a nil context")
	}
}

// TestRejectsNilTag pins the constructor boundary.
func TestRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { logrusadapter.Hook(nil) }, "tag cannot be nil")
}

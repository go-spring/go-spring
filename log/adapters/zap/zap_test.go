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

package zapadapter_test

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"go-spring.org/log"
	zapadapter "go-spring.org/log/adapters/zap"
	"go-spring.org/stdlib/testing/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Tags are registered at package init, before TestMain refreshes the config.
var (
	testTag      = log.RegisterTag("_test_zap")
	testErrorTag = log.RegisterTag("_test_zap_err")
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
	log.RegisterPlugin[captureAppender]("ZapCaptureAppender")
}

func TestMain(m *testing.M) {
	err := log.RefreshConfig(map[string]string{
		"appender.capture.type":        "ZapCaptureAppender",
		"appender.discard.type":        "DiscardAppender",
		"logger.bench.type":            "Logger",
		"logger.bench.level":           "trace",
		"logger.bench.tag":             "_test_zap_bench",
		"logger.bench.appenderRef.ref": "discard",
		"logger.trace.type":            "Logger",
		"logger.trace.level":           "trace",
		"logger.trace.tag":             "_test_zap",
		"logger.trace.appenderRef.ref": "capture",
		"logger.error.type":            "Logger",
		"logger.error.level":           "error",
		"logger.error.tag":             "_test_zap_err",
		"logger.error.appenderRef.ref": "capture",
	})
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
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
	cases := map[zapcore.Level]log.Level{
		zapcore.DebugLevel - 1: log.TraceLevel,
		zapcore.DebugLevel:     log.DebugLevel,
		zapcore.InfoLevel:      log.InfoLevel,
		zapcore.WarnLevel:      log.WarnLevel,
		zapcore.ErrorLevel:     log.ErrorLevel,
		zapcore.DPanicLevel:    log.ErrorLevel,
		zapcore.PanicLevel:     log.FatalLevel,
		zapcore.FatalLevel:     log.FatalLevel,
	}
	for lvl, want := range cases {
		assert.That(t, zapadapter.DefaultLevel(lvl)).Equal(want)
	}
}

// TestInfoAndError pins the basic mapping: the message, fields and error of
// both entry points reach the pipeline at the right level.
func TestInfoAndError(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag))

	logger.Info("hello", zap.String("k", "v"))
	logger.Error("failed", zap.Error(errors.New("boom")))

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

// TestTypedFields pins that primitive fields keep their type.
func TestTypedFields(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag))

	logger.Info("types",
		zap.Bool("b", true),
		zap.Int64("i", -7),
		zap.Uint64("u", 7),
		zap.Float64("f", 1.5),
		zap.Duration("d", 1500*time.Millisecond),
	)

	line := takeEvents(t)[0].text
	for _, want := range []string{"b=true", "i=-7", "u=7", "f=1.5", "d=1.5s"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestTimeField pins zap.Time, whose field stores UnixNano plus a location.
func TestTimeField(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag))

	logger.Info("time", zap.Time("t", time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)))

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "t=2024-01-02T03:04:05Z") {
		t.Fatalf("time field wrong: %s", line)
	}
}

// TestNamespace pins that zap namespaces flatten with a "." prefix, including
// nested namespaces.
func TestNamespace(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag))

	logger.Info("ns", zap.Namespace("a"), zap.Namespace("b"), zap.String("k", "v"))

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "a.b.k=v") {
		t.Fatalf("namespace not flattened: %s", line)
	}
}

// TestSpecialFields pins a few non-primitive zap fields: a named error and a
// complex value.
func TestSpecialFields(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag))

	logger.Info("special",
		zap.NamedError("cause", errors.New("boom")),
		zap.Complex128("c", 1+2i),
	)

	line := takeEvents(t)[0].text
	for _, want := range []string{"cause=boom", "c=(1+2i)"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

type objMarshaler struct{}

func (objMarshaler) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("k", "v")
	return nil
}

type arrMarshaler struct{}

func (arrMarshaler) MarshalLogArray(enc zapcore.ArrayEncoder) error {
	enc.AppendString("a")
	enc.AppendInt(2)
	return nil
}

type stringer struct{}

func (stringer) String() string { return "stringer" }

type inlineMarshaler struct{}

func (inlineMarshaler) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("in", "v")
	return nil
}

// TestInlineMarshaler pins that zap.Inline fields are flattened into the
// record instead of nested under a key.
func TestInlineMarshaler(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag))

	logger.Info("inline", zap.Inline(inlineMarshaler{}))

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "in=v") {
		t.Fatalf("inline field not flattened: %s", line)
	}
}

// TestMarshalers pins that object/array marshalers and Stringer values are
// rendered by zap's encoder instead of becoming opaque structs.
func TestMarshalers(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag))

	logger.Info("marshalers",
		zap.Object("obj", objMarshaler{}),
		zap.Array("arr", arrMarshaler{}),
		zap.Stringer("s", stringer{}),
	)

	line := takeEvents(t)[0].text
	for _, want := range []string{`"k":"v"`, `"a"`, "s=stringer"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestLoggerNameAndStack pins the entry metadata zap adds: the logger name and
// the stack captured by AddStacktrace.
func TestLoggerNameAndStack(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag), zap.AddStacktrace(zapcore.ErrorLevel)).Named("srv")

	logger.Error("boom")

	line := takeEvents(t)[0].text
	for _, want := range []string{"logger=srv", "stacktrace="} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestWithFields pins that logger.With fields are forwarded.
func TestWithFields(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag)).With(zap.String("app", "demo"))

	logger.Info("hello")

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "app=demo") {
		t.Fatalf("line missing with-field: %s", line)
	}
}

// TestFiltersByTagLevel pins that the tag configuration is the only filter.
func TestFiltersByTagLevel(t *testing.T) {
	logger := zap.New(zapadapter.Core(testErrorTag))

	logger.Info("dropped")
	assert.Number(t, len(takeEvents(t))).Equal(0)

	logger.Error("kept")
	assert.Number(t, len(takeEvents(t))).Equal(1)
}

// TestCaller pins that the caller zap resolves (AddCaller) is forwarded.
func TestCaller(t *testing.T) {
	logger := zap.New(zapadapter.Core(testTag), zap.AddCaller())

	logger.Info("hello")

	ev := takeEvents(t)[0]
	if !strings.Contains(ev.file, "zap_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
	}
}

// TestSyncIsNoop pins that Sync defers flushing to the gs pipeline.
func TestSyncIsNoop(t *testing.T) {
	if err := zap.New(zapadapter.Core(testTag)).Sync(); err != nil {
		t.Fatalf("Sync returned %v", err)
	}
}

// TestRejectsNilTag pins the constructor boundary.
func TestRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { zapadapter.Core(nil) }, "tag cannot be nil")
}

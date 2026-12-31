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

package zerologadapter_test

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"go-spring.org/log"
	zerologadapter "go-spring.org/log/adapters/zerolog"
	"go-spring.org/stdlib/testing/assert"
)

// Tags are registered at package init, before TestMain refreshes the config.
var (
	testTag      = log.RegisterTag("_test_zlg")
	testErrorTag = log.RegisterTag("_test_zlg_err")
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
	log.RegisterPlugin[captureAppender]("ZerologCaptureAppender")
}

func TestMain(m *testing.M) {
	err := log.RefreshConfig(map[string]string{
		"appender.capture.type":           "ZerologCaptureAppender",
		"appender.discard.type":           "DiscardAppender",
		"logger.bench.type":               "Logger",
		"logger.bench.level":              "trace",
		"logger.bench.tag":                "_test_zlg_bench",
		"logger.bench.appenderRef.ref":    "discard",
		"logger.benchflt.type":            "Logger",
		"logger.benchflt.level":           "error",
		"logger.benchflt.tag":             "_test_zlg_bench_flt",
		"logger.benchflt.appenderRef.ref": "discard",
		"logger.trace.type":               "Logger",
		"logger.trace.level":              "trace",
		"logger.trace.tag":                "_test_zlg",
		"logger.trace.appenderRef.ref":    "capture",
		"logger.error.type":               "Logger",
		"logger.error.level":              "error",
		"logger.error.tag":                "_test_zlg_err",
		"logger.error.appenderRef.ref":    "capture",
	})
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func newLogger(tag *log.Tag) zerolog.Logger {
	return zerolog.New(zerologadapter.Writer(tag)).With().Timestamp().Logger()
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
	logger := newLogger(testTag)

	logger.Info().Str("k", "v").Msg("hello")
	logger.Error().Err(errors.New("boom")).Msg("failed")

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

// TestTypedFields pins that primitive JSON values keep their type.
func TestTypedFields(t *testing.T) {
	logger := newLogger(testTag)

	logger.Info().Bool("b", true).Int("i", -7).Float64("f", 1.5).Msg("types")

	line := takeEvents(t)[0].text
	for _, want := range []string{"b=true", "i=-7", "f=1.5"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestCaller pins the caller parsed from zerolog's caller field.
func TestCaller(t *testing.T) {
	logger := zerolog.New(zerologadapter.Writer(testTag)).With().Caller().Logger()

	logger.Info().Msg("hello")

	ev := takeEvents(t)[0]
	if !strings.Contains(ev.file, "zerolog_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
	}
}

// TestFiltersByTagLevel pins that the tag configuration is the only filter.
func TestFiltersByTagLevel(t *testing.T) {
	logger := newLogger(testErrorTag)

	logger.Info().Msg("dropped")
	assert.Number(t, len(takeEvents(t))).Equal(0)

	logger.Error().Msg("kept")
	assert.Number(t, len(takeEvents(t))).Equal(1)
}

// TestBuffersPartialWrites pins the writer contract: zerolog may write a line
// in pieces, so the adapter must hold the remainder until the newline.
func TestBuffersPartialWrites(t *testing.T) {
	w := zerologadapter.Writer(testTag)
	line := []byte(`{"level":"info","message":"split"}` + "\n")

	if _, err := w.Write(line[:10]); err != nil {
		t.Fatal(err)
	}
	assert.Number(t, len(takeEvents(t))).Equal(0)

	if _, err := w.Write(line[10:]); err != nil {
		t.Fatal(err)
	}
	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	if !strings.Contains(events[0].text, "msg=split") {
		t.Fatalf("line wrong: %s", events[0].text)
	}
}

// TestKeepsNonJSONLines pins the loss-avoidance fallback: a line that is not a
// JSON object still reaches the pipeline as an INFO message.
func TestKeepsNonJSONLines(t *testing.T) {
	w := zerologadapter.Writer(testTag)
	if _, err := w.Write([]byte("plain text\n")); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
	if !strings.Contains(events[0].text, "msg=plain text") {
		t.Fatalf("line wrong: %s", events[0].text)
	}
}

// TestRejectsNilTag pins the constructor boundary.

// TestDefaultLevel pins the exported level-string mapping.
func TestDefaultLevel(t *testing.T) {
	cases := map[string]log.Level{
		"trace":   log.TraceLevel,
		"debug":   log.DebugLevel,
		"info":    log.InfoLevel,
		"warn":    log.WarnLevel,
		"error":   log.ErrorLevel,
		"fatal":   log.FatalLevel,
		"panic":   log.FatalLevel,
		"unknown": log.InfoLevel,
	}
	for level, want := range cases {
		assert.That(t, zerologadapter.DefaultLevel(level)).Equal(want)
	}
}

// TestUint64 pins that an integer above MaxInt64 stays an exact unsigned value.
func TestUint64(t *testing.T) {
	w := zerologadapter.Writer(testTag)

	if _, err := w.Write([]byte(`{"level":"info","message":"big","n":18446744073709551615}` + "\n")); err != nil {
		t.Fatal(err)
	}

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "n=18446744073709551615") {
		t.Fatalf("uint64 lost precision: %s", line)
	}
}

// TestFieldNames pins the FieldNames option for zerolog's renamed globals.
func TestFieldNames(t *testing.T) {
	w := zerologadapter.Writer(testTag, zerologadapter.FieldNames("severity", "msg", "source"))

	if _, err := w.Write([]byte(`{"severity":"warn","msg":"hello","source":"f.go:9","k":"v"}` + "\n")); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.WarnLevel)
	assert.String(t, events[0].file).Equal("f.go")
	assert.Number(t, events[0].line).Equal(9)
	line := events[0].text
	if !strings.Contains(line, "msg=hello") || !strings.Contains(line, "k=v") || strings.Contains(line, "severity") {
		t.Fatalf("line wrong: %s", line)
	}
}

// TestNestedValues pins that objects and arrays go through log.Any.
func TestNestedValues(t *testing.T) {
	w := zerologadapter.Writer(testTag)

	if _, err := w.Write([]byte(`{"level":"info","message":"x","o":{"a":1},"arr":[1,"s"]}` + "\n")); err != nil {
		t.Fatal(err)
	}

	line := takeEvents(t)[0].text
	for _, want := range []string{`"a":1`, `"s"`} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestNoFieldLeakBetweenLines pins that the pooled decoder and map do not let a
// previous line's fields leak into the next record.
func TestNoFieldLeakBetweenLines(t *testing.T) {
	w := zerologadapter.Writer(testTag)

	if _, err := w.Write([]byte(`{"level":"info","message":"first","stale":"x"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`{"level":"info","message":"second"}` + "\n")); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(2)
	if strings.Contains(events[1].text, "stale") {
		t.Fatalf("field leaked between lines: %s", events[1].text)
	}
}

// TestLevelOption pins a custom level mapping on the pre-decode path.
func TestLevelOption(t *testing.T) {
	w := zerologadapter.Writer(testTag, zerologadapter.Level(func(string) log.Level { return log.WarnLevel }))

	if _, err := w.Write([]byte(`{"level":"info","message":"mapped"}` + "\n")); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.WarnLevel)
}

// TestFilteredBeforeDecode pins that a record disabled for the tag is dropped
// using the pre-decode level check, including with renamed fields.
func TestFilteredBeforeDecode(t *testing.T) {
	w := zerologadapter.Writer(testErrorTag, zerologadapter.FieldNames("severity", "msg", "source"))

	if _, err := w.Write([]byte(`{"severity":"info","msg":"dropped","k":"v"}` + "\n")); err != nil {
		t.Fatal(err)
	}

	assert.Number(t, len(takeEvents(t))).Equal(0)
}

func TestRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { zerologadapter.Writer(nil) }, "tag cannot be nil")
}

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

package hclogadapter_test

import (
	"bytes"
	"errors"
	stdlog "log"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/go-hclog"
	"go-spring.org/log"
	hclogadapter "go-spring.org/log/adapters/hclog"
	"go-spring.org/stdlib/testing/assert"
)

// Tags are registered at package init, before TestMain refreshes the config.
var (
	testTag      = log.RegisterTag("_test_hclog")
	testErrorTag = log.RegisterTag("_test_hclog_err")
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
	log.RegisterPlugin[captureAppender]("HclogCaptureAppender")
}

func TestMain(m *testing.M) {
	err := log.RefreshConfig(map[string]string{
		"appender.capture.type":        "HclogCaptureAppender",
		"logger.trace.type":            "Logger",
		"logger.trace.level":           "trace",
		"logger.trace.tag":             "_test_hclog",
		"logger.trace.appenderRef.ref": "capture",
		"logger.error.type":            "Logger",
		"logger.error.level":           "error",
		"logger.error.tag":             "_test_hclog_err",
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

// assertCallerAttributesToTest pins that the record was attributed to the
// current test file.
func assertCallerAttributesToTest(t *testing.T, ev event) {
	t.Helper()
	if !strings.HasSuffix(ev.file, "hclog_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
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

// TestDefaultLevel pins the exported level mapping.
func TestDefaultLevel(t *testing.T) {
	cases := map[hclog.Level]log.Level{
		hclog.NoLevel: log.InfoLevel,
		hclog.Trace:   log.TraceLevel,
		hclog.Debug:   log.DebugLevel,
		hclog.Info:    log.InfoLevel,
		hclog.Warn:    log.WarnLevel,
		hclog.Error:   log.ErrorLevel,
	}
	for lvl, want := range cases {
		assert.That(t, hclogadapter.DefaultLevel(lvl)).Equal(want)
	}
}

// TestLevelMapping pins the level of every convenience method.
func TestLevelMapping(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	logger.Trace("t", "n", 1)
	logger.Debug("d")
	logger.Info("i", "k", "v")
	logger.Warn("w")
	logger.Error("e", "error", errors.New("boom"))

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(5)
	assert.That(t, events[0].level).Equal(log.TraceLevel)
	assert.That(t, events[1].level).Equal(log.DebugLevel)
	assert.That(t, events[2].level).Equal(log.InfoLevel)
	assert.That(t, events[3].level).Equal(log.WarnLevel)
	assert.That(t, events[4].level).Equal(log.ErrorLevel)

	if !strings.Contains(events[2].text, "k=v") {
		t.Fatalf("line missing field: %s", events[2].text)
	}
	if !strings.Contains(events[4].text, "error=boom") {
		t.Fatalf("line missing error: %s", events[4].text)
	}
}

// TestLogWithExplicitLevel pins the explicit-level entry point.
func TestLogWithExplicitLevel(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	logger.Log(hclog.Warn, "hello")

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.WarnLevel)
}

// TestNamedAndWith pins that the name and With fields reach the record.
func TestNamedAndWith(t *testing.T) {
	logger := hclogadapter.Logger(testTag).Named("srv").With("app", "demo")

	logger.Info("hello")

	line := takeEvents(t)[0].text
	for _, want := range []string{"app=demo", "logger=srv"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestLevelQueriesFollowTheMapping pins that Is*/GetLevel use the configured
// Level mapping rather than the raw tag levels: a mapping that folds every
// hclog level onto ERROR must report every guard as enabled on an ERROR tag.
func TestLevelQueriesFollowTheMapping(t *testing.T) {
	toError := hclogadapter.Logger(testErrorTag,
		hclogadapter.Level(func(hclog.Level) log.Level { return log.ErrorLevel }))
	assert.That(t, toError.IsTrace()).True()
	assert.That(t, toError.IsError()).True()
	assert.That(t, toError.GetLevel()).Equal(hclog.Trace)

	toTrace := hclogadapter.Logger(testErrorTag,
		hclogadapter.Level(func(hclog.Level) log.Level { return log.TraceLevel }))
	assert.That(t, toTrace.IsError()).False()
	assert.That(t, toTrace.GetLevel()).Equal(hclog.Off)
}

// TestLevelMappingAppliesToRecords pins that a custom Level mapping changes the
// recorded level, not just the queries.
func TestLevelMappingAppliesToRecords(t *testing.T) {
	logger := hclogadapter.Logger(testTag,
		hclogadapter.Level(func(hclog.Level) log.Level { return log.WarnLevel }))

	logger.Info("mapped")

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.WarnLevel)
}

// TestOffAndNoLevel pins the two special levels: Off is dropped before mapping,
// NoLevel follows the documented INFO fallback.
func TestOffAndNoLevel(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	logger.Log(hclog.Off, "dropped")
	assert.Number(t, len(takeEvents(t))).Equal(0)

	logger.Log(hclog.NoLevel, "no level")
	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
}

// TestSetLevelIsNoop pins that a library cannot change filtering behind the gs
// configuration's back.
func TestSetLevelIsNoop(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	before := logger.GetLevel()
	logger.SetLevel(hclog.Off)

	assert.That(t, logger.GetLevel()).Equal(before)
}

// TestNameComposition pins the hclog name hierarchy.
func TestNameComposition(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	assert.String(t, logger.Named("a").Named("b").Name()).Equal("a.b")
	assert.String(t, logger.Named("a").ResetNamed("c").Name()).Equal("c")
}

// TestGuardsAndLevel pins the guards under the default mapping.
func TestGuardsAndLevel(t *testing.T) {
	logger := hclogadapter.Logger(testTag)
	assert.That(t, logger.IsTrace()).True()
	assert.That(t, logger.IsDebug()).True()
	assert.That(t, logger.GetLevel()).Equal(hclog.Trace)

	quiet := hclogadapter.Logger(testErrorTag)
	assert.That(t, quiet.IsTrace()).False()
	assert.That(t, quiet.IsInfo()).False()
	assert.That(t, quiet.IsError()).True()
	assert.That(t, quiet.GetLevel()).Equal(hclog.Error)
}

// TestFiltersByTagLevel pins that the tag configuration is the only filter.
func TestFiltersByTagLevel(t *testing.T) {
	logger := hclogadapter.Logger(testErrorTag)

	logger.Info("dropped")
	assert.Number(t, len(takeEvents(t))).Equal(0)

	logger.Error("kept")
	assert.Number(t, len(takeEvents(t))).Equal(1)
}

// TestStandardLogger pins the standard library logger bridge.
func TestStandardLogger(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	logger.StandardLogger(nil).Println("plain")

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
	if !strings.Contains(events[0].text, "msg=plain") {
		t.Fatalf("line wrong: %s", events[0].text)
	}
}

// TestStandardWriterLogsAtInfo pins the minimal std-log behavior: level
// prefixes stay as message text and every line is recorded at INFO.
func TestStandardWriterLogsAtInfo(t *testing.T) {
	logger := hclogadapter.Logger(testTag)
	w := logger.StandardWriter(nil)

	if _, err := w.Write([]byte("[ERROR] boom\n")); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
	if !strings.Contains(events[0].text, "msg=[ERROR] boom") {
		t.Fatalf("line wrong: %s", events[0].text)
	}
}

// TestCaller pins that the adapter fills in the coordinates hclog's Logger
// interface does not provide: the library call site, not an empty :0.
func TestCaller(t *testing.T) {
	skipWithoutCaller(t)
	logger := hclogadapter.Logger(testTag)

	logger.Info("hello")

	assertCallerAttributesToTest(t, takeEvents(t)[0])
}

// TestLogCaller pins the direct Log path: it reaches emit one frame shallower
// than Trace/Info in source terms but the same depth in frames.
func TestLogCaller(t *testing.T) {
	skipWithoutCaller(t)
	logger := hclogadapter.Logger(testTag)

	logger.Log(hclog.Info, "direct")

	assertCallerAttributesToTest(t, takeEvents(t)[0])
}

// TestStandardLoggerCaller pins the stack offset for lines arriving through a
// standard library logger: the caller is the code that called Println.
func TestStandardLoggerCaller(t *testing.T) {
	skipWithoutCaller(t)
	logger := hclogadapter.Logger(testTag)

	logger.StandardLogger(nil).Println("plain")

	assertCallerAttributesToTest(t, takeEvents(t)[0])
}

// TestStandardLoggerPrintfCaller pins the same offset for Printf, whose std log
// call path differs from Println.
func TestStandardLoggerPrintfCaller(t *testing.T) {
	skipWithoutCaller(t)
	logger := hclogadapter.Logger(testTag)

	logger.StandardLogger(nil).Printf("via %s", "printf")

	assertCallerAttributesToTest(t, takeEvents(t)[0])
}

// TestPackageLevelLogCaller pins the offset when the adapter is installed with
// log.SetOutput and the package-level log functions are used.
func TestPackageLevelLogCaller(t *testing.T) {
	skipWithoutCaller(t)
	logger := hclogadapter.Logger(testTag)

	old := stdlog.Writer()
	stdlog.SetOutput(logger.StandardWriter(nil))
	t.Cleanup(func() { stdlog.SetOutput(old) })
	stdlog.Printf("via package %d", 1)

	assertCallerAttributesToTest(t, takeEvents(t)[0])
}

// TestWithOverridesAndSorts pins hclog's With semantics: later keys win and
// keys are sorted, so ImpliedArgs and the output are deterministic.
func TestWithOverridesAndSorts(t *testing.T) {
	logger := hclogadapter.Logger(testTag).With("b", 2).With("a", 1).With("a", 3)

	implied := logger.ImpliedArgs()
	assert.Number(t, len(implied)).Equal(4)
	assert.That(t, implied[0]).Equal("a")
	assert.That(t, implied[1]).Equal(3)
	assert.That(t, implied[2]).Equal("b")
	assert.That(t, implied[3]).Equal(2)

	logger.Info("hello")
	line := takeEvents(t)[0].text
	if !strings.Contains(line, "a=3") || !strings.Contains(line, "b=2") || strings.Contains(line, "a=1") {
		t.Fatalf("with-args wrong: %s", line)
	}
}

// TestWithOddArgAppendedLast pins that With keeps the odd trailing value after
// the sorted keys, matching hclog's ImpliedArgs order.
func TestWithOddArgAppendedLast(t *testing.T) {
	logger := hclogadapter.Logger(testTag).With("b", 2, "tail")

	implied := logger.ImpliedArgs()
	assert.Number(t, len(implied)).Equal(4)
	assert.That(t, implied[0]).Equal("b")
	assert.That(t, implied[1]).Equal(2)
	assert.That(t, implied[2]).Equal(hclog.MissingKey)
	assert.That(t, implied[3]).Equal("tail")
}

// TestOddArgKeptUnderMissingKey pins hclog's handling of an odd trailing value.
func TestOddArgKeptUnderMissingKey(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	logger.Info("hello", "a", 1, "tail")

	line := takeEvents(t)[0].text
	if !strings.Contains(line, "a=1") || !strings.Contains(line, hclog.MissingKey+"=tail") {
		t.Fatalf("odd arg lost: %s", line)
	}
}

// TestSpecialValues pins hclog's value types: Format is applied, Hex/Quote are
// rendered the way hclog renders them, and a captured stacktrace becomes its
// own field.
func TestSpecialValues(t *testing.T) {
	logger := hclogadapter.Logger(testTag)

	logger.Info("hello",
		"f", hclog.Format{"v=%d", 7},
		"h", hclog.Hex(255),
		"q", hclog.Quote("hi"),
		hclog.Stacktrace(),
	)

	line := takeEvents(t)[0].text
	for _, want := range []string{"f=v=7", "h=0xff", `q=\"hi\"`, "stacktrace="} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

// TestStandardWriterIgnoresOptions pins the deliberate simplification: the
// standard-library options are accepted for interface compatibility but not
// honored.
func TestStandardWriterIgnoresOptions(t *testing.T) {
	logger := hclogadapter.Logger(testTag)
	w := logger.StandardWriter(&hclog.StandardLoggerOptions{
		ForceLevel:  hclog.Warn,
		InferLevels: true,
	})

	if _, err := w.Write([]byte("[ERROR] boom\n")); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(1)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
	if !strings.Contains(events[0].text, "[ERROR] boom") {
		t.Fatalf("line wrong: %s", events[0].text)
	}
}

// TestStandardWriterSplitsLines pins the documented divergence: a multi-line
// write becomes one record per non-empty line.
func TestStandardWriterSplitsLines(t *testing.T) {
	logger := hclogadapter.Logger(testTag)
	w := logger.StandardWriter(nil)

	if _, err := w.Write([]byte("first\n\nsecond\n")); err != nil {
		t.Fatal(err)
	}

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(2)
	if !strings.Contains(events[0].text, "msg=first") || !strings.Contains(events[1].text, "msg=second") {
		t.Fatalf("lines wrong: %q / %q", events[0].text, events[1].text)
	}
}

// TestRejectsNilTag pins the constructor boundary.
func TestRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { hclogadapter.Logger(nil) }, "tag cannot be nil")
}

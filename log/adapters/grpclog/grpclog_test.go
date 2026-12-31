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

package grpclogadapter

import (
	"bytes"
	"math"
	"os"
	"strings"
	"sync"
	"testing"

	"go-spring.org/log"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc/grpclog"
)

// Tags are registered at package init, before TestMain refreshes the config.
var (
	testTag      = log.RegisterTag("_test_grpc")
	testInfoTag  = log.RegisterTag("_test_grpc_info")
	testDebugTag = log.RegisterTag("_test_grpc_dbg")
	testRangeTag = log.RegisterTag("_test_grpc_rng")
	testErrorTag = log.RegisterTag("_test_grpc_err")

	fatalTag    = log.RegisterTag("_test_grpc_fatal")
	fatalOffTag = log.RegisterTag("_test_grpc_fatal_off")
)

// event is what the capture appender keeps; the gs Event itself is pooled and
// must not be retained.
type event struct {
	level log.Level
	tag   string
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
		level: e.Level, tag: e.Tag, file: e.File, line: e.Line, text: buf.String(),
	})
	mu.Unlock()
}

func init() {
	log.RegisterPlugin[captureAppender]("GrpcCaptureAppender")
}

func TestMain(m *testing.M) {
	err := log.RefreshConfig(map[string]string{
		"appender.capture.type":           "GrpcCaptureAppender",
		"appender.stdout.type":            "ConsoleAppender",
		"logger.trace.type":               "Logger",
		"logger.trace.level":              "trace",
		"logger.trace.tag":                "_test_grpc",
		"logger.trace.appenderRef.ref":    "capture",
		"logger.info.type":                "Logger",
		"logger.info.level":               "info",
		"logger.info.tag":                 "_test_grpc_info",
		"logger.info.appenderRef.ref":     "capture",
		"logger.debug.type":               "Logger",
		"logger.debug.level":              "debug",
		"logger.debug.tag":                "_test_grpc_dbg",
		"logger.debug.appenderRef.ref":    "capture",
		"logger.range.type":               "Logger",
		"logger.range.level":              "trace~debug",
		"logger.range.tag":                "_test_grpc_rng",
		"logger.range.appenderRef.ref":    "capture",
		"logger.error.type":               "Logger",
		"logger.error.level":              "error",
		"logger.error.tag":                "_test_grpc_err",
		"logger.error.appenderRef.ref":    "capture",
		"logger.fataloff.type":            "Logger",
		"logger.fataloff.level":           "info~fatal",
		"logger.fataloff.tag":             "_test_grpc_fatal_off",
		"logger.fataloff.appenderRef.ref": "stdout",
	})
	if err != nil {
		panic(err)
	}
	// Install globally so grpclog.Component loggers (which dispatch through
	// DepthLoggerV2) reach this adapter in the depth tests.
	Install(testInfoTag)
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

func takeEvents(t *testing.T) []event {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	out := captured
	captured = nil
	return out
}

// stubExit replaces the process exit for the duration of the test and returns
// a pointer to the recorded code.
//
// This is the one reason the test file is an internal package, where the other
// adapters test through a <package>_test package: exit stays unexported, so no
// test hook is added to the exported API just to stub it.
func stubExit(t *testing.T) *int {
	t.Helper()
	old := exit
	code := -1
	exit = func(c int) { code = c }
	t.Cleanup(func() { exit = old })
	return &code
}

// captureStdout redirects the default console output into a buffer.
func captureStdout(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := log.Stdout
	buf := &bytes.Buffer{}
	log.Stdout = buf
	t.Cleanup(func() { log.Stdout = old })
	return buf
}

func TestLevelMapping(t *testing.T) {
	logger := New(testTag)

	logger.Info("i")
	logger.Infof("f=%d", 1)
	logger.Infoln("nl")
	logger.Warning("w")
	logger.Errorf("e=%d", 2)

	events := takeEvents(t)
	assert.Number(t, len(events)).Equal(5)
	assert.That(t, events[0].level).Equal(log.InfoLevel)
	assert.That(t, events[1].level).Equal(log.InfoLevel)
	assert.That(t, events[2].level).Equal(log.InfoLevel)
	assert.That(t, events[3].level).Equal(log.WarnLevel)
	assert.That(t, events[4].level).Equal(log.ErrorLevel)

	for i, want := range []string{"msg=i", "msg=f=1", "msg=nl", "msg=w", "msg=e=2"} {
		if !strings.Contains(events[i].text, want) {
			t.Fatalf("event %d missing %q: %s", i, want, events[i].text)
		}
	}
}

// TestDefaultVerbosity pins the threshold derived from the tag's enabled
// levels.
func TestDefaultVerbosity(t *testing.T) {
	assert.That(t, DefaultVerbosity(testTag)).Equal(math.MaxInt)
	assert.That(t, DefaultVerbosity(testDebugTag)).Equal(1)
	assert.That(t, DefaultVerbosity(testInfoTag)).Equal(0)
	assert.That(t, DefaultVerbosity(testErrorTag)).Equal(0)
}

// TestVerbosity pins the threshold against gRPC's contract (V(l) = l <= v):
// TRACE means everything, DEBUG means V(1), anything else keeps gRPC's default
// verbosity=0, so V(0) stays on even when the tag is set to ERROR.
func TestVerbosity(t *testing.T) {
	trace := New(testTag)
	assert.That(t, trace.V(0)).True()
	assert.That(t, trace.V(1)).True()
	assert.That(t, trace.V(2)).True()
	assert.That(t, trace.V(100)).True()

	debug := New(testDebugTag)
	assert.That(t, debug.V(0)).True()
	assert.That(t, debug.V(1)).True()
	assert.That(t, debug.V(2)).False()

	// Default INFO configuration matches gRPC's default verbosity=0.
	info := New(testInfoTag)
	assert.That(t, info.V(0)).True()
	assert.That(t, info.V(1)).False()
	assert.That(t, info.V(2)).False()

	quiet := New(testErrorTag)
	assert.That(t, quiet.V(0)).True()
	assert.That(t, quiet.V(1)).False()
	assert.That(t, quiet.V(2)).False()
}

// TestVerbosityIsMonotonicForRanges pins the reason for deriving one threshold:
// a range like TRACE~DEBUG enables only TRACE, and V must still satisfy
// V(2) ⇒ V(1) ⇒ V(0), which per-level mapping cannot express.
func TestVerbosityIsMonotonicForRanges(t *testing.T) {
	rangeLogger := New(testRangeTag)
	assert.That(t, rangeLogger.V(0)).True()
	assert.That(t, rangeLogger.V(1)).True()
	assert.That(t, rangeLogger.V(2)).True()
}

// TestVerbosityOption pins the override: it replaces the threshold derivation.
func TestVerbosityOption(t *testing.T) {
	logger := New(testInfoTag, Verbosity(func(*log.Tag) int { return 2 }))

	assert.That(t, logger.V(2)).True()
	assert.That(t, logger.V(3)).False()
}

// TestCaller pins that the adapter fills in the coordinates grpclog does not
// provide: the frame that called the logger method, not an empty :0.
func TestCaller(t *testing.T) {
	skipWithoutCaller(t)
	logger := New(testInfoTag)

	logger.Infof("hello")

	ev := takeEvents(t)[0]
	if !strings.HasSuffix(ev.file, "grpclog_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
	}
}

// TestDepthFromComponent pins the DepthLoggerV2 path gRPC's component loggers
// take: caller attribution must land on the code that called the component,
// not on grpclog's internal forwarder, and the component name stays in the
// message.
func TestDepthFromComponent(t *testing.T) {
	skipWithoutCaller(t)
	logger := grpclog.Component("testcomponent")

	logger.Infof("hello %d", 1)

	ev := takeEvents(t)[0]
	assert.That(t, ev.level).Equal(log.InfoLevel)
	if !strings.HasSuffix(ev.file, "grpclog_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
	}
	if !strings.Contains(ev.text, "[testcomponent] hello 1") {
		t.Fatalf("line wrong: %s", ev.text)
	}
}

// TestDepthDirect pins depth=0 for a direct grpclog.InfoDepth call: the caller
// of the forwarder, not the forwarder itself.
func TestDepthDirect(t *testing.T) {
	skipWithoutCaller(t)
	grpclog.InfoDepth(0, "direct")

	ev := takeEvents(t)[0]
	if !strings.HasSuffix(ev.file, "grpclog_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
	}
	if !strings.Contains(ev.text, "msg=direct") {
		t.Fatalf("line wrong: %s", ev.text)
	}
}

// TestFatalLogsThenExits pins the contract gRPC relies on: the record reaches
// the gs pipeline first, then the process exits with status 1.
func TestFatalLogsThenExits(t *testing.T) {
	code := stubExit(t)
	buf := captureStdout(t)

	New(fatalTag).Fatal("boom")

	if *code != 1 {
		t.Fatalf("exit code = %d, want 1", *code)
	}
	line := buf.String()
	if !strings.Contains(line, "FATAL") || !strings.Contains(line, "boom") {
		t.Fatalf("fatal record not logged: %q", line)
	}
}

// TestFatalRespectsTheTagLevel pins the one place the adapter differs from
// gRPC's default logger: the FATAL record is still filtered by the tag's level
// range, while the process exits regardless.
func TestFatalRespectsTheTagLevel(t *testing.T) {
	code := stubExit(t)
	buf := captureStdout(t)

	New(fatalOffTag).Fatal("boom")

	if *code != 1 {
		t.Fatalf("exit code = %d, want 1", *code)
	}
	if buf.Len() != 0 {
		t.Fatalf("record logged despite a level range without FATAL: %q", buf.String())
	}
}

// TestFatalDepthLogsThenExits pins the same contract for the component path.
func TestFatalDepthLogsThenExits(t *testing.T) {
	code := stubExit(t)
	buf := captureStdout(t)

	depthLogger := New(fatalTag).(grpclog.DepthLoggerV2)
	depthLogger.FatalDepth(0, "boom")

	if *code != 1 {
		t.Fatalf("exit code = %d, want 1", *code)
	}
	line := buf.String()
	if !strings.Contains(line, "FATAL") || !strings.Contains(line, "boom") {
		t.Fatalf("fatal record not logged: %q", line)
	}
}

func TestRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { New(nil) }, "tag cannot be nil")
}

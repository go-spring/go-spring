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

package log_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"go-spring.org/log"
	"go-spring.org/stdlib/testing/assert"
)

var (
	keyTraceID int
	keySpanID  int
)

var TagDefault = log.RegisterTag("_def")
var TagRequestIn = log.RegisterTag("_com_request_in")
var TagRequestOut = log.RegisterTag(log.BuildTag("com", "request", "out"))

var rootLogger = log.GetLogger(log.RootLoggerName)

// Loggers with same name 'myLogger'
var myLogger = log.GetLogger("myLogger")
var myLoggerV2 = log.GetLogger("myLogger")

///////////////////////////////////////////////////////////////////////////////

var _ log.Appender = (*SampleAppender)(nil)

type SampleAppender struct {
	log.AppenderBase
	Layout log.Layout `PluginElement:"layout,default=TextLayout"`
}

func (a *SampleAppender) Start() error { return nil }
func (a *SampleAppender) Stop()        {}
func (a *SampleAppender) Append(e *log.Event) {
	log.WriteEvent(os.Stdout, e, a.Layout)
	log.WriteEvent(os.Stderr, e, a.Layout)
}
func (a *SampleAppender) ConcurrentSafe() bool { return true }

func init() {
	log.RegisterPlugin[SampleAppender]("SampleAppender")
}

///////////////////////////////////////////////////////////////////////////////

func TestLog(t *testing.T) {
	ctx := t.Context()
	_ = os.Remove("logs/log.txt")

	logBuf := bytes.NewBuffer(nil)
	log.Stdout = logBuf
	defer func() {
		log.Stdout = os.Stdout
		log.TimeNow = nil
		log.StringFromContext = nil
		log.FieldsFromContext = nil
	}()

	log.TimeNow = func(ctx context.Context) time.Time {
		return time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	}

	log.StringFromContext = func(ctx context.Context) string {
		return ""
	}

	log.FieldsFromContext = func(ctx context.Context) []log.Field {
		traceID, _ := ctx.Value(&keyTraceID).(string)
		spanID, _ := ctx.Value(&keySpanID).(string)
		return []log.Field{
			log.String("trace_id", traceID),
			log.String("span_id", spanID),
		}
	}

	// not print; the lazy builder may be omitted
	log.Trace(ctx, TagRequestOut, "hello world")
	log.Debug(ctx, TagRequestOut, "hello world")

	// print
	log.Info(ctx, TagDefault, "hello world")
	log.Info(ctx, TagRequestIn, "hello world")

	err := log.RefreshConfig(log.ReadTestConfig())
	assert.Error(t, err).Nil()

	ctx = context.WithValue(ctx, &keyTraceID, "0a882193682db71edd48044db54cae88")
	ctx = context.WithValue(ctx, &keySpanID, "50ef0724418c0a66")

	// print
	log.Trace(ctx, TagRequestOut, "hello world", func() []log.Field {
		return nil
	})

	// print
	log.Debug(ctx, TagRequestOut, "hello world", func() []log.Field {
		return nil
	})

	// print; a nil builder is also tolerated
	log.Trace(ctx, TagRequestOut, "hello world", nil)
	log.Debug(ctx, TagRequestOut, "hello world", nil)

	// print
	log.Info(ctx, TagRequestIn, "hello world")
	log.Warn(ctx, TagRequestIn, "hello world")
	log.Error(ctx, TagRequestIn, errors.New("boom"), "hello world")
	log.Panic(ctx, TagRequestIn, "hello world")
	log.Fatal(ctx, TagRequestIn, "hello world")

	// print
	log.Info(ctx, TagRequestIn, "hello world")
	log.Warn(ctx, TagRequestIn, "hello world")
	log.Error(ctx, TagRequestIn, fmt.Errorf("hello %s", "world"), "hello world")
	log.Panic(ctx, TagRequestIn, "hello world")
	log.Fatal(ctx, TagRequestIn, "hello world")

	// not print
	log.Info(ctx, TagDefault, "hello world")

	// print
	log.Warn(ctx, TagDefault, "hello world")
	log.Error(ctx, TagDefault, errors.New("boom"), "hello world")
	log.Panic(ctx, TagDefault, "hello world")

	// print
	log.Error(ctx, TagDefault, errors.New("boom"), "", log.FieldsFromMap(map[string]any{
		"key1": "value1",
		"key2": "value2",
	}))

	rootLogger.Write(log.WarnLevel, []byte("this message is written directly\n"))
	rootLogger.Write(log.WarnLevel, []byte("this message is written directly\n"))

	expectLog := `
[INFO][2025-06-01T00:00:00.000][<<file>>:107] _def||trace_id=||span_id=||msg=hello world
[INFO][2025-06-01T00:00:00.000][<<file>>:108] _com_request_in||trace_id=||span_id=||msg=hello world
[WARN][2025-06-01T00:00:00.000][<<file>>:148] _def||trace_id=0a882193682db71edd48044db54cae88||span_id=50ef0724418c0a66||msg=hello world
[ERROR][2025-06-01T00:00:00.000][<<file>>:149] _def||trace_id=0a882193682db71edd48044db54cae88||span_id=50ef0724418c0a66||error=boom||msg=hello world
[PANIC][2025-06-01T00:00:00.000][<<file>>:150] _def||trace_id=0a882193682db71edd48044db54cae88||span_id=50ef0724418c0a66||msg=hello world
[ERROR][2025-06-01T00:00:00.000][<<file>>:153] _def||trace_id=0a882193682db71edd48044db54cae88||span_id=50ef0724418c0a66||error=boom||msg=||key1=value1||key2=value2
this message is written directly
this message is written directly
`

	_, currFile, _, _ := runtime.Caller(0)
	expectLog = strings.ReplaceAll(expectLog, "<<file>>", currFile)
	assert.String(t, logBuf.String()).Equal(strings.TrimLeft(expectLog, "\n"))

	myLogger.Write(log.InfoLevel, []byte("this message is written directly\n"))
	myLoggerV2.Write(log.InfoLevel, []byte("this message is written directly\n"))

	expectLog = `
{"level":"trace","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:117","tag":"_com_request_out","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"debug","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:122","tag":"_com_request_out","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"trace","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:127","tag":"_com_request_out","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"debug","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:128","tag":"_com_request_out","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"info","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:131","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"warn","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:132","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"error","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:133","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","error":"boom","msg":"hello world"}
{"level":"panic","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:134","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"fatal","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:135","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"info","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:138","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"warn","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:139","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"error","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:140","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","error":"hello world","msg":"hello world"}
{"level":"panic","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:141","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
{"level":"fatal","time":"2025-06-01T00:00:00.000","fileLine":"<<file>>:142","tag":"_com_request_in","trace_id":"0a882193682db71edd48044db54cae88","span_id":"50ef0724418c0a66","msg":"hello world"}
this message is written directly
this message is written directly
`

	// Since an asynchronous logger is used, it is necessary to call stop first
	// before performing the assertion to ensure all log entries are flushed and
	// the logger is properly stopped.
	log.Destroy()

	b, err := os.ReadFile("logs/log.txt")
	assert.Error(t, err).Nil()
	expectLog = strings.ReplaceAll(expectLog, "<<file>>", currFile)
	assert.String(t, string(b)).Equal(strings.TrimLeft(expectLog, "\n"))
}

func TestRecord(t *testing.T) {
	logBuf := bytes.NewBuffer(nil)
	log.Stdout = logBuf
	t.Cleanup(func() {
		log.Stdout = os.Stdout
	})

	log.Record(context.Background(), log.InfoLevel, log.TagAppDef, 1, log.Msg("hello record"))
	assert.String(t, logBuf.String()).Contains("_app_def||msg=hello record")
}

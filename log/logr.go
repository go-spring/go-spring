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
	"runtime"
	"time"

	"github.com/go-logr/logr"
)

// Logr returns a [logr.Logger] that writes into this package's log pipeline
// under tag. It complements [SlogHandler]: logr-based libraries — client-go,
// the OpenTelemetry SDK, controller-runtime — take it directly:
//
//	otel.SetLogger(log.Logr(tagLogr))
//	klog.SetLogger(log.Logr(tagLogr))
//
// logr calls carry no context, so context fields (trace_id) are not injected
// for logr records. Libraries that need them should log through slog instead.
func Logr(tag *Tag, opts ...LogrOption) logr.Logger {
	if tag == nil {
		panic("log: Logr tag can't be nil")
	}
	s := &logrSink{tag: tag, level: defaultLogrLevel, callDepth: 1}
	for _, opt := range opts {
		opt(s)
	}
	return logr.New(s)
}

// LogrOption configures a [Logr] logger.
type LogrOption func(*logrSink)

// LogrLevel overrides the logr verbosity → gs level mapping. The default maps
// V(0) to INFO, V(1) to DEBUG and higher verbosity to TRACE.
func LogrLevel(fn func(level int) Level) LogrOption {
	return func(s *logrSink) {
		if fn != nil {
			s.level = fn
		}
	}
}

// defaultLogrLevel maps logr's verbosity onto gs's fixed levels.
func defaultLogrLevel(level int) Level {
	switch {
	case level <= 0:
		return InfoLevel
	case level == 1:
		return DebugLevel
	default:
		return TraceLevel
	}
}

// logrSink is [logr.LogSink] over one tag's logger. WithValues/WithName/
// WithCallDepth return copies, so a logger's sink is never mutated.
type logrSink struct {
	tag   *Tag
	level func(int) Level

	// name is the accumulated Logger.WithName path.
	name string
	// values are Logger.WithValues fields, already converted.
	values []Field
	// callDepth is RuntimeInfo.CallDepth plus any WithCallDepth offset.
	callDepth int
}

// Init adopts logr's call depth so caller attribution points at the library,
// not at this sink.
func (s *logrSink) Init(info logr.RuntimeInfo) {
	if info.CallDepth > 0 {
		s.callDepth = info.CallDepth
	}
}

func (s *logrSink) Enabled(level int) bool {
	return getLogger(s.tag).GetLevel().Enable(s.level(level))
}

func (s *logrSink) Info(level int, msg string, kv ...any) {
	// Logger.Info already checks Enabled, but Error does not; keep both calls
	// honoring the tag's configured level.
	if !s.Enabled(level) {
		return
	}
	file, line := s.caller()
	appendEvent(context.Background(), s.level(level), s.tag.tag, getLogger(s.tag),
		file, line, s.fields(msg, kv)...)
}

func (s *logrSink) Error(err error, msg string, kv ...any) {
	if !getLogger(s.tag).GetLevel().Enable(ErrorLevel) {
		return
	}
	fields := s.fields(msg, kv)
	if err != nil {
		fields = append(fields, Err(err))
	}
	file, line := s.caller()
	appendEvent(context.Background(), ErrorLevel, s.tag.tag, getLogger(s.tag),
		file, line, fields...)
}

func (s *logrSink) WithValues(kv ...any) logr.LogSink {
	ns := *s
	ns.values = make([]Field, 0, len(s.values)+len(kv)/2)
	ns.values = append(ns.values, s.values...)
	ns.values = append(ns.values, logrFields(kv)...)
	return &ns
}

func (s *logrSink) WithName(name string) logr.LogSink {
	ns := *s
	if ns.name == "" {
		ns.name = name
	} else {
		ns.name = ns.name + "." + name
	}
	return &ns
}

// WithCallDepth implements [logr.CallDepthLogSink], letting a wrapper ask the
// sink to skip its own frames.
func (s *logrSink) WithCallDepth(depth int) logr.LogSink {
	ns := *s
	ns.callDepth += depth
	return &ns
}

func (s *logrSink) fields(msg string, kv []any) []Field {
	out := make([]Field, 0, 1+len(s.values)+len(kv)/2+1)
	out = append(out, Msg(msg))
	if s.name != "" {
		out = append(out, String("logger", s.name))
	}
	out = append(out, s.values...)
	out = append(out, logrFields(kv)...)
	return out
}

func logrFields(kv []any) []Field {
	out := make([]Field, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		key, ok := kv[i].(string)
		if !ok {
			continue // logr keys are strings; skip a malformed pair
		}
		out = appendLogrValue(out, key, kv[i+1])
	}
	return out
}

func appendLogrValue(out []Field, key string, v any) []Field {
	switch val := v.(type) {
	case logr.Marshaler:
		return append(out, Any(key, val.MarshalLog()))
	case error:
		if key == "error" {
			return append(out, Err(val))
		}
		return append(out, String(key, val.Error()))
	case time.Duration:
		return append(out, String(key, val.String()))
	case time.Time:
		return append(out, String(key, val.Format(time.RFC3339Nano)))
	default:
		return append(out, Any(key, val))
	}
}

// caller resolves the library call site. callDepth frames sit between the
// caller of Logger.Info/Error and this sink (RuntimeInfo.CallDepth is 1);
// one extra frame skips caller itself and one skips this sink's Info/Error.
func (s *logrSink) caller() (string, int) {
	depth := s.callDepth
	if depth <= 0 {
		depth = 1
	}
	_, file, line, _ := runtime.Caller(2 + depth)
	return file, line
}

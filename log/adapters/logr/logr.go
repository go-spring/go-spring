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

// Package logradapter routes libraries that log through the go-logr interface
// (client-go, the OpenTelemetry SDK, controller-runtime) into the Go-Spring
// log pipeline. It is an optional module: the core log package depends only on
// the standard library.
package logradapter

import (
	"context"
	"time"

	"github.com/go-logr/logr"

	"go-spring.org/log"
)

// Option configures a [Logger].
type Option func(*sink)

// Level overrides the logr verbosity → gs level mapping. It defaults to
// [DefaultLevel].
func Level(fn func(level int) log.Level) Option {
	return func(s *sink) {
		if fn != nil {
			s.level = fn
		}
	}
}

// Logger returns a [logr.Logger] that writes into the gs log pipeline under
// tag:
//
//	otel.SetLogger(logradapter.Logger(tagLogr))
//	klog.SetLogger(logradapter.Logger(tagLogr))
//
// logr calls carry no context, so context fields (trace_id) are not injected
// for logr records. Libraries that need them should log through slog instead.
func Logger(tag *log.Tag, opts ...Option) logr.Logger {
	if tag == nil {
		panic("logradapter: tag can't be nil")
	}
	s := &sink{tag: tag, level: DefaultLevel, callDepth: 1}
	for _, opt := range opts {
		opt(s)
	}
	return logr.New(s)
}

// DefaultLevel maps logr's verbosity onto gs's fixed levels: V(0) to INFO,
// V(1) to DEBUG and higher verbosity to TRACE. Negative levels cannot come from
// [logr.Logger] (it clamps them to 0) and fall back to INFO.
func DefaultLevel(level int) log.Level {
	switch {
	case level <= 0:
		return log.InfoLevel
	case level == 1:
		return log.DebugLevel
	default:
		return log.TraceLevel
	}
}

// sink is [logr.LogSink] over one tag's logger. WithValues/WithName/
// WithCallDepth return copies, so a logger's sink is never mutated.
type sink struct {
	tag   *log.Tag
	level func(int) log.Level

	// name is the accumulated Logger.WithName path.
	name string
	// values are Logger.WithValues fields, already converted.
	values []log.Field
	// callDepth is RuntimeInfo.CallDepth plus any WithCallDepth offset.
	callDepth int
}

var (
	_ logr.LogSink          = (*sink)(nil)
	_ logr.CallDepthLogSink = (*sink)(nil)
)

// Init adopts logr's call depth so caller attribution points at the library,
// not at this sink.
func (s *sink) Init(info logr.RuntimeInfo) {
	if info.CallDepth > 0 {
		s.callDepth = info.CallDepth
	}
}

func (s *sink) Enabled(level int) bool {
	return s.tag.Enabled(s.level(level))
}

func (s *sink) Info(level int, msg string, kv ...any) {
	// Logger.Info already checks Enabled; the check here skips building fields
	// for a disabled level.
	if !s.Enabled(level) {
		return
	}
	log.Record(context.Background(), s.level(level), s.tag, s.callerSkip(), s.fields(msg, kv)...)
}

func (s *sink) Error(err error, msg string, kv ...any) {
	if !s.tag.Enabled(log.ErrorLevel) {
		return
	}
	fields := s.fields(msg, kv)
	if err != nil {
		fields = append(fields, log.Err(err))
	}
	log.Record(context.Background(), log.ErrorLevel, s.tag, s.callerSkip(), fields...)
}

func (s *sink) WithValues(kv ...any) logr.LogSink {
	ns := *s
	ns.values = make([]log.Field, 0, len(s.values)+(len(kv)+1)/2)
	ns.values = append(ns.values, s.values...)
	ns.values = appendValues(ns.values, kv)
	return &ns
}

func (s *sink) WithName(name string) logr.LogSink {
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
func (s *sink) WithCallDepth(depth int) logr.LogSink {
	ns := *s
	ns.callDepth += depth
	return &ns
}

func (s *sink) fields(msg string, kv []any) []log.Field {
	out := make([]log.Field, 0, 2+len(s.values)+(len(kv)+1)/2)
	out = append(out, log.Msg(msg))
	if s.name != "" {
		out = append(out, log.String("logger", s.name))
	}
	out = append(out, s.values...)
	return appendValues(out, kv)
}

// appendValues appends logr's key/value pairs to out, skipping a pair whose key
// is not a string (logr keys are strings).
func appendValues(out []log.Field, kv []any) []log.Field {
	for i := 0; i+1 < len(kv); i += 2 {
		key, ok := kv[i].(string)
		if !ok {
			continue
		}
		out = appendValue(out, key, kv[i+1])
	}
	return out
}

func appendValue(out []log.Field, key string, v any) []log.Field {
	switch val := v.(type) {
	case logr.Marshaler:
		return append(out, log.Any(key, val.MarshalLog()))
	case error:
		if key == "error" {
			return append(out, log.Err(val))
		}
		return append(out, log.String(key, val.Error()))
	case time.Duration:
		return append(out, log.String(key, val.String()))
	case time.Time:
		return append(out, log.String(key, val.Format(time.RFC3339Nano)))
	default:
		return append(out, log.Any(key, val))
	}
}

// callerSkip is Record's frame count. logr adds callDepth frames between the
// end user and this sink (RuntimeInfo.CallDepth is 1); recordFields, Record and
// this sink's Info/Error method add three more.
func (s *sink) callerSkip() int {
	depth := s.callDepth
	if depth <= 0 {
		depth = 1
	}
	return depth + 3
}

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

// Package zapadapter routes libraries that log through go.uber.org/zap into
// the Go-Spring log pipeline. It is an optional module: the core log package
// depends only on the standard library.
package zapadapter

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"go.uber.org/zap/zapcore"

	"go-spring.org/log"
)

// Option configures a [Core].
type Option func(*core)

// Level overrides the zap → gs level mapping. It defaults to [DefaultLevel].
func Level(fn func(zapcore.Level) log.Level) Option {
	return func(c *core) {
		if fn != nil {
			c.level = fn
		}
	}
}

// Core returns a [zapcore.Core] that writes into the gs log pipeline under
// tag. Install it as the zap logger's core:
//
//	logger := zap.New(zapadapter.Core(tag), zap.AddCaller())
//
// Fields, the message, the logger name, the caller and a captured stack are
// forwarded; filtering stays with the tag's configured logger, so one log
// config governs both sources.
func Core(tag *log.Tag, opts ...Option) zapcore.Core {
	if tag == nil {
		panic("zapadapter: tag can't be nil")
	}
	c := &core{tag: tag, level: DefaultLevel}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// DefaultLevel maps zap's levels onto gs's fixed levels: Debug to DEBUG, Info
// to INFO, Warn to WARN, Error and DPanic to ERROR, Panic and Fatal to FATAL.
// Levels below Debug (custom verbosity) fall back to TRACE.
func DefaultLevel(l zapcore.Level) log.Level {
	switch {
	case l < zapcore.DebugLevel:
		return log.TraceLevel
	case l == zapcore.DebugLevel:
		return log.DebugLevel
	case l < zapcore.WarnLevel:
		return log.InfoLevel
	case l < zapcore.ErrorLevel:
		return log.WarnLevel
	case l < zapcore.PanicLevel: // Error and DPanic
		return log.ErrorLevel
	default: // Panic and Fatal
		return log.FatalLevel
	}
}

// core is [zapcore.Core] over one tag's logger. With returns a copy, so a
// logger's core is never mutated.
type core struct {
	tag    *log.Tag
	level  func(zapcore.Level) log.Level
	fields []log.Field
}

var _ zapcore.Core = (*core)(nil)

func (c *core) Enabled(l zapcore.Level) bool {
	return c.tag.Enabled(c.level(l))
}

func (c *core) With(fs []zapcore.Field) zapcore.Core {
	nc := *c
	nc.fields = make([]log.Field, 0, len(c.fields)+len(fs))
	nc.fields = append(nc.fields, c.fields...)
	nc.fields = appendFields(nc.fields, fs)
	return &nc
}

func (c *core) Check(ent zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(ent.Level) {
		return ce.AddCore(ent, c)
	}
	return ce
}

// Write forwards the entry. zap already resolved the caller, so the adapter
// hands the coordinates straight to [log.RecordAt]; the logger name and a
// captured stack become fields. zap records carry no context, hence context
// fields (trace_id) are not injected.
func (c *core) Write(ent zapcore.Entry, fs []zapcore.Field) error {
	file, line := "", 0
	if ent.Caller.Defined {
		file, line = ent.Caller.File, ent.Caller.Line
	}
	out := make([]log.Field, 0, 2+len(c.fields)+len(fs))
	out = append(out, log.Msg(ent.Message))
	if ent.LoggerName != "" {
		out = append(out, log.String("logger", ent.LoggerName))
	}
	if ent.Stack != "" {
		out = append(out, log.String("stacktrace", ent.Stack))
	}
	out = append(out, c.fields...)
	out = appendFields(out, fs)
	log.RecordAt(context.Background(), c.level(ent.Level), c.tag, file, line, out...)
	return nil
}

// Sync implements [zapcore.Core]; the gs pipeline owns its own flushing.
func (c *core) Sync() error { return nil }

// appendFields converts zap fields into gs fields, flattening namespaces with a
// "." prefix and appending into out.
func appendFields(out []log.Field, fs []zapcore.Field) []log.Field {
	prefix := ""
	for _, f := range fs {
		if f.Type == zapcore.NamespaceType {
			prefix = joinKey(prefix, f.Key)
			continue
		}
		out = appendField(out, joinKey(prefix, f.Key), f)
	}
	return out
}

func joinKey(prefix, key string) string {
	switch {
	case prefix == "":
		return key
	case key == "":
		return prefix
	default:
		return prefix + "." + key
	}
}

func appendField(out []log.Field, key string, f zapcore.Field) []log.Field {
	switch f.Type {
	case zapcore.SkipType:
		return out
	case zapcore.BoolType:
		return append(out, log.Bool(key, f.Integer != 0))
	case zapcore.Int64Type, zapcore.Int32Type, zapcore.Int16Type, zapcore.Int8Type:
		return append(out, log.Int(key, f.Integer))
	case zapcore.Uint64Type, zapcore.Uint32Type, zapcore.Uint16Type, zapcore.Uint8Type, zapcore.UintptrType:
		return append(out, log.Uint(key, uint64(f.Integer)))
	case zapcore.Float64Type:
		return append(out, log.Float(key, math.Float64frombits(uint64(f.Integer))))
	case zapcore.Float32Type:
		return append(out, log.Float(key, float64(math.Float32frombits(uint32(f.Integer)))))
	case zapcore.StringType:
		return append(out, log.String(key, f.String))
	case zapcore.ByteStringType:
		if b, ok := f.Interface.([]byte); ok {
			return append(out, log.String(key, string(b)))
		}
		return append(out, log.Any(key, f.Interface))
	case zapcore.BinaryType:
		return append(out, log.Any(key, f.Interface))
	case zapcore.Complex128Type, zapcore.Complex64Type:
		return append(out, log.String(key, fmt.Sprint(f.Interface)))
	case zapcore.ErrorType:
		err, ok := f.Interface.(error)
		if !ok {
			return append(out, log.Any(key, f.Interface))
		}
		if key == "error" {
			return append(out, log.Err(err))
		}
		return append(out, log.String(key, err.Error()))
	case zapcore.DurationType:
		return append(out, log.String(key, time.Duration(f.Integer).String()))
	case zapcore.TimeType:
		loc := time.UTC
		if l, ok := f.Interface.(*time.Location); ok && l != nil {
			loc = l
		}
		return append(out, log.String(key, time.Unix(0, f.Integer).In(loc).Format(time.RFC3339Nano)))
	case zapcore.TimeFullType:
		if t, ok := f.Interface.(time.Time); ok {
			return append(out, log.String(key, t.Format(time.RFC3339Nano)))
		}
		return append(out, log.Any(key, f.Interface))
	case zapcore.ReflectType:
		return append(out, log.Any(key, f.Interface))
	case zapcore.InlineMarshalerType:
		enc := zapcore.NewMapObjectEncoder()
		f.AddTo(enc)
		keys := make([]string, 0, len(enc.Fields))
		for k := range enc.Fields {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			out = append(out, log.Any(joinKey(key, k), enc.Fields[k]))
		}
		return out
	case zapcore.ArrayMarshalerType, zapcore.ObjectMarshalerType, zapcore.StringerType:
		// Let zap's own object encoder render the value, so marshalers keep
		// their content instead of being marshalled as an opaque struct.
		enc := zapcore.NewMapObjectEncoder()
		f.AddTo(enc)
		if v, ok := enc.Fields[f.Key]; ok {
			return append(out, log.Any(key, v))
		}
		return append(out, log.Any(key, enc.Fields))
	default:
		return append(out, log.Any(key, f.Interface))
	}
}

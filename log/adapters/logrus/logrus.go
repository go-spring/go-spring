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

// Package logrusadapter routes libraries that log through
// github.com/sirupsen/logrus into the Go-Spring log pipeline. It is an
// optional module: the core log package depends only on the standard library.
package logrusadapter

import (
	"context"
	"slices"
	"time"

	"github.com/sirupsen/logrus"

	"go-spring.org/log"
)

// Option configures a [Hook].
type Option func(*hook)

// Level overrides the logrus → gs level mapping. It defaults to
// [DefaultLevel].
func Level(fn func(logrus.Level) log.Level) Option {
	return func(h *hook) {
		if fn != nil {
			h.level = fn
		}
	}
}

// Hook returns a [logrus.Hook] that writes into the gs log pipeline under tag.
// Install it on the logrus logger:
//
//	logger := logrus.New()
//	logger.AddHook(logrusadapter.Hook(tag))
//
// Fields, the message, the entry's context and — when logrus reports it — the
// caller are forwarded; filtering stays with the tag's configured logger, so
// one log config governs both sources.
func Hook(tag *log.Tag, opts ...Option) logrus.Hook {
	if tag == nil {
		panic("logrusadapter: tag can't be nil")
	}
	h := &hook{tag: tag, level: DefaultLevel}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// DefaultLevel maps logrus's levels onto gs's fixed levels: Trace to TRACE,
// Debug to DEBUG, Info to INFO, Warn to WARN, Error to ERROR, Panic to PANIC
// and Fatal to FATAL; unknown values fall back to FATAL.
func DefaultLevel(l logrus.Level) log.Level {
	switch l {
	case logrus.TraceLevel:
		return log.TraceLevel
	case logrus.DebugLevel:
		return log.DebugLevel
	case logrus.InfoLevel:
		return log.InfoLevel
	case logrus.WarnLevel:
		return log.WarnLevel
	case logrus.ErrorLevel:
		return log.ErrorLevel
	case logrus.PanicLevel:
		return log.PanicLevel
	default: // logrus.FatalLevel and unknown values
		return log.FatalLevel
	}
}

type hook struct {
	tag   *log.Tag
	level func(logrus.Level) log.Level
}

var _ logrus.Hook = (*hook)(nil)

func (h *hook) Levels() []logrus.Level {
	return logrus.AllLevels
}

// Fire forwards one entry. The record inherits the entry's context (logrus's
// WithContext), so context fields such as trace_id are injected when present;
// an entry without one falls back to [context.Background]. The caller is
// recorded only when the logger has ReportCaller enabled.
func (h *hook) Fire(e *logrus.Entry) error {
	level := h.level(e.Level)
	if !h.tag.Enabled(level) {
		return nil
	}

	fields := entryFields(e)

	file, line := "", 0
	if e.HasCaller() {
		file, line = e.Caller.File, e.Caller.Line
	}
	ctx := e.Context
	if ctx == nil {
		ctx = context.Background()
	}
	log.RecordAt(ctx, level, h.tag, file, line, fields...)
	return nil
}

// entryFields converts one entry's message and data into gs fields. The map is
// unordered, so keys are sorted for stable output; the single-field case skips
// the sort and its allocation.
func entryFields(e *logrus.Entry) []log.Field {
	fields := make([]log.Field, 0, 1+len(e.Data))
	fields = append(fields, log.Msg(e.Message))
	switch len(e.Data) {
	case 0:
		return fields
	case 1:
		for k, v := range e.Data {
			fields = appendValue(fields, k, v)
		}
		return fields
	}

	// A small map keeps the key list on the stack; larger ones fall back to the
	// heap.
	var keyBuf [8]string
	keys := keyBuf[:0]
	if len(e.Data) > len(keyBuf) {
		keys = make([]string, 0, len(e.Data))
	}
	for k := range e.Data {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fields = appendValue(fields, k, e.Data[k])
	}
	return fields
}

func appendValue(out []log.Field, key string, v any) []log.Field {
	switch val := v.(type) {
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

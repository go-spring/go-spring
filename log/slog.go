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
	"log/slog"
	"runtime"
	"time"
)

// SlogHandler returns a [slog.Handler] that forwards every record into this
// package's log pipeline under tag. It is the receiving end of Go's standard
// logging track: an application installs it once,
//
//	slog.SetDefault(slog.New(log.SlogHandler(log.TagAppDef)))
//
// and every library that logs through slog joins the same tag routing, level
// configuration, layout and context fields (trace_id) as the framework's own
// lines.
//
// The handler only converts and forwards; filtering and formatting stay with
// the tag's configured logger, so the same log config governs both sources.
func SlogHandler(tag *Tag, opts ...SlogOption) slog.Handler {
	if tag == nil {
		panic("log: SlogHandler tag can't be nil")
	}
	h := &slogHandler{tag: tag, level: defaultSlogLevel, groupSep: "."}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// SlogOption configures a [SlogHandler].
type SlogOption func(*slogHandler)

// SlogLevel overrides the slog→gs level mapping. The default maps slog's
// level offsets onto this package's fixed levels (see defaultSlogLevel).
func SlogLevel(fn func(slog.Level) Level) SlogOption {
	return func(h *slogHandler) {
		if fn != nil {
			h.level = fn
		}
	}
}

// SlogGroupSeparator sets the separator used to flatten slog groups
// (default "."). A group attr "http" with child "method" becomes "http.method".
func SlogGroupSeparator(sep string) SlogOption {
	return func(h *slogHandler) {
		h.groupSep = sep
	}
}

// defaultSlogLevel maps slog's relative levels onto gs's fixed levels.
func defaultSlogLevel(l slog.Level) Level {
	switch {
	case l < slog.LevelDebug:
		return TraceLevel
	case l < slog.LevelInfo:
		return DebugLevel
	case l < slog.LevelWarn:
		return InfoLevel
	case l < slog.LevelError:
		return WarnLevel
	default:
		return ErrorLevel
	}
}

// slogHandler is [slog.Handler] over one tag's logger. It is immutable: WithAttrs
// and WithGroup return copies, so the handler a logger holds is never mutated.
type slogHandler struct {
	tag      *Tag
	level    func(slog.Level) Level
	groupSep string

	// attrs are logger-scoped fields (slog.Logger.With), already flattened.
	attrs []Field
	// group is the flattening prefix from slog.Logger.WithGroup.
	group string
}

func (h *slogHandler) Enabled(_ context.Context, l slog.Level) bool {
	return getLogger(h.tag).GetLevel().Enable(h.level(l))
}

func (h *slogHandler) Handle(ctx context.Context, r slog.Record) error {
	if ctx == nil {
		ctx = context.Background()
	}
	fields := make([]Field, 0, 1+len(h.attrs)+r.NumAttrs())
	fields = append(fields, Msg(r.Message))
	fields = append(fields, h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		fields = appendSlogAttr(fields, h.group, h.groupSep, a)
		return true
	})

	file, line := slogCaller(r.PC)
	appendEvent(ctx, h.level(r.Level), h.tag.tag, getLogger(h.tag), file, line, fields...)
	return nil
}

func (h *slogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	nh := *h
	nh.attrs = make([]Field, 0, len(h.attrs)+len(attrs))
	nh.attrs = append(nh.attrs, h.attrs...)
	for _, a := range attrs {
		nh.attrs = appendSlogAttr(nh.attrs, h.group, h.groupSep, a)
	}
	return &nh
}

func (h *slogHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	nh := *h
	if nh.group == "" {
		nh.group = name
	} else {
		nh.group = nh.group + nh.groupSep + name
	}
	return &nh
}

// appendSlogAttr converts one slog attr (or group) into gs fields, applying the
// group prefix. Attributes an slog handler may encounter but this package has a
// direct field for are mapped to it; everything else goes through Any, so no
// value is lost.
func appendSlogAttr(out []Field, prefix, sep string, a slog.Attr) []Field {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return out
	}
	if a.Value.Kind() == slog.KindGroup {
		groupPrefix := prefix
		if a.Key != "" {
			groupPrefix = joinSlogKey(prefix, a.Key, sep)
		}
		for _, child := range a.Value.Group() {
			out = appendSlogAttr(out, groupPrefix, sep, child)
		}
		return out
	}

	key := joinSlogKey(prefix, a.Key, sep)
	switch a.Value.Kind() {
	case slog.KindString:
		return append(out, String(key, a.Value.String()))
	case slog.KindInt64:
		return append(out, Int(key, a.Value.Int64()))
	case slog.KindUint64:
		return append(out, Uint(key, a.Value.Uint64()))
	case slog.KindFloat64:
		return append(out, Float(key, a.Value.Float64()))
	case slog.KindBool:
		return append(out, Bool(key, a.Value.Bool()))
	case slog.KindDuration:
		return append(out, String(key, a.Value.Duration().String()))
	case slog.KindTime:
		return append(out, String(key, a.Value.Time().Format(time.RFC3339Nano)))
	default:
		v := a.Value.Any()
		if err, ok := v.(error); ok && a.Key == "error" {
			return append(out, Err(err))
		}
		return append(out, Any(key, v))
	}
}

func joinSlogKey(prefix, key, sep string) string {
	switch {
	case prefix == "":
		return key
	case key == "":
		return prefix
	default:
		return prefix + sep + key
	}
}

// slogCaller resolves the caller pc slog captured for the record. It is 0 only
// when the process disabled pc capture (slog's internal IgnorePC), in which case
// the caller is left empty rather than pointing at this handler.
func slogCaller(pc uintptr) (string, int) {
	if pc == 0 {
		return "", 0
	}
	frames := runtime.CallersFrames([]uintptr{pc})
	frame, _ := frames.Next()
	return frame.File, frame.Line
}

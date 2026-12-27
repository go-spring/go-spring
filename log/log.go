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
	"os"
	"runtime"
	"time"
)

var (
	// defaultLayout is the default layout for log messages.
	defaultLayout = &TextLayout{
		BaseLayout: BaseLayout{
			FileLineMaxLength: 48,
		},
	}

	// defaultLogger is the fallback logger that will be used if no custom logger
	// is configured for a specific tag.
	defaultLogger Logger = &ConsoleLogger{
		LoggerBase: LoggerBase{
			Level: LevelRange{
				MinLevel: defaultLogLevel(),
				MaxLevel: MaxLevel,
			},
		},
		Layout: defaultLayout,
		appender: &ConsoleAppender{
			AppenderBase: AppenderBase{
				Layout: defaultLayout,
			},
		},
	}

	// TagAppDef is the default tag for application-related logs.
	TagAppDef = RegisterAppTag("def", "")

	// TagBizDef is the default tag for business-related logs.
	TagBizDef = RegisterBizTag("def", "")

	// ReportError is an optional hook function that is invoked whenever an error
	// occurs during logging. It can be overridden to handle error reporting, such as
	// logging the error to a separate error log or sending alerts.
	ReportError = func(err error) {}

	// TimeNow is an optional override function that provides a custom timestamp.
	// It can be replaced during testing or in special cases where a fixed time
	// is required, ensuring consistency in log events across test runs.
	TimeNow func(ctx context.Context) time.Time

	// StringFromContext is an optional hook to extract a string (e.g., trace ID)
	// from the context. This string will be attached to the log event.
	// Avoid performing complex calculations in this function.
	// It's recommended to use cached results for better performance.
	StringFromContext func(ctx context.Context) string

	// FieldsFromContext is an optional hook to extract structured fields
	// (e.g., trace ID, span ID, or request metadata) from the context.
	// Avoid performing complex calculations in this function.
	// It's recommended to use cached results for better performance.
	FieldsFromContext func(ctx context.Context) []Field
)

// defaultLogLevel returns the default log level for the default logger.
// It checks the environment variable "GS_LOGGER_DEFAULT_LEVEL" and returns
// the corresponding log level. If the environment variable is not set,
// it defaults to InfoLevel.
func defaultLogLevel() Level {
	s, ok := os.LookupEnv("GS_LOGGER_DEFAULT_LEVEL")
	if !ok {
		return InfoLevel
	}
	r, err := ParseLevelRange(s)
	if err != nil {
		panic(err) // can panic here
	}
	return r.MinLevel
}

// RegisterAppTag registers or retrieves a Tag intended for application-layer logs,
// which are typically used to log events related to the application lifecycle,
// such as startup, shutdown, or health checks.
//   - subType: component or module name
//   - action: lifecycle phase or behavior (optional)
func RegisterAppTag(subType, action string) *Tag {
	return RegisterTag(BuildTag("app", subType, action))
}

// RegisterBizTag registers or retrieves a Tag intended for business-logic logs.
//   - subType: business domain or feature name
//   - action: operation being logged (optional)
func RegisterBizTag(subType, action string) *Tag {
	return RegisterTag(BuildTag("biz", subType, action))
}

// RegisterRPCTag registers or retrieves a Tag intended for RPC logs,
// covering external/internal dependency interactions.
//   - subType: protocol or target system (e.g., http, grpc, redis)
//   - action: RPC phase (e.g., send, retry, fail)
func RegisterRPCTag(subType, action string) *Tag {
	return RegisterTag(BuildTag("rpc", subType, action))
}

// getLogger returns the logger associated with the given tag.
// If no logger is bound, the default logger is returned.
func getLogger(tag *Tag) Logger {
	if l := tag.logger.Load().Logger; l != nil {
		return l
	}
	return defaultLogger
}

// Trace logs a message at TraceLevel using an optional lazy field generator.
// The msg parameter must be a constant string without formatting verbs;
// put variable data into fields returned by the generator instead.
// The generator may be omitted (or nil) when the call has no fields to add;
// only the first generator is used, and it is only invoked if the level is
// enabled.
func Trace(ctx context.Context, tag *Tag, msg string, fns ...func() []Field) {
	if l := getLogger(tag); l.GetLevel().Enable(TraceLevel) {
		var fields []Field
		if len(fns) > 0 && fns[0] != nil {
			fields = fns[0]()
		}
		record(ctx, TraceLevel, tag.tag, l, 2, msg, nil, fields)
	}
}

// Debug logs a message at DebugLevel using an optional lazy field generator.
// The msg parameter must be a constant string without formatting verbs;
// put variable data into fields returned by the generator instead.
// The generator may be omitted (or nil) when the call has no fields to add;
// only the first generator is used, and it is only invoked if the level is
// enabled.
func Debug(ctx context.Context, tag *Tag, msg string, fns ...func() []Field) {
	if l := getLogger(tag); l.GetLevel().Enable(DebugLevel) {
		var fields []Field
		if len(fns) > 0 && fns[0] != nil {
			fields = fns[0]()
		}
		record(ctx, DebugLevel, tag.tag, l, 2, msg, nil, fields)
	}
}

// Info logs a message with structured fields at InfoLevel.
// The msg parameter must be a constant string without formatting verbs;
// put variable data into fields instead.
func Info(ctx context.Context, tag *Tag, msg string, fields ...Field) {
	if l := getLogger(tag); l.GetLevel().Enable(InfoLevel) {
		record(ctx, InfoLevel, tag.tag, l, 2, msg, nil, fields)
	}
}

// Warn logs a message with structured fields at WarnLevel.
// The msg parameter must be a constant string without formatting verbs;
// put variable data into fields instead.
func Warn(ctx context.Context, tag *Tag, msg string, fields ...Field) {
	if l := getLogger(tag); l.GetLevel().Enable(WarnLevel) {
		record(ctx, WarnLevel, tag.tag, l, 2, msg, nil, fields)
	}
}

// Error logs an error with a message and structured fields at ErrorLevel.
// A non-nil err is emitted under the fixed error key; a nil err emits no error
// field. The msg parameter must be a constant string without formatting verbs;
// put variable data into fields instead.
func Error(ctx context.Context, tag *Tag, err error, msg string, fields ...Field) {
	if l := getLogger(tag); l.GetLevel().Enable(ErrorLevel) {
		record(ctx, ErrorLevel, tag.tag, l, 2, msg, err, fields)
	}
}

// Panic logs a message with structured fields at PanicLevel.
// The msg parameter must be a constant string without formatting verbs;
// put variable data into fields instead.
func Panic(ctx context.Context, tag *Tag, msg string, fields ...Field) {
	if l := getLogger(tag); l.GetLevel().Enable(PanicLevel) {
		record(ctx, PanicLevel, tag.tag, l, 2, msg, nil, fields)
	}
}

// Fatal logs a message with structured fields at FatalLevel.
// The msg parameter must be a constant string without formatting verbs;
// put variable data into fields instead.
func Fatal(ctx context.Context, tag *Tag, msg string, fields ...Field) {
	if l := getLogger(tag); l.GetLevel().Enable(FatalLevel) {
		record(ctx, FatalLevel, tag.tag, l, 2, msg, nil, fields)
	}
}

// Record logs a message at the given level for the given tag. The caller
// supplies the complete field sequence; Record injects no msg field.
func Record(ctx context.Context, level Level, tag *Tag, skip int, fields ...Field) {
	if l := getLogger(tag); l.GetLevel().Enable(level) {
		recordFields(ctx, level, tag.tag, l, skip, fields...)
	}
}

// RecordAt logs fields at level for the given tag with explicit caller
// coordinates. Unlike [Record], which derives file/line from a frame-skip
// count, it is the seam for adapters whose source library has already resolved
// the caller (zap/logrus `Entry.Caller`, zerolog's parsed caller field).
func RecordAt(ctx context.Context, level Level, tag *Tag, file string, line int, fields ...Field) {
	if l := getLogger(tag); l.GetLevel().Enable(level) {
		appendEvent(ctx, level, tag.tag, l, file, line, fields...)
	}
}

// record performs the actual logging logic after level checking and builds the
// entry's [error, msg, fields...] sequence.
func record(ctx context.Context, level Level, tag string, logger Logger, skip int, msg string, err error, fields []Field) {
	file, line := caller(skip)
	appendEntry(ctx, level, tag, logger, file, line, msg, err, fields)
}

// recordFields is the Record path: the caller already ordered its fields.
func recordFields(ctx context.Context, level Level, tag string, logger Logger, skip int, fields ...Field) {
	file, line := caller(skip)
	appendEvent(ctx, level, tag, logger, file, line, fields...)
}

func caller(skip int) (string, int) {
	// skip is expressed relative to record/recordFields, exactly as before this
	// helper existed; the extra frame is caller itself.
	switch callerType {
	case CallerTypeDefault:
		_, file, line, _ := runtime.Caller(skip + 1)
		return file, line
	case CallerTypeFast:
		return FastCaller(skip + 1)
	case CallerTypeNone:
		return "", 0
	default: // for linter
		return "", 0
	}
}

// appendEntry builds an Event whose fields are [Err, Msg, fields...] and hands
// it to logger. The sequence is copied into the event's inline array, so the
// common case allocates no slice.
func appendEntry(ctx context.Context, level Level, tag string, logger Logger,
	file string, line int, msg string, err error, fields []Field) {

	e := getEvent()
	n := 1 + len(fields)
	if err != nil {
		n++
	}
	var dst []Field
	if n <= len(e.inline) {
		dst = e.inline[:n]
	} else {
		dst = make([]Field, n)
	}
	i := 0
	if err != nil {
		dst[i] = Err(err)
		i++
	}
	dst[i] = Msg(msg)
	i++
	copy(dst[i:], fields)
	e.Fields = dst

	fillEvent(ctx, e, level, tag, file, line)
	logger.Append(e)
}

// appendEvent builds one Event from fields the caller already ordered (Record,
// RecordAt and the slog handler) and hands it to logger. file/line are the
// caller's coordinates: record walks the stack, an adapter already holds
// them.
func appendEvent(ctx context.Context, level Level, tag string, logger Logger, file string, line int, fields ...Field) {
	e := getEvent()
	if len(fields) <= len(e.inline) {
		dst := e.inline[:len(fields)]
		copy(dst, fields)
		e.Fields = dst
	} else {
		e.Fields = fields
	}

	fillEvent(ctx, e, level, tag, file, line)
	logger.Append(e)
}

// fillEvent sets the event's metadata and context-derived fields.
func fillEvent(ctx context.Context, e *Event, level Level, tag, file string, line int) {
	now := time.Now()
	if TimeNow != nil {
		now = TimeNow(ctx)
	}

	var ctxString string
	if StringFromContext != nil {
		ctxString = StringFromContext(ctx)
	}

	// Contextual fields, in evaluation order: what the context itself carries
	// (the WithFields chain, then the Collector's accumulated fields), and
	// finally whatever a user-installed FieldsFromContext hook returns. Later
	// wins on a duplicate key, so the hook keeps the last word it has always had.
	ctxFields := contextFields(ctx)
	if FieldsFromContext != nil {
		ctxFields = append(ctxFields, FieldsFromContext(ctx)...)
	}

	e.Level = level
	e.Time = now
	e.File = file
	e.Line = line
	e.Tag = tag
	e.CtxString = ctxString
	e.CtxFields = ctxFields
}

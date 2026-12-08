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

// Package zerologadapter routes libraries that log through
// github.com/rs/zerolog into the Go-Spring log pipeline. It is an optional
// module: the core log package depends only on the standard library.
//
// zerolog's hook API does not expose a record's fields, so this adapter sits
// on the logger's output writer and reads the JSON lines zerolog emits. Wire
// it as the logger's writer and leave zerolog.ConsoleWriter out of the chain:
//
//	logger := zerolog.New(zerologadapter.Writer(tag)).With().Timestamp().Caller().Logger()
package zerologadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go-spring.org/log"
)

// Option configures the writer.
type Option func(*writer)

// Level overrides the zerolog level-string → gs level mapping. It defaults to
// [DefaultLevel].
func Level(fn func(level string) log.Level) Option {
	return func(w *writer) {
		if fn != nil {
			w.level = fn
			w.customLevel = true
		}
	}
}

// Writer returns an [io.Writer] that converts zerolog's JSON output into gs
// records under tag. Caller attribution requires zerolog's Caller() option;
// records carry no context, so context fields (trace_id) are not injected.
func Writer(tag *log.Tag, opts ...Option) io.Writer {
	if tag == nil {
		panic("zerologadapter: tag can't be nil")
	}
	w := &writer{
		tag:          tag,
		level:        DefaultLevel,
		levelField:   "level",
		messageField: "message",
		callerField:  "caller",
	}
	for _, opt := range opts {
		opt(w)
	}
	w.levelToken = []byte(`"` + w.levelField + `":"`)
	return w
}

// FieldNames overrides the JSON field names zerolog was configured with
// (zerolog's package-level LevelFieldName, MessageFieldName and
// CallerFieldName globals). Empty values keep the default.
func FieldNames(level, message, caller string) Option {
	return func(w *writer) {
		if level != "" {
			w.levelField = level
		}
		if message != "" {
			w.messageField = message
		}
		if caller != "" {
			w.callerField = caller
		}
	}
}

// DefaultLevel maps zerolog's level strings onto gs's fixed levels: trace,
// debug, info, warn, error and fatal/panic; unknown strings fall back to INFO.
func DefaultLevel(s string) log.Level {
	return defaultLevelBytes([]byte(s))
}

// writer buffers zerolog output and handles one complete JSON line per record.
// Write may be called concurrently, so the buffer is guarded.
type writer struct {
	tag   *log.Tag
	level func(string) log.Level

	levelField   string
	messageField string
	callerField  string

	// levelToken is `"<levelField>":"`, the prefix zerolog writes first, used
	// to check the level before paying for JSON decoding.
	levelToken []byte
	// customLevel reports that Level was overridden, so the pre-decode check
	// cannot use the byte table.
	customLevel bool

	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.buf.Write(p)
	for {
		line := w.buf.Bytes()
		i := bytes.IndexByte(line, '\n')
		if i < 0 {
			break
		}
		w.handle(line[:i])
		w.buf.Next(i + 1)
	}
	return len(p), nil
}

// mapPool reuses the decoded field map; the JSON decoder is not reusable, so
// only the map is pooled.
var mapPool = sync.Pool{New: func() any { return make(map[string]any) }}

// handle converts one line. A line that is not a JSON object (e.g. a stray
// write from a custom zerolog writer) is kept as an INFO message rather than
// dropped.
func (w *writer) handle(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}

	// zerolog writes the level first, so a filtered record can be dropped
	// before any JSON decoding; an enabled record reuses the parsed level.
	lineLevel, hasLevel := w.lineLevel(line)
	if hasLevel && !w.tag.Enabled(lineLevel) {
		return
	}

	m := mapPool.Get().(map[string]any)
	clear(m)
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		if m != nil {
			clear(m)
			mapPool.Put(m)
		}
		log.RecordAt(context.Background(), log.InfoLevel, w.tag, "", 0, log.Msg(string(line)))
		return
	}
	if m == nil { // the line held a JSON null
		m = make(map[string]any)
	}

	level := lineLevel
	if !hasLevel {
		level = w.level(stringValue(m, w.levelField))
	}
	msg := stringValue(m, w.messageField)
	file, lineNo := parseCaller(stringValue(m, w.callerField))
	delete(m, w.levelField)
	delete(m, w.messageField)
	delete(m, w.callerField)
	delete(m, "time") // gs stamps the record itself

	// A small map keeps its key list on the stack; larger ones fall back to the
	// heap.
	var keyBuf [8]string
	keys := keyBuf[:0]
	if len(m) > len(keyBuf) {
		keys = make([]string, 0, len(m))
	}
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	fields := make([]log.Field, 0, 1+len(keys))
	fields = append(fields, log.Msg(msg))
	for _, k := range keys {
		fields = appendValue(fields, k, m[k])
	}
	log.RecordAt(context.Background(), level, w.tag, file, lineNo, fields...)

	// Do not keep an unusually large map alive in the pool.
	clear(m)
	if len(keys) <= 64 {
		mapPool.Put(m)
	}
}

// quoteByte terminates the level string in the raw line.
var quoteByte = []byte{'"'}

// lineLevel extracts the level before JSON decoding: zerolog writes the level
// field first. It reports false when the token is missing or malformed, in
// which case the caller falls back to the decoded map.
func (w *writer) lineLevel(line []byte) (log.Level, bool) {
	i := bytes.Index(line, w.levelToken)
	if i < 0 {
		return log.NoneLevel, false
	}
	name, _, ok := bytes.Cut(line[i+len(w.levelToken):], quoteByte)
	if !ok {
		return log.NoneLevel, false
	}
	if w.customLevel {
		return w.level(string(name)), true
	}
	return defaultLevelBytes(name), true
}

// zerologLevels is the single level-name table shared by [DefaultLevel] and the
// allocation-free pre-decode check.
var zerologLevels = [...]struct {
	name  []byte
	level log.Level
}{
	{[]byte("trace"), log.TraceLevel},
	{[]byte("debug"), log.DebugLevel},
	{[]byte("info"), log.InfoLevel},
	{[]byte("warn"), log.WarnLevel},
	{[]byte("error"), log.ErrorLevel},
	{[]byte("fatal"), log.FatalLevel},
	{[]byte("panic"), log.FatalLevel},
}

// defaultLevelBytes is the byte form of [DefaultLevel], used where the level is
// still a slice of the raw line.
func defaultLevelBytes(b []byte) log.Level {
	for i := range zerologLevels {
		if bytes.EqualFold(b, zerologLevels[i].name) {
			return zerologLevels[i].level
		}
	}
	return log.InfoLevel
}

func stringValue(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// parseCaller splits zerolog's "file:line" caller field.
func parseCaller(s string) (string, int) {
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return s, 0
	}
	line, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return s, 0
	}
	return s[:i], line
}

func appendValue(out []log.Field, key string, v any) []log.Field {
	switch val := v.(type) {
	case nil:
		return append(out, log.Nil(key))
	case string:
		return append(out, log.String(key, val))
	case bool:
		return append(out, log.Bool(key, val))
	case json.Number:
		if i, err := val.Int64(); err == nil {
			return append(out, log.Int(key, i))
		}
		// json.Number has no Uint64 helper; a value above MaxInt64 is still an
		// exact unsigned integer.
		if s := val.String(); !strings.ContainsAny(s, ".eE") {
			if u, err := strconv.ParseUint(s, 10, 64); err == nil {
				return append(out, log.Uint(key, u))
			}
		}
		if f, err := val.Float64(); err == nil {
			return append(out, log.Float(key, f))
		}
		return append(out, log.String(key, val.String()))
	default:
		return append(out, log.Any(key, val))
	}
}

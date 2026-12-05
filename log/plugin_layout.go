/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * You may not use this file except in compliance with the License.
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
	"strconv"
	"sync"
	"time"
)

// scratchPool supplies the small byte buffers the layouts render into before
// handing them to a Writer. A stack array would escape to the heap when passed
// to the Writer interface; pooling keeps the output path allocation-free.
var scratchPool = sync.Pool{New: func() any { return new([32]byte) }}

func init() {
	RegisterPlugin[TextLayout]("TextLayout")
	RegisterPlugin[JSONLayout]("JSONLayout")
}

// Layout defines how a log event is encoded into a writer.
// Implementations should write fully formatted log data to `w`.
// Layouts do NOT manage memory or buffering; callers are responsible.
type Layout interface {
	EncodeTo(e *Event, w Writer)
}

// BaseLayout provides common utilities for layouts, e.g., file:line formatting.
type BaseLayout struct {
	FileLineMaxLength int `PluginAttribute:"fileLineMaxLength,default=48"`
}

// GetFileLine returns the "file:line" string for a log event.
// If the result exceeds FileLineMaxLength,
// the leading part is truncated and replaced with "...".
func (c *BaseLayout) GetFileLine(e *Event) string {
	fileLine := e.File + ":" + strconv.Itoa(e.Line)
	if c.FileLineMaxLength <= 16 {
		return fileLine
	}
	if n := len(fileLine); n > c.FileLineMaxLength {
		fileLine = "..." + fileLine[n-c.FileLineMaxLength+3:]
	}
	return fileLine
}

// TextLayout encodes a log event as a human-readable text line.
type TextLayout struct {
	BaseLayout
}

// timeLayout is the fixed timestamp format both layouts render.
const timeLayout = "2006-01-02T15:04:05.000"

// appendTime writes t in timeLayout without allocating a string.
func appendTime(w Writer, t time.Time) {
	buf := scratchPool.Get().(*[32]byte)
	_, _ = w.Write(t.AppendFormat(buf[:0], timeLayout))
	scratchPool.Put(buf)
}

// writeFileLine writes "file:line", applying BaseLayout's truncation rule,
// without building an intermediate string.
func writeFileLine(w Writer, e *Event, maxLen int) {
	buf := scratchPool.Get().(*[32]byte)
	defer scratchPool.Put(buf)

	file, line := e.File, e.Line
	digits := strconv.AppendInt(buf[:0], int64(line), 10)
	n := len(file) + 1 + len(digits)

	if maxLen > 16 && n > maxLen {
		keep := maxLen - 3
		_, _ = w.WriteString("...")
		if keep <= len(digits) {
			_, _ = w.Write(digits[len(digits)-keep:])
			return
		}
		fileKeep := keep - len(digits) - 1
		if fileKeep < len(file) {
			_, _ = w.WriteString(file[len(file)-fileKeep:])
		} else {
			_, _ = w.WriteString(file)
		}
		_ = w.WriteByte(':')
		_, _ = w.Write(digits)
		return
	}

	_, _ = w.WriteString(file)
	_ = w.WriteByte(':')
	_, _ = w.Write(digits)
}

// writeFileLineJSON is writeFileLine with JSON escaping of the file path.
func writeFileLineJSON(w Writer, e *Event, maxLen int) {
	buf := scratchPool.Get().(*[32]byte)
	defer scratchPool.Put(buf)

	file, line := e.File, e.Line
	digits := strconv.AppendInt(buf[:0], int64(line), 10)
	n := len(file) + 1 + len(digits)

	if maxLen > 16 && n > maxLen {
		keep := maxLen - 3
		_, _ = w.WriteString("...")
		if keep <= len(digits) {
			_, _ = w.Write(digits[len(digits)-keep:])
			return
		}
		fileKeep := keep - len(digits) - 1
		if fileKeep < len(file) {
			WriteLogString(w, file[len(file)-fileKeep:])
		} else {
			WriteLogString(w, file)
		}
		_ = w.WriteByte(':')
		_, _ = w.Write(digits)
		return
	}

	WriteLogString(w, file)
	_ = w.WriteByte(':')
	_, _ = w.Write(digits)
}

// EncodeTo writes the log event to the provided writer in plain-text format.
func (c *TextLayout) EncodeTo(e *Event, w Writer) {
	const separator = "||"

	// Write basic header fields
	_, _ = w.WriteString("[")
	_, _ = w.WriteString(e.Level.UpperName())
	_, _ = w.WriteString("][")
	appendTime(w, e.Time)
	_, _ = w.WriteString("][")
	writeFileLine(w, e, c.FileLineMaxLength)
	_, _ = w.WriteString("] ")
	_, _ = w.WriteString(e.Tag)
	_, _ = w.WriteString(separator)
	if e.CtxString != "" {
		_, _ = w.WriteString(e.CtxString)
		_, _ = w.WriteString(separator)
	}

	// Encode structured fields
	enc := getTextEncoder(w, separator)
	enc.AppendEncoderBegin()
	EncodeFields(enc, e.CtxFields)
	EncodeFields(enc, e.Fields)
	enc.AppendEncoderEnd()
	putTextEncoder(enc)

	_ = w.WriteByte('\n')
}

// JSONLayout encodes a log event as a structured JSON object.
type JSONLayout struct {
	BaseLayout
}

// EncodeTo writes the log event to the provided writer in JSON format.
// appendTimeField writes a fixed-format timestamp as a JSON string value,
// without formatting it into a temporary string.
func (enc *JSONEncoder) appendTimeField(name string, t time.Time) {
	enc.AppendKey(name)
	enc.last = JSONTokenValue
	_ = enc.out.WriteByte('"')
	appendTime(enc.out, t)
	_ = enc.out.WriteByte('"')
}

// appendFileLineField writes file:line as a JSON string value, applying
// BaseLayout's truncation rule without an intermediate string.
func (enc *JSONEncoder) appendFileLineField(name string, e *Event, maxLen int) {
	enc.AppendKey(name)
	enc.last = JSONTokenValue
	_ = enc.out.WriteByte('"')
	writeFileLineJSON(enc.out, e, maxLen)
	_ = enc.out.WriteByte('"')
}

func (c *JSONLayout) EncodeTo(e *Event, w Writer) {
	enc := getJSONEncoder(w)
	enc.AppendEncoderBegin()

	// Write basic header fields
	String("level", e.Level.LowerName()).Encode(enc)
	enc.appendTimeField("time", e.Time)
	enc.appendFileLineField("fileLine", e, c.FileLineMaxLength)
	String("tag", e.Tag).Encode(enc)
	if e.CtxString != "" {
		String("ctxString", e.CtxString).Encode(enc)
	}

	// Encode structured fields
	EncodeFields(enc, e.CtxFields)
	EncodeFields(enc, e.Fields)
	enc.AppendEncoderEnd()
	putJSONEncoder(enc)

	_ = w.WriteByte('\n')
}

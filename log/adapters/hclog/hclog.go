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

// Package hclogadapter routes libraries that log through HashiCorp's
// github.com/hashicorp/go-hclog (Consul, Nomad, Vault SDKs) into the Go-Spring
// log pipeline. It is an optional module: the core log package depends only on
// the standard library.
package hclogadapter

import (
	"context"
	"io"
	stdlog "log"
	"strings"

	"github.com/hashicorp/go-hclog"

	"go-spring.org/log"
)

// Option configures a [Logger].
type Option func(*logger)

// Level overrides the hclog → gs level mapping. It defaults to
// [DefaultLevel].
func Level(fn func(hclog.Level) log.Level) Option {
	return func(l *logger) {
		if fn != nil {
			l.level = fn
		}
	}
}

// Logger returns an [hclog.Logger] that writes into the gs log pipeline under
// tag:
//
//	logger := hclogadapter.Logger(tag)
//	consulCfg.Logger = logger // e.g. api.Config.Logger
//
// Fields, the message, the logger name and the caller are recorded; filtering
// stays with the tag's configured logger. hclog calls carry no context, so
// trace_id is not injected.
func Logger(tag *log.Tag, opts ...Option) hclog.Logger {
	if tag == nil {
		panic("hclogadapter: tag can't be nil")
	}
	l := &logger{tag: tag, level: DefaultLevel}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// levelMapping is hclog's fixed level mapping onto gs's levels; NoLevel and
// unknown values fall back to INFO.
var levelMapping = map[hclog.Level]log.Level{
	hclog.Trace: log.TraceLevel,
	hclog.Debug: log.DebugLevel,
	hclog.Info:  log.InfoLevel,
	hclog.Warn:  log.WarnLevel,
	hclog.Error: log.ErrorLevel,
}

// DefaultLevel maps hclog's levels onto gs's fixed levels.
func DefaultLevel(l hclog.Level) log.Level {
	if gs, ok := levelMapping[l]; ok {
		return gs
	}
	return log.InfoLevel
}

const (
	// callerSkip is Record's frame count from emit: Record's caller is emit,
	// one more frame is the public logging method, and the library call site
	// sits above it.
	callerSkip = 4

	// stdlogSkip is the same for lines arriving through [logger.StandardWriter]:
	// the standard library's Printf/Println → output → Write path sits in
	// between, so the call site is further up. Calibrated against Go's log
	// package; TestStandardLoggerCaller pins it.
	stdlogSkip = 8
)

// logger implements [hclog.Logger] over one tag's logger. Every With-style
// method returns a copy, so a logger is never mutated.
type logger struct {
	tag   *log.Tag
	level func(hclog.Level) log.Level

	name    string
	implied []any // sorted key/value pairs, hclog.With semantics
}

var _ hclog.Logger = (*logger)(nil)

func (l *logger) Log(level hclog.Level, msg string, args ...any) {
	l.emit(callerSkip, level, msg, args...)
}

func (l *logger) Trace(msg string, args ...any) { l.emit(callerSkip, hclog.Trace, msg, args...) }
func (l *logger) Debug(msg string, args ...any) { l.emit(callerSkip, hclog.Debug, msg, args...) }
func (l *logger) Info(msg string, args ...any)  { l.emit(callerSkip, hclog.Info, msg, args...) }
func (l *logger) Warn(msg string, args ...any)  { l.emit(callerSkip, hclog.Warn, msg, args...) }
func (l *logger) Error(msg string, args ...any) { l.emit(callerSkip, hclog.Error, msg, args...) }

// emit forwards one record. skip counts the frames between this method and the
// caller of the public entry point that reached it.
func (l *logger) emit(skip int, level hclog.Level, msg string, args ...any) {
	if level == hclog.Off {
		return
	}
	gl := l.level(level)
	if !l.tag.Enabled(gl) {
		return
	}

	fields := make([]log.Field, 0, 2+(len(l.implied)+1)/2+(len(args)+1)/2)
	fields = append(fields, log.Msg(msg))
	if l.name != "" {
		fields = append(fields, log.String("logger", l.name))
	}
	fields = appendFields(fields, l.implied)
	fields = appendFields(fields, args)
	log.Record(context.Background(), gl, l.tag, skip, fields...)
}

func (l *logger) IsTrace() bool { return l.tag.Enabled(l.level(hclog.Trace)) }
func (l *logger) IsDebug() bool { return l.tag.Enabled(l.level(hclog.Debug)) }
func (l *logger) IsInfo() bool  { return l.tag.Enabled(l.level(hclog.Info)) }
func (l *logger) IsWarn() bool  { return l.tag.Enabled(l.level(hclog.Warn)) }
func (l *logger) IsError() bool { return l.tag.Enabled(l.level(hclog.Error)) }

// SetLevel is a no-op: the tag's configured logger owns filtering, so a
// library cannot change it behind the log configuration's back.
func (l *logger) SetLevel(hclog.Level) {}

// GetLevel reports the most verbose level currently enabled for the tag.
// hclog's severity levels run consecutively from Trace to Error, so the
// threshold is simply the first enabled one.
func (l *logger) GetLevel() hclog.Level {
	for level := hclog.Trace; level <= hclog.Error; level++ {
		if l.tag.Enabled(l.level(level)) {
			return level
		}
	}
	return hclog.Off
}

// With mirrors hclog's own With: later keys override earlier ones, keys are
// sorted, and an odd trailing value is kept under hclog.MissingKey.
func (l *logger) With(args ...any) hclog.Logger {
	nl := *l
	nl.implied = mergeArgs(l.implied, args)
	return &nl
}

func (l *logger) ImpliedArgs() []any { return l.implied }

func (l *logger) Name() string { return l.name }

func (l *logger) Named(name string) hclog.Logger {
	nl := *l
	if nl.name == "" {
		nl.name = name
	} else {
		nl.name = nl.name + "." + name
	}
	return &nl
}

func (l *logger) ResetNamed(name string) hclog.Logger {
	nl := *l
	nl.name = name
	return &nl
}

// StandardLogger returns a standard library logger writing into this logger.
// The standard-library options are accepted for interface compatibility and
// ignored: every line is recorded at INFO.
func (l *logger) StandardLogger(*hclog.StandardLoggerOptions) *stdlog.Logger {
	return stdlog.New(l.StandardWriter(nil), "", 0)
}

// StandardWriter returns an [io.Writer] for log.SetOutput. Like
// [logger.StandardLogger], the options are accepted for interface compatibility
// and ignored: every non-empty line is recorded at INFO. It is meant to sit
// behind the standard library's logger: caller attribution assumes that
// logging path.
func (l *logger) StandardWriter(*hclog.StandardLoggerOptions) io.Writer {
	return &stdWriter{logger: l}
}

// stdWriter adapts an io.Writer for log.SetOutput: every non-empty line is
// recorded at INFO. Unlike hclog's stdlog adapter it does not parse level
// prefixes; a multi-line write becomes one record per line because a gs record
// is one line.
type stdWriter struct {
	logger *logger
}

func (w *stdWriter) Write(p []byte) (int, error) {
	for line := range strings.SplitSeq(strings.TrimRight(string(p), " \t\n"), "\n") {
		if line == "" {
			continue
		}
		w.logger.emit(stdlogSkip, hclog.Info, line)
	}
	return len(p), nil
}

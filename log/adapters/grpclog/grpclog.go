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

// Package grpclogadapter routes gRPC's internal log output (grpclog: resolver,
// transport and balancer events) into the Go-Spring log pipeline. It is an
// optional module: the core log package depends only on the standard library.
//
// grpclog's "ln" forms end the message with a newline; every record trims that
// terminator because a gs record is one line.
package grpclogadapter

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"

	"google.golang.org/grpc/grpclog"

	"go-spring.org/log"
)

// Option configures the logger.
type Option func(*logger)

// Verbosity overrides how the tag's enabled levels are translated into gRPC's
// single verbosity threshold. It defaults to [DefaultVerbosity] and is called
// on every V check, so it should stay cheap.
func Verbosity(fn func(tag *log.Tag) int) Option {
	return func(l *logger) {
		if fn != nil {
			l.verbosity = fn
		}
	}
}

// Install sets the adapter as gRPC's global logger. It is not mutex-protected;
// call it before any gRPC code runs.
func Install(tag *log.Tag, opts ...Option) {
	grpclog.SetLoggerV2(New(tag, opts...))
}

// New returns a [grpclog.LoggerV2] that writes into the gs log pipeline under
// tag. Install it as gRPC's global logger:
//
//	grpclog.SetLoggerV2(grpclogadapter.New(tag))
//
// or use [Install]. grpclog calls carry no context, so context fields
// (trace_id) are not injected; file/line are resolved from the call stack.
//
// The logger also implements [grpclog.DepthLoggerV2], which gRPC's component
// loggers (grpclog.Component) use. Implementing it keeps file/line at the real
// call site instead of grpclog's internal forwarder.
func New(tag *log.Tag, opts ...Option) grpclog.LoggerV2 {
	if tag == nil {
		panic("grpclogadapter: tag can't be nil")
	}
	l := &logger{tag: tag, verbosity: DefaultVerbosity}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// DefaultVerbosity derives gRPC's single verbosity threshold from tag: TRACE
// means "everything enabled", DEBUG means V(1), and anything else keeps gRPC's
// default verbosity=0. Deriving one threshold (instead of mapping each level
// independently) keeps V monotone for every level range and keeps V(0) on, as
// gRPC's default does.
func DefaultVerbosity(tag *log.Tag) int {
	switch {
	case tag.Enabled(log.TraceLevel):
		return math.MaxInt
	case tag.Enabled(log.DebugLevel):
		return 1
	default:
		return 0
	}
}

type logger struct {
	tag       *log.Tag
	verbosity func(tag *log.Tag) int
}

var (
	_ grpclog.LoggerV2      = (*logger)(nil)
	_ grpclog.DepthLoggerV2 = (*logger)(nil)
)

// callerSkip is Record's frame count from output: Record's caller is output,
// one more frame is the logging method, and the gRPC or user call site sits
// above that.
const callerSkip = 4

// exit is os.Exit, replaceable in tests so the fatal paths can be exercised.
var exit = os.Exit

func (l *logger) V(level int) bool {
	return level <= l.verbosity(l.tag)
}

func (l *logger) Info(args ...any) {
	if l.tag.Enabled(log.InfoLevel) {
		l.output(0, log.InfoLevel, fmt.Sprint(args...))
	}
}

func (l *logger) Infoln(args ...any) {
	if l.tag.Enabled(log.InfoLevel) {
		l.output(0, log.InfoLevel, fmt.Sprintln(args...))
	}
}

func (l *logger) Infof(format string, args ...any) {
	if l.tag.Enabled(log.InfoLevel) {
		l.output(0, log.InfoLevel, fmt.Sprintf(format, args...))
	}
}

// InfoDepth is the component-logger form of [logger.Info]: gRPC's
// grpclog.Component loggers call it, and its depth keeps caller attribution at
// the real call site instead of grpclog's internal forwarder.
func (l *logger) InfoDepth(depth int, args ...any) {
	if l.tag.Enabled(log.InfoLevel) {
		l.output(1+depth, log.InfoLevel, fmt.Sprintln(args...))
	}
}

func (l *logger) Warning(args ...any) {
	if l.tag.Enabled(log.WarnLevel) {
		l.output(0, log.WarnLevel, fmt.Sprint(args...))
	}
}

func (l *logger) Warningln(args ...any) {
	if l.tag.Enabled(log.WarnLevel) {
		l.output(0, log.WarnLevel, fmt.Sprintln(args...))
	}
}

func (l *logger) Warningf(format string, args ...any) {
	if l.tag.Enabled(log.WarnLevel) {
		l.output(0, log.WarnLevel, fmt.Sprintf(format, args...))
	}
}

// WarningDepth is the component-logger form of [logger.Warning].
func (l *logger) WarningDepth(depth int, args ...any) {
	if l.tag.Enabled(log.WarnLevel) {
		l.output(1+depth, log.WarnLevel, fmt.Sprintln(args...))
	}
}

func (l *logger) Error(args ...any) {
	if l.tag.Enabled(log.ErrorLevel) {
		l.output(0, log.ErrorLevel, fmt.Sprint(args...))
	}
}

func (l *logger) Errorln(args ...any) {
	if l.tag.Enabled(log.ErrorLevel) {
		l.output(0, log.ErrorLevel, fmt.Sprintln(args...))
	}
}

func (l *logger) Errorf(format string, args ...any) {
	if l.tag.Enabled(log.ErrorLevel) {
		l.output(0, log.ErrorLevel, fmt.Sprintf(format, args...))
	}
}

// ErrorDepth is the component-logger form of [logger.Error].
func (l *logger) ErrorDepth(depth int, args ...any) {
	if l.tag.Enabled(log.ErrorLevel) {
		l.output(1+depth, log.ErrorLevel, fmt.Sprintln(args...))
	}
}

// Fatal logs at FATAL, then exits with status 1 as gRPC's contract requires.
// The record is handed to the tag's logger first; when that logger is an
// AsyncLogger the process may exit before the record is flushed.
func (l *logger) Fatal(args ...any) {
	if l.tag.Enabled(log.FatalLevel) {
		l.output(0, log.FatalLevel, fmt.Sprint(args...))
	}
	exit(1)
}

// Fatalln is [logger.Fatal] with fmt.Sprintln semantics.
func (l *logger) Fatalln(args ...any) {
	if l.tag.Enabled(log.FatalLevel) {
		l.output(0, log.FatalLevel, fmt.Sprintln(args...))
	}
	exit(1)
}

// Fatalf is [logger.Fatal] with fmt.Sprintf semantics.
func (l *logger) Fatalf(format string, args ...any) {
	if l.tag.Enabled(log.FatalLevel) {
		l.output(0, log.FatalLevel, fmt.Sprintf(format, args...))
	}
	exit(1)
}

// FatalDepth is the component-logger form of [logger.Fatal]: it logs the
// record and then exits, so the async-flush caveat applies here too.
func (l *logger) FatalDepth(depth int, args ...any) {
	if l.tag.Enabled(log.FatalLevel) {
		l.output(1+depth, log.FatalLevel, fmt.Sprintln(args...))
	}
	exit(1)
}

// output forwards one record. extraSkip counts the frames between the logging
// method and the call site: 0 for LoggerV2 methods, 1+depth for DepthLoggerV2
// methods (grpclog's forwarder adds one frame on top of the supplied depth).
// This also honors gs's caller type (fast / none).
func (l *logger) output(extraSkip int, level log.Level, msg string) {
	log.Record(context.Background(), level, l.tag, callerSkip+extraSkip,
		log.Msg(strings.TrimSuffix(msg, "\n")))
}

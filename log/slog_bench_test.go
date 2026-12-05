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
	"io"
	"log/slog"
	"testing"
)

// formatDiscardLogger renders each event into io.Discard, so a benchmark
// includes the layout cost exactly as the native slog handlers do.
type formatDiscardLogger struct {
	LoggerBase
	layout Layout
}

func (l *formatDiscardLogger) Start() error { return nil }
func (l *formatDiscardLogger) Stop()        {}

func (l *formatDiscardLogger) Append(e *Event) {
	WriteEvent(io.Discard, e, l.layout)
	e.Reset()
}

func installFormatDiscard(b *testing.B) {
	b.Helper()
	l := &formatDiscardLogger{
		LoggerBase: LoggerBase{Level: LevelRange{MinLevel: TraceLevel, MaxLevel: MaxLevel}},
		layout:     &TextLayout{},
	}
	testSlogTag.logger.Store(&loggerValue{l})
	b.Cleanup(testSlogTag.reset)
}

// The same record in every benchmark: message "hello" with k=v and n=42.

func BenchmarkNativeSlogText(b *testing.B) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		logger.InfoContext(ctx, "hello", "k", "v", "n", 42)
	}
}

func BenchmarkNativeSlogJSON(b *testing.B) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		logger.InfoContext(ctx, "hello", "k", "v", "n", 42)
	}
}

// BenchmarkGsLogNative is the baseline: gs's own entry point, no slog hop.
func BenchmarkGsLogNative(b *testing.B) {
	installFormatDiscard(b)
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		Info(ctx, testSlogTag, "hello", String("k", "v"), Int("n", 42))
	}
}

// BenchmarkGsSlogHandler includes the adapter conversion and the gs layout,
// matching the native handlers' path end to end.
func BenchmarkGsSlogHandler(b *testing.B) {
	installFormatDiscard(b)
	logger := slog.New(SlogHandler(testSlogTag))
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		logger.InfoContext(ctx, "hello", "k", "v", "n", 42)
	}
}

// BenchmarkSlogAdapterOnly isolates the adapter's conversion cost: a discard
// logger drops every event without formatting.
func BenchmarkSlogAdapterOnly(b *testing.B) {
	discard := &DiscardLogger{LoggerBase: LoggerBase{
		Level: LevelRange{MinLevel: TraceLevel, MaxLevel: MaxLevel},
	}}
	testSlogTag.logger.Store(&loggerValue{discard})
	b.Cleanup(testSlogTag.reset)

	logger := slog.New(SlogHandler(testSlogTag))
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		logger.InfoContext(ctx, "hello", "k", "v", "n", 42)
	}
}

// BenchmarkGsLogNativeNumbers pins the numeric-field path: int/uint/float
// encoding currently formats each value into a temporary string.
func BenchmarkGsLogNativeNumbers(b *testing.B) {
	installFormatDiscard(b)
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		Info(ctx, testSlogTag, "hello", Int("i", 42), Uint("u", uint64(7)), Float("f", 1.5), Bool("ok", true))
	}
}

// BenchmarkGsLogNativeRuntimeCaller is BenchmarkGsLogNative with the standard
// runtime.Caller path, for comparing its cost and allocations with FastCaller.
func BenchmarkGsLogNativeRuntimeCaller(b *testing.B) {
	old := callerType
	callerType = CallerTypeDefault
	b.Cleanup(func() { callerType = old })
	installFormatDiscard(b)
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		Info(ctx, testSlogTag, "hello", String("k", "v"), Int("n", 42))
	}
}

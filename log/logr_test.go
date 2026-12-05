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
	"errors"
	"strings"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

var testLogrTag = RegisterTag("_test_logr")

func withCaptureLogr(t *testing.T, minLevel Level) *captureLogger {
	t.Helper()
	cap := &captureLogger{LoggerBase: LoggerBase{
		Level: LevelRange{MinLevel: minLevel, MaxLevel: MaxLevel},
	}}
	testLogrTag.logger.Store(&loggerValue{cap})
	t.Cleanup(testLogrTag.reset)
	return cap
}

func TestLogrInfoAndError(t *testing.T) {
	cap := withCaptureLogr(t, TraceLevel)
	logger := Logr(testLogrTag)

	logger.Info("hello", "k", "v")
	logger.Error(errors.New("boom"), "failed")

	assert.Number(t, len(cap.events)).Equal(2)
	assert.That(t, cap.events[0].level).Equal(InfoLevel)
	assert.That(t, cap.events[1].level).Equal(ErrorLevel)

	if line := cap.lines[0]; !strings.Contains(line, "msg=hello") || !strings.Contains(line, "k=v") {
		t.Fatalf("info line wrong: %s", line)
	}
	if line := cap.lines[1]; !strings.Contains(line, "error=boom") {
		t.Fatalf("error line wrong: %s", line)
	}
}

func TestLogrVerbosityMapping(t *testing.T) {
	cap := withCaptureLogr(t, TraceLevel)
	logger := Logr(testLogrTag)

	logger.V(0).Info("v0")
	logger.V(1).Info("v1")
	logger.V(2).Info("v2")

	assert.That(t, cap.events[0].level).Equal(InfoLevel)
	assert.That(t, cap.events[1].level).Equal(DebugLevel)
	assert.That(t, cap.events[2].level).Equal(TraceLevel)
}

func TestLogrWithValuesAndName(t *testing.T) {
	cap := withCaptureLogr(t, TraceLevel)
	logger := Logr(testLogrTag).WithValues("app", "demo").WithName("k8s")

	logger.Info("hello")

	line := cap.lines[0]
	for _, want := range []string{"app=demo", "logger=k8s"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line missing %q: %s", want, line)
		}
	}
}

func TestLogrFiltersByTagLevel(t *testing.T) {
	cap := withCaptureLogr(t, ErrorLevel)
	logger := Logr(testLogrTag)

	logger.Info("dropped")
	assert.Number(t, len(cap.events)).Equal(0)

	logger.Error(errors.New("boom"), "kept")
	assert.Number(t, len(cap.events)).Equal(1)
}

func TestLogrCaller(t *testing.T) {
	cap := withCaptureLogr(t, TraceLevel)
	logger := Logr(testLogrTag)

	logger.Info("hello")

	ev := cap.events[0]
	if !strings.Contains(ev.file, "logr_test.go") || ev.line <= 0 {
		t.Fatalf("caller not attributed to the test: %s:%d", ev.file, ev.line)
	}
}

func TestLogrRejectsNilTag(t *testing.T) {
	assert.Panic(t, func() { Logr(nil) }, "tag can't be nil")
}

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

package logrusadapter

import (
	"testing"

	"github.com/sirupsen/logrus"
)

// BenchmarkEntryFields measures the per-entry field conversion with several
// fields, which needs the sorted key pass.
func BenchmarkEntryFields(b *testing.B) {
	e := &logrus.Entry{Data: logrus.Fields{"a": 1, "b": "x", "c": true, "d": 1.5}}
	b.ReportAllocs()
	for b.Loop() {
		_ = entryFields(e)
	}
}

// BenchmarkEntryFieldsSingle pins that the common single-field case needs no
// key sort and no extra allocation.
func BenchmarkEntryFieldsSingle(b *testing.B) {
	e := &logrus.Entry{Data: logrus.Fields{"a": 1}}
	b.ReportAllocs()
	for b.Loop() {
		_ = entryFields(e)
	}
}

// BenchmarkEntryFieldsEmpty pins the no-field case.
func BenchmarkEntryFieldsEmpty(b *testing.B) {
	e := &logrus.Entry{}
	b.ReportAllocs()
	for b.Loop() {
		_ = entryFields(e)
	}
}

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

package logradapter

import (
	"errors"
	"testing"

	"go-spring.org/log"
)

// BenchmarkAppendValues measures the per-record key/value conversion.
func BenchmarkAppendValues(b *testing.B) {
	kv := []any{"k", "v", "n", 7, "error", errors.New("boom")}
	b.ReportAllocs()
	for b.Loop() {
		out := appendValues(make([]log.Field, 0, (len(kv)+1)/2), kv)
		_ = out
	}
}

// BenchmarkAppendValuesEmpty pins that an arg-less record needs no extra
// allocation for its field conversion.
func BenchmarkAppendValuesEmpty(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var out []log.Field
		out = appendValues(out, nil)
		_ = out
	}
}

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

package hclogadapter

import (
	"errors"
	"testing"

	"go-spring.org/log"
)

// BenchmarkAppendFields measures the per-record field conversion.
func BenchmarkAppendFields(b *testing.B) {
	args := []any{"k", "v", "n", 7, "error", errors.New("boom")}
	b.ReportAllocs()
	for b.Loop() {
		fields := appendFields(make([]log.Field, 0, (len(args)+1)/2), args)
		_ = fields
	}
}

// BenchmarkAppendFieldsEmpty pins that an arg-less record needs no extra
// allocation for its field conversion.
func BenchmarkAppendFieldsEmpty(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var fields []log.Field
		fields = appendFields(fields, nil)
		_ = fields
	}
}

// BenchmarkMergeArgs measures the With merge, which runs at configuration time.
func BenchmarkMergeArgs(b *testing.B) {
	implied := []any{"a", 1, "b", 2}
	args := []any{"c", 3, "a", 4, "tail"}
	b.ReportAllocs()
	for b.Loop() {
		_ = mergeArgs(implied, args)
	}
}

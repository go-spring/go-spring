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

package zerologadapter

import (
	"testing"

	"go-spring.org/log"
)

var (
	benchTag       = log.RegisterTag("_test_zlg_bench")
	benchFilterTag = log.RegisterTag("_test_zlg_bench_flt")
)

// BenchmarkWrite measures parsing one zerolog JSON line into the gs pipeline
// with a discard appender.
func BenchmarkWrite(b *testing.B) {
	w := Writer(benchTag)
	line := []byte(`{"level":"info","message":"hello","k":"v","n":7}` + "\n")
	b.SetBytes(int64(len(line)))
	b.ReportAllocs()
	for b.Loop() {
		_, _ = w.Write(line)
	}
}

// BenchmarkWriteFiltered measures the pre-decode level check: the tag only
// enables ERROR, so the INFO line is dropped without JSON parsing.
func BenchmarkWriteFiltered(b *testing.B) {
	w := Writer(benchFilterTag)
	line := []byte(`{"level":"info","message":"hello","k":"v","n":7}` + "\n")
	b.SetBytes(int64(len(line)))
	b.ReportAllocs()
	for b.Loop() {
		_, _ = w.Write(line)
	}
}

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

// Package metrics reads the Prometheus exposition format an example scrapes
// from its own /metrics endpoint, so a smoke test can assert on a series by
// name and labels instead of matching text.

package metrics

import (
	"math"
	"strconv"
	"strings"
)

// Sum adds the values of every sample of metric whose labels carry all of
// want — a counter split by status code or method, for instance, sums over
// those; a metric with no such sample contributes zero.
func Sum(body, metric string, want map[string]string) float64 {
	var total float64
	for _, sample := range Samples(body, metric, want) {
		total += sample.Value
	}
	return total
}

// Has reports whether body holds at least one sample of metric whose labels
// carry all of want.
func Has(body, metric string, want map[string]string) bool {
	return len(Samples(body, metric, want)) > 0
}

// Sample is one exposition line: its labels as written, and its value.
type Sample struct {
	Labels string
	Value  float64
}

// Samples returns the samples of metric whose labels carry all of want,
// written as `key="value"`. A line whose value does not parse to a finite
// number is skipped.
func Samples(body, metric string, want map[string]string) []Sample {
	var out []Sample
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimPrefix(line, " ") // OpenMetrics-style indentation
		rest, ok := strings.CutPrefix(line, metric)
		if !ok || !(rest == "" || rest[0] == '{' || rest[0] == ' ') {
			continue
		}
		var labels string
		if rest != "" && rest[0] == '{' {
			end := strings.IndexByte(rest, '}')
			if end < 0 {
				continue
			}
			labels, rest = rest[1:end], rest[end+1:]
		}
		if !hasLabels(labels, want) {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out = append(out, Sample{Labels: labels, Value: v})
	}
	return out
}

// hasLabels reports whether labels, the inside of a `{...}` group, carries
// every pair of want as `key="value"`.
func hasLabels(labels string, want map[string]string) bool {
	for k, v := range want {
		if !strings.Contains(labels, k+"=\""+v+"\"") {
			return false
		}
	}
	return true
}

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

package scheduling_test

import (
	"testing"
	"time"

	"go-spring.org/cloud/scheduling"
)

func FuzzParseCron(f *testing.F) {
	for _, seed := range []string{
		"* * * * *", "0 0 * * *", "*/5 * * * *", "0 0 1 * *", "0 0 * * 0", "0 0 * * 7",
		"@daily", "@hourly", "@weekly", "@nope", "@", "", "   ", "0 0", "0 0 * * * *",
		"60 * * * *", "* 24 * * *", "* * 0 * *", "* * 32 * *", "* * 0-6 * *", "5-1 * * * *",
		"*/0 * * * *", "*/-1 * * * *", "1-10/3 * * * *", "1,2,3,*/2 * * * *", "a * * * *",
		"- * * * *", "/2 * * * *", "1- * * * *", "0 0 30 2 *", "0 0 31 4 *",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, expr string) {
		tr, err := scheduling.ParseCron(expr)
		if err != nil {
			return
		}

		// Any accepted expression must either fire on a whole minute after the
		// reference or admit that nothing matches (zero time).
		ref := time.Date(2025, 1, 1, 12, 34, 56, 789, time.UTC)
		next := tr.Next(scheduling.TriggerContext{Now: ref})
		if next.IsZero() {
			return
		}
		if !next.After(ref) {
			t.Fatalf("ParseCron(%q): Next(%v) = %v, not after ref", expr, ref, next)
		}
		if next.Second() != 0 || next.Nanosecond() != 0 {
			t.Fatalf("ParseCron(%q): Next = %v, not on a minute boundary", expr, next)
		}
	})
}

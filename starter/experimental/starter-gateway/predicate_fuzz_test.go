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

package StarterGateway

import (
	"strings"
	"testing"
)

func FuzzAntMatch(f *testing.F) {
	for _, seed := range [][2]string{
		{"", ""},
		{"/**", "/a/b/c"},
		{"/a/*", "/a/b"},
		{"/a/**", "/a/b/c"},
		{"/**/b", "/a/b"},
		{"/**/**/x", "/a/b/c/x"},
		{"/v*", "/v1"},
		{"/", "/"},
		{"a", "/a/"},
		{"//a//", "a"},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, pattern, path string) {
		got := antMatch(pattern, path)

		// Segments are slash-trimmed, so a pattern with no glob characters matches
		// any path that is the same after trimming slashes. The empty pattern is
		// special-cased before splitting and only matches the empty path.
		if !strings.ContainsAny(pattern, "*") && pattern != "" {
			if want := strings.Trim(pattern, "/") == strings.Trim(path, "/"); got != want {
				t.Fatalf("antMatch(%q, %q) = %v, want %v", pattern, path, got, want)
			}
		}

		// "**" anywhere at the root always matches.
		if pattern == "/**" && !got {
			t.Fatalf("antMatch(\"/**\", %q) = false", path)
		}

		// Matching is by segments, so redundant slashes must not change the result.
		if strings.Trim(pattern, "/") != "" && strings.Trim(path, "/") != "" {
			if alt := antMatch("/"+pattern+"/", "/"+path+"/"); alt != got {
				t.Fatalf("antMatch(%q, %q) = %v but slash-wrapped variant = %v", pattern, path, got, alt)
			}
		}
	})
}

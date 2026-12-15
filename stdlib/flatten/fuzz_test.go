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

package flatten

import (
	"strconv"
	"testing"
)

func FuzzSplitPath(f *testing.F) {
	for _, seed := range []string{
		"foo", "foo.bar", "foo.bar[0]", "a[1][2]",
		"", ".", "..", "[", "]", "[]", "a[]", "a[0]b", "a.[0]", "a[0].b", ".a", "a.", "a..b", "a b", "a[", "a[-1]", "a[1.5]", "中文.key", "a[０]",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, key string) {
		p, err := SplitPath(key)
		if err != nil {
			return
		}

		// A successful parse yields at least one non-empty segment.
		if len(p) == 0 {
			t.Fatalf("SplitPath(%q) = empty path with nil error", key)
		}
		for _, seg := range p {
			if seg.Elem == "" {
				t.Fatalf("SplitPath(%q) yielded an empty segment", key)
			}
			if seg.Type == PathTypeIndex {
				if _, err := strconv.ParseUint(seg.Elem, 10, 64); err != nil {
					t.Fatalf("SplitPath(%q) yielded invalid index %q", key, seg.Elem)
				}
			}
		}
	})
}

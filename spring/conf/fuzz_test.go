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

package conf_test

import (
	"strings"
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
)

func FuzzResolve(f *testing.F) {
	// Storage values deliberately contain no "${" so that any "${" left in a
	// successfully resolved output means the scanner skipped a reference.
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"host": "localhost",
		"port": 8080,
		"url":  "http://${host}:${port}",
		"loop": "${loop}",
		"deep": "${a}",
		"a":    "${b}",
		"b":    "${c}",
		"c":    "end",
	}))

	for _, seed := range []string{
		"", "plain", "${host}", "http://${host}:${port}", "${url}",
		"${", "}", "${}", "${host", "${${host}}", "${host:${port}}", "${host:${}}",
		"${host}}", "${host}${", "${loop}", "${deep}", "${a:${b:${c}}}", "$", "$$ {}", "${ }", "${host:-x}",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out, err := conf.Resolve(p, s)
		if err != nil {
			return
		}

		if strings.Contains(out, "${") {
			t.Fatalf("Resolve(%q) = %q left an unresolved reference", s, out)
		}
		// Resolving an already resolved string must be a no-op.
		if again, err := conf.Resolve(p, out); err != nil || again != out {
			t.Fatalf("Resolve(%q) = %q is not idempotent: %q, %v", s, out, again, err)
		}
	})
}

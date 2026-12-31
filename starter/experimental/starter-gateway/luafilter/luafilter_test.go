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

package luafilter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

func writeScript(t *testing.T, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "filter.lua")
	assert.That(t, os.WriteFile(path, []byte(src), 0o600)).Nil()
	return path
}

func serve(t *testing.T, f *Filter, token string) *httptest.ResponseRecorder {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("next"))
	})
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	if token != "" {
		req.Header.Set("X-Token", token)
	}
	rec := httptest.NewRecorder()
	f.Wrap(next).ServeHTTP(rec, req)
	return rec
}

const guard = `
resp.set_header("X-Lua-Filter", "guard")
if req.header("X-Token") ~= "sesame" then
    deny(403, "forbidden: bad token")
    return
end
`

func TestFilter(t *testing.T) {

	t.Run("missing script", func(t *testing.T) {
		_, err := New(context.Background(), filepath.Join(t.TempDir(), "nope.lua"))
		assert.Error(t, err).Matches(`read script`)
	})

	t.Run("broken script", func(t *testing.T) {
		_, err := New(context.Background(), writeScript(t, "this is not lua"))
		assert.Error(t, err).Matches(`compile script`)
	})

	t.Run("deny and pass", func(t *testing.T) {
		f, err := New(context.Background(), writeScript(t, guard))
		assert.That(t, err).Nil()
		defer f.Close()

		rec := serve(t, f, "")
		assert.That(t, rec.Code).Equal(http.StatusForbidden)
		assert.That(t, rec.Body.String()).Equal("forbidden: bad token")

		rec = serve(t, f, "sesame")
		assert.That(t, rec.Code).Equal(http.StatusOK)
		assert.That(t, rec.Body.String()).Equal("next")
		assert.That(t, rec.Header().Get("X-Lua-Filter")).Equal("guard")
	})

	t.Run("reload swaps the script", func(t *testing.T) {
		path := writeScript(t, guard)
		f, err := New(context.Background(), path)
		assert.That(t, err).Nil()
		defer f.Close()

		assert.That(t, os.WriteFile(path, []byte("deny(410, \"gone\")\n"), 0o600)).Nil()
		assert.That(t, f.Reload()).Nil()
		rec := serve(t, f, "sesame")
		assert.That(t, rec.Code).Equal(http.StatusGone)
	})

	t.Run("a broken reload keeps the running script", func(t *testing.T) {
		path := writeScript(t, guard)
		f, err := New(context.Background(), path)
		assert.That(t, err).Nil()
		defer f.Close()

		assert.That(t, os.WriteFile(path, []byte("this is not lua"), 0o600)).Nil()
		assert.Error(t, f.Reload()).Matches(`compile script`)
		assert.That(t, serve(t, f, "sesame").Code).Equal(http.StatusOK)
	})

	t.Run("a runtime error is a 500", func(t *testing.T) {
		f, err := New(context.Background(), writeScript(t, "error(\"boom\")"))
		assert.That(t, err).Nil()
		defer f.Close()

		rec := serve(t, f, "")
		assert.That(t, rec.Code).Equal(http.StatusInternalServerError)
		assert.String(t, rec.Body.String()).Matches("lua filter error: .*boom")
	})
}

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

package components_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-spring.org/cloud/actuator/components"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/testing/require"
)

type testConfig struct {
	Addr string
}

func TestHandlerListsRegisteredComponents(t *testing.T) {
	starter.Component("components-test-lock",
		starter.Kind("lock"),
		starter.Claims("${spring.lock}", "redis"),
		starter.Config[testConfig](),
	)
	starter.Component("components-test-file",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Title: "spring.config.import (file)",
			Type:  "object",
		}),
	)

	rec := httptest.NewRecorder()
	components.NewHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/components", nil))

	require.Number(t, rec.Code).Equal(http.StatusOK)
	require.String(t, rec.Header().Get("Content-Type")).Equal("application/json")

	var body struct {
		Components []struct {
			Name   string `json:"name"`
			Kind   string `json:"kind"`
			Claims []struct {
				Prefix  string `json:"prefix"`
				Backend string `json:"backend"`
			} `json:"claims"`
			Configs []string        `json:"configs"`
			Schema  *starter.Schema `json:"schema"`
		} `json:"components"`
	}
	require.Error(t, json.Unmarshal(rec.Body.Bytes(), &body)).Nil()

	byName := map[string]int{}
	for i, c := range body.Components {
		byName[c.Name] = i
	}

	lockIdx, ok := byName["components-test-lock"]
	require.That(t, ok).True("lock component missing")
	lock := body.Components[lockIdx]
	require.String(t, lock.Kind).Equal("lock")
	require.Number(t, len(lock.Claims)).Equal(1)
	require.String(t, lock.Claims[0].Prefix).Equal("${spring.lock}")
	require.String(t, lock.Claims[0].Backend).Equal("redis")
	require.Number(t, len(lock.Configs)).Equal(1)
	require.That(t, lock.Schema).Nil()

	fileIdx, ok := byName["components-test-file"]
	require.That(t, ok).True("config-file component missing")
	file := body.Components[fileIdx]
	require.That(t, file.Schema).NotNil()
	require.String(t, file.Schema.Title).Equal("spring.config.import (file)")
	// Empty collections are rendered as [] rather than null.
	require.That(t, file.Claims).NotNil()
	require.That(t, file.Configs).NotNil()
}

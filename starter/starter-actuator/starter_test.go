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

package StarterActuator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-spring.org/cloud/actuator/endpoint"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"go-spring.org/stdlib/testing/require"
)

func endpointHandler(t *testing.T, endpoints []*endpoint.Endpoint, pattern string) http.Handler {
	t.Helper()
	for _, e := range endpoints {
		if e.Pattern == pattern {
			return e.Handler
		}
	}
	t.Fatalf("endpoint %q is not registered", pattern)
	return nil
}

// TestGovernanceAndRefreshListTheSameRoot pins the actuator's single projection
// point: a governance root registers only source.Reporter, and both endpoints
// read that same live root state.
func TestGovernanceAndRefreshListTheSameRoot(t *testing.T) {
	src := source.NewPushSource("good", "etcd:/g/fault")
	root, err := source.Arm(context.Background(), "fault", src, func(_ context.Context, doc string) error {
		if doc == "bad" {
			return errors.New("bind failed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	src.Push(ctx, source.Snapshot[string]{Value: "good", Version: "41"})
	src.Push(ctx, source.Snapshot[string]{Value: "bad", Version: "42"})

	gs.Configure(func(app gs.App) {
		app.Property("spring.actuator.addr", "127.0.0.1:0")
		app.Provide(func() source.Reporter { return root }).Name("testGovernanceRoot")
	}).RunTest(t, func(s *struct {
		Endpoints []*endpoint.Endpoint `autowire:"?"`
	}) {
		govHandler := endpointHandler(t, s.Endpoints, "GET /governance")
		refreshHandler := endpointHandler(t, s.Endpoints, "GET /refresh")

		rec := httptest.NewRecorder()
		govHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/governance", nil))
		require.Number(t, rec.Code).Equal(http.StatusOK)
		var gov struct {
			Roots []struct {
				Root    string `json:"root"`
				Source  string `json:"source"`
				Applied string `json:"applied"`
				Seen    string `json:"seen"`
				State   string `json:"state"`
				Error   string `json:"error"`
			} `json:"roots"`
		}
		require.Error(t, json.Unmarshal(rec.Body.Bytes(), &gov)).Nil()
		require.Slice(t, gov.Roots).Length(1)
		assert.String(t, gov.Roots[0].Root).Equal("fault")
		assert.String(t, gov.Roots[0].Source).Equal("etcd:/g/fault")
		assert.String(t, gov.Roots[0].Applied).Equal("41")
		assert.String(t, gov.Roots[0].Seen).Equal("42")
		assert.String(t, gov.Roots[0].State).Equal("failed")
		assert.String(t, gov.Roots[0].Error).Equal("bind failed")

		rec = httptest.NewRecorder()
		refreshHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/refresh", nil))
		require.Number(t, rec.Code).Equal(http.StatusOK)
		var ref struct {
			Items []struct {
				Item    string `json:"item"`
				Source  string `json:"source"`
				Version string `json:"version"`
				State   string `json:"state"`
				Error   string `json:"error"`
			} `json:"items"`
		}
		require.Error(t, json.Unmarshal(rec.Body.Bytes(), &ref)).Nil()
		require.Slice(t, ref.Items).Length(1)
		assert.String(t, ref.Items[0].Item).Equal(gov.Roots[0].Root)
		assert.String(t, ref.Items[0].Source).Equal(gov.Roots[0].Source)
		assert.String(t, ref.Items[0].Version).Equal(gov.Roots[0].Applied)
		assert.String(t, ref.Items[0].State).Equal(gov.Roots[0].State)
		assert.String(t, ref.Items[0].Error).Equal(gov.Roots[0].Error)
	})
}

// TestActuatorNeedsBothKeys pins the switch the server and every endpoint
// share: an address is not enough once the actuator is opted out, and opting
// in is not enough without an address.
func TestActuatorNeedsBothKeys(t *testing.T) {
	endpoints := func(props map[string]string) int {
		n := 0
		gs.Configure(func(app gs.App) {
			for k, v := range props {
				app.Property(k, v)
			}
		}).RunTest(t, func(s *struct {
			Endpoints []*endpoint.Endpoint `autowire:"?"`
		}) {
			n = len(s.Endpoints)
		})
		return n
	}
	assert.Number(t, endpoints(map[string]string{"spring.actuator.addr": "127.0.0.1:0"})).Equal(3)
	assert.Number(t, endpoints(map[string]string{
		"spring.actuator.addr":    "127.0.0.1:0",
		"spring.actuator.enabled": "false",
	})).Equal(0)
	assert.Number(t, endpoints(map[string]string{"spring.actuator.enabled": "true"})).Equal(0)
}

// TestEmptyGovernanceAndRefresh pins that both endpoints return empty lists
// when the process links no control-plane root.
func TestEmptyGovernanceAndRefresh(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.actuator.addr", "127.0.0.1:0")
	}).RunTest(t, func(s *struct {
		Endpoints []*endpoint.Endpoint `autowire:"?"`
	}) {
		for _, tc := range []struct {
			pattern string
			body    string
		}{
			{"GET /governance", "{\"roots\":[]}\n"},
			{"GET /refresh", "{\"items\":[]}\n"},
		} {
			rec := httptest.NewRecorder()
			endpointHandler(t, s.Endpoints, tc.pattern).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			require.Number(t, rec.Code).Equal(http.StatusOK)
			assert.String(t, rec.Body.String()).Equal(tc.body)
		}
	})
}

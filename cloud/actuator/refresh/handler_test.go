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

package refresh

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/require"
)

type fakeReporter struct{ reports []Report }

func (f fakeReporter) Reports() []Report { return f.reports }

type body struct {
	LastRefresh *struct {
		Item   string `json:"item"`
		Source string `json:"source"`
		At     string `json:"at"`
		Error  string `json:"error"`
	} `json:"last_refresh"`
	Items []struct {
		Item        string `json:"item"`
		Source      string `json:"source"`
		Version     string `json:"version"`
		State       string `json:"state"`
		Error       string `json:"error"`
		LastRefresh *struct {
			At    string `json:"at"`
			Error string `json:"error"`
		} `json:"last_refresh"`
	} `json:"items"`
}

func serve(t *testing.T, h *Handler, url string) body {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	require.Number(t, rec.Code).Equal(http.StatusOK)
	require.String(t, rec.Header().Get("Content-Type")).Equal("application/json")
	var b body
	require.Error(t, json.Unmarshal(rec.Body.Bytes(), &b)).Nil()
	return b
}

func TestHandlerEmpty(t *testing.T) {
	b := serve(t, NewHandler(nil), "/refresh")
	require.Slice(t, b.Items).Empty()
	require.That(t, b.LastRefresh).Nil()
}

func TestHandlerListsAllReportersSorted(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	h := NewHandler([]Reporter{
		fakeReporter{[]Report{
			{Item: "config", Source: "nacos:app", Version: "b", State: StateReady, At: t0},
			{Item: "config", Source: "apollo:ns", Version: "a", State: StateReady, At: t0},
		}},
		fakeReporter{[]Report{
			{Item: "fault", Source: "etcd:/gov.yaml", Version: "41", State: StateFailed, Error: "bind failed", At: t0},
		}},
	})

	got := serve(t, h, "/refresh")
	require.Slice(t, got.Items).Length(3)
	require.String(t, got.Items[0].Item).Equal("config")
	require.String(t, got.Items[0].Source).Equal("apollo:ns")
	require.String(t, got.Items[1].Source).Equal("nacos:app")
	require.String(t, got.Items[2].Item).Equal("fault")
	require.String(t, got.Items[2].State).Equal("failed")
	require.String(t, got.Items[2].Error).Equal("bind failed")
	require.That(t, got.Items[2].LastRefresh).Nil()
	require.That(t, got.LastRefresh).Nil() // no row fired a round
}

func TestHandlerDerivesLastRefresh(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	h := NewHandler([]Reporter{
		fakeReporter{[]Report{
			{Item: "config", Source: "apollo:ns", Version: "a", State: StateReady, At: t0,
				LastRefresh: &Refresh{At: t0.Add(time.Minute), Error: "bind failed"}},
		}},
		fakeReporter{[]Report{
			{Item: "config", Source: "file:/etc/app", Version: "b", State: StateReady, At: t0,
				LastRefresh: &Refresh{At: t0.Add(2 * time.Minute)}},
		}},
	})

	got := serve(t, h, "/refresh")
	require.That(t, got.LastRefresh).NotNil()
	require.String(t, got.LastRefresh.Source).Equal("file:/etc/app") // the latest round wins
	require.String(t, got.LastRefresh.Item).Equal("config")
	require.String(t, got.LastRefresh.At).Equal(t0.Add(2 * time.Minute).Format(time.RFC3339Nano))
	require.String(t, got.LastRefresh.Error).Equal("")

	// The filter scopes the derived round to the listed items.
	got = serve(t, h, "/refresh?item=config")
	require.String(t, got.LastRefresh.Source).Equal("file:/etc/app")

	h = NewHandler([]Reporter{
		fakeReporter{[]Report{
			{Item: "config", Source: "apollo:ns", Version: "a", State: StateReady, At: t0,
				LastRefresh: &Refresh{At: t0.Add(time.Minute), Error: errors.New("x").Error()}},
		}},
	})
	got = serve(t, h, "/refresh")
	require.String(t, got.LastRefresh.Error).Equal("x")
}

func TestHandlerFiltersByItem(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	h := NewHandler([]Reporter{
		fakeReporter{[]Report{
			{Item: "config", Source: "a", Version: "1", State: StateReady, At: t0},
			{Item: "fault", Source: "b", Version: "2", State: StateReady, At: t0,
				LastRefresh: &Refresh{At: t0}},
		}},
	})

	got := serve(t, h, "/refresh?item=config")
	require.Slice(t, got.Items).Length(1)
	require.String(t, got.Items[0].Item).Equal("config")
	require.That(t, got.LastRefresh).Nil() // fault's round is outside the filter

	got = serve(t, h, "/refresh?item=nothing")
	require.Slice(t, got.Items).Empty()
	require.That(t, got.LastRefresh).Nil()
}

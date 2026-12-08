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

package governance_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-spring.org/cloud/actuator/governance"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/stdlib/testing/require"
)

type fakeReporter struct {
	report source.Report
}

func (f fakeReporter) Status() source.Report { return f.report }

type body struct {
	Roots []struct {
		Root     string          `json:"root"`
		Source   string          `json:"source"`
		Applied  string          `json:"applied"`
		Seen     string          `json:"seen"`
		State    string          `json:"state"`
		Error    string          `json:"error"`
		Document json.RawMessage `json:"document"`
	} `json:"roots"`
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) body {
	t.Helper()
	var b body
	require.Error(t, json.Unmarshal(rec.Body.Bytes(), &b)).Nil()
	return b
}

func TestHandlerListsReportsSorted(t *testing.T) {
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	h := governance.NewHandler([]source.Reporter{
		fakeReporter{source.Report{Root: "fault", Source: "nacos:g/f", Applied: "41", Seen: "42", State: source.StateFailed, Error: "bind failed", At: at}},
		fakeReporter{source.Report{Root: "loadbalance", Source: "etcd:/g", Applied: "42", Seen: "42", State: source.StateReady, At: at}},
	})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/governance", nil))

	require.Number(t, rec.Code).Equal(http.StatusOK)
	require.String(t, rec.Header().Get("Content-Type")).Equal("application/json")

	got := decode(t, rec)
	require.Number(t, len(got.Roots)).Equal(2)
	require.String(t, got.Roots[0].Root).Equal("fault")
	require.String(t, got.Roots[0].Applied).Equal("41")
	require.String(t, got.Roots[0].Seen).Equal("42")
	require.String(t, got.Roots[0].State).Equal("failed")
	require.String(t, got.Roots[0].Error).Equal("bind failed")
	require.String(t, got.Roots[1].Root).Equal("loadbalance")
	require.String(t, got.Roots[1].State).Equal("ready")
}

func TestHandlerEmpty(t *testing.T) {
	rec := httptest.NewRecorder()
	governance.NewHandler(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/governance", nil))

	require.Number(t, rec.Code).Equal(http.StatusOK)
	got := decode(t, rec)
	require.Number(t, len(got.Roots)).Equal(0)
	// An empty list is [] rather than null.
	require.String(t, rec.Body.String()).Equal("{\"roots\":[]}\n")
}

func TestHandlerDocumentOptInAndRootFilter(t *testing.T) {
	h := governance.NewHandler([]source.Reporter{
		fakeReporter{source.Report{
			Root:     "fault",
			Applied:  "41",
			Seen:     "41",
			State:    source.StateReady,
			Document: map[string]any{"runId": "drill-1"},
		}},
		fakeReporter{source.Report{
			Root:     "loadbalance",
			Applied:  "42",
			Seen:     "42",
			State:    source.StateReady,
			Document: map[string]any{"balancer": "least_conn"},
		}},
	})

	// Default response omits Document so /governance stays compact.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/governance", nil))
	got := decode(t, rec)
	require.Number(t, len(got.Roots)).Equal(2)
	require.Number(t, len(got.Roots[0].Document)).Equal(0)
	require.Number(t, len(got.Roots[1].Document)).Equal(0)

	// ?doc=1 includes each root's serving document.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/governance?doc=1", nil))
	got = decode(t, rec)
	require.Number(t, len(got.Roots)).Equal(2)
	require.String(t, string(got.Roots[0].Document)).Equal(`{"runId":"drill-1"}`)
	require.String(t, string(got.Roots[1].Document)).Equal(`{"balancer":"least_conn"}`)

	// ?root=loadbalance&doc=true filters to the named root with its document.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/governance?root=loadbalance&doc=true", nil))
	got = decode(t, rec)
	require.Number(t, len(got.Roots)).Equal(1)
	require.String(t, got.Roots[0].Root).Equal("loadbalance")
	require.String(t, string(got.Roots[0].Document)).Equal(`{"balancer":"least_conn"}`)
}

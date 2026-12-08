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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/stdlib/errutil"
)

type fakePublisher struct {
	docs    map[string][]byte
	putHits int
	getErr  error
	putErr  error
}

func (f *fakePublisher) Get(_ context.Context, root string, cfg BackendConfig) (ReadResult, error) {
	if f.getErr != nil {
		return ReadResult{}, f.getErr
	}
	addr, err := cfg.ResolveAddress(root)
	if err != nil {
		return ReadResult{}, err
	}
	data, ok := f.docs[addr]
	if !ok {
		return ReadResult{Address: addr, Found: false}, nil
	}
	return ReadResult{
		Address: addr,
		Found:   true,
		Content: string(data),
		Version: source.ContentVersion(data),
	}, nil
}

func (f *fakePublisher) Put(_ context.Context, root string, cfg BackendConfig, content []byte) (PublishResult, error) {
	f.putHits++
	if f.putErr != nil {
		return PublishResult{}, f.putErr
	}
	addr, err := cfg.ResolveAddress(root)
	if err != nil {
		return PublishResult{}, err
	}
	if f.docs == nil {
		f.docs = make(map[string][]byte)
	}
	f.docs[addr] = append([]byte(nil), content...)
	return PublishResult{
		Address: addr,
		Version: source.ContentVersion(content),
	}, nil
}

func postJSON(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestServer_IndexAndRoots(t *testing.T) {
	srv := NewServer(&fakePublisher{}, 0).Handler()

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("unexpected index response: code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "Go-Spring 治理控制台") {
		t.Fatal("index html missing expected title")
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/roots", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/roots status=%d", rec.Code)
	}
	var payload struct {
		Roots []RootSpec `json:"roots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode roots: %v", err)
	}
	if len(payload.Roots) != 6 {
		t.Fatalf("got %d roots, want 6", len(payload.Roots))
	}
}

func TestServer_Validate(t *testing.T) {
	srv := NewServer(&fakePublisher{}, 0).Handler()

	rec := postJSON(t, srv, "/api/validate", validateRequest{
		Root:    "loadbalance",
		Address: "/demo/governance/loadbalance.yaml",
		Content: "balancer: round_robin\n",
	})
	var okResp validateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &okResp); err != nil {
		t.Fatalf("decode validate response: %v", err)
	}
	if !okResp.OK || okResp.Version == "" {
		t.Fatalf("expected valid response, got %+v", okResp)
	}

	rec = postJSON(t, srv, "/api/validate", validateRequest{
		Root:    "fault",
		Address: "/demo/governance/fault.yaml",
		Content: "spring:\n  fault:\n    client:\n      rules: []\n",
	})
	var errResp validateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode invalid response: %v", err)
	}
	if errResp.OK || errResp.Error == "" {
		t.Fatalf("expected validation failure for missing run-id, got %+v", errResp)
	}
}

func TestServer_LoadAndPublish(t *testing.T) {
	fp := &fakePublisher{}
	srv := NewServer(fp, 0).Handler()
	backend := BackendConfig{Kind: "etcd", AppName: "order", Endpoints: "127.0.0.1:2379"}

	// Load absent document.
	rec := postJSON(t, srv, "/api/load", loadRequest{Root: "loadbalance", Backend: backend})
	var lr loadResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil {
		t.Fatalf("decode load: %v", err)
	}
	if !lr.OK || lr.Found || lr.Address != "/order/governance/loadbalance.yaml" {
		t.Fatalf("unexpected load result: %+v", lr)
	}

	// Publish invalid document must be blocked before calling Put.
	rec = postJSON(t, srv, "/api/publish", publishRequest{
		Root:    "fault",
		Content: "spring:\n  fault:\n    client:\n      rules: []\n",
		Backend: backend,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid publish, got %d", rec.Code)
	}
	if fp.putHits != 0 {
		t.Fatalf("Put should not have been called on invalid doc, hits=%d", fp.putHits)
	}

	// Publish valid document succeeds and is readable back.
	doc := "balancer: least_conn\n"
	rec = postJSON(t, srv, "/api/publish", publishRequest{
		Root:    "loadbalance",
		Content: doc,
		Backend: backend,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid publish, got %d: %s", rec.Code, rec.Body.String())
	}
	var pr publishResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatalf("decode publish: %v", err)
	}
	if !pr.OK || pr.Address != "/order/governance/loadbalance.yaml" || pr.Version != source.ContentVersion([]byte(doc)) {
		t.Fatalf("unexpected publish response: %+v", pr)
	}

	rec = postJSON(t, srv, "/api/load", loadRequest{Root: "loadbalance", Backend: backend})
	lr = loadResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil {
		t.Fatalf("decode load after publish: %v", err)
	}
	if !lr.Found || lr.Content != doc || lr.Version != pr.Version {
		t.Fatalf("unexpected load after publish: %+v", lr)
	}

	// SkipValidate allows pushing an invalid doc for negative testing.
	rec = postJSON(t, srv, "/api/publish", publishRequest{
		Root:         "fault",
		Content:      "not-a-valid-fault-doc",
		Backend:      backend,
		SkipValidate: true,
	})
	if rec.Code != http.StatusOK || fp.putHits != 2 {
		t.Fatalf("expected skipValidate publish to succeed, code=%d hits=%d", rec.Code, fp.putHits)
	}

	// Backend failure maps to 502.
	fp.putErr = errutil.Explain(nil, "etcd unreachable")
	rec = postJSON(t, srv, "/api/publish", publishRequest{
		Root:    "loadbalance",
		Content: doc,
		Backend: backend,
	})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on backend failure, got %d", rec.Code)
	}
}

func TestServer_StatusProxy(t *testing.T) {
	var gotAuth, gotQuery string
	actuator := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/governance" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("doc") == "1" {
			_, _ = w.Write([]byte(`{"roots":[{"root":"loadbalance","source":"etcd:/order/governance/loadbalance.yaml","applied":"abc123","seen":"abc123","state":"ready","document":{"Balancer":"least_conn"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"roots":[{"root":"loadbalance","source":"etcd:/order/governance/loadbalance.yaml","applied":"abc123","seen":"abc123","state":"ready"}]}`))
	}))
	defer actuator.Close()

	srv := NewServer(&fakePublisher{}, 0).Handler()

	rec := postJSON(t, srv, "/api/status", statusRequest{
		URL:        actuator.URL,
		Token:      "secret-tok",
		IncludeDoc: true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status proxy returned %d: %s", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer secret-tok" {
		t.Fatalf("unexpected Authorization header: %q", gotAuth)
	}
	if gotQuery != "doc=1" {
		t.Fatalf("expected query doc=1, got %q", gotQuery)
	}
	var sr statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
		t.Fatalf("decode status response: %v", err)
	}
	if !sr.OK || len(sr.Roots) != 1 || sr.Roots[0].Applied != "abc123" || sr.Roots[0].Document == nil {
		t.Fatalf("unexpected status response: %+v", sr)
	}

	// Non-http schemes must be rejected.
	rec = postJSON(t, srv, "/api/status", statusRequest{URL: "file:///etc/passwd"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-http scheme, got %d", rec.Code)
	}
}

func TestNormalizeGovernanceURL(t *testing.T) {
	u, err := normalizeGovernanceURL("127.0.0.1:9370", false)
	if err != nil || u != "http://127.0.0.1:9370/governance" {
		t.Fatalf("got (%q, %v)", u, err)
	}
	u, err = normalizeGovernanceURL("http://127.0.0.1:9370/custom/governance", true)
	if err != nil || u != "http://127.0.0.1:9370/custom/governance?doc=1" {
		t.Fatalf("got (%q, %v)", u, err)
	}
}

func TestServer_YAMLJSONRoundTrip(t *testing.T) {
	srv := NewServer(&fakePublisher{}, 0).Handler()

	// YAML -> JSON
	rec := postJSON(t, srv, "/api/yaml-to-json", yamlToJSONRequest{
		Content: "balancer: least_conn\nrequest-failures: 5\n",
	})
	var y2j yamlToJSONResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &y2j); err != nil {
		t.Fatalf("decode yaml-to-json: %v", err)
	}
	if !y2j.OK || y2j.Data["balancer"] != "least_conn" {
		t.Fatalf("unexpected yaml-to-json response: %+v", y2j)
	}

	// JSON -> YAML
	rec = postJSON(t, srv, "/api/json-to-yaml", jsonToYAMLRequest{Data: y2j.Data})
	var j2y jsonToYAMLResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &j2y); err != nil {
		t.Fatalf("decode json-to-yaml: %v", err)
	}
	if !j2y.OK || !strings.Contains(j2y.Content, "balancer: least_conn") {
		t.Fatalf("unexpected json-to-yaml response: %+v", j2y)
	}
	// Round-tripped YAML must still pass governance validation.
	if err := ValidateDoc("loadbalance", "loadbalance.yaml", "", []byte(j2y.Content)); err != nil {
		t.Fatalf("round-tripped YAML failed ValidateDoc: %v", err)
	}

	// All 6 templates survive yaml-to-json -> json-to-yaml -> ValidateDoc.
	for _, spec := range rootSpecs {
		r1 := postJSON(t, srv, "/api/yaml-to-json", yamlToJSONRequest{Content: spec.Template})
		var d1 yamlToJSONResponse
		if err := json.Unmarshal(r1.Body.Bytes(), &d1); err != nil || !d1.OK {
			t.Fatalf("root %q yaml-to-json failed: err=%v resp=%+v", spec.Name, err, d1)
		}
		r2 := postJSON(t, srv, "/api/json-to-yaml", jsonToYAMLRequest{Data: d1.Data})
		var d2 jsonToYAMLResponse
		if err := json.Unmarshal(r2.Body.Bytes(), &d2); err != nil || !d2.OK {
			t.Fatalf("root %q json-to-yaml failed: err=%v resp=%+v", spec.Name, err, d2)
		}
		if err := ValidateDoc(spec.Name, spec.Name+".yaml", "", []byte(d2.Content)); err != nil {
			t.Fatalf("root %q round-trip failed ValidateDoc: %v\nyaml:\n%s", spec.Name, err, d2.Content)
		}
	}

	// Disarmed fault document (only run-id, empty client/server omitted by form pruneEmpty) must be valid.
	disarmed := map[string]any{"spring": map[string]any{"fault": map[string]any{"run-id": "drill-off"}}}
	rDisarm := postJSON(t, srv, "/api/json-to-yaml", jsonToYAMLRequest{Data: disarmed})
	var dDisarm jsonToYAMLResponse
	if err := json.Unmarshal(rDisarm.Body.Bytes(), &dDisarm); err != nil || !dDisarm.OK {
		t.Fatalf("disarmed fault json-to-yaml failed: %v %+v", err, dDisarm)
	}
	if err := ValidateDoc("fault", "fault.yaml", "", []byte(dDisarm.Content)); err != nil {
		t.Fatalf("disarmed fault doc failed ValidateDoc: %v", err)
	}

	// Invalid YAML returns ok=false instead of 500.
	rec = postJSON(t, srv, "/api/yaml-to-json", yamlToJSONRequest{Content: "balancer: [unclosed"})
	y2j = yamlToJSONResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &y2j); err != nil {
		t.Fatalf("decode bad yaml response: %v", err)
	}
	if y2j.OK || y2j.Error == "" {
		t.Fatalf("expected ok=false on bad yaml, got %+v", y2j)
	}
}

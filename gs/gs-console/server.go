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
	"embed"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/stdlib/errutil"
	"gopkg.in/yaml.v3"
)

const (
	maxRequestBytes = 2 << 20 // 2 MiB cap on incoming rule documents
	maxStatusBytes  = 1 << 20 // 1 MiB cap on proxied actuator responses
)

//go:embed web/index.html
var webFS embed.FS

// Server serves the embedded web UI and the JSON API backing it.
type Server struct {
	pub        Publisher
	httpClient *http.Client
	verbose    int
}

// NewServer creates a Server backed by pub.
func NewServer(pub Publisher, verbose int) *Server {
	return &Server{
		pub:        pub,
		httpClient: &http.Client{Timeout: defaultBackendTimeout},
		verbose:    verbose,
	}
}

// Handler returns the HTTP handler serving the UI and API endpoints.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /api/roots", s.handleRoots)
	mux.HandleFunc("POST /api/validate", s.handleValidate)
	mux.HandleFunc("POST /api/load", s.handleLoad)
	mux.HandleFunc("POST /api/publish", s.handlePublish)
	mux.HandleFunc("POST /api/status", s.handleStatus)
	mux.HandleFunc("POST /api/yaml-to-json", s.handleYAMLToJSON)
	mux.HandleFunc("POST /api/json-to-yaml", s.handleJSONToYAML)
	return s.logMiddleware(mux)
}

func (s *Server) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.verbose >= 1 {
			log.Printf("[DEBUG] %s %s", r.Method, r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *Server) handleRoots(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Roots []RootSpec `json:"roots"`
	}{Roots: rootSpecs})
}

type validateRequest struct {
	Root    string `json:"root"`
	Address string `json:"address"`
	Format  string `json:"format"`
	Content string `json:"content"`
}

type validateResponse struct {
	OK      bool   `json:"ok"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req validateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, validateResponse{Error: err.Error()})
		return
	}
	data := []byte(req.Content)
	if err := ValidateDoc(req.Root, req.Address, req.Format, data); err != nil {
		writeJSON(w, http.StatusOK, validateResponse{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, validateResponse{
		OK:      true,
		Version: source.ContentVersion(data),
	})
}

type loadRequest struct {
	Root    string        `json:"root"`
	Backend BackendConfig `json:"backend"`
}

type loadResponse struct {
	OK      bool   `json:"ok"`
	Address string `json:"address,omitempty"`
	Found   bool   `json:"found"`
	Content string `json:"content,omitempty"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) handleLoad(w http.ResponseWriter, r *http.Request) {
	var req loadRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, loadResponse{Error: err.Error()})
		return
	}
	res, err := s.pub.Get(r.Context(), req.Root, req.Backend)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, loadResponse{Error: err.Error()})
		return
	}
	if s.verbose >= 2 {
		log.Printf("[DEBUG] load root=%s backend=%s address=%s found=%t version=%s",
			req.Root, req.Backend.Kind, res.Address, res.Found, res.Version)
	}
	writeJSON(w, http.StatusOK, loadResponse{
		OK:      true,
		Address: res.Address,
		Found:   res.Found,
		Content: res.Content,
		Version: res.Version,
	})
}

type publishRequest struct {
	Root         string        `json:"root"`
	Format       string        `json:"format"`
	Content      string        `json:"content"`
	Backend      BackendConfig `json:"backend"`
	SkipValidate bool          `json:"skipValidate"`
}

type publishResponse struct {
	OK      bool   `json:"ok"`
	Address string `json:"address,omitempty"`
	Version string `json:"version,omitempty"`
	Stage   string `json:"stage,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	var req publishRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, publishResponse{Stage: "request", Error: err.Error()})
		return
	}
	addr, err := req.Backend.ResolveAddress(req.Root)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, publishResponse{Stage: "address", Error: err.Error()})
		return
	}

	data := []byte(req.Content)
	if !req.SkipValidate {
		if err = ValidateDoc(req.Root, addr, req.Format, data); err != nil {
			writeJSON(w, http.StatusBadRequest, publishResponse{Stage: "validate", Error: err.Error()})
			return
		}
	}

	res, err := s.pub.Put(r.Context(), req.Root, req.Backend, data)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, publishResponse{Stage: "publish", Error: err.Error()})
		return
	}
	log.Printf("[INFO] publish root=%s backend=%s address=%s version=%s",
		req.Root, req.Backend.Kind, res.Address, res.Version)
	writeJSON(w, http.StatusOK, publishResponse{
		OK:      true,
		Address: res.Address,
		Version: res.Version,
	})
}

type statusRequest struct {
	URL        string `json:"url"`
	Token      string `json:"token"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	IncludeDoc bool   `json:"includeDoc"`
}

type statusResponse struct {
	OK         bool            `json:"ok"`
	Endpoint   string          `json:"endpoint,omitempty"`
	StatusCode int             `json:"statusCode,omitempty"`
	Roots      []source.Report `json:"roots,omitempty"`
	Error      string          `json:"error,omitempty"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req statusRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, statusResponse{Error: err.Error()})
		return
	}
	endpoint, err := normalizeGovernanceURL(req.URL, req.IncludeDoc)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, statusResponse{Error: err.Error()})
		return
	}

	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, statusResponse{Endpoint: endpoint, Error: err.Error()})
		return
	}
	if tok := strings.TrimSpace(req.Token); tok != "" {
		httpReq.Header.Set("Authorization", "Bearer "+tok)
	} else if req.Username != "" {
		httpReq.SetBasicAuth(req.Username, req.Password)
	}

	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, statusResponse{Endpoint: endpoint, Error: err.Error()})
		return
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStatusBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, statusResponse{Endpoint: endpoint, StatusCode: resp.StatusCode, Error: err.Error()})
		return
	}
	if len(body) > maxStatusBytes {
		writeJSON(w, http.StatusBadGateway, statusResponse{
			Endpoint:   endpoint,
			StatusCode: resp.StatusCode,
			Error:      "actuator response exceeded 1 MiB limit",
		})
		return
	}
	if resp.StatusCode != http.StatusOK {
		writeJSON(w, http.StatusBadGateway, statusResponse{
			Endpoint:   endpoint,
			StatusCode: resp.StatusCode,
			Error:      strings.TrimSpace(string(body)),
		})
		return
	}

	var payload struct {
		Roots []source.Report `json:"roots"`
	}
	if err = json.Unmarshal(body, &payload); err != nil {
		writeJSON(w, http.StatusBadGateway, statusResponse{
			Endpoint:   endpoint,
			StatusCode: resp.StatusCode,
			Error:      errutil.Explain(err, "decode actuator /governance response failed").Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, statusResponse{
		OK:         true,
		Endpoint:   endpoint,
		StatusCode: resp.StatusCode,
		Roots:      payload.Roots,
	})
}

// normalizeGovernanceURL turns a user-entered actuator address (such as
// "127.0.0.1:9370", "http://127.0.0.1:9370", or a full /governance URL) into
// an http(s) URL pointing at /governance, adding doc=1 when includeDoc is set.
func normalizeGovernanceURL(raw string, includeDoc bool) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errutil.Explain(nil, "actuator url is required (e.g. http://127.0.0.1:9370)")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", errutil.Explain(err, "invalid actuator url %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errutil.Explain(nil, "actuator url scheme %q not allowed (want http or https)", u.Scheme)
	}
	if u.Host == "" {
		return "", errutil.Explain(nil, "actuator url %q is missing host", raw)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/governance"
	}
	if includeDoc {
		q := u.Query()
		q.Set("doc", "1")
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return errutil.Explain(err, "invalid JSON body")
	}
	return nil
}

type yamlToJSONRequest struct {
	Content string `json:"content"`
}

type yamlToJSONResponse struct {
	OK    bool           `json:"ok"`
	Data  map[string]any `json:"data,omitempty"`
	Error string         `json:"error,omitempty"`
}

func (s *Server) handleYAMLToJSON(w http.ResponseWriter, r *http.Request) {
	var req yamlToJSONRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, yamlToJSONResponse{Error: err.Error()})
		return
	}
	data := map[string]any{}
	if strings.TrimSpace(req.Content) != "" {
		if err := yaml.Unmarshal([]byte(req.Content), &data); err != nil {
			writeJSON(w, http.StatusOK, yamlToJSONResponse{OK: false, Error: err.Error()})
			return
		}
		if data == nil {
			data = map[string]any{}
		}
	}
	writeJSON(w, http.StatusOK, yamlToJSONResponse{OK: true, Data: data})
}

type jsonToYAMLRequest struct {
	Data map[string]any `json:"data"`
}

type jsonToYAMLResponse struct {
	OK      bool   `json:"ok"`
	Content string `json:"content"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) handleJSONToYAML(w http.ResponseWriter, r *http.Request) {
	var req jsonToYAMLRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, jsonToYAMLResponse{Error: err.Error()})
		return
	}
	if len(req.Data) == 0 {
		writeJSON(w, http.StatusOK, jsonToYAMLResponse{OK: true, Content: ""})
		return
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(req.Data); err != nil {
		writeJSON(w, http.StatusOK, jsonToYAMLResponse{OK: false, Error: err.Error()})
		return
	}
	_ = enc.Close()
	writeJSON(w, http.StatusOK, jsonToYAMLResponse{OK: true, Content: buf.String()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

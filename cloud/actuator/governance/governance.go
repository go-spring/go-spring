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

// Package governance serves the actuator's /governance endpoint: the
// convergence state of every linked control-plane root. Each root's center
// implements [source.Reporter]; the handler sorts the reports by root so the
// output is stable across calls.
//
// Query parameters:
//   - doc=1 (or doc=true): include each root's currently serving document in
//     its report (omitted by default so the endpoint stays compact).
//   - root=<name>: return only the named root.
package governance

import (
	"encoding/json"
	"net/http"
	"sort"

	"go-spring.org/cloud/governance/capability/source"
)

// Handler serves the governance roots' reports as JSON.
type Handler struct {
	reporters []source.Reporter
}

// NewHandler returns a handler over the given reporters. An empty slice is
// valid: a process with no governance root answers {"roots":[]}.
func NewHandler(reporters []source.Reporter) *Handler {
	return &Handler{reporters: reporters}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rootFilter := q.Get("root")
	includeDoc := q.Get("doc") == "1" || q.Get("doc") == "true"

	reports := make([]source.Report, 0, len(h.reporters))
	for _, rep := range h.reporters {
		st := rep.Status()
		if rootFilter != "" && st.Root != rootFilter {
			continue
		}
		if !includeDoc {
			st.Document = nil
		}
		reports = append(reports, st)
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Root < reports[j].Root })

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Roots []source.Report `json:"roots"`
	}{Roots: reports})
}

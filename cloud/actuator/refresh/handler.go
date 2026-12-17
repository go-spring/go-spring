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
	"net/http"
	"sort"
)

// Handler serves the actuator's /refresh endpoint: every Reporter's items in
// one list, plus the last refresh round derived from them. The items are read
// per request from their owners, so the list is what is in effect right now,
// never a copy taken at startup.
//
// Query parameters:
//   - item=<name>: return only the named item's reports (e.g. item=config).
//     The derived last round is scoped to the same filter.
type Handler struct {
	reporters []Reporter
}

// NewHandler returns a handler over the given reporters. An empty slice is
// valid: a process with no refreshed item answers {"items":[]}.
func NewHandler(reporters []Reporter) *Handler {
	return &Handler{reporters: reporters}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	item := r.URL.Query().Get("item")

	items := make([]Report, 0)
	for _, rep := range h.reporters {
		for _, it := range rep.Reports() {
			if item != "" && it.Item != item {
				continue
			}
			items = append(items, it)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Item != items[j].Item {
			return items[i].Item < items[j].Item
		}
		return items[i].Source < items[j].Source
	})

	// The last round is the latest LastRefresh across the listed items — the
	// firing source's row, which also names the change that caused it. It is
	// derived here rather than recorded anywhere, so there is no second copy
	// of "when did the last round run" to drift from the rows.
	var last *lastRefresh
	for i := range items {
		if lr := items[i].LastRefresh; lr != nil && (last == nil || lr.At.After(last.At)) {
			last = &lastRefresh{Item: items[i].Item, Source: items[i].Source, Refresh: *lr}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response{LastRefresh: last, Items: items})
}

// lastRefresh is the most recent round across the listed items, with the item
// and source that fired it. Refresh is embedded so its fields sit beside them
// in the JSON: item, source, at, error.
type lastRefresh struct {
	Item   string `json:"item"`
	Source string `json:"source"`
	Refresh
}

type response struct {
	LastRefresh *lastRefresh `json:"last_refresh,omitempty"`
	Items       []Report     `json:"items"`
}

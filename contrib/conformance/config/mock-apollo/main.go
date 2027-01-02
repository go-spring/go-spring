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

// Command mock-apollo is the config conformance probe's stand-in Apollo
// server. It serves the endpoints agollo drives (meta service discovery, cold
// load, re-fetch, long-poll notifications) and exposes POST /publish and
// POST /delete for the check script's publisher to mutate a namespace's
// properties document. A namespace with no stored document reads back as an
// empty namespace.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const addr = "127.0.0.1:18080"

// store holds every namespace's configurations and the notification id agollo
// long-polls on. Any publish or delete bumps the id so waiters return.
type store struct {
	mu       sync.Mutex
	configs  map[string]map[string]string
	notifyID int64
}

func newStore() *store {
	return &store{configs: map[string]map[string]string{}}
}

func (s *store) set(namespace, content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configs[namespace] = parseProperties(content)
	s.notifyID++
}

func (s *store) del(namespace string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.configs, namespace)
	s.notifyID++
}

func (s *store) get(namespace string) (map[string]string, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.configs[namespace]
	if cfg == nil {
		cfg = map[string]string{}
	}
	return cfg, s.notifyID
}

// parseProperties turns a properties document into Apollo's flat string map,
// mirroring what the real server stores for a properties namespace.
func parseProperties(content string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

func main() {
	s := newStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/services/config":
			fmt.Fprintf(w, `[{"appName":"demo","instanceId":"mock","homepageUrl":"http://%s"}]`, addr)
		case strings.HasPrefix(r.URL.Path, "/configfiles/json/"):
			// /configfiles/json/{appId}/{cluster}/{namespace}: raw map.
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/configfiles/json/"), "/")
			ns := ""
			if len(parts) >= 3 {
				ns = parts[2]
			}
			cfg, _ := s.get(ns)
			writeJSON(w, cfg)
		case strings.HasPrefix(r.URL.Path, "/configs/"):
			// /configs/{appId}/{cluster}/{namespace}: ApolloConfig envelope.
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/configs/"), "/")
			ns := ""
			if len(parts) >= 3 {
				ns = parts[2]
			}
			cfg, id := s.get(ns)
			fmt.Fprintf(w, `{"appId":"demo","cluster":"default","namespaceName":%q,`+
				`"configurations":%s,"releaseKey":"%d"}`, ns, mustJSON(cfg), id)
		case r.URL.Path == "/notifications/v2":
			notifyLongPoll(s, w, r)
		case r.URL.Path == "/publish":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			s.set(r.URL.Query().Get("namespace"), string(body))
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/delete":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			s.del(r.URL.Query().Get("namespace"))
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		panic(err)
	}
	if err := http.Serve(ln, mux); err != nil {
		panic(err)
	}
}

// notifyLongPoll implements Apollo's notifications/v2 contract: hold the
// request until the namespace's notification id advances past the client's,
// or ~30s elapse (then 304). Only the namespace that can have content
// ("application") ever notifies; any other namespace always times out empty.
func notifyLongPoll(s *store, w http.ResponseWriter, r *http.Request) {
	var notifies []struct {
		NamespaceName  string `json:"namespaceName"`
		NotificationID int64  `json:"notificationId"`
	}
	raw := r.URL.Query().Get("notifications")
	if err := json.Unmarshal([]byte(raw), &notifies); err != nil || len(notifies) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ns, clientID := notifies[0].NamespaceName, notifies[0].NotificationID

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if ns == "application" {
			if _, id := s.get(ns); id > clientID {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `[{"namespaceName":%q,"notificationId":%d}]`, ns, id)
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	w.WriteHeader(http.StatusNotModified)
}

func writeJSON(w http.ResponseWriter, v any) {
	_ = json.NewEncoder(w).Encode(v)
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

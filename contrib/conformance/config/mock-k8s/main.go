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

// Command mock-k8s is the config conformance probe's stand-in Kubernetes API
// server for the k8s backend. It serves the ConfigMap GET and the informer's
// list + watch for one object ("app-config" in the default namespace) and
// exposes POST /publish and POST /delete for the check script's publisher to
// create, update, or remove it. Any other object name reads back as NotFound.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	addr      = "127.0.0.1:18081"
	namespace = "default"
	objName   = "app-config"
	dataKey   = "application.properties"
)

// event is one line of a watch response.
type event struct {
	Type   string    `json:"type"`
	Object configMap `json:"object"`
}

// configMap is the subset of a ConfigMap the starter reads and the informer
// tracks.
type configMap struct {
	APIVersion string            `json:"apiVersion"`
	Kind       string            `json:"kind"`
	Metadata   map[string]any    `json:"metadata"`
	Data       map[string]string `json:"data"`
}

// store holds the single ConfigMap's presence, content, and resource version,
// and fans changes out to the open watch connections.
type store struct {
	mu       sync.Mutex
	present  bool
	content  string
	rv       int64
	watchSeq []chan event
}

func newStore() *store {
	return &store{rv: 1}
}

func (s *store) object() configMap {
	return configMap{
		APIVersion: "v1",
		Kind:       "ConfigMap",
		Metadata: map[string]any{
			"name":            objName,
			"namespace":       namespace,
			"resourceVersion": strconv.FormatInt(s.rv, 10),
		},
		Data: map[string]string{dataKey: s.content},
	}
}

func (s *store) publish(content string) {
	s.mu.Lock()
	typ := "MODIFIED"
	if !s.present {
		s.present = true
		typ = "ADDED"
	}
	s.content = content
	s.rv++
	ev := event{Type: typ, Object: s.object()}
	s.mu.Unlock()
	s.broadcast(ev)
}

func (s *store) delete() {
	s.mu.Lock()
	if !s.present {
		s.mu.Unlock()
		return
	}
	old := s.object()
	s.present = false
	s.rv++
	s.mu.Unlock()
	s.broadcast(event{Type: "DELETED", Object: old})
}

func (s *store) snapshot() (bool, configMap, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.present {
		return false, configMap{}, s.rv
	}
	return true, s.object(), s.rv
}

func (s *store) subscribe() chan event {
	ch := make(chan event, 8)
	s.mu.Lock()
	s.watchSeq = append(s.watchSeq, ch)
	s.mu.Unlock()
	return ch
}

func (s *store) unsubscribe(ch chan event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.watchSeq {
		if c == ch {
			s.watchSeq = append(s.watchSeq[:i], s.watchSeq[i+1:]...)
			return
		}
	}
}

func (s *store) broadcast(ev event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.watchSeq {
		select {
		case ch <- ev:
		default:
		}
	}
}

func main() {
	s := newStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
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
			s.publish(string(body))
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/delete":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			s.delete()
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(r.URL.Path, "/api/v1/namespaces/"+namespace+"/configmaps"):
			serveConfigMaps(s, w, r)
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

func serveConfigMaps(s *store, w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/namespaces/"+namespace+"/configmaps")
	if r.URL.Query().Get("watch") == "true" {
		serveWatch(s, w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	// Collection list, used by the informer's initial sync.
	if path == "" || path == "/" {
		present, obj, rv := s.snapshot()
		items := []configMap{}
		if present {
			items = []configMap{obj}
		}
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"ConfigMapList","metadata":{"resourceVersion":"%d"},"items":%s}`,
			rv, mustJSON(items))
		return
	}
	// Single-object GET; only app-config exists.
	name := strings.TrimPrefix(path, "/")
	if name != objName {
		writeNotFound(w, name)
		return
	}
	present, obj, _ := s.snapshot()
	if !present {
		writeNotFound(w, name)
		return
	}
	_, _ = w.Write([]byte(mustJSON(obj)))
}

// serveWatch holds the watch request open: WatchList delivers the initial
// object and the bookmark that ends the initial list, then every later change
// streams as an event line.
func serveWatch(s *store, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	present, obj, rv := s.snapshot()
	if r.URL.Query().Get("sendInitialEvents") == "true" {
		if present {
			fmt.Fprintf(w, "%s\n", mustJSON(event{Type: "ADDED", Object: obj}))
		}
		fmt.Fprintf(w, `{"type":"BOOKMARK","object":{"apiVersion":"v1","kind":"ConfigMap",`+
			`"metadata":{"resourceVersion":"%d","annotations":{"k8s.io/initial-events-end":"true"}}}}`+"\n", rv)
		if flusher != nil {
			flusher.Flush()
		}
	}
	ch := s.subscribe()
	defer s.unsubscribe(ch)
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			fmt.Fprintf(w, "%s\n", mustJSON(ev))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func writeNotFound(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","metadata":{},"status":"Failure",`+
		`"message":%q,"reason":"NotFound","details":{"name":%q,"kind":"configmaps"},"code":404}`,
		"configmaps \""+name+"\" not found", name)
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

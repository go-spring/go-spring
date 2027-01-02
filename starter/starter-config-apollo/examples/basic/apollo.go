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

// This file is the example's in-process mock Apollo config service. It stands in
// for a real Apollo stack (which would need MySQL plus configservice/admin/
// portal) by serving exactly the endpoints agollo drives, so the example can
// exercise the cold load and the notification-driven hot reload with no docker.

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/stdlib/goutil"
)

const mockAddr = "127.0.0.1:18080"

// apolloStore is the mock service's mutable state: the namespace's pool
// configuration and the notification id agollo long-polls on. Publishing bumps
// the id so a waiter's poll returns, mirroring Apollo's notifications/v2
// contract.
type apolloStore struct {
	mu       sync.Mutex
	cfg      PoolConfig
	notifyID int64
}

func (s *apolloStore) set(cfg PoolConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	s.notifyID++
}

func (s *apolloStore) get() (PoolConfig, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg, s.notifyID
}

// configurations renders the stored pool config the way Apollo returns a
// namespace: a flat map of string keys to string values.
func (s *apolloStore) configurations() map[string]string {
	cfg, _ := s.get()
	return map[string]string{
		"pool.max-idle":     fmt.Sprintf("%d", cfg.MaxIdle),
		"pool.max-conn-age": cfg.MaxConnAge.String(),
	}
}

var store = &apolloStore{cfg: PoolConfig{MaxIdle: 4, MaxConnAge: 2 * time.Second}}

// mockConfigService serves the endpoints agollo drives:
//
//	/services/config (meta service discovery),
//	/configfiles/json/{appId}/{cluster}/{ns} (cold load),
//	/configs/{appId}/{cluster}/{ns} (the re-fetch after a notification),
//	/notifications/v2 (the long poll).
//
// POST /publish?max-idle=4&max-conn-age=2s is a knob for manual runs. It returns
// only after the listener is bound, so the caller can start the app knowing the
// mock accepts.
func mockConfigService() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(os.Stderr, "[mock-apollo] %s %s\n", r.Method, r.URL.String())
		switch r.URL.Path {
		case "/services/config":
			fmt.Fprintf(w, `[{"appName":"demo","instanceId":"mock","homepageUrl":"http://%s"}]`, mockAddr)
		case "/configfiles/json/demo/default/application":
			// The /configfiles/json/... endpoint returns the raw JSON object
			// (unmarshalled straight into the configurations map), not the
			// ApolloConfig envelope.
			writeJSON(w, store.configurations())
		case "/configs/demo/default/application":
			// The re-fetch that follows a notification returns the ApolloConfig
			// envelope, whose "configurations" map is what agollo caches.
			_, id := store.get()
			fmt.Fprintf(w, `{"appId":"demo","cluster":"default","namespaceName":"application",`+
				`"configurations":%s,"releaseKey":"%d"}`, mustJSON(store.configurations()), id)
		case "/notifications/v2":
			notifyLongPoll(w, r)
		case "/publish":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			q := r.URL.Query()
			age, err := time.ParseDuration(q.Get("max-conn-age"))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			store.set(PoolConfig{MaxIdle: 4, MaxConnAge: age})
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ln, err := net.Listen("tcp", mockAddr)
	if err != nil {
		smoke.Fail("[mock-apollo] listen on %s failed: %v", mockAddr, err)
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		if err := http.Serve(ln, mux); err != nil {
			smoke.Fail("[mock-apollo] serve failed: %v", err)
		}
	}, goutil.InheritCancel)
}

// notifyLongPoll implements Apollo's notifications/v2 contract: it holds the
// request until the namespace's notification id advances past the client's, or
// ~30s elapse (then 304, nothing changed). Returning immediately would just
// make agollo re-poll every 2s; holding mirrors the real server.
func notifyLongPoll(w http.ResponseWriter, r *http.Request) {
	var notifies []struct {
		NamespaceName  string `json:"namespaceName"`
		NotificationID int64  `json:"notificationId"`
	}
	notifications := r.URL.Query().Get("notifications")
	if err := json.Unmarshal([]byte(notifications), &notifies); err != nil || len(notifies) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ns, clientID := notifies[0].NamespaceName, notifies[0].NotificationID

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if _, id := store.get(); id > clientID {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `[{"namespaceName":%q,"notificationId":%d}]`, ns, id)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	w.WriteHeader(http.StatusNotModified)
}

// writeJSON and mustJSON serialize v, the second one for embedding in a larger
// document; both exist so the handlers can stay one-liners.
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

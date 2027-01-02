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
	"context"
	"fmt"
	"net"
	"net/http"
	"os"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/stdlib/goutil"
)

// mockAddr is where the in-process mock Kubernetes API listens; conf/kubeconfig
// points at it so the example runs without a cluster, like the Apollo example's
// mock config service.
const mockAddr = "127.0.0.1:18081"

// mockConfigMap is the ConfigMap the mock serves, mirroring deploy/configmap.yaml.
const mockConfigMap = `{"apiVersion":"v1","kind":"ConfigMap",` +
	`"metadata":{"name":"app-config","namespace":"default","resourceVersion":"1"},` +
	`"data":{"application.yaml":"pool:\n  max-idle: 2\n  max-conn-age: 1h\nserver:\n  port: 8080\n"}}`

// startMockK8sAPI serves the two requests the starter makes against the API
// server: a ConfigMap GET, and the informer's list + watch. The watch request is
// held open until the client goes away, as a real API server would.
func startMockK8sAPI() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(os.Stderr, "[mock-k8s] %s %s\n", r.Method, r.URL.String())
		if r.URL.Query().Get("watch") == "true" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			if r.URL.Query().Get("sendInitialEvents") == "true" {
				// WatchList: deliver the initial object and the bookmark that
				// ends the initial list, so the informer's cache syncs.
				fmt.Fprintf(w, `{"type":"ADDED","object":%s}`+"\n", mockConfigMap)
				fmt.Fprint(w, `{"type":"BOOKMARK","object":{"apiVersion":"v1","kind":"ConfigMap",`+
					`"metadata":{"resourceVersion":"1","annotations":{"k8s.io/initial-events-end":"true"}}}}`+"\n")
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/default/configmaps/app-config":
			_, _ = w.Write([]byte(mockConfigMap))
		case "/api/v1/namespaces/default/configmaps":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"ConfigMapList",`+
				`"metadata":{"resourceVersion":"1"},"items":[%s]}`, mockConfigMap)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ln, err := net.Listen("tcp", mockAddr)
	if err != nil {
		smoke.Fail("[mock-k8s] listen on %s failed: %v", mockAddr, err)
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		if err := http.Serve(ln, mux); err != nil {
			smoke.Fail("[mock-k8s] serve failed: %v", err)
		}
	}, goutil.InheritCancel)
}

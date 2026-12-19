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
	"net/http"

	"go-spring.org/cloud/experimental/session"
	"go-spring.org/cloud/governance/dataplane/inbound"
	gredis "go-spring.org/cloud/redis"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// newDriver builds the net/http server's Driver: the two session managers the
// routes use, modeled as two replicas over ONE Redis-backed store. No
// in-process state is shared between them, only Redis: what A writes, B reads.
func newDriver(store session.SessionStore, alt session.SessionStore, client *gredis.Client) (*apiDriver, error) {
	webStore, altStore, redisClient = store, alt, client
	opt := session.Options{IdleTimeout: idleTimeout}
	mgrA, err := session.NewManager(store, opt, nil)
	if err != nil {
		return nil, err
	}
	mgrB, err := session.NewManager(store, opt, nil)
	if err != nil {
		return nil, err
	}
	return &apiDriver{mgrA: mgrA, mgrB: mgrB}, nil
}

// apiDriver is the net/http server's Driver: the standard assembly from the
// bundled DefaultDriver, then the two replicas' routes on its mux.
type apiDriver struct {
	mgrA, mgrB *session.Manager
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	mux := s.ServeMux()

	// Replica A: writes an attribute.
	mux.Handle("/a/set", d.mgrA.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		session.Set(s, "user", r.URL.Query().Get("user"))
		_, _ = w.Write([]byte("ok"))
	})))

	// Replica A: rotates the session id (session-fixation defense on login)
	// while keeping the attributes.
	mux.Handle("/a/login", d.mgrA.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		s.RenewID()
		_, _ = w.Write([]byte("ok"))
	})))

	// Replica B: reads the attribute A wrote — only possible via the shared store.
	mux.Handle("/b/get", d.mgrB.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, _ := session.FromContext(r.Context())
		if v, ok, _ := session.Get[string](s, "user"); ok {
			_, _ = w.Write([]byte(v))
		}
	})))

	return s, nil
}

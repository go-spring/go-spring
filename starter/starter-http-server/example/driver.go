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

// example demonstrates starter-http-server: a net/http server assembled by an
// application Driver, with the security middleware kit mounted on it — a bearer-authenticated
// API route, an authority-gated admin route, and a browser-style CSRF-guarded
// route. It self-asserts every gate before exiting 0.
package main

import (
	"context"
	"fmt"
	"net/http"

	"go-spring.org/cloud/security"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// apiDriver is the application's Driver: the standard assembly from the
// bundled DefaultDriver, then the routes on its mux, each wrapped by the
// middleware kit's chain.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	v := staticValidator{}
	mux := s.ServeMux()

	// /api/me requires a valid token; /api/admin additionally requires the
	// "admin" authority — the ordered chain authenticates before it
	// authorizes.
	mux.Handle("/api/me", StarterHTTPServer.Chain(
		StarterHTTPServer.Authenticate(v, true),
	)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, _ := security.FromContext(r.Context())
		_, _ = fmt.Fprintf(w, "hello %s", a.Principal.Subject)
	})))
	mux.Handle("/api/admin", StarterHTTPServer.Chain(
		StarterHTTPServer.Authenticate(v, true),
		StarterHTTPServer.Authorize("admin"),
	)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("admin ok"))
	})))

	// A browser-style, cookie-based route guarded by CSRF double-submit.
	mux.Handle("/session", StarterHTTPServer.CSRF(StarterHTTPServer.CSRFConfig{})(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("session ok"))
		})))

	return s, nil
}

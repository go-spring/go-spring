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
	"net/http"

	"go-spring.org/cloud/security"
	StarterHTTPServer "go-spring.org/starter-http-server"
	_ "go-spring.org/starter-oauth2-resourceserver"
	// Blank-importing the starter registers the validators configured under
	// spring.security.oauth2.resourceserver.jwt — one per key source.
)

// newDriver builds the net/http server's Driver from the four validator beans.
func newDriver(hmac, remote, oidc, opaque security.TokenValidator) *apiDriver {
	return &apiDriver{hmac: hmac, remote: remote, oidc: oidc, opaque: opaque}
}

// apiDriver is the net/http server's Driver: the standard assembly from the
// bundled DefaultDriver, then one Authenticate-guarded subtree per entry.
type apiDriver struct {
	hmac, remote, oidc, opaque security.TokenValidator
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	hmac, remote, oidc, opaque := d.hmac, d.remote, d.oidc, d.opaque
	mux := s.ServeMux()
	for name, v := range map[string]security.TokenValidator{"hmac": hmac, "remote": remote, "oidc": oidc, "opaque": opaque} {
		sub := http.NewServeMux()
		// /<entry>/me echoes the authenticated subject — reaching it means
		// the bearer token already verified in the Authenticate middleware.
		sub.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
			a, _ := security.FromContext(r.Context())
			_, _ = fmt.Fprintf(w, "hello %s", a.Principal.Subject)
		})
		mux.Handle("/"+name+"/", http.StripPrefix("/"+name, StarterHTTPServer.Authenticate(v, true)(sub)))
	}
	return s, nil
}

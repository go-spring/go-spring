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
package StarterGateway

import (
	"net/http"

	"go-spring.org/cloud/security"
)

// bearerAuthFilter authenticates a request through a security.TokenValidator
// before it is proxied: a missing bearer credential is a 401 with the bare
// Bearer challenge, a rejected one a 401 carrying the RFC 6750 invalid_token
// code, and a verified identity is attached to the request context for the
// upstream hop. It is built from the shared security primitives (ParseBearer,
// WithAuthentication, BearerChallenge) so a route protected here behaves
// exactly like one behind a server family's Authenticate middleware.
//
// A route that names a validator in jwt-auth is protected by that very
// decision, so the check is always required — there is no optional mode here.
func bearerAuthFilter(v security.TokenValidator) Filter {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := security.ParseBearerToken(r.Header.Get("Authorization"))
			if token == "" {
				unauthorized(w, "missing bearer token", "")
				return
			}
			auth, err := v.Validate(r.Context(), token)
			if err != nil || auth == nil || !auth.Authenticated {
				unauthorized(w, "invalid token", security.BearerErrorInvalidToken)
				return
			}
			next.ServeHTTP(w, r.WithContext(security.WithAuthentication(r.Context(), auth)))
		})
	}
}

// unauthorized writes a 401 with a Bearer challenge. errCode is an RFC 6750
// code, or "" when the request carried no credential at all.
func unauthorized(w http.ResponseWriter, msg, errCode string) {
	w.Header().Set("WWW-Authenticate", security.BearerChallenge(errCode))
	http.Error(w, msg, http.StatusUnauthorized)
}

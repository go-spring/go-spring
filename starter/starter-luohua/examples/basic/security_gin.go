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
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/security"
)

// ginAuthenticate is the example's own gin adapter over luohua's token
// validator: it mirrors cloud/security's Authenticate for gin.HandlerFunc so
// the demo can guard a route group. starter-gin ships no middleware.
// router_test.go exercises it; security_echo.go and http_server_guarded_test.go
// are the echo and the net/http counterparts, kept for their tests alone.
func ginAuthenticate(v security.TokenValidator, required bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := security.ParseBearerToken(c.GetHeader("Authorization"))
		if token == "" {
			if required {
				c.Header("WWW-Authenticate", security.BearerChallenge(""))
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
			c.Next()
			return
		}
		auth, err := v.Validate(c.Request.Context(), token)
		if err != nil || auth == nil || !auth.Authenticated {
			c.Header("WWW-Authenticate", security.BearerChallenge(security.BearerErrorInvalidToken))
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Request = c.Request.WithContext(security.WithAuthentication(c.Request.Context(), auth))
		c.Next()
	}
}

// ginAuthorize requires the verified Authentication attached by ginAuthenticate
// to hold at least one of authorities: 401 when absent, 403 when insufficient.
func ginAuthorize(authorities ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		auth, _ := security.FromContext(c.Request.Context())
		if !auth.HasAnyAuthority() {
			c.Header("WWW-Authenticate", security.BearerChallenge(""))
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		if !auth.HasAnyAuthority(authorities...) {
			c.Header("WWW-Authenticate", security.BearerChallenge(security.BearerErrorInsufficientScope))
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
}

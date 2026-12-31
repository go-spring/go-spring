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

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/security"
)

// echoAuthenticate is the example's own echo adapter over luohua's token
// validator, the echo counterpart of ginAuthenticate.
//
// Nothing in main.go uses this file: it exists for echo_guarded_test.go alone.
// The example guards its route with gin. The echo and the net/http counterparts
// are kept beside it on purpose, one test per HTTP family, so that the same
// luohua token is shown going through each family's security shell. The three
// read alike and are not folded into one.
func echoAuthenticate(v security.TokenValidator, required bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			token := security.ParseBearerToken(c.Request().Header.Get("Authorization"))
			if token == "" {
				if required {
					c.Response().Header().Set("WWW-Authenticate", security.BearerChallenge(""))
					return echo.NewHTTPError(http.StatusUnauthorized, "missing bearer token")
				}
				return next(c)
			}
			auth, err := v.Validate(c.Request().Context(), token)
			if err != nil || auth == nil || !auth.Authenticated {
				c.Response().Header().Set("WWW-Authenticate", security.BearerChallenge(security.BearerErrorInvalidToken))
				return echo.NewHTTPError(http.StatusUnauthorized, "invalid token")
			}
			c.SetRequest(c.Request().WithContext(security.WithAuthentication(c.Request().Context(), auth)))
			return next(c)
		}
	}
}

// echoAuthorize is the echo counterpart of ginAuthorize.
func echoAuthorize(authorities ...string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth, _ := security.FromContext(c.Request().Context())
			if !auth.HasAnyAuthority() {
				c.Response().Header().Set("WWW-Authenticate", security.BearerChallenge(""))
				return echo.NewHTTPError(http.StatusUnauthorized, "unauthenticated")
			}
			if !auth.HasAnyAuthority(authorities...) {
				c.Response().Header().Set("WWW-Authenticate", security.BearerChallenge(security.BearerErrorInsufficientScope))
				return echo.NewHTTPError(http.StatusForbidden, "forbidden")
			}
			return next(c)
		}
	}
}

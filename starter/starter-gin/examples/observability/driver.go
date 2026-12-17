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

	"github.com/gin-gonic/gin"
	_ "go-spring.org/starter-actuator"
	StarterGin "go-spring.org/starter-gin"
	_ "go-spring.org/starter-otel"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGin.Config) (*StarterGin.Server, error) {
	s, err := StarterGin.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// otelhttp.NewMiddleware fits gin's middleware signature, but the
	// response writer it wraps never reaches c.Writer, so the status
	// and size it records would not be the real ones. Wrapping the
	// route handler instead hands otelhttp the writer gin actually
	// writes through. WithRouteTag names the route on every span and
	// metric: this otelhttp version does not read gin's route itself.
	s.Engine().GET(greetRoute, gin.WrapH(otelhttp.NewHandler(
		otelhttp.WithRouteTag(greetRoute, http.HandlerFunc(greet)), "GET "+greetRoute)))
	return s, nil
}

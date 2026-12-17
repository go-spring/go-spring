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

	"github.com/labstack/echo/v4"
	_ "go-spring.org/starter-actuator"
	StarterEcho "go-spring.org/starter-echo"
	_ "go-spring.org/starter-otel"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	s, err := StarterEcho.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	e := s.Echo()

	// otelhttp starts a server span per request, extracts the incoming
	// trace context, records the request metric and reads the OTel
	// globals starter-otel installed. Its constructor returns
	// func(http.Handler) http.Handler, a standard net/http middleware,
	// which echo.WrapMiddleware turns into an echo one.
	//
	// traceparentResponse runs inside that span, so it can stamp the
	// response with the span's own context. This is the example's
	// line, not otelhttp's, and it is what lets a caller correlate the
	// answer with the trace.
	e.Use(echo.WrapMiddleware(otelhttp.NewMiddleware(operation,
		otelhttp.WithSpanNameFormatter(spanName))), traceparentResponse)

	// WithRouteTag marks the span and the metric with the route
	// pattern, so /metrics is aggregated per route and not per URL.
	e.GET(route, echo.WrapHandler(otelhttp.WithRouteTag(route, http.HandlerFunc(greet))))
	return s, nil
}

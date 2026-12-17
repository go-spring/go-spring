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

	"github.com/gogf/gf/v2/net/ghttp"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct {
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	s, err := StarterGoFrameHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		// The starter does not wrap responses. This middleware maps
		// goframe's validation error to HTTP 400; using
		// ghttp.MiddlewareHandlerResponse instead would return the same
		// code inside a 200 envelope.
		group.Middleware(respond)
		group.GET("/health", func(r *ghttp.Request) {
			r.Response.Write("ok")
		})
		group.POST("/greet", greet)
	})
	return s, nil
}

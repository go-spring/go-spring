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

	"github.com/gogf/gf/v2/net/ghttp"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct {
	g *Greeter
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	s, err := StarterGoFrameHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		// The response envelope is the application's own middleware.
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln("Hello World!")
		})
		// A standard controller: goframe reflects over the bound struct's
		// (ctx, *Req) (*Res, error) methods and routes each by the g.Meta tag
		// on its request type — the shape `gf gen ctrl` produces. Its result is
		// wrapped by MiddlewareHandlerResponse into {code,message,data}.
		group.Bind(&greetController{g: d.g})
		// The error path keeps its own status and body: an existing
		// response buffer is not re-wrapped.
		group.GET("/fail", func(r *ghttp.Request) {
			r.Response.WriteStatus(http.StatusTeapot, `{"code":1001,"message":"teapot"}`)
		})
	})
	return s, nil
}

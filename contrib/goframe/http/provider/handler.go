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

	etcdreg "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// starter-goframe registers one server bean per ${spring.goframe-http.api.<name>}
	// entry and no service: this package provides the Driver that assembles the
	// "api" instance. The Driver is a bean, so it injects the etcd address
	// itself; an empty value means no registration.
	gs.Provide(newProviderDriver,
		gs.IndexArg(0, gs.TagArg("${goframe.provider.registry.etcd:=}")),
	).Name("providerDriver").Caller(1)
}

// newProviderDriver installs the goframe registry the server publishes into
// before any server is built: ghttp and grpcx snapshot gsvc's registry at
// construction, so it must be in place by then.
func newProviderDriver(etcdAddr string) (StarterGoFrameHTTP.Driver, error) {
	if etcdAddr != "" {
		gsvc.SetRegistry(etcdreg.New(etcdAddr))
	}
	return providerDriver{}, nil
}

// providerDriver adds this application's services to the standard assembly.
type providerDriver struct {
	StarterGoFrameHTTP.DefaultDriver
}

func (d providerDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// The goframe response envelope is the application's own middleware.
	svr.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		register(group)
	})
	return svr, nil
}

// register binds HelloController onto the response-wrapping router group the
// component already carries.
func register(group *ghttp.RouterGroup) {
	group.Bind(
		&HelloController{},
	)
}

// HelloReq / HelloRes are the request and response types for the hello route.
//
// A stock goframe project keeps these under api/hello/v*/ and generates the
// matching controller with `gf gen ctrl`. Here the handler is hand-written and
// self-contained in this file, so the example no longer depends on goframe's
// generated api/ + internal/controller/ tree — the g.Meta tag still drives
// goframe's route registration (GET /hello) and OpenAPI metadata.
type HelloReq struct {
	g.Meta `path:"/hello" tags:"Hello" method:"get" summary:"You first hello api"`
}

// HelloRes carries no fields; the handler writes the body directly. The
// text/html mime tag keeps the response type goframe-standard.
type HelloRes struct {
	g.Meta `mime:"text/html" example:"string"`
}

// HelloController is bound via group.Bind in register. goframe reflects over
// its methods whose signature is (ctx, *Req) (*Res, error) and wires each to
// the route declared on the request type's g.Meta tag.
type HelloController struct{}

// Hello writes a fixed body the consumer asserts on. Returning nil res is fine
// because the body is written directly onto the response. Logging through the
// request ctx makes glog stamp each line with the active span's trace-id, so
// the log entry correlates with the trace exported to Jaeger.
func (c *HelloController) Hello(ctx context.Context, req *HelloReq) (res *HelloRes, err error) {
	g.Log().Info(ctx, "handling hello request")
	g.RequestFromCtx(ctx).Response.Writeln("Hello World!")
	return
}

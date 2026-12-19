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

// Command example shows the two kratos HTTP extension points together. Two
// entries, each served by its own Server bean, install a native kratos
// middleware on their transport server with Use; the handler runs it via
// ctx.Middleware. Each Server bean contributes the native kratos.Option (a
// kratos.Registrar), the process-wide seam. The app self-asserts both.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/registry"
	ktransport "github.com/go-kratos/kratos/v2/transport"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

const (
	apiAddr   = "127.0.0.1:18211"
	adminAddr = "127.0.0.1:18212"
)

func init() {
	// A shared recorder stands in for a real registry: each Server hands it to NewInstance as
	// a native kratos.Option, so both kratos.Apps register into it on start.
	gs.Provide(func() *recorder {
		recorderBean = &recorder{}
		return recorderBean
	})
	gs.Provide(func(rec *recorder) StarterKratosHTTP.Server { return &apiServer{rec} }).Name("api")
	gs.Provide(func(rec *recorder) StarterKratosHTTP.Server { return &adminServer{rec} }).Name("admin")
}

// Two Server beans, one per instance: each builds the server through NewInstance
// with the native kratos.Option a registrar is, then mounts its own middleware
// and route. The instance name is opaque to a Server bean, so the tag
// difference is two beans, named after their entries.
type apiServer struct{ rec *recorder }

func (d *apiServer) Build(ctx context.Context, _ string, config StarterKratosHTTP.Config, _ *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config, kratos.Registrar(d.rec))
	if err != nil {
		return nil, err
	}
	s.HTTP.Use("/*", stamp("api"))
	s.HTTP.Route("/").GET("/whoami", whoami("api"))
	return s, nil
}

type adminServer struct{ rec *recorder }

func (d *adminServer) Build(ctx context.Context, _ string, config StarterKratosHTTP.Config, _ *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config, kratos.Registrar(d.rec))
	if err != nil {
		return nil, err
	}
	s.HTTP.Use("/*", stamp("admin"))
	s.HTTP.Route("/").GET("/whoami", whoami("admin"))
	return s, nil
}

// stamp is a native kratos middleware writing the instance tag onto the reply
// header through the transport carried on the context.
func stamp(tag string) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			if tr, ok := ktransport.FromServerContext(ctx); ok {
				tr.ReplyHeader().Set("X-Instance", tag)
			}
			return next(ctx, req)
		}
	}
}

// whoami runs the middleware chain explicitly: kratos HTTP middleware is
// applied by the handler through ctx.Middleware.
func whoami(tag string) khttp.HandlerFunc {
	return func(c khttp.Context) error {
		_, err := c.Middleware(func(context.Context, any) (any, error) {
			return nil, c.String(http.StatusOK, tag)
		})(c, nil)
		return err
	}
}

// recorder is an in-memory registry.Registrar that records registrations so the
// self-test can observe that the registrar option was wired into both apps.
var recorderBean *recorder

type recorder struct {
	mu    sync.Mutex
	names []string
}

func (r *recorder) Register(_ context.Context, si *registry.ServiceInstance) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(si.Endpoints) > 0 {
		r.names = append(r.names, si.Name)
	}
	return nil
}

func (r *recorder) Deregister(context.Context, *registry.ServiceInstance) error { return nil }

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.names)
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "curl -i http://127.0.0.1:18211/whoami ; curl -i http://127.0.0.1:18212/whoami")
}

func runTest() {
	smoke.WaitReady("http://"+apiAddr, 8*time.Second)
	smoke.WaitReady("http://"+adminAddr, 8*time.Second)
	assertWhoami(apiAddr, "api")
	assertWhoami(adminAddr, "admin")

	for start := time.Now(); ; {
		if recorderBean.count() >= 2 {
			break
		}
		if time.Since(start) > 8*time.Second {
			smoke.Fail("registrar recorded %d instances, want 2", recorderBean.count())
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("registrar recorded 2 instances")

	fmt.Println("SMOKE OK")
}

// assertWhoami fails unless the instance at addr answers want in its body and
// in X-Instance: the body proves the right Server bean was picked, the header
// that the native middleware ran.
func assertWhoami(addr, want string) {
	resp := smoke.Get("http://"+addr+"/whoami").
		AssertStatus(http.StatusOK).
		AssertBody(want).
		AssertHeader("X-Instance", want)
	fmt.Printf("%s -> %s (X-Instance=%s)\n", addr, resp.Body, resp.Header.Get("X-Instance"))
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}

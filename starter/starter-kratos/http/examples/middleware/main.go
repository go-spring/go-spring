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
// entries select their own named RegisterFunc beans, each installing a native
// kratos middleware on its transport server with Use; the handler runs it via
// ctx.Middleware. An OptionsFunc contributes a native kratos.Option (a
// kratos.Registrar), the process-wide seam. The app self-asserts both.
package main

import (
	"context"
	"fmt"
	"io"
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
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

const (
	apiAddr   = "127.0.0.1:18211"
	adminAddr = "127.0.0.1:18212"
)

func init() {
	gs.Provide(func() *recorder {
		recorderBean = &recorder{}
		return recorderBean
	}).Caller(1)
	gs.Provide(func(rec *recorder) StarterKratosHTTP.OptionsFunc {
		return func(StarterKratosHTTP.Config) ([]kratos.Option, error) {
			return []kratos.Option{kratos.Registrar(rec)}, nil
		}
	}).Caller(1)

	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(_ string, s *StarterKratosHTTP.Server) error {
			s.HTTP().Use("/*", stamp("api"))
			s.HTTP().Route("/").GET("/whoami", whoami("api"))
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
		return func(_ string, s *StarterKratosHTTP.Server) error {
			s.HTTP().Use("/*", stamp("admin"))
			s.HTTP().Route("/").GET("/whoami", whoami("admin"))
			return nil
		}
	}).Name("adminRegister").Caller(1)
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
// self-test can observe that the OptionsFunc was wired into both apps.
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
	gs.RunSmoke(func() {
		runTest()
	}, "curl -i http://127.0.0.1:18211/whoami ; curl -i http://127.0.0.1:18212/whoami")
}

func runTest() {
	assertWhoami(apiAddr, "api")
	assertWhoami(adminAddr, "admin")

	for start := time.Now(); ; {
		if recorderBean.count() >= 2 {
			break
		}
		if time.Since(start) > 8*time.Second {
			fail("registrar recorded %d instances, want 2", recorderBean.count())
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("registrar recorded 2 instances")

	fmt.Println("SMOKE OK")
}

func assertWhoami(addr, want string) {
	var body, instance string
	var status int
	for start := time.Now(); ; {
		resp, err := http.Get("http://" + addr + "/whoami") //nolint:gosec // the example dials its own server
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			body, status, instance = string(b), resp.StatusCode, resp.Header.Get("X-Instance")
			break
		}
		if time.Since(start) > 8*time.Second {
			fail("GET %s/whoami: %v", addr, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status != http.StatusOK {
		fail("%s/whoami: got status %d want 200", addr, status)
	}
	if body != want {
		fail("%s/whoami: got body %q want %q (wrong RegisterFunc bean selected)", addr, body, want)
	}
	if instance != want {
		fail("%s/whoami: X-Instance %q want %q (native middleware did not run)", addr, instance, want)
	}
	fmt.Printf("%s -> %s (X-Instance=%s)\n", addr, body, instance)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		if err := os.Chdir(filepath.Dir(filename)); err != nil {
			panic(err)
		}
	}
}

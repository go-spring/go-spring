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
package StarterKratosGRPC

import (
	"context"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// TestServerBeanRequiresRegisterFunc: a configured entry with no RegisterFunc
// bean is a wiring error. The starter no longer skips such a server silently.
func TestServerBeanRequiresRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-grpc.api.addr", "127.0.0.1:0")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestServerBeanWired: with a RegisterFunc bean the entry produces one server
// bean, so a process that configures servers and registers services wires.
func TestServerBeanWired(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-grpc.api.addr", "127.0.0.1:0")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.That(t, err).Nil()
}

// TestServerBeanNamedRegisterFunc: an entry's ${register-func} key names the
// bean it uses, so two named beans coexist without ambiguity. Naming a bean
// that does not exist fails loud, and leaving the key empty while two beans
// exist is an ambiguity error.
func TestServerBeanNamedRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.kratos-grpc.api.register-func", "apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.kratos-grpc.api.register-func", "missing")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.Error(t, err).Matches("missing")

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.kratos-grpc.api.addr", "127.0.0.1:0")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.Error(t, err)
}

// tagServiceDesc is a hand-written unary service so the runtime case needs no
// generated code. Each instance registers it with its own tag.
type tagService interface{ Tag() string }

type tagImpl struct{ tag string }

func (t tagImpl) Tag() string { return t.tag }

var tagServiceDesc = grpc.ServiceDesc{
	ServiceName: "conformance.Tag",
	HandlerType: (*tagService)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Get",
		Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
			in := new(wrapperspb.StringValue)
			if err := dec(in); err != nil {
				return nil, err
			}
			return wrapperspb.String(srv.(tagService).Tag()), nil
		},
	}},
	Metadata: "conformance_tag.proto",
}

// TestMultipleEntriesServe starts two configured instances on real ephemeral
// ports, each selecting its own named RegisterFunc bean, and proves both
// answers come from the bean that instance selected.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	api, err := newServer("api", Config{Addr: apiAddr}, noopOptions, func(_ string, s *Server) error {
		s.GRPC().RegisterService(&tagServiceDesc, tagImpl{tag: "api"})
		return nil
	})
	assert.That(t, err).Nil()
	admin, err := newServer("admin", Config{Addr: adminAddr}, noopOptions, func(_ string, s *Server) error {
		s.GRPC().RegisterService(&tagServiceDesc, tagImpl{tag: "admin"})
		return nil
	})
	assert.That(t, err).Nil()

	stop := startAll(t, api, admin)
	defer stop()

	assertTagAt(t, apiAddr, "api")
	assertTagAt(t, adminAddr, "admin")
}

func startAll(t *testing.T, servers ...*Server) func() {
	t.Helper()
	done := make([]chan error, len(servers))
	for i, s := range servers {
		done[i] = make(chan error, 1)
		go func(ch chan error, s *Server) { ch <- s.Run(context.Background(), firedSignal{}) }(done[i], s)
	}
	return func() {
		for _, s := range servers {
			_ = s.Stop(context.Background())
		}
		for _, ch := range done {
			select {
			case err := <-ch:
				assert.That(t, err).Nil()
			case <-time.After(5 * time.Second):
				t.Fatal("server did not stop")
			}
		}
	}
}

func assertTagAt(t *testing.T, addr, want string) {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	for start := time.Now(); ; {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = conn.Invoke(ctx, "/conformance.Tag/Get", &wrapperspb.StringValue{}, resp)
		cancel()
		if err == nil || time.Since(start) > 5*time.Second {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
	assert.String(t, resp.GetValue()).Equal(want)
}

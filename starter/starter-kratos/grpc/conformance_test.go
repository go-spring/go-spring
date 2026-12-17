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

	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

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
// ports, each built the way a named Driver bean builds (the standard assembly, then its own routes), and proves both
// answers come from the bean that instance selected.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	api, err := buildServer("api", Config{Addr: apiAddr}, func(_ string, s *Server) error {
		s.GRPC().RegisterService(&tagServiceDesc, tagImpl{tag: "api"})
		return nil
	})
	assert.That(t, err).Nil()
	admin, err := buildServer("admin", Config{Addr: adminAddr}, func(_ string, s *Server) error {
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

// buildServer is what a Driver does, for the tests: the standard assembly from
// DefaultDriver, then a register closure mounting on it.
func buildServer(name string, c Config, r func(string, *Server) error) (*Server, error) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), name, c)
	if err != nil {
		return nil, err
	}
	if err := r(name, s); err != nil {
		return nil, err
	}
	return s, nil
}

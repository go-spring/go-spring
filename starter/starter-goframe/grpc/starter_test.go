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

package StarterGoFrameGRPC

import (
	"context"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// TestRequiresRegisterFunc: a configured entry with no RegisterFunc bean is a
// wiring error. The starter does not skip such a server silently.
func TestRequiresRegisterFunc(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-grpc.api.name", "requires-rf")
	}).Validate()
	assert.Error(t, err).Matches("RegisterFunc")
}

// TestNamedRegisterFuncSelection: when several RegisterFunc beans exist, the
// entry's ${register-func} key selects one explicitly; naming a bean that does
// not exist fails loud.
func TestNamedRegisterFuncSelection(t *testing.T) {
	err := gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-grpc.api.name", "selected-api")
		app.Property("spring.goframe-grpc.api.register-func", "apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("apiRegister")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		}).Name("adminRegister")
	}).Validate()
	assert.That(t, err).Nil()

	err = gs.Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", "127.0.0.1:0")
		app.Property("spring.goframe-grpc.api.name", "missing-api")
		app.Property("spring.goframe-grpc.api.register-func", "missing")
		app.Provide(func() RegisterFunc {
			return func(string, *Server) error { return nil }
		})
	}).Validate()
	assert.Error(t, err).Matches("missing")
}

// TestMultipleEntriesServe: two configured entries become two server beans and
// both serve on their own ephemeral port. Each instance marks only its own
// name SERVING, so a client proves which entry answered through which server.
func TestMultipleEntriesServe(t *testing.T) {
	apiAddr := freeAddr(t)
	adminAddr := freeAddr(t)

	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.goframe-grpc.api.addr", apiAddr)
		app.Property("spring.goframe-grpc.api.name", "multiple-api")
		app.Property("spring.goframe-grpc.admin.addr", adminAddr)
		app.Property("spring.goframe-grpc.admin.name", "multiple-admin")
		app.Provide(func() RegisterFunc {
			return func(name string, s *Server) error {
				hs := health.NewServer()
				hs.SetServingStatus(name, healthpb.HealthCheckResponse_SERVING)
				healthpb.RegisterHealthServer(s.GRPC(), hs)
				return nil
			}
		})
	}).RunTest(t, func(s *struct {
		Servers []gs.Server `autowire:"?"`
	}) {
		servers := 0
		for _, sv := range s.Servers {
			if _, ok := sv.(*Server); ok {
				servers++
			}
		}
		assert.Number(t, servers).Equal(2)

		assertServing(t, apiAddr, "api")
		assertServing(t, adminAddr, "admin")
	})
}

// assertServing polls the native health service until the listener answers and
// requires the entry's own name to be SERVING.
func assertServing(t *testing.T, addr, want string) {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer func() { _ = conn.Close() }()

	client := healthpb.NewHealthClient(conn)
	deadline := time.Now().Add(5 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		resp, err := client.Check(ctx, &healthpb.HealthCheckRequest{Service: want})
		cancel()
		if err == nil {
			assert.That(t, resp.GetStatus()).Equal(healthpb.HealthCheckResponse_SERVING)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server on %s never served %q: %v", addr, want, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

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

package StarterGRPCServer

import (
	"context"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// TestDefaultDriver pins the standard assembly: a bare server on the
// configured address, carrying no service.
func TestDefaultDriver(t *testing.T) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:8000", ConnectionTimeout: time.Second})
	assert.That(t, err).Nil()
	assert.String(t, svr.addr).Equal("127.0.0.1:8000")
	assert.That(t, svr.GRPC()).NotNil()
	assert.Number(t, len(svr.GRPC().GetServiceInfo())).Equal(0)
}

// TestDriverAdd is the ADD shape: a driver embeds DefaultDriver and
// registers its services on the server the standard assembly returned.
func TestDriverAdd(t *testing.T) {
	d := struct {
		DefaultDriver
	}{}
	svr, err := d.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	hs := health.NewServer()
	healthpb.RegisterHealthServer(svr.GRPC(), hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	assert.That(t, svr.GRPC().GetServiceInfo()["grpc.health.v1.Health"]).NotNil()
}

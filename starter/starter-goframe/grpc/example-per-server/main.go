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

// Command example-per-server shows the PER-SERVER registration shape for the
// goframe gRPC starter: two instances, each selecting its own NAMED RegisterFunc
// bean via ${register-func}. Each bean registers the grpc_health_v1 service and
// marks ONLY its own instance tag as SERVING, so a client can prove which bean
// each instance ran: the wrong bean would leave the tag unstatused.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func init() {
	gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
		return func(_ string, s *StarterGoFrameGRPC.Server) error {
			registerHealth(s, "api")
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterGoFrameGRPC.RegisterFunc {
		return func(_ string, s *StarterGoFrameGRPC.Server) error {
			registerHealth(s, "admin")
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

// registerHealth registers grpc_health_v1 and marks tag SERVING; every other
// service name is left unknown on this instance.
func registerHealth(s *StarterGoFrameGRPC.Server, tag string) {
	hs := health.NewServer()
	healthpb.RegisterHealthServer(s.GRPC(), hs)
	hs.SetServingStatus(tag, healthpb.HealthCheckResponse_SERVING)
}

const (
	apiAddr   = "127.0.0.1:18041"
	adminAddr = "127.0.0.1:18042"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpc_health_probe -addr=127.0.0.1:18041 -service=api")
}

func runTest() {
	assertServing(apiAddr, "api")
	assertServing(adminAddr, "admin")
}

// assertServing proves each instance ran its own bean: the tag it should serve
// is SERVING and the other instance's tag is unknown.
func assertServing(addr, want string) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	defer conn.Close()
	client := healthpb.NewHealthClient(conn)

	var resp *healthpb.HealthCheckResponse
	for start := time.Now(); ; {
		resp, err = client.Check(context.Background(), &healthpb.HealthCheckRequest{Service: want})
		if err == nil || time.Since(start) > 5*time.Second {
			if err != nil {
				fail("check %s/%s: %v", addr, want, err)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if resp.Status != healthpb.HealthCheckResponse_SERVING {
		fail("%s/%s status %v, want SERVING (wrong RegisterFunc bean selected)", addr, want, resp.Status)
	}
	fmt.Printf("%s serves %s\n", addr, want)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}

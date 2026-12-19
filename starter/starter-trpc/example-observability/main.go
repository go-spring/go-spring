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
// Command example is starter-trpc's observability example. A tRPC call is
// observed three ways, all of it configured in trpc_go.yaml and imported
// plugins: call metrics in the Prometheus format, a business counter through
// the framework's metrics API, and rpcz — recent calls kept in memory and
// readable through the admin server. The debuglog filter logs every request.
//
// The app self-asserts what each of them recorded and exits non-zero on
// failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/example-observability/idl"
	_ "trpc.group/trpc-go/trpc-filter/debuglog"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/errs"
	"trpc.group/trpc-go/trpc-go/metrics"
	_ "trpc.group/trpc-go/trpc-metrics-prometheus"
	_ "trpc.group/trpc-go/trpc-metrics-runtime"
)

func init() {
	gs.Provide(func() StarterTRPC.Server { return apiServer{} }).Name("trpc")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	greetpb.RegisterGreeterService(s, &GreeterServiceImpl{})
	return s, nil
}

// GreeterServiceImpl implements the Greeter service defined in greet.proto.
type GreeterServiceImpl struct{}

// SayHi counts its refusals through the framework's metrics API — the one
// standard interface the upstream docs ask services to use, whatever the
// sink behind it. Here the sink is the Prometheus plugin.
func (s *GreeterServiceImpl) SayHi(ctx context.Context, req *greetpb.SayHiRequest) (*greetpb.SayHiReply, error) {
	if req.Name == "fail" {
		metrics.IncrCounter("GreetRefused", 1)
		return nil, errs.New(12001, "greeting refused")
	}
	return &greetpb.SayHiReply{Greeting: "Hello, " + req.Name + "!"}, nil
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

const (
	adminAddr  = "http://127.0.0.1:11015"
	metricsURL = "http://127.0.0.1:8113/metrics"
)

// runTest makes two calls — one succeeding, one failing — and reads each
// observation backend back.
func runTest() {
	ctx := trpc.BackgroundContext()
	proxy := greetpb.NewGreeterClientProxy()

	for start := time.Now(); ; {
		if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "Go-Spring"}); err == nil {
			break
		} else if time.Since(start) > 5*time.Second {
			smoke.Fail("call SayHi: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "fail"}); errs.Code(err) != 12001 {
		smoke.Fail("call SayHi(fail): got %v, want code 12001", err)
	}

	// Prometheus: the metrics filter counted both calls on each side, by code,
	// and the handler's own counter is there under the same namespace. Names
	// are <namespace>_<subsystem>_<metric>.
	metrics := getBody(metricsURL)
	for _, want := range []string{
		`Development_trpc_ServerFilter_requests{`, `Development_trpc_ClientFilter_requests{`,
		`Code="0"`, `Code="12001"`, `Development_trpc_GreetRefused`,
	} {
		if !strings.Contains(metrics, want) {
			smoke.Fail("metrics: %s does not contain %s", metricsURL, want)
		}
	}
	fmt.Println("prometheus: call metrics carry both codes, and the business counter is exported")

	// rpcz: the admin server keeps the most recent calls.
	rpcz := getBody(adminAddr + "/cmds/rpcz/spans?num=20")
	if !strings.Contains(rpcz, "/trpc.helloworld.observe.Greeter/SayHi") {
		smoke.Fail("rpcz: %s does not hold a SayHi span: %s", adminAddr, rpcz)
	}
	fmt.Println("rpcz: the admin server holds the SayHi calls")

	// log: the framework's log plugin writes the debuglog filter's request
	// lines to the JSON file trpc_go.yaml configures.
	logFile := "logs/observability.log"
	for start := time.Now(); ; {
		body, err := os.ReadFile(logFile)
		if err == nil && strings.Contains(string(body), "SayHi") {
			break
		}
		if time.Since(start) > 3*time.Second {
			smoke.Fail("log: %s does not hold a SayHi line", logFile)
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("log: the debuglog filter wrote", logFile)
}

// getBody fetches url, a backend's own endpoint, and returns its body.
func getBody(url string) string {
	return smoke.Get(url).Body
}

// init sets the working directory of the application to the directory
// where this source file resides, so the configuration files are found
// next to it. A binary built elsewhere keeps its working directory.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(filename))
	}
}

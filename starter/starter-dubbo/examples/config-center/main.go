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

// Command examples/config-center shows how dubbo-go's config center fits next to
// Go-Spring's configuration without either becoming a second owner:
//
//   - Go-Spring owns which servers exist and their endpoints
//     (spring.dubbo.server.*).
//   - dubbo-go owns the instance and the RPC-level provider/consumer defaults.
//     Its config-center block pulls a key from ZooKeeper during
//     dubbo.NewInstance and unmarshals it over conf/dubbogo.yaml.
//
// The provider service's group exists only in the center (conf/center.yaml,
// seeded by check.sh) — not in the file and not in this code. The exported
// service URL therefore proves the override reached the server, and the direct
// call proves the service still serves. A starter that dropped the config-center
// overrides would export the service with no group and fail check.sh.
//
// No registry is involved: the smoke client dials the address directly.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterDubbo "go-spring.org/starter-dubbo"
)

const (
	addr = "127.0.0.1:20005"
	// echoInterface is the classic-Dubbo interface name used by both sides.
	echoInterface = "com.example.EchoService"
	// group is the value the config center supplies for this service. It is
	// deliberately absent from conf/dubbogo.yaml and from this file.
	group = "center-group"
)

// smokeClient is the starter's *client.Client, captured when the container
// wires the bean below. smoke.Main starts the check before wiring completes, so
// dialClient waits for it. Exporting the bean as a Rooter is what makes an
// otherwise uninjected bean get built at all.
var smokeClient *client.Client

type clientRef struct{}

func dialClient() *client.Client {
	start := time.Now()
	for smokeClient == nil {
		if time.Since(start) > 30*time.Second {
			smoke.Fail("starter client bean was never constructed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return smokeClient
}

func init() {
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("api")

	gs.Provide(func(cli *client.Client) *clientRef {
		smokeClient = cli
		return &clientRef{}
	}).As[gs.Rooter]()
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	n := instance.Native
	// No group here: it comes from the config center through the
	// provider.services entry that check.sh seeds into ZooKeeper.
	if err := n.Register(&EchoProvider{}, nil, server.WithInterface(echoInterface)); err != nil {
		return nil, err
	}
	return instance, nil
}

// EchoProvider implements the classic-Dubbo EchoService. There is no code
// generator for non-Triple protocols: dubbo-go reflects over the exported
// methods, and Reference pins the interface name the consumer dials.
type EchoProvider struct{}

func (p *EchoProvider) Echo(_ context.Context, name string) (string, error) {
	return "Hello from the config center, " + name + "!", nil
}

// Reference pins the exported interface name so the provider and consumer do
// not have to agree on the Go struct name.
func (p *EchoProvider) Reference() string { return echoInterface }

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest calls the served method, proving the group the center supplied is the
// group the provider registered and the consumer selects.
func runTest() {
	ctx := context.Background()
	conn, err := dialClient().Dial(echoInterface,
		client.WithURL("dubbo://"+addr),
		client.WithProtocolDubbo(),
		client.WithGroup(group),
	)
	if err != nil {
		smoke.Fail("dial %s with group %s: %v", echoInterface, group, err)
	}
	var reply string
	if err := conn.CallUnary(ctx, []any{"config-center"}, &reply, "Echo"); err != nil {
		smoke.Fail("dubbo call: %v", err)
	}
	if want := "Hello from the config center, config-center!"; reply != want {
		smoke.Fail("reply: got %q want %q", reply, want)
	}
	fmt.Println("reply:", reply)

	// The marker check.sh greps; check.sh additionally greps the exported
	// service URL for group=center-group, which is what proves the center won.
	fmt.Println("SMOKE OK")
}

// init sets the working directory of the application to the directory where
// this source file resides, so relative config loading works from any cwd.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}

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
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
)

const (
	// echoInterface is the classic-Dubbo interface name used by both sides.
	echoInterface = "com.example.EchoService"
	// group is the value the config center supplies for this service. It is
	// deliberately absent from conf/dubbogo.yaml and from this file.
	group = "center-group"
)

func init() {
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("api")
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
	smoke.Run(runTest)
}

// runTest calls the served method, proving the group the center supplied is the
// group the provider registered and the consumer selects.
//
// It is given the starter's client bean and the address of the
// spring.dubbo.server.api entry.
func runTest(ctx context.Context, ts *struct {
	Client *client.Client `autowire:""`
	Addr   string         `value:"${spring.dubbo.server.api.addr}"`
}) {
	// The provider is served by this same process. A direct-URL Dial connects
	// immediately, and dubbo-go cannot build an invoker chain before the
	// listener exists, so wait for the listener, then dial.
	smoke.WaitPort(ts.Addr, 30*time.Second)
	conn, err := ts.Client.Dial(echoInterface,
		client.WithURL("dubbo://"+ts.Addr),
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

}

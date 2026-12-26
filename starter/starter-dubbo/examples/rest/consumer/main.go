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

package main

import (
	"context"
	"fmt"
	"time"

	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/protocol/rest/config"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"

	// The starter owns dubbo-go's plugins and provides the process-level
	// *client.Client built from conf/dubbogo.yaml.
	_ "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/rest/idl"
)

// ── REST protocol wiring ─────────────────────────────────────────────────────
//
// The REST protocol needs an HTTP routing table on both the provider and
// consumer side. This init installs the RestServiceConfigMap — a process-wide
// singleton that must be populated before the server/client starts. It is the
// one piece of REST that cannot be hidden behind a typed stub constructor;
// changing the path or verb on one side without updating the other silently
// produces 404s or 405s.

func init() {
	config.SetRestConsumerServiceConfigMap(map[string]*config.RestServiceConfig{
		greet.GreetServiceInterface: {
			// resty is the only client implementation shipped with dubbo-go v3.
			Client:   "resty",
			Produces: "application/json",
			Consumes: "application/json",
			RestMethodConfigsMap: map[string]*config.RestMethodConfig{
				greet.MethodGreet: {
					InterfaceName:  greet.GreetServiceInterface,
					MethodName:     greet.MethodGreet,
					Path:           greet.GreetPath,
					MethodType:     greet.GreetHTTPMethod,
					Produces:       "application/json",
					Consumes:       "application/json",
					QueryParamsMap: map[int]string{0: greet.GreetQueryName},
					Body:           -1,
				},
			},
		},
	})
}

// ── Typed stub (hand-written; not code-generated) ────────────────────────────
//
// For non-Triple protocols there is no code generator, so the typed wrapper
// lives here in the application. It wraps the raw *client.Client, Dial-ing
// once at construction time and reusing the same connection for every call,
// and exposes the same constructor shape as a Triple-generated NewXxxService.

// GreetService is a typed wrapper around a Dubbo client connection for the
// GreetService. The business bean depends on *GreetService instead of the raw
// *client.Client.
type GreetService struct {
	conn *client.Connection
}

// Greet calls the remote Greet RPC.
func (s *GreetService) Greet(ctx context.Context, name string) (string, error) {
	var resp string
	if err := s.conn.CallUnary(ctx, []any{name}, &resp, greet.MethodGreet); err != nil {
		return "", err
	}
	return resp, nil
}

// NewGreetService constructs a *GreetService from a *client.Client. The
// signature matches a Triple-generated constructor. It Dials the interface
// once at construction time; every call reuses the same connection.
func NewGreetService(cli *client.Client, opts ...client.ReferenceOption) (*GreetService, error) {
	conn, err := cli.Dial(greet.GreetServiceInterface, opts...)
	if err != nil {
		return nil, err
	}
	return &GreetService{conn: conn}, nil
}

func main() {
	// The starter's *client.Client is autowired; the wrapper adds the reference
	// timeout. The rest protocol comes from consumer.protocol in the native
	// file, and the REST routing table from init above.
	gs.Provide(func(cli *client.Client) (*GreetService, error) {
		return NewGreetService(cli, client.WithRequestTimeout(3*time.Second))
	})

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest exercises the Greet RPC end-to-end and asserts on the echoed value.
// scripts/smoke-test.sh greps the printed line, so keep its wording stable.
// A failed assertion ends the process with a non-zero status; returning is what
// stops the application.
func runTest(ctx context.Context, ts *struct {
	Svc *GreetService `autowire:""`
}) {
	want := "Hello, Dubbo-Go!"

	// The registry hands the provider's address over asynchronously, so the
	// call is retried instead of raced.
	var resp string
	smoke.Retry(func() error {
		var err error
		resp, err = ts.Svc.Greet(ctx, want)
		return err
	}, 30*time.Second, "greet "+want)
	fmt.Println("Response from discovered provider:", resp)
	if resp != want {
		smoke.Fail("greet: got %q want %q", resp, want)
	}
}

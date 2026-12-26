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

// Command example is starter-dubbo's example: one process-level instance and
// one server. The instance's native config comes from conf/dubbogo.yaml; the
// starter registers no service, so the Server bean registers the example's.
//
// No registry is involved: the smoke client dials the address directly. The
// app self-asserts real calls (injected bean, business error, client
// timeout, triple metadata) and exits non-zero on failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/basic/idl/proto"
)

func init() {
	// A bean the Server bean injects at wiring time: the greeting word.
	gs.Provide(func() *GreetingWord { return &GreetingWord{Word: "Hello"} }).Name("greetingWord")

	// The service registration extension point: the Server bean named after
	// the entry spring.dubbo.server.alpha.
	gs.Provide(func(asm *StarterDubbo.Assembly, w *GreetingWord) StarterDubbo.Server {
		return &apiServer{asm: asm, w: w}
	}).Name("alpha")
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
	w   *GreetingWord
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	// dubbo-go keys an exported service by interface+group+version in one
	// process, so the group names the serving entry.
	if err := greet.RegisterGreetServiceHandler(instance.Native,
		&GreetProvider{word: s.w.Word, instance: name}, server.WithGroup(name)); err != nil {
		return nil, err
	}
	return instance, nil
}

// GreetingWord is the bean injected into the Server bean.
type GreetingWord struct {
	Word string
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct {
	// word is injected through the Server bean.
	word string
	// instance is the spring.dubbo.server entry name, so a reply names its server.
	instance string
}

// Greet echoes the request name back, prefixed with the injected word and the
// instance name. Three request names stand in for framework behaviors:
// "slow" outlives the client's per-call timeout, "refuse" answers with a
// business error, and a request carrying the x-from header has it echoed.
func (p *GreetProvider) Greet(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	switch req.Name {
	case "slow":
		time.Sleep(500 * time.Millisecond)
		return &greet.GreetResponse{Greeting: p.instance + ": too late"}, nil
	case "refuse":
		// A plain error is what the framework turns into a business error
		// (triple code 17) for the caller.
		return nil, errors.New("greeting refused by " + p.instance)
	}
	greeting := p.word + " from " + p.instance + ", " + req.Name + "!"
	// triple metadata: the client puts x-from on the outgoing context, the
	// handler reads it from the incoming one.
	if header, ok := triple_protocol.FromIncomingContext(ctx); ok {
		// Triple metadata keys are lowercase on the wire; http.Header.Get would
		// canonicalize the key and miss it.
		if v := header["x-from"]; len(v) > 0 {
			greeting += " (x-from=" + v[0] + ")"
		}
	}
	return &greet.GreetResponse{Greeting: greeting}, nil
}

func main() {
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest dials the served server directly (no registry) and asserts the
// injected-bean, business-error, timeout and metadata paths; fail exits
// non-zero. It is given the starter's client and instance beans and the
// address of the spring.dubbo.server.alpha entry.
func runTest(ctx context.Context, ts *struct {
	Client    *client.Client  `autowire:""`
	Instance  *dubbo.Instance `autowire:""`
	AlphaAddr string          `value:"${spring.dubbo.server.alpha.addr}"`
}) {
	alpha := service(ts.Client, ts.AlphaAddr)

	// The Server bean had the GreetingWord bean injected, and the reply
	// names the spring.dubbo.server entry.
	ar := call(alpha, ctx, &greet.GreetRequest{Name: "Go-Spring"})
	if want := "Hello from alpha, Go-Spring!"; ar.Greeting != want {
		smoke.Fail("alpha greeting: got %q want %q", ar.Greeting, want)
	}
	fmt.Println("alpha:", ar.Greeting)

	// Business error: a plain error from the handler reaches the caller as a
	// triple business error (code 17).
	_, err := alpha.Greet(ctx, &greet.GreetRequest{Name: "refuse"})
	if err == nil {
		smoke.Fail("refuse: got nil error, want a business error")
	}
	if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeBizError {
		smoke.Fail("refuse: got code %d, want %d (BizError): %v", code, triple_protocol.CodeBizError, err)
	}
	if !strings.Contains(err.Error(), "greeting refused by alpha") {
		smoke.Fail("refuse: message %q does not carry the handler's error", err)
	}
	fmt.Println("business error:", err)

	// Framework-native client timeout: the handler sleeps 500ms, the consumer
	// allows 100ms. WithClientRequestTimeout lands on the URL as the triple
	// timeout. (client.WithCallRequestTimeout does not survive: triple's
	// parseAttachments overwrites the invocation attachment with the URL
	// timeout.)
	slow := service(timeoutClient(ts.Instance, 100*time.Millisecond), ts.AlphaAddr)
	begin := time.Now()
	_, err = slow.Greet(ctx, &greet.GreetRequest{Name: "slow"})
	if err == nil {
		smoke.Fail("slow: got nil error, want a deadline error")
	}
	if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeDeadlineExceeded {
		smoke.Fail("slow: got code %d, want %d (DeadlineExceeded): %v", code, triple_protocol.CodeDeadlineExceeded, err)
	}
	fmt.Printf("100ms reference timeout fired after %s\n", time.Since(begin).Round(time.Millisecond))

	// Framework-native triple metadata: an outgoing header reaches the
	// handler, which echoes it into the response body.
	mctx := triple_protocol.AppendToOutgoingContext(ctx, "x-from", "client")
	mr := call(alpha, mctx, &greet.GreetRequest{Name: "meta"})
	if want := "Hello from alpha, meta! (x-from=client)"; mr.Greeting != want {
		smoke.Fail("metadata: got %q want %q", mr.Greeting, want)
	}
	fmt.Println("metadata:", mr.Greeting)

}

// timeoutClient derives a client from the instance with the consumer-level
// request timeout set.
func timeoutClient(ins *dubbo.Instance, timeout time.Duration) *client.Client {
	// A reference-level timeout loses to the consumer-level one when the
	// URL is built (dubbo-go writes consumer.request-timeout last), so the
	// timeout case needs a client-level override. The starter's client
	// cannot carry it; this derives a client from the same instance.
	cli, err := ins.NewClient(
		client.WithClientRequestTimeout(timeout),
		// One attempt, so the measured duration is the timeout itself.
		client.WithClientRetries(0),
	)
	if err != nil {
		smoke.Fail("create timeout client: %v", err)
	}
	return cli
}

// service creates a direct client for addr and the greet service on it, in
// the group the matching server exports.
func service(cli *client.Client, addr string) greet.GreetService {
	svc, err := greet.NewGreetService(cli, client.WithURL(addr), client.WithGroup("alpha"))
	if err != nil {
		smoke.Fail("create greet service for %s: %v", addr, err)
	}
	return svc
}

// call retries until the server answers, bounded to 5s.
func call(svc greet.GreetService, ctx context.Context, req *greet.GreetRequest) *greet.GreetResponse {
	var rsp *greet.GreetResponse
	smoke.Retry(func() error {
		var err error
		rsp, err = svc.Greet(ctx, req)
		return err
	}, 5*time.Second, "call "+req.Name)
	return rsp
}

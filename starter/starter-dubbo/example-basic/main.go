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

// Command example is starter-dubbo's example: one configured instance,
// assembled through the Driver bean its ${driver} key names. The starter
// registers no service, so the driver registers the example's.
//
// The served instance uses the ADD shape (embed DefaultDriver, register on
// Server.Dubbo()); runTest also builds the REPLACE shape (build the instance
// from Config.InstanceOptions, append a native option, register on it) to show
// both extension paths. The REPLACE server is not served: dubbo-go's service
// registry is process-global, so a second server in the same process collides
// (see temp/trpc-alignment/blockers-dubbo.md).
//
// No registry is involved: the smoke client dials the address directly. The
// app self-asserts real calls (injected bean, business error, client
// timeout, triple metadata) and exits non-zero on failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/protocol/triple/triple_protocol"
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/example-basic/idl/proto"
)

func init() {
	// A bean the drivers inject at wiring time: the greeting word.
	gs.Provide(func() *GreetingWord { return &GreetingWord{Word: "Hello"} }).Name("greetingWord")

	// The custom Driver bean coexists with the bundled DefaultDriver, so the
	// configured instance names the one it uses in its ${driver} key.
	gs.Provide(func(w *GreetingWord) StarterDubbo.Driver {
		return &alphaDriver{word: w.Word}
	}).Name("dubboAlphaDriver").Caller(1)
}

// GreetingWord is the bean injected into the drivers.
type GreetingWord struct {
	Word string
}

// alphaDriver is the ADD shape: the standard assembly, plus the service.
type alphaDriver struct {
	StarterDubbo.DefaultDriver
	word string
}

func (d alphaDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// dubbo-go keys an exported service by interface+group+version in one
	// process, so the two instances register the same interface in different
	// groups; the clients select the group the same way.
	if err := greet.RegisterGreetServiceHandler(svr.Dubbo(),
		&GreetProvider{word: d.word, instance: name}, server.WithGroup(name)); err != nil {
		return nil, err
	}
	return svr, nil
}

// betaDriver is the REPLACE shape: it builds the dubbo-go instance itself, so
// it can append native options the Config does not cover — here WithModule,
// whose value shows up as module=<value> in the exported triple URL.
type betaDriver struct {
	word string
}

func (d betaDriver) CreateServer(_ context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, dubbo.WithModule("beta-replace"))
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(svr,
		&GreetProvider{word: d.word, instance: name}, server.WithGroup(name)); err != nil {
		return nil, err
	}
	return StarterDubbo.NewServer(c, svr), nil
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct {
	// word is injected through the Driver bean.
	word string
	// instance is the spring.dubbo entry name, so a reply names its server.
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

// alphaAddr is the configured entry; betaAddr is the address of the REPLACE
// server built below, which is assembled but never served.
const (
	alphaAddr = "127.0.0.1:20000"
	betaAddr  = "127.0.0.1:20001"
)

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest dials the served instance directly (no registry) and asserts the
// injected-bean, business-error, timeout and metadata paths. It also builds
// the REPLACE-shape driver to prove that path assembles a server; fail exits
// non-zero.
func runTest() {
	ctx := context.Background()
	alpha := dial(alphaAddr, "alpha")

	// The ADD shape was assembled by the container: the Driver bean had the
	// GreetingWord bean injected, and the reply names the spring entry.
	ar := call(alpha, ctx, &greet.GreetRequest{Name: "Go-Spring"})
	if want := "Hello from alpha, Go-Spring!"; ar.Greeting != want {
		fail("alpha greeting: got %q want %q", ar.Greeting, want)
	}
	fmt.Println("alpha:", ar.Greeting)

	// The REPLACE shape: build the instance from Config.InstanceOptions plus a
	// native option, then register on the server it produced. It is not served
	// here — dubbo-go keeps one process-global service registry, so a second
	// server in the same process is not supported.
	beta, err := betaDriver{word: "Hello"}.CreateServer(ctx, "beta", StarterDubbo.Config{
		Addr: betaAddr,
		Name: "greeter-beta",
	})
	if err != nil {
		fail("REPLACE driver: %v", err)
	}
	if beta == nil || beta.Dubbo() == nil {
		fail("REPLACE driver: assembled no server")
	}
	fmt.Println("REPLACE driver assembled a server (not served)")

	// Business error: a plain error from the handler reaches the caller as a
	// triple business error (code 17).
	_, err = alpha.Greet(ctx, &greet.GreetRequest{Name: "refuse"})
	if err == nil {
		fail("refuse: got nil error, want a business error")
	}
	if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeBizError {
		fail("refuse: got code %d, want %d (BizError): %v", code, triple_protocol.CodeBizError, err)
	}
	if !strings.Contains(err.Error(), "greeting refused by alpha") {
		fail("refuse: message %q does not carry the handler's error", err)
	}
	fmt.Println("business error:", err)

	// Framework-native client timeout: the handler sleeps 500ms, the consumer
	// allows 100ms. WithClientRequestTimeout lands on the URL as the triple
	// timeout. (client.WithCallRequestTimeout does not survive: triple's
	// parseAttachments overwrites the invocation attachment with the URL
	// timeout.)
	slow := dialWithTimeout(alphaAddr, "alpha", 100*time.Millisecond)
	begin := time.Now()
	_, err = slow.Greet(ctx, &greet.GreetRequest{Name: "slow"})
	if err == nil {
		fail("slow: got nil error, want a deadline error")
	}
	if code := triple_protocol.CodeOf(err); code != triple_protocol.CodeDeadlineExceeded {
		fail("slow: got code %d, want %d (DeadlineExceeded): %v", code, triple_protocol.CodeDeadlineExceeded, err)
	}
	fmt.Printf("100ms reference timeout fired after %s\n", time.Since(begin).Round(time.Millisecond))

	// Framework-native triple metadata: an outgoing header reaches the
	// handler, which echoes it into the response body.
	mctx := triple_protocol.AppendToOutgoingContext(ctx, "x-from", "client")
	mr := call(alpha, mctx, &greet.GreetRequest{Name: "meta"})
	if want := "Hello from alpha, meta! (x-from=client)"; mr.Greeting != want {
		fail("metadata: got %q want %q", mr.Greeting, want)
	}
	fmt.Println("metadata:", mr.Greeting)

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// dial creates a direct client for addr and the greet service on it, in the
// group the matching server exports.
func dial(addr, group string) greet.GreetService {
	return dialWithTimeout(addr, group, 0)
}

// dialWithTimeout is dial with the consumer-level request timeout set; a zero
// timeout leaves dubbo-go's default.
func dialWithTimeout(addr, group string, timeout time.Duration) greet.GreetService {
	cliOpts := []client.ClientOption{client.WithClientURL(addr)}
	if timeout > 0 {
		cliOpts = append(cliOpts,
			client.WithClientRequestTimeout(timeout),
			// One attempt, so the measured duration is the timeout itself.
			client.WithClientRetries(0),
		)
	}
	cli, err := client.NewClient(cliOpts...)
	if err != nil {
		fail("create client for %s: %v", addr, err)
	}
	svc, err := greet.NewGreetService(cli, client.WithGroup(group))
	if err != nil {
		fail("create greet service for %s: %v", addr, err)
	}
	return svc
}

// call retries until the server answers, bounded to 5s, so the smoke test does
// not depend on a fixed startup sleep.
func call(svc greet.GreetService, ctx context.Context, req *greet.GreetRequest) *greet.GreetResponse {
	start := time.Now()
	for {
		rsp, err := svc.Greet(ctx, req)
		if err == nil {
			return rsp
		}
		if time.Since(start) > 5*time.Second {
			fail("call %q: %v", req.Name, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}

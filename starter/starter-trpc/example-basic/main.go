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

// Command example is starter-trpc's example. The tRPC side is configured the
// native way, in trpc_go.yaml — listening, filters, the client backend, the
// admin server, a plugin — and starter-trpc starts that file as trpc.NewServer
// does. The starter registers no service: the application hands it a
// StarterTRPC.RegisterFunc, which registers the service on the server the same
// way it would on what trpc.NewServer returns.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greet "go-spring.org/starter-trpc/example-basic/idl"
	_ "trpc.group/trpc-go/trpc-filter/recovery"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/client"
	"trpc.group/trpc-go/trpc-go/errs"
	trpcpb "trpc.group/trpc/trpc-protocol/pb/go/trpc"
)

func init() {
	gs.Provide(func() *Counter { return &Counter{} }).Name("greetCounter")
	gs.Provide(func(hits *Counter) StarterTRPC.RegisterFunc {
		return func(s *StarterTRPC.Server) error {
			svc := &GreetServiceImpl{hits: hits}
			// One process, two services: each has its own entry in the file
			// and both are registered from this one function.
			greet.RegisterGreetServiceService(s, svc)
			greet.RegisterEchoServiceService(s, &EchoServiceImpl{})

			// A custom admin command, as trpc-go documents it, on the admin server
			// the file opened.
			a, err := trpc.GetAdminService(s.Server)
			if err != nil {
				return err
			}

			a.HandleFunc("/cmds/greet/hits", func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]int64{"hits": hits.Load()})
			})
			// What the asynchronous work has finished, readable the same way.
			a.HandleFunc("/cmds/greet/async", func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]int64{"done": svc.asyncDone.Load()})
			})
			return nil
		}
	})
}

// Counter counts the greetings served. It is a bean so the handler and the
// admin command share the same one.
type Counter struct {
	n atomic.Int64
}

func (c *Counter) Load() int64 { return c.n.Load() }

// GreetServiceImpl implements the GreetService defined in greet.proto.
type GreetServiceImpl struct {
	hits *Counter
	// asyncDone counts the background tasks that finished.
	asyncDone atomic.Int64
}

// Greet returns a greeting for the request name. Five names stand in for
// behaviors the framework switches on: "panic" is caught by the recovery
// filter, "slow" outlives the client timeout, "refuse" answers with a
// business error code, "async" finishes its real work after replying, and
// the rest are greeted.
func (s *GreetServiceImpl) Greet(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	switch req.Name {
	case "panic":
		panic("boom")
	case "slow":
		time.Sleep(time.Second)
		return &greet.GreetResponse{Greeting: "too late"}, nil
	case "refuse":
		// errs.New is how a business failure reaches the framework, which
		// reports it; a plain error would not be counted.
		return nil, errs.New(12001, "greeting refused")
	case "async":
		// trpc.Go hands the work to a goroutine with a cloned context: the
		// request's own context is cancelled once this handler returns, and
		// must not be used after that. The timeout bounds the goroutine's
		// life, and a panic in it is recovered and reported.
		_ = trpc.Go(ctx, 5*time.Second, func(ctx context.Context) {
			time.Sleep(200 * time.Millisecond)
			s.asyncDone.Add(1)
		})
		return &greet.GreetResponse{Greeting: "working on it"}, nil
	}
	s.hits.n.Add(1)
	// Metadata set here travels back to the caller in the response head.
	if from := trpc.GetMetaData(ctx, "x-from"); len(from) > 0 {
		trpc.SetMetaData(ctx, "x-echo", append(from, "+server"...))
	}
	// The client-side unary filter put this on the request; echo it back so
	// the self-test can prove the filter ran. On the server, request metadata
	// is what trpc.GetMetaData reads.
	if v := trpc.GetMetaData(ctx, "x-client-filter"); len(v) > 0 {
		trpc.SetMetaData(ctx, "x-echo-filter", v)
	}
	return &greet.GreetResponse{Greeting: greetingWord(ctx) + ", " + req.Name + "!"}, nil
}

// EchoServiceImpl implements EchoService, the process's second service.
type EchoServiceImpl struct{}

// Echo returns the request text unchanged, so a large payload proves the
// client's compression setting round-trips.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *greet.EchoRequest) (*greet.EchoResponse, error) {
	return &greet.EchoResponse{Text: req.Text}, nil
}

// adminAddr is the admin server trpc_go.yaml opens; greetWord is the word its
// greeting plugin configures.
const (
	adminAddr = "http://127.0.0.1:11014"
	greetWord = "Welcome"
)

func main() {
	gs.RunSmoke(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest exercises the server through what trpc_go.yaml configured. The
// proxies carry no option: address, timeout and filters come from the file.
func runTest() {
	ctx := trpc.BackgroundContext()
	proxy := greet.NewGreetServiceClientProxy()

	// The server serves once the container is ready; the file's 200ms client
	// timeout bounds each attempt.
	var rsp *greet.GreetResponse
	var err error
	for start := time.Now(); ; {
		rsp, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
		if err == nil {
			break
		}
		if time.Since(start) > 5*time.Second {
			fail("call Greet: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Println("greeting from server:", rsp.Greeting)
	if want := greetWord + ", Go-Spring!"; rsp.Greeting != want {
		fail("unexpected greeting: got %q want %q (the plugin's word from trpc_go.yaml)", rsp.Greeting, want)
	}

	// recovery: a panicking handler answers an error code, and the server
	// keeps serving.
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "panic"})
	if errs.Code(err) != errs.RetServerSystemErr {
		fail("panic: got %v, want code %d from the recovery filter", err, errs.RetServerSystemErr)
	}
	if rsp, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "again"}); err != nil {
		fail("call after panic: %v", err)
	}
	fmt.Println("server still serving after a recovered panic:", rsp.Greeting)

	// client timeout: the file gives this backend 200ms.
	start := time.Now()
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "slow"})
	if errs.Code(err) != errs.RetClientTimeout {
		fail("slow: got %v, want code %d from the client timeout", err, errs.RetClientTimeout)
	}
	fmt.Printf("slow call timed out by the file after %s\n", time.Since(start).Round(time.Millisecond))

	// A per-call option overrides the file: 50ms replaces the 200ms above.
	start = time.Now()
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "slow"}, client.WithTimeout(50*time.Millisecond))
	if errs.Code(err) != errs.RetClientTimeout {
		fail("slow with an option: got %v, want code %d", err, errs.RetClientTimeout)
	}
	if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
		fail("slow with a 50ms option took %s; the file's 200ms was not overridden", elapsed)
	}
	fmt.Printf("per-call option overrode the file, timed out after %s\n", time.Since(start).Round(time.Millisecond))

	// The second service has its own backend entry with gzip on the wire; a
	// 4KB payload round-trips through it.
	echo := greet.NewEchoServiceClientProxy()
	text := strings.Repeat("compressible ", 512)
	er, err := echo.Echo(ctx, &greet.EchoRequest{Text: text})
	if err != nil {
		fail("echo over the compressed backend: %v", err)
	}
	if er.Text != text {
		fail("echo: got %d bytes, want %d", len(er.Text), len(text))
	}
	fmt.Printf("second service echoed %d bytes over gzip\n", len(text))

	// metadata: what the client sends reaches the handler, and what the
	// handler sets comes back in the response head. The client-side filter
	// added its own metadata on the way out.
	head := &trpcpb.ResponseProtocol{}
	if _, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "meta"},
		client.WithMetaData("x-from", []byte("client")), client.WithRspHead(head)); err != nil {
		fail("call with metadata: %v", err)
	}
	if got := string(head.TransInfo["x-echo"]); got != "client+server" {
		fail("metadata echo: got %q want %q", got, "client+server")
	}
	if got := string(head.TransInfo["x-echo-filter"]); got != "1" {
		fail("client filter echo: got %q want %q", got, "1")
	}
	fmt.Println("metadata echoed by the handler:", string(head.TransInfo["x-echo"]),
		"client filter:", string(head.TransInfo["x-echo-filter"]))

	// business error code: errs.New puts the code on the error.
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "refuse"})
	if errs.Code(err) != 12001 {
		fail("refuse: got %v, want business code 12001", err)
	}
	fmt.Println("business error code:", errs.Code(err))

	// asynchronous work: the reply comes back at once, the work finishes later.
	begin := time.Now()
	if rsp, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "async"}); err != nil || time.Since(begin) > 100*time.Millisecond {
		fail("async: replied in %s with %v, want at once", time.Since(begin), err)
	}
	for start := time.Now(); ; {
		_, body := get(adminAddr + "/cmds/greet/async")
		if strings.TrimSpace(body) == `{"done":1}` {
			break
		}
		if time.Since(start) > 3*time.Second {
			fail("async: the background task never finished")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("async work finished after the reply")

	// admin server: health, the command list, and the example's own command.
	if code, _ := get(adminAddr + "/is_healthy/"); code != http.StatusOK {
		fail("is_healthy: status %d", code)
	}
	if _, cmds := get(adminAddr + "/cmds"); !strings.Contains(cmds, "/cmds/greet/hits") {
		fail("cmds: %s does not list /cmds/greet/hits", cmds)
	}
	_, hits := get(adminAddr + "/cmds/greet/hits")
	if strings.TrimSpace(hits) != `{"hits":3}` {
		fail("hits: got %s, want 3 greeted calls", hits)
	}
	fmt.Println("admin:", strings.TrimSpace(hits))
}

// get does GET on url and returns the status code and the body.
func get(url string) (int, string) {
	resp, err := http.Get(url) //nolint:gosec // the example dials its own admin server
	if err != nil {
		fail("GET %s: %v", url, err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		fail("GET %s: %v", url, err)
	}
	return resp.StatusCode, string(body)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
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

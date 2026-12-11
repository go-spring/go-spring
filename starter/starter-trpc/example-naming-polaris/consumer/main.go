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

// Command consumer exercises Polaris as a naming service, which is more
// than a registry: it balances by weight and opens a circuit breaker on an
// instance that keeps failing. Its trpc_go.yaml names a polarismesh target
// and tunes the circuit breaker to act within seconds.
//
// It serves nothing, so it contributes a SetupFunc: the starter loads the
// framework file and calls it. SCENARIO picks what the self-test checks:
//
//	weights    instance b carries weight 9 and a weight 1: most calls go to b
//	failover   b has been killed without deregistering: the calls fail for a
//	           moment, then the circuit breaker opens for b and all succeed
//	recover    b is back: once the breaker lets a probe through, both answer
//
// Failure exits non-zero.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/example-naming-polaris/idl"
	trpc "trpc.group/trpc-go/trpc-go"
	_ "trpc.group/trpc-go/trpc-naming-polarismesh"
)

// ready is closed once the framework file is loaded.
var ready = make(chan struct{})

func init() {
	gs.Provide(func() StarterTRPC.SetupFunc {
		return func() error {
			close(ready)
			return nil
		}
	})
}

func main() {
	gs.RunSmoke(func() {
		<-ready
		ctx := trpc.BackgroundContext()
		proxy := greetpb.NewGreeterClientProxy()
		switch os.Getenv("SCENARIO") {
		case "weights":
			weights(ctx, proxy)
		case "failover":
			failover(ctx, proxy)
		case "recover":
			recover(ctx, proxy)
		default:
			fail("unknown SCENARIO %q", os.Getenv("SCENARIO"))
		}
	}, "Follow the README commands in another terminal.")
}

// weights calls a hundred times and checks the split: with weights 1 and 9,
// weighted random gives b about 90 of them. The first calls wait for the
// consumer's own discovery to fill, which takes a moment after it starts.
func weights(ctx context.Context, proxy greetpb.GreeterClientProxy) {
	for start := time.Now(); ; {
		if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "warmup"}); err == nil {
			break
		} else if time.Since(start) > 30*time.Second {
			fail("first call: %v (is the service registered?)", err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	seen := map[string]int{}
	for i := 0; i < 100; i++ {
		rsp, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "consumer"})
		if err != nil {
			fail("call %d: %v", i, err)
		}
		seen[rsp.Instance]++
	}
	fmt.Println("100 calls by instance:", counts(seen))
	if seen["a"] < 2 || seen["b"] < 70 {
		fail("weights: got %s, want about 10 to a and 90 to b", counts(seen))
	}
}

// failover keeps calling through the failures a dead instance causes, until
// twenty calls in a row succeed: the circuit breaker has opened for it.
func failover(ctx context.Context, proxy greetpb.GreeterClientProxy) {
	var ok, failed, streak int
	for start := time.Now(); streak < 20; {
		if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "consumer"}); err != nil {
			failed, streak = failed+1, 0
		} else {
			ok, streak = ok+1, streak+1
		}
		if time.Since(start) > 60*time.Second {
			fail("failover: %d ok and %d failed calls, the circuit breaker never settled", ok, failed)
		}
	}
	fmt.Printf("circuit breaker: %d calls failed before it opened for the dead instance, then 20 in a row succeeded\n", failed)
}

// recover calls until both instances answer again: the breaker lets a probe
// through to b after its sleep window, and closes when the probe succeeds.
func recover(ctx context.Context, proxy greetpb.GreeterClientProxy) {
	seen := map[string]int{}
	for start := time.Now(); ; {
		if rsp, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "consumer"}); err == nil {
			seen[rsp.Instance]++
		}
		if seen["a"] > 0 && seen["b"] > 0 {
			fmt.Println("both instances answer again:", counts(seen))
			return
		}
		if time.Since(start) > 60*time.Second {
			fail("recover: only %s answered, b never came back", counts(seen))
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func counts(m map[string]int) string {
	return fmt.Sprintf("a=%d b=%d", m["a"], m["b"])
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory
// where this source file was built, so the configuration files are found
// next to it. A binary built elsewhere keeps its working directory.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(filename))
	}
}

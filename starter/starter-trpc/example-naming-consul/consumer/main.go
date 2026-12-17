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
// Command consumer calls the Greeter service by name. Its trpc_go.yaml names
// a Consul target instead of an address: the naming plugin looks the service
// up in Consul, and the round-robin load balancer spreads the calls over the
// instances registered there.
//
// It serves nothing, so it contributes a SetupFunc rather than naming a driver:
// the starter loads the framework file — the naming plugin, the client
// backend — and calls it. The SetupFunc only signals that the framework is
// ready; the self-test, which must not run before that, waits for it.
//
// EXPECT_INSTANCES lists the instances that must answer: "a,b" while all are
// up, "a" once one has been stopped and deregistered. Failure exits non-zero;
// success then lets gs.RunSmoke stop the process the way it expects, by signal.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/example-naming-consul/idl"
	trpc "trpc.group/trpc-go/trpc-go"
	_ "trpc.group/trpc-go/trpc-naming-consul"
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
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest keeps calling until exactly the expected instances have answered:
// a just-started instance needs a moment to register and pass its health
// check, and a stopped one a moment to leave the registry.
func runTest() {
	want := strings.Split(strings.TrimPrefix(os.Getenv("EXPECT_INSTANCES"), ","), ",")
	ctx := trpc.BackgroundContext()
	proxy := greetpb.NewGreeterClientProxy()

	seen := map[string]int{}
	for start := time.Now(); ; {
		rsp, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "consumer"})
		if err == nil {
			seen[rsp.Instance]++
		}
		if matches(seen, want) {
			break
		}
		if time.Since(start) > 30*time.Second {
			fmt.Println("instances that answered:", counts(seen))
			fail("want exactly %v to answer, got %v (last error: %v)", want, keys(seen), err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	fmt.Println("instances that answered:", counts(seen))
}

// matches reports whether exactly the wanted instances answered at least once.
func matches(seen map[string]int, want []string) bool {
	if len(seen) != len(want) {
		return false
	}
	for _, w := range want {
		if seen[w] == 0 {
			return false
		}
	}
	return true
}

func keys(m map[string]int) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func counts(m map[string]int) string {
	var parts []string
	for _, k := range keys(m) {
		parts = append(parts, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(parts, " ")
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory
// where this source file was built, so the configuration files are found
// next to it. A binary built elsewhere keeps its working directory: the
// smoke test runs it from the directory it wants.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(filename))
	}
}

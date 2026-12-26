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
// It serves nothing, so it provides no Server bean: the starter loads the
// framework file — the naming plugin, the client backends — the way it does
// for a server, and the proxy below finds them.
//
// // EXPECT_INSTANCES lists the instances that must answer: "a,b" while all are
// up, "a" once one has been stopped and deregistered. Failure exits non-zero;
// success then lets smoke.Run stop the process the way it expects, by signal.
package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"go-spring.org/cloud/smoke"
	_ "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/examples/naming-consul/idl"
	_ "trpc.group/trpc-go/trpc-naming-consul"
)

func main() {
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest keeps calling until exactly the expected instances have answered:
// a just-started instance needs a moment to register and pass its health
// check, and a stopped one a moment to leave the registry.
func runTest(ctx context.Context) {
	want := strings.Split(strings.TrimPrefix(os.Getenv("EXPECT_INSTANCES"), ","), ",")

	proxy := greetpb.NewGreeterClientProxy()

	seen := map[string]int{}
	var lastErr error
	smoke.Retry(func() error {
		rsp, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "consumer"})
		if err == nil {
			seen[rsp.Instance]++
			lastErr = nil
		} else {
			lastErr = err
		}
		if matches(seen, want) {
			return nil
		}
		return fmt.Errorf("want exactly %v to answer, got %v (last error: %v)", want, keys(seen), lastErr)
	}, 30*time.Second, "instances to answer")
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

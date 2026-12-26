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

	"go-spring.org/cloud/smoke"
)

// The provider is a long-lived process: gs.Run() starts the Kitex server
// registered in server.go, which publishes itself into etcd, then blocks until
// it receives SIGTERM/SIGINT. Unlike the old single-process example, there is
// no inline client here — discovery and the RPC call live in the consumer.
func main() {
	// Nothing to assert here, the consumer calls this provider. Block until
	// the application stops, so that Main keeps it running.
	smoke.Run(func(ctx context.Context) { <-ctx.Done() }, "Follow the README commands in another terminal.")
}

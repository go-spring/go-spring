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

// driver.go is the "construction seam" concept of this starter: the discovery
// dial seam that client construction (newClient in starter.go) owns. Unlike
// unlike the redis starter there is no Driver abstraction here — the seam is the
// discovery dial: newPickChain builds a resolver-backed endpoint picker and
// starter.go feeds its picks into the per-connection dial.

package StarterMongoDB

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
)

// newPickChain is the entry's discovery arm: the by-name resolver over the
// backend its ${discovery} label cites, wrapped in the governed load-balancing
// chain the dial reads on every new connection. The caller constructs it only
// when in-process discovery applies ([go-spring.org/cloud/governance/dataplane/outbound.Runtime.UsesDiscovery]); it
// fails loudly when the entry routes by service-name but cites no backend bean.
// See [outbound.Runtime.DiscoveryChain] for the registration it performs.
func newPickChain(ctx context.Context, c Config, runtime *outbound.Runtime) (*loadbalance.Chain, error) {
	resolver, err := runtime.DiscoveryResolver(ctx, "mongodb", c.Discovery, c.ServiceName, c.Scheme)
	if err != nil {
		return nil, err
	}
	return runtime.LoadBalance.Chain(ctx, resolver, serviceLabel(c))
}

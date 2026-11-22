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

package loadbalance

import (
	"context"

	"go-spring.org/cloud/discovery"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/stdlib/errutil"
)

// NewStaticPool builds the pool a fixed-address client selects from: addrs is
// the WHOLE candidate set, fixed for the pool's life. It is the static
// counterpart of [Manager.Chain]: the same [Pool] machinery, the same [Picker]
// surface, so a client's dial path is built the same way whether its addresses
// come from a registry or from its own configuration.
//
// The strategy is the global base one (round-robin) — a fixed set has no
// selection document to name another, and a caller who genuinely needs a
// different strategy over a fixed set composes [NewPool] directly.
//
// The difference from a governed chain is exactly what the source's fixity
// implies, and it is decided HERE, at construction — never on the request path:
//
//   - No suspension. Ejection presupposes a recovery channel — another instance
//     to fail over to, or the naming service handing back a healthy one — and a
//     fixed set has neither, so suspending would only self-inflict an outage.
//     The tracker is therefore built with both failure arms disabled: outcomes
//     are still settled per round (the balancer's own accounting, the failover
//     exclusion), but no threshold can ever trip.
//   - No selection document. A standalone pool carries [Selection]{} — no
//     pushed rule can narrow or move a set the configuration owns, which also
//     keeps a broad governance rule from reaching an address it was never
//     meant for. The metadata match and drain stages read the empty selection
//     and the fixed endpoints, and both are no-ops.
//
// service is the label the tracker's logs carry; it names the client, not a
// registry service. An empty addrs is a construction error: a pool with nothing
// to pick from cannot serve.
func NewStaticPool(service string, addrs ...string) (*Pool, error) {
	if len(addrs) == 0 {
		return nil, errutil.Explain(nil, "loadbalance: static pool for %q has no endpoints", service)
	}
	// Both failure arms negative: the tracker's words for "this arm never
	// suspends" (see [TrackerConfig]). MinHealthyPercent stays 0 — disabled —
	// for the same reason: there is no healthier set to panic back to.
	tracker, err := NewTracker(service, TrackerConfig{
		DialThreshold:    -1,
		RequestThreshold: -1,
	}, emptyObserver{})
	if err != nil {
		return nil, err
	}
	fixed := make([]discovery.Endpoint, len(addrs))
	for i, a := range addrs {
		fixed[i] = discovery.Endpoint{Addr: a}
	}
	return NewPool(func(context.Context) ([]discovery.Endpoint, error) {
		return fixed, nil
	}, balancer.NewRoundRobin(), tracker, Selection{}), nil
}

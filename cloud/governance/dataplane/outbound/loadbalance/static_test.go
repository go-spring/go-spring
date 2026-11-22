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
	"errors"
	"testing"

	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewStaticPoolRejectsEmptySet pins the construction boundary: a pool with
// nothing to pick from cannot serve, so it is refused at construction.
func TestNewStaticPoolRejectsEmptySet(t *testing.T) {
	_, err := NewStaticPool("svc")
	assert.Error(t, err).NotNil()
}

// TestStaticPoolNeverSuspends pins the pool's defining property: however many
// dial failures an endpoint settles, it stays in rotation — a fixed set has no
// recovery channel, so ejection would only self-inflict an outage.
func TestStaticPoolNeverSuspends(t *testing.T) {
	p, err := NewStaticPool("svc", "10.0.0.1:6379", "10.0.0.2:6379")
	assert.Error(t, err).Nil()

	ctx := context.Background()
	for range 20 {
		peer, perr := p.Pick(ctx, balancer.PickInfo{}, nil)
		assert.Error(t, perr).Nil()
		peer.Complete(ctx, chain.ConnectError(errors.New("refused")))
	}
	// Both endpoints are still servable — no suspension, no panic floor, the
	// whole fixed set every time.
	live := p.tracker.Available(ctx, eps("10.0.0.1:6379", "10.0.0.2:6379"))
	assert.Slice(t, addrs(live)).Length(2)
}

// TestStaticPoolKeepsSoleEndpoint pins the failover shape on a fixed set: with
// every candidate excluded, a one-endpoint set still serves it (retrying the
// only address beats failing the call).
func TestStaticPoolKeepsSoleEndpoint(t *testing.T) {
	p, err := NewStaticPool("svc", "10.0.0.1:6379")
	assert.Error(t, err).Nil()

	peer, perr := p.Pick(context.Background(), balancer.PickInfo{}, []string{"10.0.0.1:6379"})
	assert.Error(t, perr).Nil()
	assert.That(t, peer.Addr).Equal("10.0.0.1:6379")
}

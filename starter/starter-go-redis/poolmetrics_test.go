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

package StarterGoRedis

import (
	"testing"

	"github.com/redis/go-redis/v9"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/stdlib/testing/assert"
)

// statsStub exposes an adjustable PoolStats over the UniversalClient seam.
type statsStub struct {
	redis.UniversalClient
	s redis.PoolStats
}

func (t *statsStub) PoolStats() *redis.PoolStats {
	s := t.s
	return &s
}

// TestTerminalStatsMapsCounters proves the snapshot mapping: go-redis's live
// accounting becomes the family's PoolStats — held = total minus idle,
// parked = idle, and the acquire outcomes read straight off the driver's
// counters (misses→dialed, timeouts→exhausted, no dial-failure word). The
// OTel exporter samples this snapshot; nothing samples or diffs in between.
func TestTerminalStatsMapsCounters(t *testing.T) {
	term := &terminal{raw: &statsStub{s: redis.PoolStats{
		Hits: 10, Misses: 3, Timeouts: 2, TotalConns: 7, IdleConns: 2,
	}}, maxActive: 16, maxIdle: 8}

	got := term.Stats()
	assert.That(t, got == connpool.PoolStats{
		Active:    5,
		Idle:      2,
		Endpoints: 1,
		MaxActive: 16,
		MaxIdle:   8,
		Hit:       10,
		Dialed:    3,
		Exhausted: 2,
	}).True()
}

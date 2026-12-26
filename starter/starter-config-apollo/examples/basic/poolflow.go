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

// poolflow.go drives the pool through the same scenario in every config-center
// example; only the publish function differs per backend. It is kept byte-identical
// across those examples (pool_test.go in the sibling examples checks that), so a reader who has seen one
// has seen them all:
//
//  1. publish an initial config and wait for the pool to pick it up
//  2. let a connection exceed pool.max-conn-age and watch it be closed, not reused
//  3. publish a new config and wait for the pool to pick it up
//  4. watch the connection dialed under the old config be closed, and the new
//     connection carry the new config
//  5. watch a connection under the current config be reused

import (
	"fmt"
	"time"

	"go-spring.org/cloud/smoke"
)

// poolProperties renders a PoolConfig as the properties document every backend
// stores under its imported key.
func poolProperties(c PoolConfig) string {
	return fmt.Sprintf("pool.max-idle=%d\npool.max-conn-age=%s\n", c.MaxIdle, c.MaxConnAge)
}

// runPoolTest runs the scenario described above. publish writes a PoolConfig to
// the backend the pool imports its config from, and returns once it is visible
// to the provider's watcher.
func runPoolTest(p *Pool, publish func(PoolConfig) error) {
	// publishAndWait writes cfg and polls the bound gs.Dync field until the
	// provider has pulled the change in and the framework has committed it.
	// A backend that has just been started may refuse the first publish, so
	// it is retried until it succeeds.
	publishAndWait := func(cfg PoolConfig) {
		smoke.Retry(func() error { return publish(cfg) }, 20*time.Second, "publish config")
		smoke.Until(func() bool { return p.Cfg.Value() == cfg }, 20*time.Second,
			fmt.Sprintf("config refresh to %+v", cfg))
		fmt.Printf("config observed: %+v\n", cfg)
	}

	// 1. Initial config. max-conn-age is short so step 2 needs no long sleep.
	publishAndWait(PoolConfig{MaxIdle: 4, MaxConnAge: 2 * time.Second})

	// 2. Connection expiry: a connection is stamped with the config at dial
	// time, and one older than pool.max-conn-age is closed on the next Get
	// instead of being handed out.
	c1 := p.Get()
	fmt.Printf("dialed conn #%d with %+v\n", c1.ID, c1.Cfg)
	p.Put(c1)
	time.Sleep(2500 * time.Millisecond)
	c2 := p.Get()
	if c2 == c1 || !c1.closed {
		smoke.Fail("expired conn #%d should be closed and replaced, got #%d (old closed=%v)", c1.ID, c2.ID, c1.closed)
	}
	fmt.Printf("conn #%d expired after %s, dialed conn #%d\n", c1.ID, 2500*time.Millisecond, c2.ID)
	p.Put(c2)

	// 3. Config hot-reload.
	publishAndWait(PoolConfig{MaxIdle: 2, MaxConnAge: time.Hour})

	// 4. The refreshed config applies without any pool-side refresh logic:
	// the connection dialed under the old config is stale by snapshot, so
	// Get closes it and dials a new one that carries the new config.
	c3 := p.Get()
	if c3 == c2 || !c2.closed {
		smoke.Fail("stale conn #%d should be closed and replaced, got #%d (old closed=%v)", c2.ID, c3.ID, c2.closed)
	}
	if c3.Cfg != p.Cfg.Value() {
		smoke.Fail("conn #%d should carry config %+v, got %+v", c3.ID, p.Cfg.Value(), c3.Cfg)
	}
	fmt.Printf("conn #%d stale by config, dialed conn #%d with %+v\n", c2.ID, c3.ID, c3.Cfg)

	// 5. A connection under the current config is reused, not re-dialed.
	p.Put(c3)
	c4 := p.Get()
	if c4 != c3 {
		smoke.Fail("conn #%d should be reused, got #%d", c3.ID, c4.ID)
	}
	fmt.Printf("conn #%d reused\n", c3.ID)
	p.Put(c4)
	fmt.Println("pool self-test passed")
}

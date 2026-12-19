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

// driver.go defines the pool-creation seam (Driver + DefaultDriver) and the
// ants [gopool.Terminal].

package StarterAnts

import (
	"context"
	"errors"
	"fmt"

	"github.com/panjf2000/ants/v2"
	"go-spring.org/cloud/gopool"
	"go-spring.org/log"
)

// terminal is the starter's [gopool.Terminal]: one *ants.Pool. It only
// enqueues and translates; what a task means is decided above it.
type terminal struct {
	pool *ants.Pool
}

var _ gopool.Terminal = (*terminal)(nil)

// Submit enqueues the prepared task and translates ants' native rejection
// onto the family's sentinels, so callers never depend on the ants package.
func (t *terminal) Submit(task func()) error {
	err := t.pool.Submit(task)
	switch {
	case errors.Is(err, ants.ErrPoolOverload):
		return gopool.ErrPoolOverload
	case errors.Is(err, ants.ErrPoolClosed):
		return gopool.ErrPoolClosed
	}
	return err
}

// Stats returns one point-in-time snapshot of the pool's state.
func (t *terminal) Stats() gopool.Stats {
	return gopool.Stats{
		Cap:     t.pool.Cap(),
		Running: t.pool.Running(),
		Free:    t.pool.Free(),
		Waiting: t.pool.Waiting(),
	}
}

// Release closes the pool and releases all workers.
func (t *terminal) Release() { t.pool.Release() }

// antsLogger bridges ants' internal log output into go-spring.org/log so
// library messages stay in the application's structured log stream rather than
// falling back to stdlib log.
type antsLogger struct{}

func (antsLogger) Printf(format string, args ...any) {
	log.Warn(context.Background(), log.TagAppDef, fmt.Sprintf(format, args...))
}

// Driver defines how to create a Pool from configuration. It is a CONTAINER
// BEAN: the starter registers the bundled [DefaultDriver] unconditionally, and a
// company or umbrella starter may provide its own Driver bean (its constructor
// returns StarterAnts.Driver) — the entry's ${driver} key decides which one a
// pool is built through. A custom driver is a bean, so it may inject the
// configuration/beans it needs — e.g. company config bound from a properties
// file at wiring time.
//
// A Driver always returns the family's *gopool.Pool: task semantics and
// metrics are the family's and cannot be skipped, so a custom Driver decides
// the backend (it may build on [DefaultDriver]) and nothing else.
//
// A pool entry selects its Driver via its ${driver} key
// (spring.ants.<name>.driver = <bean-name>): the key may stay empty only while
// the bundled [DefaultDriver] is the sole Driver bean — once the application
// contributes its own, leaving it empty is an ambiguity error that names the
// candidates — and naming a missing bean fails startup. Per-instance differences
// are otherwise expressed through [Config].
//
// The name handed to CreatePool is OPAQUE to the driver: use it for logs,
// errors and labels, and pass it down to what it builds — but never branch on
// it. Per-instance differences belong in [Config]; picking another
// implementation belongs to the entry's ${driver} key.
type Driver interface {
	CreatePool(ctx context.Context, name string, config Config, obs gopool.Observer) (*gopool.Pool, error)
}

// DefaultDriver is the bundled default implementation of the Driver interface.
// It creates a standard *ants.Pool behind a [terminal], inside the family's
// [gopool.Pool].
type DefaultDriver struct{}

// CreatePool creates a new ants pool based on the provided configuration.
// Panic recovery is not configured here: [gopool.Pool.Submit] wraps every
// task in goutil.Task, whose deferred recover reports into the shared goutil
// panic chain before the panic can reach ants.
func (DefaultDriver) CreatePool(ctx context.Context, name string, config Config, obs gopool.Observer) (*gopool.Pool, error) {
	pool, err := ants.NewPool(config.Size,
		ants.WithExpiryDuration(config.ExpiryDuration),
		ants.WithPreAlloc(config.PreAlloc),
		ants.WithMaxBlockingTasks(config.MaxBlockingTasks),
		ants.WithNonblocking(config.Nonblocking),
		ants.WithDisablePurge(config.DisablePurge),
		ants.WithLogger(antsLogger{}),
	)
	if err != nil {
		return nil, err
	}
	return gopool.NewPool(name, &terminal{pool: pool}, obs)
}

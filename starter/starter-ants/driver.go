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
// concrete *ants.Pool adapter.

package StarterAnts

import (
	"context"
	"fmt"
	"time"

	"github.com/panjf2000/ants/v2"
	"go-spring.org/log"
	"go-spring.org/stdlib/goutil"
)

// Ensure antsPool implements Pool and releaseTimeoutPool.
var (
	_ Pool               = (*antsPool)(nil)
	_ releaseTimeoutPool = (*antsPool)(nil)
)

// antsPool wraps *ants.Pool to implement Pool.
type antsPool struct {
	pool *ants.Pool
}

func (p *antsPool) Submit(task func()) error             { return p.pool.Submit(task) }
func (p *antsPool) Running() int                         { return p.pool.Running() }
func (p *antsPool) Free() int                            { return p.pool.Free() }
func (p *antsPool) Cap() int                             { return p.pool.Cap() }
func (p *antsPool) Waiting() int                         { return p.pool.Waiting() }
func (p *antsPool) Release()                             { p.pool.Release() }
func (p *antsPool) ReleaseTimeout(d time.Duration) error { return p.pool.ReleaseTimeout(d) }

// antsLogger bridges ants' internal log output into go-spring.org/log so
// library messages stay in the application's structured log stream rather than
// falling back to stdlib log.
type antsLogger struct{}

func (antsLogger) Printf(format string, args ...any) {
	log.Warn(context.Background(), log.TagAppDef, fmt.Sprintf(format, args...))
}

// Driver defines how to create a Pool from configuration. It is an OPTIONAL
// CONTAINER BEAN: a company or umbrella starter may provide its own Driver bean
// (its constructor returns StarterAnts.Driver); when none is present,
// starter-ants falls back to the bundled [DefaultDriver] inside pool assembly.
// A custom driver is a bean, so it may inject the configuration/beans it needs
// — e.g. company config bound from a properties file at wiring time.
//
// When several Driver beans coexist in the container, a pool entry selects
// one by name via its ${driver} key (spring.ants.<name>.driver = <bean-name>;
// "?" = the single Driver bean by type; naming a missing bean fails startup),
// and per-instance differences are otherwise expressed through [Config].
type Driver interface {
	CreatePool(c Config) (Pool, error)
}

// DefaultDriver is the bundled default implementation of the Driver interface.
// It creates a standard *ants.Pool wrapped in an antsPool. Observer chaining
// and metrics observation are applied on top by pool assembly (createPool), not
// by the driver.
type DefaultDriver struct{}

// CreatePool creates a new ants pool based on the provided configuration.
// A panicking task is bridged straight into the shared goutil panic chain
// (the structured-log bridge go-spring.org/log installs), so pool panics
// land in the same report stream as goroutine, handler and job panics. ants
// hands over only the panic value, so ReportPanic is called from the
// deferred recover in the worker — the panicking frames are still on the
// stack. A process needing custom panic handling contributes its own Driver
// bean with its own ants.WithPanicHandler.
func (DefaultDriver) CreatePool(c Config) (Pool, error) {
	pool, err := ants.NewPool(c.Size,
		ants.WithExpiryDuration(c.ExpiryDuration),
		ants.WithPreAlloc(c.PreAlloc),
		ants.WithMaxBlockingTasks(c.MaxBlockingTasks),
		ants.WithNonblocking(c.Nonblocking),
		ants.WithDisablePurge(c.DisablePurge),
		ants.WithLogger(antsLogger{}),
		ants.WithPanicHandler(func(p any) {
			goutil.ReportPanic(context.Background(), p)
		}),
	)
	if err != nil {
		return nil, err
	}
	return &antsPool{
		pool: pool,
	}, nil
}

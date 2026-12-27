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

// Package service consumes the configured locker exactly as production code
// would: it injects lock.Locker by the instance name from configuration,
// declares a container-managed leader election over it, and runs one pass of
// the lock demo — a guarded critical section and a contended TryAcquire that
// correctly skips.
package service

import (
	"context"
	"time"

	"go-spring.org/cloud/lock"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Demo injects the "demo" lock instance declared in conf/app.properties
// (spring.lock.demo.backend=memory; the bean name is the entry name). The bean
// is the observe-wrapped MemoryLocker; from here it is just a Locker.
type Demo struct {
	Locker lock.Locker `autowire:"demo"`
}

// Run executes the demo steps once, in order; gs calls it during startup as a
// Runner.
func (d *Demo) Run(ctx context.Context) error {
	if err := d.criticalSection(ctx); err != nil {
		return err
	}
	return d.contendedSkip(ctx)
}

func init() {
	// The demo bean runs its single pass during startup as a Runner.
	gs.Provide(func() *Demo {
		return &Demo{} // Locker is field-autowired from the "demo" bean
	}).As[gs.Runner]()

	// The election is a container-managed bean: the Runner starts the campaign
	// on the demo Locker and the destroy hook waits for the lock to be released
	// on shutdown.
	gs.Provide(func(d *Demo) (*lock.ElectionRunner, error) {
		return lock.NewElectionRunner(lock.ElectionConfig{
			Locker: d.Locker,
			Key:    "leaders/reporter",
			OnStartedLeading: func(ctx context.Context) {
				// Leader work runs for the term; ctx is cancelled on loss or shutdown.
				<-ctx.Done()
			},
		})
	}).As[gs.Runner]().Destroy((*lock.ElectionRunner).Stop)
}

// criticalSection takes the lock, does the work under it, releases it.
func (d *Demo) criticalSection(ctx context.Context) error {
	held, err := d.Locker.Acquire(ctx, "jobs/rollup", lock.WithTTL(30*time.Second))
	if err != nil {
		return errutil.Explain(err, "acquire jobs/rollup")
	}
	log.Info(ctx, log.TagAppDef, "demo: entered critical section",
		log.String("lock.key", held.Key()), log.String("token", held.Token()))
	select {
	case <-held.Lost():
		return errutil.Explain(nil, "demo: lease lost inside the critical section")
	default:
	}
	if err := held.Unlock(ctx); err != nil {
		return errutil.Explain(err, "unlock jobs/rollup")
	}
	log.Info(ctx, log.TagAppDef, "demo: finished critical section")
	return nil
}

// contendedSkip shows TryAcquire's skip semantics: holding the key with one
// handle, a second attempt reports ok=false with a nil error.
func (d *Demo) contendedSkip(ctx context.Context) error {
	held, err := d.Locker.Acquire(ctx, "jobs/rollup")
	if err != nil {
		return errutil.Explain(err, "acquire jobs/rollup")
	}
	defer held.Unlock(ctx)

	_, ok, err := d.Locker.TryAcquire(ctx, "jobs/rollup")
	if err != nil {
		return errutil.Explain(err, "unexpected backend error")
	}
	if ok {
		return errutil.Explain(nil, "demo: contended TryAcquire unexpectedly succeeded")
	}
	log.Info(ctx, log.TagAppDef, "demo: contended TryAcquire correctly skipped")
	return nil
}

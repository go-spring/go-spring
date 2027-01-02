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

package lock

import (
	"context"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/goutil"
)

var _ gs.Runner = (*ElectionRunner)(nil)

// ElectionRunner hosts an [Election] in the container lifecycle: an
// application declares it as a bean exported as gs.Runner and destroyed with
// Stop:
//
//	gs.Provide(func(l lock.Locker) (*lock.ElectionRunner, error) {
//		return lock.NewElectionRunner(lock.ElectionConfig{
//			Locker: l,
//			Key:    "leaders/reporter",
//			OnStartedLeading: func(ctx context.Context) {
//				// leader work; ctx is cancelled on loss or shutdown
//			},
//		})
//	}).As[gs.Runner]().Destroy((*lock.ElectionRunner).Stop)
//
// Run starts the blocking [Election.Run] loop on its own goroutine and
// returns immediately, so as a gs.Runner it starts the campaign before servers
// without blocking startup. Stop waits for that loop to return, so the leader
// work has stopped and the lock is released before the application exits. The
// loop resigns when the context passed to Run (the application context) is
// cancelled; behaviour — callbacks, IsLeader, timing — is [Election]'s.
type ElectionRunner struct {
	*Election

	// done is set by Run and read by Stop with no lock: gs invokes Run once
	// during startup and Stop once at shutdown, in that order.
	done chan struct{}
}

// NewElectionRunner builds an [ElectionRunner] around cfg. It returns an error
// if the config is invalid, like [NewElection].
func NewElectionRunner(cfg ElectionConfig) (*ElectionRunner, error) {
	e, err := NewElection(cfg)
	if err != nil {
		return nil, err
	}
	return &ElectionRunner{Election: e}, nil
}

// Run starts [Election.Run] on a goroutine and returns nil at once, as the
// gs.Runner contract requires. The campaign ends when ctx is cancelled; the
// error Election.Run returns for that cancellation is expected and discarded.
func (r *ElectionRunner) Run(ctx context.Context) error {
	done := make(chan struct{})
	r.done = done
	goutil.Go(ctx, func(ctx context.Context) {
		defer close(done)
		_ = r.Election.Run(ctx)
	}, goutil.InheritCancel)
	return nil
}

// Stop waits for the loop started by Run to return, so the leader work has
// finished and the lock has been released. It is a destroy hook; calling it
// when Run was never called returns at once.
func (r *ElectionRunner) Stop() {
	if r.done != nil {
		<-r.done
	}
}

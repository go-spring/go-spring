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

package StarterLockRedis

import (
	"context"
	"testing"

	"go-spring.org/cloud/lock"
	"go-spring.org/stdlib/testing/assert"
)

// TestObserve_AlwaysWrapped proves the unconditional contract: the bean
// bean's concrete type is lock.ObservedLocker: the backend stays reachable
// through the open Locker field, lock semantics still hold through it, and
// Close passes through to the backend.
func TestObservedLocker_PassesThrough(t *testing.T) {
	inner := lock.NewMemoryLocker()
	l := &lock.ObservedLocker{Locker: inner, System: "redis", Observer: mustObserve(t)}
	if l.Locker != lock.Locker(inner) {
		t.Fatal("the backend's locker must stay reachable through the open Locker field")
	}
	held, ok, err := l.TryAcquire(context.Background(), "k", lock.WithRenewInterval(-1))
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
	assert.Error(t, held.Unlock(context.Background())).Nil()
	assert.Error(t, l.Close()).Nil()
}

func mustObserve(t *testing.T) lock.Observer {
	t.Helper()
	o, err := lock.NewOTelObserver()
	if err != nil {
		t.Fatal(err)
	}
	return o
}

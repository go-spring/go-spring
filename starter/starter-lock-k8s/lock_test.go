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

package StarterLockK8s

import (
	"context"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/lock"
	"go-spring.org/stdlib/testing/assert"
	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	typedcoordinationv1 "k8s.io/client-go/kubernetes/typed/coordination/v1"
)

// newTestLocker builds a Locker backed by the client-go fake clientset so the
// Lease acquire/renew/release logic runs without a cluster.
func newTestLocker() *k8sLocker {
	return newK8sLockerWithClient(context.Background(), fake.NewSimpleClientset(), "default", "lock-")
}

// TestTryAcquireContendedThenReleased proves the core mutual-exclusion contract:
// the first TryAcquire wins, a second contends (ok=false, no lease created twice),
// and after Unlock the key is free to take again.
// TestDisabledRenewIsRejected proves a caller-requested no-renew lease fails
// loud: the renewal loop always runs, and a negative interval would otherwise
// reach time.NewTicker and panic.
func TestDisabledRenewIsRejected(t *testing.T) {
	l := newTestLocker()
	_, _, err := l.TryAcquire(context.Background(), "job", lock.WithRenewInterval(-time.Second))
	assert.Error(t, err).NotNil()
}

func TestTryAcquireContendedThenReleased(t *testing.T) {
	ctx := context.Background()
	l := newTestLocker()
	defer func() { assert.Error(t, l.Close()).Nil() }()

	held, ok, err := l.TryAcquire(ctx, "job")
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
	assert.String(t, held.Key()).Equal("job")

	// Contention: a second acquirer with a different identity cannot take it.
	_, ok2, err := l.TryAcquire(ctx, "job", lock.WithToken("other"))
	assert.Error(t, err).Nil()
	assert.That(t, ok2).False()

	// Release, then it becomes available again.
	assert.Error(t, held.Unlock(ctx)).Nil()

	held3, ok3, err := l.TryAcquire(ctx, "job", lock.WithToken("other"))
	assert.Error(t, err).Nil()
	assert.That(t, ok3).True()
	assert.String(t, held3.Token()).Equal("other")
	assert.Error(t, held3.Unlock(ctx)).Nil()
}

// TestReentrantSameToken proves a holder can re-acquire its own lease (renewal
// path) without contending with itself.
func TestReentrantSameToken(t *testing.T) {
	ctx := context.Background()
	l := newTestLocker()
	defer func() { assert.Error(t, l.Close()).Nil() }()

	h1, ok, err := l.TryAcquire(ctx, "job", lock.WithToken("me"))
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	h2, ok, err := l.TryAcquire(ctx, "job", lock.WithToken("me"))
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	assert.Error(t, h1.Unlock(ctx)).Nil()
	assert.Error(t, h2.Unlock(ctx)).Nil()
}

// TestUnlockIsIdempotent proves a second Unlock is a no-op and Lost() is closed
// after release.
func TestUnlockIsIdempotent(t *testing.T) {
	ctx := context.Background()
	l := newTestLocker()
	defer func() { assert.Error(t, l.Close()).Nil() }()

	held, ok, err := l.TryAcquire(ctx, "job")
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	assert.Error(t, held.Unlock(ctx)).Nil()
	assert.Error(t, held.Unlock(ctx)).Nil()

	select {
	case <-held.Lost():
	case <-time.After(time.Second):
		t.Fatal("Lost() not closed after Unlock")
	}
}

// TestUnlockWaitsForInFlightRenewal proves Unlock cannot leave a renewal write
// landing after its release clear: the renewal is held at the API layer while
// Unlock runs, and the final Lease state must still be unheld. Without waiting
// for the renew loop to exit, the in-flight update would re-stamp our identity
// after the clear and make a waiter wait out a full TTL.
func TestUnlockWaitsForInFlightRenewal(t *testing.T) {
	ctx := context.Background()
	base := fake.NewSimpleClientset()
	g := newGatedLeases(base.CoordinationV1().Leases("default"))
	l := newK8sLockerWithClient(context.Background(), &gatedClientset{Interface: base, leases: g}, "default", "lock-")
	defer func() { assert.Error(t, l.Close()).Nil() }()

	held, ok, err := l.TryAcquire(ctx, "job",
		lock.WithTTL(5*time.Second), lock.WithRenewInterval(20*time.Millisecond))
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	select {
	case <-g.hit:
	case <-time.After(2 * time.Second):
		t.Fatal("renewal did not reach the API")
	}

	unlocked := make(chan error, 1)
	go func() { unlocked <- held.Unlock(ctx) }()

	// Unlock must not return while the renewal write is still in flight.
	select {
	case <-unlocked:
	case <-time.After(200 * time.Millisecond):
	}
	close(g.gate)

	select {
	case <-g.landed:
	case <-time.After(2 * time.Second):
		t.Fatal("renewal write never completed")
	}
	select {
	case err := <-unlocked:
		assert.Error(t, err).Nil()
	case <-time.After(2 * time.Second):
		t.Fatal("Unlock did not return after the renewal finished")
	}

	lease, err := base.CoordinationV1().Leases("default").Get(ctx, "lock-job", metav1.GetOptions{})
	assert.Error(t, err).Nil()
	assert.That(t, lease.Spec.HolderIdentity != nil && *lease.Spec.HolderIdentity == "").True()
}

// gatedLeases blocks the first Lease Update until gate is closed, modeling a
// renewal write that is in flight when Unlock runs. Subsequent writes pass
// through untouched.
type gatedLeases struct {
	typedcoordinationv1.LeaseInterface
	hit     chan struct{} // closed when the first Update starts
	gate    chan struct{} // closed by the test to let the first Update finish
	landed  chan struct{} // closed when the first Update has been applied
	hitOnce sync.Once
	done    sync.Once
}

func newGatedLeases(inner typedcoordinationv1.LeaseInterface) *gatedLeases {
	return &gatedLeases{
		LeaseInterface: inner,
		hit:            make(chan struct{}),
		gate:           make(chan struct{}),
		landed:         make(chan struct{}),
	}
}

func (g *gatedLeases) Update(ctx context.Context, lease *coordinationv1.Lease, opts metav1.UpdateOptions) (*coordinationv1.Lease, error) {
	g.hitOnce.Do(func() {
		close(g.hit)
		<-g.gate
	})
	out, err := g.LeaseInterface.Update(ctx, lease, opts)
	g.done.Do(func() { close(g.landed) })
	return out, err
}

// gatedClientset routes all Lease traffic through the gated LeaseInterface.
type gatedClientset struct {
	kubernetes.Interface
	leases typedcoordinationv1.LeaseInterface
}

func (c *gatedClientset) CoordinationV1() typedcoordinationv1.CoordinationV1Interface {
	return &gatedCoordination{CoordinationV1Interface: c.Interface.CoordinationV1(), leases: c.leases}
}

type gatedCoordination struct {
	typedcoordinationv1.CoordinationV1Interface
	leases typedcoordinationv1.LeaseInterface
}

func (c *gatedCoordination) Leases(string) typedcoordinationv1.LeaseInterface { return c.leases }

// TestAcquireBlocksUntilReleased proves the blocking Acquire returns once the
// current holder releases, exercising the retry loop.
func TestAcquireBlocksUntilReleased(t *testing.T) {
	ctx := context.Background()
	l := newTestLocker()
	defer func() { assert.Error(t, l.Close()).Nil() }()

	first, ok, err := l.TryAcquire(ctx, "job")
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()

	got := make(chan lock.Lock, 1)
	go func() {
		h, err := l.Acquire(ctx, "job", lock.WithToken("waiter"), lock.WithRetryInterval(20*time.Millisecond))
		if err == nil {
			got <- h
		}
	}()

	// The waiter must not proceed while the lock is held.
	select {
	case <-got:
		t.Fatal("Acquire returned while lock was held")
	case <-time.After(100 * time.Millisecond):
	}

	assert.Error(t, first.Unlock(ctx)).Nil()

	select {
	case h := <-got:
		assert.String(t, h.Token()).Equal("waiter")
		assert.Error(t, h.Unlock(ctx)).Nil()
	case <-time.After(2 * time.Second):
		t.Fatal("Acquire did not return after release")
	}
}

// TestPerCallTTLFlowsIntoLease proves the cross-backend contract that a
// per-acquisition lock.WithTTL reaches the backend: the value must land in the
// Lease's leaseDurationSeconds rather than being silently replaced by a fixed
// starter default (the bug the etcd backend used to have before lock.Resolve).
func TestPerCallTTLFlowsIntoLease(t *testing.T) {
	ctx := context.Background()
	l := newTestLocker()
	defer func() { assert.Error(t, l.Close()).Nil() }()

	held, ok, err := l.TryAcquire(ctx, "job", lock.WithTTL(42*time.Second))
	assert.Error(t, err).Nil()
	assert.That(t, ok).True()
	defer func() { _ = held.Unlock(ctx) }()

	lease, err := l.client.CoordinationV1().Leases("default").Get(ctx, "lock-job", metav1.GetOptions{})
	assert.Error(t, err).Nil()
	assert.That(t, lease.Spec.LeaseDurationSeconds != nil).True()
	assert.Number(t, *lease.Spec.LeaseDurationSeconds).Equal(int32(42))
}

// TestElectionElectsOneLeader proves stdlib/lock's Election runs unchanged on
// the K8s-Lease backend: exactly one campaigner becomes leader.
func TestElectionElectsOneLeader(t *testing.T) {
	l := newTestLocker()
	defer func() { assert.Error(t, l.Close()).Nil() }()

	elected := make(chan struct{}, 1)
	e, err := lock.NewElection(lock.ElectionConfig{
		Locker:           l,
		Key:              "leader",
		RetryInterval:    20 * time.Millisecond,
		OnStartedLeading: func(ctx context.Context) { elected <- struct{}{} },
	})
	assert.That(t, err).Nil()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()

	select {
	case <-elected:
		assert.That(t, e.IsLeader()).True()
	case <-time.After(2 * time.Second):
		t.Fatal("no leader elected")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("election did not stop")
	}
}

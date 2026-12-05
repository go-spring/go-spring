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

// Package StarterLockK8s wires a Kubernetes-Lease-backed distributed lock into
// Go-Spring. Blank-importing the package registers one [lock.Locker] bean per
// entry under "${spring.lock}", each owning its own Kubernetes clientset and
// backing every lock with a coordination.k8s.io/Lease object.
//
// It is the K8s-native backend of the lock abstraction: leader election and
// distributed locking use the control plane's own Lease API (the mechanism
// behind kube-controller-manager's --leader-elect and spring-cloud-kubernetes),
// so an in-cluster application needs no extra middleware (etcd/consul/redis).
// Business code depends only on lock.Locker/lock.Election and never on this
// package, so switching backend is a blank-import swap under the shared
// "spring.lock" prefix.
package StarterLockK8s

import (
	"go-spring.org/cloud/lock"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("lock-k8s",
		starter.Kind("lock"),
		starter.Claims("${spring.lock}", "k8s"),
		starter.Config[Config](),
	)
	// Register one k8s-backed Locker per instance whose `backend` names this
	// starter. conf.BindByBackend scans the instances table first and binds
	// ONLY the claimed subtrees, so another backend's entry is never validated
	// against this backend's schema. The bean is named by the instance alone,
	// so application wiring never mentions the backend.
	gs.Module(gs.OnProperty("spring.lock"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.lock}", "k8s")
		if err != nil {
			return err
		}
		for name, one := range claimed {
			r.Provide(newLocker, gs.IndexArg(1, gs.ValueArg(one))).
				Name(name).
				Destroy(destroyK8sLocker).
				Caller(1)
		}
		return nil
	})
}

// destroyK8sLocker releases the Locker's backend resources on shutdown. Locks
// handed out before shutdown own their own renewal goroutines and Lease objects;
// their leases expire naturally once the process exits. The bean is a
// lock.Locker (possibly observe-wrapped); Close passes through the wrapper.
func destroyK8sLocker(l lock.Locker) error {
	return l.Close()
}

// newLocker is the bean constructor behind the instance name: it builds the
// k8s locker and wraps it with the shared observe-lock adapter (trace span +
// duration metric + access log; lock.system="k8s"). Observability is part of
// the locker's contract, not a switch — when starter-otel is not imported the
// global OTel providers are no-ops, so the wrapper adds negligible overhead.
func newLocker(ctx *gs.ContextProvider, c Config, obs lock.Observer) (lock.Locker, error) {
	inner, err := newK8sLocker(ctx, c)
	if err != nil {
		return nil, err
	}
	return lock.ObserveWith(inner, "k8s", obs), nil
}

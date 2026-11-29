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
	"k8s.io/client-go/kubernetes"

	k8sstarter "go-spring.org/starter-k8s"
)

// Config binds one Kubernetes-Lease-backed distributed-lock instance under
// "spring.lock.<name>" (with `backend=k8s`). Every other field has a
// default so a minimal in-cluster configuration needs no more than the backend
// value; the ServiceAccount config and the "default" namespace are used.
//
// Lock timing (TTL, renew, retry) is not configured here: it is carried by the
// per-acquire [lock.Option] values (and their defaults), so the same knobs work
// identically across every lock backend.
type Config struct {
	// Backend names this instance's implementation; only backend=k8s entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'k8s'"`

	// Namespace is the Kubernetes namespace the Lease objects live in. The
	// application's ServiceAccount needs get/create/update RBAC on
	// coordination.k8s.io/leases in this namespace.
	Namespace string `value:"${namespace:=default}"`

	// Settings carries `kubeconfig` (path to a kubeconfig file; empty uses the
	// in-cluster ServiceAccount config), bound flat.
	k8sstarter.Settings

	// KeyPrefix is prepended to every lock key to form the Lease object name so
	// multiple applications can share one namespace without colliding. The
	// resulting name must be a valid DNS-1123 subdomain (lowercase alphanumerics,
	// '-' and '.'); pick keys accordingly.
	KeyPrefix string `value:"${key-prefix:=}"`
}

// buildClient builds a Kubernetes clientset for c: in-cluster when Kubeconfig
// is empty, otherwise from the kubeconfig file. It is built eagerly at startup
// so a missing ServiceAccount or bad kubeconfig fails fast.
func buildClient(c Config) (kubernetes.Interface, error) {
	return k8sstarter.NewClientset(c.Settings)
}

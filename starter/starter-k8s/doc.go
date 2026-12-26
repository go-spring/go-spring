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

// Package StarterK8s is the shared Kubernetes adapter for the k8s-backed
// starters (config, discovery, lock): the ONE definition of how a REST config
// and a clientset are obtained — in-cluster when no kubeconfig is given,
// otherwise from the named file — together with the one seam every consumer
// needs around that client: client-go's klog output is routed into the gs log
// pipeline at package init.
//
// It is a COMPONENT starter, not a leaf one: it registers no bean and starts no
// goroutine; importing it only declares one log tag and installs the klog
// bridge, neither of which produces output on its own. A capability starter
// embeds [Settings] anonymously in its own config block, calls [NewClientset]
// from its own constructor, and keeps owning its client.
//
// There is deliberately no probe helper: [NewClientset] does not dial, and the
// first real API call is the reachability check — it also covers RBAC, which a
// health endpoint could not. See README.md for connection settings and the
// maintainer checklist.
package StarterK8s

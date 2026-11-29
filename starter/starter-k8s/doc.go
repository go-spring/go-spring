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
// otherwise from the named file.
//
// It is a COMPONENT starter, not a leaf one: it declares no init(), registers
// no bean, and importing it is inert. A capability starter embeds [Settings]
// anonymously in its own config block — the field binds FLAT, so the existing
// `kubeconfig` key is unchanged — and calls [NewClientset] from its own
// constructor. Each capability starter still owns its client.
//
// Namespaces, object kinds, lease names and RBAC expectations stay in the
// capability that means them.
package StarterK8s

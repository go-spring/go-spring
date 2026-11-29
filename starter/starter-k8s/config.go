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

package StarterK8s

// Settings is the Kubernetes connection block shared by every k8s-backed
// starter. Embed it ANONYMOUSLY in a capability starter's config struct:
// anonymous embedding binds these fields at the enclosing block's level, so the
// property key is the same `kubeconfig` it has always been.
type Settings struct {
	// Kubeconfig is the path to a kubeconfig file used when running outside a
	// cluster (local development, tests). When empty the in-cluster
	// ServiceAccount config is used.
	Kubeconfig string `value:"${kubeconfig:=}"`
}

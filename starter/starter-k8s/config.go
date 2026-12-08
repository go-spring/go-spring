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
// starter. A capability starter that binds a config struct embeds it
// ANONYMOUSLY, so these fields land at the enclosing block's level and the
// property key stays a flat `kubeconfig`; a provider that gets its settings
// another way (config-k8s reads `kubeconfig` from the source URL) builds the
// struct directly.
//
// Only the connection choice lives here. Credentials, TLS and proxy settings
// come from the kubeconfig file or the in-cluster ServiceAccount, and there is
// deliberately no rate-limit key: client-go's 5 QPS / 10 burst is ample for
// this layer's control-plane call volume (Lease renewals every TTL/3, one list
// plus a long watch per informer), so a public tuning key would be contract
// without a demonstrated need.
type Settings struct {
	// Kubeconfig is the path to a kubeconfig file for runs outside a cluster
	// (local development, tests). Empty selects the in-cluster ServiceAccount
	// config; outside a cluster, that path fails at construction.
	Kubeconfig string `value:"${kubeconfig:=}"`
}

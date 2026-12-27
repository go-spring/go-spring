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

// Package StarterEtcd is the shared etcd adapter for the etcd-backed starters
// (config, discovery, governance, lock): the ONE definition of the connection
// block ([Settings]) and of how a clientv3 client is built from it.
//
// It is a COMPONENT starter, not a leaf one: it declares no init(), registers
// no bean, and importing it is inert. A capability starter embeds [Settings]
// anonymously in its own config block — the fields bind FLAT, so the existing
// property keys (`endpoints`, `username`, `dial-timeout`, `tls.*`, ...) are
// unchanged — and calls [New] / [Probe] from its own constructor. Each
// capability starter still owns its client and closes it; nothing is shared at
// runtime, only the adapter code is.
//
// Do not add capability policy here: lease TTLs, key prefixes and document
// keys belong to the capability that means them. The shared ping/health
// switches live in [Settings], consumed by each capability constructor rather
// than by [New] / [Probe].
package StarterEtcd

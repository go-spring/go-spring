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

// Package StarterNacos is the shared Nacos adapter for the Nacos-backed
// starters (config, discovery, governance): the ONE definition of the server
// connection block ([Settings]) and of how the SDK's config and naming clients
// are built from it.
//
// It is a COMPONENT starter, not a leaf one: it declares no init(), registers
// no bean, and importing it is inert. A capability starter embeds [Settings]
// anonymously in its own config block — the fields bind FLAT, so existing
// property keys (`server`, `namespace`, `username`, `timeout-ms`, `tls.*`, ...)
// are unchanged — and calls [NewConfigClient] / [NewNamingClient] from its own
// constructor. Each capability starter still owns and closes its client.
//
// A capability whose timeout key predates the shared one (governance's
// `dial-timeout`) keeps that key locally and copies it into
// [Settings.TimeoutMs] before constructing; the setting, not the key, is what
// the adapter speaks.
//
// Do not add capability policy here: dataIds, service groups, clusters and
// startup-probe switches belong to the capability that means them.
package StarterNacos

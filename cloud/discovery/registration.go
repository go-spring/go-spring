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

// registration.go is the WRITE side of discovery: the vocabulary a process
// publishes itself with. The read side — what a consumer resolves — is the
// endpoint, in discovery.go. The two halves of one domain live in one package
// on purpose: [Instance] is the write-side mirror of the read side's endpoint,
// and a reader of one should find the other beside it.

package discovery

import "context"

// Instance is the process advertisement every registry publishes: one
// physical instance of a named service. It is the write-side mirror of
// the discovery read side's endpoint — the registration Server fills it from
// the global ${spring.registration} identity block, so every backend registers the
// SAME instance content (a multi-registry setup is one publication fanned out to
// several centers, not several publications).
//
// Version, Zone and Scheme mirror the routing dimensions consumers read:
// Zone and Scheme land in the endpoint's matching fields, while version
// surfaces through the endpoint's Metadata. Backends whose protocol has only
// a metadata map (Nacos, Consul) store these three fields under their own
// metadata key convention at write time.
type Instance struct {
	// ServiceName is the service this instance belongs to; consumers resolve
	// endpoints by this name.
	ServiceName string

	// ID identifies this instance within the service; empty lets the backend
	// derive one (e.g. from the address).
	ID string

	// Addr is the instance's host:port as consumers dial it.
	Addr string

	// Scheme selects the transport consumers should dial: "" or "tcp" for a
	// plain TCP connection (the default), "tls"/"https" when it requires TLS,
	// "http"/"https" for HTTP-level routing. It is advisory, and mirrors
	// the endpoint's Scheme.
	Scheme string

	// Weight is the load-balancing weight handed to consumers; 0 means
	// "drained" under the repo-wide Weight=0 drain semantics.
	Weight int

	// Version is the application version of this instance; empty means not
	// advertised. Consumers may route on it (e.g. canary by version).
	Version string

	// Zone is the availability zone / unit this instance sits in; empty means
	// not advertised. Consumers may prefer same-zone instances. Backends that
	// restore endpoints surface it as the endpoint's Zone field.
	Zone string

	// Metadata carries additional backend-agnostic attributes. Each registry
	// backend stores it the way its protocol allows and hands it back through
	// the endpoint's Metadata.
	Metadata map[string]string
}

// Registry publishes one [Instance] into ONE discovery center. Each backend
// starter derives one Registry per configured block; the registration Server
// collects them all and drives them through a single lifecycle — register on
// app-ready, deregister on shutdown, broadcast weight changes.
// Implementations must make Deregister and UpdateWeight idempotent.
type Registry interface {
	// Register publishes inst into this center. It is called once, after the
	// application is ready.
	Register(ctx context.Context, inst Instance) error

	// Deregister removes inst from this center. It is called on shutdown and
	// must be safe to call again (deregister fallbacks).
	Deregister(ctx context.Context, inst Instance) error

	// UpdateWeight re-advertises inst with a new weight without the instance
	// leaving discovery.
	UpdateWeight(ctx context.Context, inst Instance, weight int) error
}

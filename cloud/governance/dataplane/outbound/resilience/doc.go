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

// Package resilience is the centralized protection authority for the process:
// retry, circuit breaking, rate limiting and timeout.
//
// This package is CLIENT-ONLY. Outbound calls run through a [chain.Executor]
// held for the client's lifetime; inbound requests run through
// [go-spring.org/cloud/governance/dataplane/inbound/admission]'s per-instance [admission.Guard], which has its own
// policy vocabulary and engine. There is no inbound manager, no inbound
// [Driver] method and no inbound policy type here — the two directions do not
// share a shape.
//
// The manager is container-free: it imports no IoC concept and holds no global.
// Its dependency on the governance center is inverted into plain types (Apply
// takes the pushed half), so this package never imports a control-plane root and
// no center reaches into this package's internals. The gs wiring
// (providing the manager as a bean, injecting it into the starters) lives in
// starter.go.
//
// The BACKEND, unlike the policies, is not pushed: it is fixed at construction —
// the [Driver] the container selected from ${spring.resilience.driver}, a
// startup decision, since switching it drops every executor's state.
//
// # A push reaches the executor shell
//
// Each Apply publishes its capability's document and then moves only the organ
// whose configuration changed inside the executors it built (see
// [Manager.ApplyBreaker] and [Manager.ApplyRateLimit]). The executor object is
// permanent — a client holds it for life — so what moves is its internal state,
// never the shell. The timeout/retry policy carries no materialized state: its
// document is read on the next call.
//
// One label maps to exactly ONE executor per direction. That is not an
// optimization but a semantic requirement: a breaker and limiter are
// per-RESOURCE state, so two objects sharing a label (a rebuilt client, two pools
// for one service name) must share the breaker rather than each getting its own
// and effectively doubling the trip threshold.
//
// # The static baseline and the timeout/retry control plane
//
// Call-level timeout and retry have ONE control plane — this package — and
// exactly three ways in, in descending precedence:
//
//  1. the PUSHED document (a platform push, runtime-adjustable), whose rules
//     match per interface first, then the whole-service "-" rule;
//  2. the label's STATIC baseline — the [TimeoutRetry] block embedded in the
//     starter's instance configuration (the keys timeout, connect-timeout and
//     retry.*, the same embedding shape discovery.Addressing uses), handed to
//     [Manager.Wrap] at construction. It is a plain constructor argument: not
//     a Source, not a bean, never pushed, never inherited — a declared
//     baseline is the executor's own;
//  3. [Conservative], the floor [Manager.Wrap] adopts FIELD-WISE for every
//     budget leg a declaration left at zero — an unbudgeted call is not a
//     state the model offers, and "no baseline" cannot be expressed (an
//     unbounded call belongs outside the plane, on the driver's Raw seam).
//
// The layer beneath all three is the DRIVER, and it is a follower, not a
// control point: a governed call's ctx deadline overrides the driver's socket
// and pool-wait timeouts, and its own retry is pinned off — the governance
// retry is the only retry, because it is the only one that knows a call's
// idempotency. A starter writes the driver's transport defaults out
// explicitly in its options (so what an instance runs on is readable), but
// they are a floor for the silent case, not a substitute for policy.
//
// The operational split this buys: set a sensible default in config (the
// first instinct), adjust urgently through governance (the push overrides
// without a restart). Breaker and rate limit have no static leg — for them
// the pushed "-" service rule is the only service-scope mechanism, and it
// stays.
//
// One invariant holds across every policy document, this package's and the
// other capabilities': a MAGNITUDE field (a budget, rate, threshold or
// count) defaults to zero — zero means "no constraint", so a document never
// says what it does not say. Non-zero tag defaults are legal only for enum
// selectors (a limiter kind, an error class) and only inside a rule the
// document already declares: those pick an implementation, they do not add
// a constraint. Breaking this would both forge constraints an admin never
// wrote and blind the static baseline's zero-is-unsaid adoption.
//
// Requiredness and validation are separate jobs, each with its own syntax:
// a REQUIRED field carries no default at all (a missing key fails the
// bind), while an expr states a VALIDITY condition on a bound value (a
// range, an enum) — never "!= ”" in place of a default. A rule's Service
// is required, so it reads value:"${service}" with no fallback; its
// magnitude legs are optional-by-zero, so they read value:"${timeout:=0}".
//
// # Files
//
// The package is laid out one file per capability, over shared rule and runtime
// files:
//
//	timeoutretry.go              the timeout/retry policy, document, resolution, validation
//	                             and the selector/scope vocabulary all capabilities share
//	breaker.go                   the breaker policy, document, resolution, validation and state key
//	ratelimit.go                 the rate-limit document, resolution, stage and rule identity
//	manager.go                   the runtime: the three published documents
//	executor.go                  the chain node + its per-label state
//	observe.go                   the executor's own state metrics
//	adapter_run.go,              the outbound seams
//	adapter_http.go
package resilience

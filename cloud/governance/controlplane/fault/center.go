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

// Package fault is the fault-injection CONTROL PLANE: one config ROOT, peer to
// governance, that owns the experiment document an operator publishes.
//
// It is deliberately NOT part of the policy root. Fault injection and
// policy (retry, breaker, rate limit, endpoint selection) are different kinds
// of thing:
//
//   - policy is stateless and replaced whole; an experiment has an identity and
//     cumulative guardrails that must survive a push;
//   - policy is tuned by the service owner; an experiment is armed by whoever
//     runs the drill, under different permissions and a different blast radius;
//   - a break in policy weakens protection; a break in an experiment injects
//     production failures.
//
// Sharing one document would force one writer (two platforms read-modify-writing
// it lose each other's changes), one validation (a bad experiment would reject
// an unrelated retry change), and one key space (config-center ACLs are granted
// by prefix, so "may tune retry" would imply "may arm a fire").
//
// The transport is shared, the document is not: this root consumes the same
// generic [source.Source] contract as every other root, but the transport itself
// (a file, a config center, a stream) is provided by whoever owns the
// deployment's configuration — a company-level source starter. The document is
// [Document] from the data plane: the root binds it and fans it out to
// the two direction managers. It lives under spring.fault.*. A process whose
// source starter provides no Source[Document] is simply not armed — a
// legitimate state that a single shared document could not express.
//
// The lifecycle is the document's presence: a rule appears and it starts; it
// disappears and its counters are released. Identity is (run id, rule name), so
// a reorder, an unrelated edit or a re-push inside one run never resets a live
// rule's counters, while a new run id starts fresh. There is no start/stop call
// and no persistence — injection is in-process only; a restart is a fresh
// process with fresh counters, and a future platform must treat it as such.
package fault

import (
	"context"

	"go-spring.org/cloud/governance/capability/source"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
)

// Center is the fault control-plane root: it holds the drill document and
// commits each direction to its own manager. See [source.Root] for the
// subscription, the initial load and the report.
type Center = source.Root[Document]

// NewCenter arms the fault root over the two direction managers and the source
// src. Every constraint is a field expr tag judged at conf.Bind, and the
// direction split is in the types themselves (a client config cannot express
// an inbound answer, and vice versa), so the apply just commits what it is
// given: the document's run id is the drill id of both directions.
func NewCenter(ctx context.Context, client *clientfault.Manager, server *serverfault.Manager,
	src source.Source[Document]) (*Center, error) {
	return source.Arm(ctx, "fault", src, func(ctx context.Context, doc Document) error {
		if doc.RunID != "" {
			doc.Client.RunID = doc.RunID
			doc.Server.RunID = doc.RunID
		}
		client.Refresh(doc.Client)
		server.Refresh(doc.Server)
		return nil
	})
}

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

// Package StarterTransactionSeata connects a Go-Spring application to a Seata
// Transaction Coordinator (TC): the client half of Seata's AT / TCC / XA
// modes, interoperating with a seata-server the way a Java participant does.
// It is enabled by a blank import:
//
//	import _ "go-spring.org/starter-transaction-seata"
//
// and three configuration keys (spring.transaction.seata.application-id /
// tx-service-group / tc-address), after which the container holds:
//
//   - a *Client — the process-wide seata-go client, whose construction is the
//     init: TM, RM, the AT/XA drivers and the TC remoting are all ready once
//     the bean exists. Business code never holds it; it uses seata-go directly:
//     tm.WithGlobalTx to bracket a global transaction, the seata-at-mysql
//     driver through starter-transaction-seata-gorm for AT mode;
//   - a gs.Runner that registers every bean exported as rm.TwoPhaseInterface
//     with the TC, so a TCC resource is known to the coordinator before the
//     application serves.
//
// This is the Seata-protocol sibling of the in-process coordinators
// (starter-transaction-at-gorm / -tcc / -saga): those run a transaction
// inside one process with no TC; this one talks to a TC so participants in
// other processes join the same global transaction. The two do not mix —
// a context carries either an in-process coordinator's XID or Seata's.
//
// This is a Contributor-archetype starter (see starter/DESIGN.md §2.3): it
// opens no port and starts no server. The TM/RM remoting connects lazily on
// the first global transaction, so an unreachable TC surfaces then — except
// two startup paths that contact the TC synchronously: an AT datasource opened
// by starter-transaction-seata-gorm registers itself with the TC on open, and
// every rm.TwoPhaseInterface bean is registered by this starter's gs.Runner
// during startup. Both fail startup when the TC is down; each RM registration
// waits up to seata-go's default 30s request timeout.
package StarterTransactionSeata

import (
	"context"

	"github.com/seata/seata-go/pkg/rm"
	"github.com/seata/seata-go/pkg/rm/tcc"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("transaction-seata",
		starter.Kind("transaction"),
		starter.Claims("${spring.transaction.seata}", ""),
		starter.Config[Config](),
	)
	// The process-wide client. Its construction is the seata-go init; nothing
	// injects it (business code uses seata-go directly), so export it as a
	// gs.Rooter to have the container construct it at startup.
	gs.Provide(newClient,
		gs.IndexArg(0, gs.ContextArg()),
		gs.IndexArg(1, gs.TagArg("${spring.transaction.seata}"))).
		Name("transaction-seata.client").
		Condition(enabled).
		As[gs.Rooter]()

	// The TCC registration Runner: collects every rm.TwoPhaseInterface bean and
	// registers each with the TC, once wiring is complete (so the list is full).
	gs.Provide(newTCCRunner).
		Name("transaction-seata.tcc-runner").
		Condition(enabled).
		As[gs.Runner]()
}

// enabled matches when the starter is not explicitly disabled.
var enabled = gs.OnProperty("spring.transaction.seata.enabled").HavingValue("true").MatchIfMissing()

// tccRunner registers the application's TCC resources with the TC. As a
// gs.Runner it executes once, synchronously, during startup — after wiring,
// so every TwoPhaseInterface bean is already constructed.
type tccRunner struct {
	Services []rm.TwoPhaseInterface `autowire:"?"`

	// register is the registration seam: seata-go's NewTCCServiceProxy
	// (...).RegisterResource by default, replaced in tests because
	// registration talks to the TC.
	register func(rm.TwoPhaseInterface) error
}

// newTCCRunner is the constructor registered with the container; the beans
// are populated by the autowire tags.
func newTCCRunner() *tccRunner { return &tccRunner{register: registerTCCResource} }

// Run registers every TCC resource. A resource the TC refuses fails startup:
// a branch the TC does not know about would be committed uncoordinated, which
// is the one outcome a transaction coordinator exists to prevent. An
// application with no TCC beans (AT mode only) contributes an empty list and
// this is a no-op.
func (r *tccRunner) Run(ctx context.Context) error {
	for _, svc := range r.Services {
		if err := r.register(svc); err != nil {
			return err
		}
		log.Info(ctx, log.TagAppDef, "seata tcc resource registered", log.String("action", svc.GetActionName()))
	}
	return nil
}

// registerTCCResource hands one TwoPhaseInterface to seata-go:
// NewTCCServiceProxy parses the resource (method names, parameters) and
// registers it with the TC's RM.
func registerTCCResource(svc rm.TwoPhaseInterface) error {
	_, err := tcc.NewTCCServiceProxy(svc)
	return err
}

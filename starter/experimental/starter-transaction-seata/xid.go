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

package StarterTransactionSeata

import (
	"context"

	"github.com/seata/seata-go/pkg/constant"
	"github.com/seata/seata-go/pkg/tm"
	"go-spring.org/cloud/propagate"
)

// XID moves the Seata global-transaction id across a protocol boundary: the
// marker's owner pair over a [propagate.Carrier], the same shape cloud/traffic
// is for the load-test label. An inbound seam calls [XID.Extract] with the
// hop's own metadata and hands the returned context to the handler; an
// outbound seam calls [XID.Inject] with the request's metadata before sending.
//
// The wire name is Seata's own (constant.XidKey, "TX_XID"), matched
// case-insensitively like every carrier here, so a request from a Java or
// seata-go participant is read and a request to one is understood.
var XID = xidMarker{}

type xidMarker struct{}

// Extract tags ctx with the XID the carrier carries, so the handler's writes
// join that global transaction. A context already inside one keeps its own
// XID: the transaction the caller begun is the one its branches belong to,
// whatever a downstream might echo back. Without a header the context comes
// back untouched — no Seata slot is allocated for traffic that has none.
func (xidMarker) Extract(ctx context.Context, c propagate.Carrier) context.Context {
	var xid string
	for _, k := range []string{constant.XidKey, constant.XidKeyLowercase} {
		for _, v := range c.Values(k) {
			if v != "" {
				xid = v
				break
			}
		}
		if xid != "" {
			break
		}
	}
	if xid == "" || tm.IsGlobalTx(ctx) {
		return ctx
	}
	ctx = tm.InitSeataContext(ctx)
	tm.SetXID(ctx, xid)
	return ctx
}

// Inject writes ctx's XID onto the carrier when ctx is inside a global
// transaction, and does nothing otherwise — a request sent outside one must
// carry no header, or a participant might join a stale transaction.
func (xidMarker) Inject(ctx context.Context, c propagate.Carrier) {
	if xid := tm.GetXID(ctx); xid != "" {
		c.Set(constant.XidKey, xid)
	}
}

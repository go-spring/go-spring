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
	"net/http"
	"testing"

	"github.com/seata/seata-go/pkg/tm"
	"go-spring.org/cloud/propagate"
	"go-spring.org/stdlib/testing/assert"
)

// TestXIDInjectWritesSeataHeader proves the outbound half: a context inside a
// global transaction puts its XID on the carrier under Seata's own header
// name, so a Java or seata-go participant on the other end reads it back.
func TestXIDInjectWritesSeataHeader(t *testing.T) {
	ctx := tm.InitSeataContext(context.Background())
	tm.SetXID(ctx, "127.0.0.1:8091:123456")

	h := http.Header{}
	XID.Inject(ctx, propagate.Header(h))
	assert.That(t, h.Get("TX_XID")).Equal("127.0.0.1:8091:123456")
}

// TestXIDInjectIsANoOpOutsideAGlobalTransaction pins that a request sent
// outside any global transaction carries no header — a participant must not
// mistake a stale or empty XID for an invitation to join one.
func TestXIDInjectIsANoOpOutsideAGlobalTransaction(t *testing.T) {
	h := http.Header{}
	XID.Inject(context.Background(), propagate.Header(h))
	assert.That(t, len(h)).Equal(0)
}

// TestXIDExtractReadsSeataHeader proves the inbound half: the header Seata
// participants write (either spelling Seata's own middleware accepts) lands
// on the context as the XID seata-go's driver and TM read.
func TestXIDExtractReadsSeataHeader(t *testing.T) {
	for _, key := range []string{"TX_XID", "tx_xid"} {
		h := http.Header{}
		h.Set(key, "10.0.0.1:8091:42")
		ctx := XID.Extract(context.Background(), propagate.Header(h))
		assert.That(t, tm.IsGlobalTx(ctx)).True()
		assert.That(t, tm.GetXID(ctx)).Equal("10.0.0.1:8091:42")
	}
}

// TestXIDExtractKeepsTheCallersXid proves a context already inside a global
// transaction is not re-tagged by an inbound header: the XID the caller begun
// is the one its branches belong to, whatever a downstream might echo back.
func TestXIDExtractKeepsTheCallersXid(t *testing.T) {
	ctx := tm.InitSeataContext(context.Background())
	tm.SetXID(ctx, "mine:1")

	h := http.Header{}
	h.Set("TX_XID", "theirs:2")
	got := XID.Extract(ctx, propagate.Header(h))
	assert.That(t, tm.GetXID(got)).Equal("mine:1")
}

// TestXIDExtractWithoutHeaderLeavesContextUntouched pins the plain path: no
// header, no global transaction, and the very same context comes back so no
// hop allocates a Seata slot for traffic that has none.
func TestXIDExtractWithoutHeaderLeavesContextUntouched(t *testing.T) {
	ctx := context.Background()
	got := XID.Extract(ctx, propagate.Header(http.Header{}))
	assert.That(t, got == ctx).True()
	assert.That(t, tm.IsGlobalTx(got)).False()
}

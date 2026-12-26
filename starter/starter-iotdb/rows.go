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

package StarterIoTDB

import (
	"context"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/errutil"
)

// Rows is the governed result set a [Client.Query] callback receives. Next is
// a governed call of its own so that page fetches triggered while iterating
// carry the same timeout, breaker, limiter and observability as the opening
// query. The non-RPC typed getters are promoted from the embedded
// *client.SessionDataSet; use the embedded field only as the raw escape hatch —
// calling its Next or Close bypasses governance. Close releases the
// server-side statement and is ungoverned, so an open breaker cannot block
// cleanup.
type Rows struct {
	*client.SessionDataSet
	dataSet dataSet
	chain   InnerCall
	prop    traffic.Propagator
	sql     string
}

// Next advances the result set, fetching the next page when the current one is
// spent. It is never re-run: a failed fetch leaves the result set in an
// uncertain state, so a retry round would only re-read the same error — the
// guard is the timeout, the breaker and the limiter.
func (r *Rows) Next(ctx context.Context) (bool, error) {
	if r == nil || r.dataSet == nil {
		return false, errutil.Explain(nil, "iotdb: nil rows")
	}
	ctx = resilience.NoRetry(ctx)
	var ok bool
	err := r.chain.Run(ctx, operation(ctx, r.prop, "fetch", r.sql), func(attemptCtx context.Context) error {
		if err := checkContext(attemptCtx); err != nil {
			return err
		}
		var err error
		ok, err = r.dataSet.Next()
		return err
	})
	return ok, err
}

// Close closes the result set. It is ungoverned on purpose: releasing the
// statement must not be refused by a breaker that has opened underneath it;
// the callback's return does it automatically if the caller does not.
func (r *Rows) Close() error {
	if r == nil || r.dataSet == nil {
		return errutil.Explain(nil, "iotdb: nil rows")
	}
	return r.dataSet.Close()
}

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

// health.go is the module's single health implementation: the startup probe
// and the actuator indicator both call HealthCheck.

package StarterIoTDB

import (
	"context"
	"time"

	"go-spring.org/stdlib/errutil"
)

// healthQuery is the read-only statement the table model uses for health.
// The table session interface exposes no Ping; a metadata query is the smallest
// round trip that still verifies authentication and server reachability.
const healthQuery = "SHOW DATABASES"

// defaultHealthTimeout bounds a health probe that arrives without a deadline.
const defaultHealthTimeout = 1500 * time.Millisecond

// HealthCheck probes one client through its raw pool. It bypasses the
// governance chain on purpose: a readiness check must reflect the backend, not
// a rate limiter or an open circuit, and must not feed operation metrics or
// breaker statistics. The tree model uses the session's own Ping; the table
// model runs a read-only query because its session interface has no Ping.
//
// Context cancellation reaches the tree Ping and the table query through the
// query timeout. Acquisition from the pool is bounded by the pool's connection
// and wait timeouts, which the library does not take from a context.
func HealthCheck(ctx context.Context, c *Client) error {
	if c == nil || c.pool == nil {
		return errutil.Explain(nil, "iotdb: nil client")
	}
	if err := checkContext(ctx); err != nil {
		return err
	}
	if _, ok := ctx.Deadline(); !ok {
		timeout := c.pingTimeout
		if timeout <= 0 {
			timeout = defaultHealthTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	sess, err := c.pool.acquire()
	if err != nil {
		return err
	}
	defer func() { _ = sess.release() }()
	return sess.ping(ctx)
}

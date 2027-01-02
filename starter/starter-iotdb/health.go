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
	"go-spring.org/stdlib/goutil"
)

// healthQuery is the read-only statement the table model uses for health.
// The table session interface exposes no Ping; a metadata query is the smallest
// round trip that still verifies authentication and server reachability.
const healthQuery = "SHOW DATABASES"

// defaultHealthTimeout is the wall-clock bound HealthCheck applies when the
// Client carries no ping-timeout.
const defaultHealthTimeout = 1500 * time.Millisecond

// HealthCheck probes one client through its raw pool. It bypasses the
// governance chain on purpose: a readiness check must reflect the backend, not
// a rate limiter or an open circuit, and must not feed operation metrics or
// breaker statistics. The tree model uses the session's own Ping; the table
// model runs a read-only query because its session interface has no Ping.
//
// The starter enforces ping-timeout on its own wall clock: the pool acquire
// and the model's ping run in the background and HealthCheck returns when they
// answer or when the budget expires, whichever comes first. The upstream
// driver does not enforce it: the tree Ping ignores the context and sets no
// socket timeout, the table query only sends the deadline as a server-side
// timeout while the client read has no deadline, and pool acquisition does not
// take a context. A driver call behind a timed-out probe keeps running (and
// holds the borrowed session) until the driver returns.
func HealthCheck(ctx context.Context, c *Client) error {
	if c == nil || c.pool == nil {
		return errutil.Explain(nil, "iotdb: nil client")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	timeout := c.pingTimeout
	if timeout <= 0 {
		timeout = defaultHealthTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	done := make(chan error, 1)
	goutil.Go(pctx, func(context.Context) { done <- c.probe(pctx) }, goutil.InheritCancel)
	select {
	case err := <-done:
		return err
	case <-pctx.Done():
		if ctx.Err() != nil {
			return errutil.Explain(ctx.Err(), "iotdb: health check canceled")
		}
		return errutil.Explain(nil, "iotdb: health check timed out after %s", timeout)
	}
}

// probe acquires one session and runs the model's ping. It owns the release of
// the session it borrowed; the result channel in HealthCheck is buffered so
// this always drains even after the timeout path returned.
func (c *Client) probe(ctx context.Context) error {
	sess, err := c.pool.acquire()
	if err != nil {
		return err
	}
	defer func() { _ = sess.release() }()
	return sess.ping(ctx)
}

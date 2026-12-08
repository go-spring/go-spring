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

// probe.go owns the reachability checks both directions share: the optional
// startup probe (config Ping) and the runtime Ping a health indicator calls.
// The startup probe runs in the direction bean's construction path, AFTER the
// driver has returned the complete client, so the driver itself only
// constructs.

package common

import (
	"context"
	"net"
	"time"

	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Probe verifies TCP reachability of the configured name servers when c.Ping is
// set. The probe dials the first reachable address with a single c.PingTimeout
// budget for the whole sweep, so N unreachable name servers cost the timeout
// once, not once each. RocketMQ's remoting layer connects lazily — a wrong
// address list would otherwise surface only on the first produce/consume — so
// the ping path verifies reachability up front.
func Probe(ctx context.Context, c ConnConfig) error {
	if !c.Ping {
		return nil
	}
	cctx := log.WithFields(ctx, log.Strings("name_servers", c.NameServers))
	pctx, cancel := context.WithTimeout(cctx, c.PingTimeout)
	defer cancel()
	if err := dialNameServers(pctx, c.NameServers); err != nil {
		log.Error(cctx, log.TagAppDef, err, "rocketmq: ping failed")
		return errutil.Explain(err, "rocketmq name server probe failed on %v", c.NameServers)
	}
	return nil
}

// Ping is the runtime health check: the same bounded name-server TCP sweep,
// driven by the caller's context. Health indicators get a ctx with the
// actuator's check timeout; without a deadline one second is used.
//
// rocketmq-client-go exposes no broker liveness call on its public Producer and
// PushConsumer interfaces. A send would put a message on the wire, and the
// consumer's GetOffsetDiffMap reads local queues only, so neither is a probe.
// The name-server sweep is the SDK-independent reachability signal: it catches a
// dead or misaddressed NameServer, not ACL errors or a dropped broker (the
// client discovers those on first use).
func Ping(ctx context.Context, c ConnConfig) error {
	timeout := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return ctx.Err()
		}
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := dialNameServers(pctx, c.NameServers); err != nil {
		return errutil.Explain(err, "rocketmq name server probe failed on %v", c.NameServers)
	}
	return nil
}

// dialNameServers returns nil as soon as one address accepts a TCP connection,
// and the last dial error otherwise.
func dialNameServers(ctx context.Context, addrs []string) error {
	dialer := net.Dialer{}
	err := errutil.Explain(nil, "empty name server list")
	for _, addr := range addrs {
		conn, derr := dialer.DialContext(ctx, "tcp", addr)
		if derr == nil {
			_ = conn.Close()
			return nil
		}
		err = derr
	}
	return err
}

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

// assembly.go holds the direction-neutral construction helpers each
// direction's Driver composes: the shared options (reconnect/timeout handlers,
// auth, TLS), the connect dial, the startup connectivity check and the runtime
// round-trip probe. The Driver interface and its default implementation belong
// to producer and consumer — a company may replace either side independently —
// but neither side re-implements how a NATS connection is assembled.

package common

import (
	"context"
	"time"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// Connection-state values the counter and the log lines share.
const (
	connDisconnected = "disconnected"
	connReconnected  = "reconnected"
	connClosed       = "closed"
)

// Options assembles the generic connection options: the name/reconnect/timeout
// options, RetryOnFailedConnect, the async error/disconnect/reconnect/close
// handlers (which both log and count, see connStateCounter), the
// user/token/creds/nkey auth and TLS. A direction's Driver appends its own
// options after these and calls [Dial].
//
// nats.Conn's Set*Handler methods replace a slot rather than layering, so a
// custom driver cannot add handlers on top of these: it either keeps the base
// options or replaces the handlers outright. Options are applied in order, so a
// custom driver can pass nats.RetryOnFailedConnect(false) in its extra options
// to restore the upstream construction failure.
func Options(ctx context.Context, c ConnConfig, observe connstate.Observer) ([]nats.Option, error) {
	// Connection-layer events are counted as well as logged, from this one
	// place (see connstate.NewCounter for why the pair cannot be split).
	connState := connstate.NewCounter(System, observe)
	opts := []nats.Option{
		nats.Name(c.Name),
		nats.MaxReconnects(c.MaxReconnects),
		nats.ReconnectWait(c.ReconnectWait),
		nats.Timeout(c.ConnectTimeout),
		// A failed initial dial must not abort construction when ping is
		// false: the connection enters the reconnecting state and retries on
		// max-reconnects/reconnect-wait, bounded first by connect-timeout.
		nats.RetryOnFailedConnect(true),
		nats.ErrorHandler(func(_ *nats.Conn, sub *nats.Subscription, err error) {
			subj := ""
			if sub != nil {
				subj = sub.Subject
			}
			log.Error(ctx, log.TagAppDef, err, "nats async error", log.String("subject", subj))
		}),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
			log.Warn(ctx, log.TagAppDef, "nats disconnected", append(connState.Record(ctx, connDisconnected),
				log.Err(err))...)
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			log.Info(ctx, log.TagAppDef, "nats reconnected", append(connState.Record(ctx, connReconnected),
				log.String("url", nc.ConnectedUrlRedacted()))...)
		}),
		nats.ClosedHandler(func(_ *nats.Conn) {
			log.Info(ctx, log.TagAppDef, "nats connection closed", connState.Record(ctx, connClosed)...)
		}),
	}
	if c.Username != "" {
		opts = append(opts, nats.UserInfo(c.Username, c.Password))
	}
	if c.Token != "" {
		opts = append(opts, nats.Token(c.Token))
	}
	if c.CredsFile != "" {
		opts = append(opts, nats.UserCredentials(c.CredsFile))
	}
	if c.NKeyFile != "" {
		opt, err := nats.NkeyOptionFromSeed(c.NKeyFile)
		if err != nil {
			return nil, errutil.Explain(err, "failed to load nats nkey seed: %s", c.NKeyFile)
		}
		opts = append(opts, opt)
	}
	if c.TLS.Enabled {
		tlsCfg, err := c.TLS.BuildClient()
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "nats build TLS failed")
			return nil, errutil.Explain(err, "nats: build TLS")
		}
		if tlsCfg != nil {
			opts = append(opts, nats.Secure(tlsCfg))
		} else {
			opts = append(opts, nats.Secure())
		}
	}
	return opts, nil
}

// Dial gives a complete connection: the base [Options] plus extra, nats.Connect
// and the construction logs. It does not probe. A custom driver composes it:
//
//	func (d CorpDriver) CreateProducerConn(ctx context.Context, name string, config PublisherConfig, rt *outbound.Runtime) (*nats.Conn, error) {
//		return common.Dial(ctx, name, config.ConnConfig, d.Observe, nats.UserInfo(user, pass))
//	}
//
// Because the base options enable RetryOnFailedConnect, an unreachable server
// does not fail Dial: construction attempts one dial bounded by connect-timeout
// and, when it fails, returns a connection in the reconnecting state. Only
// option/pool setup errors (malformed URL, bad TLS or credentials file) still
// return an error here.
func Dial(ctx context.Context, name string, c ConnConfig, observe connstate.Observer, extra ...nats.Option) (*nats.Conn, error) {
	displayURL := netutil.RedactURL(c.URL)
	log.Debug(ctx, log.TagAppDef, "creating nats connection", func() []log.Field {
		return []log.Field{log.String("url", displayURL), log.String("name", c.Name)}
	})
	opts, err := Options(ctx, c, observe)
	if err != nil {
		err = netutil.RedactURLInError(err, c.URL)
		log.Error(ctx, log.TagAppDef, err, "nats: create connection failed", log.String("url", displayURL), log.String("name", name))
		return nil, errutil.Explain(err, "failed to create nats connection: %s", displayURL)
	}
	nc, err := nats.Connect(c.URL, append(opts, extra...)...)
	if err != nil {
		err = netutil.RedactURLInError(err, c.URL)
		log.Error(ctx, log.TagAppDef, err, "nats connect failed", log.String("url", displayURL), log.String("name", name))
		return nil, errutil.Explain(err, "failed to connect nats: %s", displayURL)
	}
	if nc.IsConnected() {
		log.Info(ctx, log.TagAppDef, "create nats connection success", log.String("url", displayURL), log.String("name", name))
	} else {
		// The initial dial failed and the connection is retrying in the
		// background; the async reconnect/close handlers report the outcome.
		log.Warn(ctx, log.TagAppDef, "nats connection created in reconnecting state", log.String("url", displayURL), log.String("name", name))
	}
	return nc, nil
}

// CheckStartupConnectivity is the optional startup probe (config Ping), run by
// the direction bean constructors AFTER the Driver has returned the complete
// connection. A Driver only constructs, so the probe lives here, not in it. On
// failure it drains the just-built connection and returns the explained error.
//
// The check is one flush round trip the server must answer, bounded by
// ping-timeout — the same evidence the runtime health probe uses.
func CheckStartupConnectivity(ctx context.Context, name string, nc *nats.Conn, c ConnConfig) error {
	if !c.Ping {
		return nil
	}
	if err := nc.FlushTimeout(c.PingTimeout); err != nil {
		err = netutil.RedactURLInError(err, c.URL)
		log.Error(ctx, log.TagAppDef, err, "nats: check connectivity at startup failed", log.String("url", netutil.RedactURL(c.URL)), log.String("name", name))
		_ = nc.Drain()
		return errutil.Explain(err, "nats: startup connectivity check failed: %s", netutil.RedactURL(c.URL))
	}
	return nil
}

// Ping is the runtime health round trip: a flush for which the server must
// answer, bounded by the caller's context. Health indicators get a ctx with the
// actuator's check timeout; without a deadline one second is used, matching the
// other client starters.
func Ping(ctx context.Context, nc *nats.Conn) error {
	timeout := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return ctx.Err()
		}
	}
	return nc.FlushTimeout(timeout)
}

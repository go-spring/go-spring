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
// direction's Driver composes: the TLS build, the amqp dial and the
// connection-state bridge, the optional startup probe and the runtime round-trip
// probe. The Driver interface and its default implementation belong to producer
// and consumer — a company may replace either side independently — but neither
// side re-implements how an AMQP connection is assembled.

package common

import (
	"context"
	"net"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/netutil"
)

// Connection-state values the counter and the log lines share.
const (
	connClosed    = "closed"
	connBlocked   = "blocked"
	connUnblocked = "unblocked"
)

// Dial creates a new *amqp.Connection from the connection-level configuration,
// with the construction logs. The TLS build, the amqp.DialConfig (which
// performs the TCP + AMQP handshake synchronously) and the connection-state
// bridge all live here, so a company driver composes this instead of rewriting
// them:
//
//	func (d CorpDriver) CreateConn(ctx context.Context, name string, config PublisherConfig, rt *outbound.Runtime) (*amqp.Connection, error) {
//		return common.Dial(ctx, name, config.ConnConfig, d.Observe)
//	}
//
// ctx also bounds the TCP dial: amqp091's default dial ignores ctx, so the
// hook is replaced with one that dials under ctx and keeps the SDK's
// handshake deadline (the URI's connection_timeout, default 30s). That makes a
// reconnect attempt cancelable when the owner stops while the broker is down.
//
// It does not probe: the opt-in startup probe runs in the direction bean
// constructors, after the driver has returned the complete connection. It may
// be called again to replace a lost connection; the event goroutines of the
// previous connection exit when that connection closes.
func Dial(ctx context.Context, name string, c ConnConfig, observe connstate.Observer) (*amqp.Connection, error) {
	log.Debug(ctx, log.TagAppDef, "creating rabbitmq connection", func() []log.Field {
		// The URL carries credentials: only the redacted form is logged.
		return []log.Field{log.String("name", name)}
	})
	displayURL := netutil.RedactURL(c.URL)
	tc, err := c.TLS.BuildClient()
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "rabbitmq: build TLS failed")
		return nil, errutil.Explain(err, "rabbitmq: build TLS")
	}
	cfg := amqp.Config{
		Vhost:           c.Vhost,
		Heartbeat:       c.Heartbeat,
		TLSClientConfig: tc,
		Dial:            dialContext(ctx, c.URL),
	}
	conn, err := amqp.DialConfig(c.URL, cfg)
	if err != nil {
		err = netutil.RedactURLInError(err, c.URL)
		log.Error(ctx, log.TagAppDef, err, "rabbitmq: dial failed", log.String("url", displayURL))
		return nil, errutil.Explain(err, "failed to dial rabbitmq: %s", displayURL)
	}

	// Bridge connection-level events into go-spring's log AND the connection
	// metric. NotifyClose fires once when the connection tears down;
	// NotifyBlocked fires whenever the broker throttles the publisher. Both
	// channels are closed by amqp091 on connection shutdown, so the goroutines
	// exit naturally without leaking.
	connState := connstate.NewCounter(System, observe)
	closeCh := conn.NotifyClose(make(chan *amqp.Error, 1))
	blockCh := conn.NotifyBlocked(make(chan amqp.Blocking, 1))
	goutil.Go(ctx, func(ctx context.Context) {
		for e := range closeCh {
			if e == nil {
				log.Info(ctx, log.TagAppDef, "rabbitmq connection closed", append(connState.Record(ctx, connClosed),
					log.String("url", displayURL))...)
				continue
			}
			log.Warn(ctx, log.TagAppDef, "rabbitmq connection closed", append(connState.Record(ctx, connClosed),
				log.String("url", displayURL),
				log.Int("code", e.Code),
				log.String("reason", e.Reason),
				log.Bool("server", e.Server),
				log.Bool("recover", e.Recover))...)
		}
	}, goutil.InheritCancel)
	goutil.Go(ctx, func(ctx context.Context) {
		for b := range blockCh {
			if b.Active {
				log.Warn(ctx, log.TagAppDef, "rabbitmq connection blocked", append(connState.Record(ctx, connBlocked),
					log.String("url", displayURL),
					log.String("reason", b.Reason))...)
			} else {
				log.Info(ctx, log.TagAppDef, "rabbitmq connection unblocked", append(connState.Record(ctx, connUnblocked),
					log.String("url", displayURL))...)
			}
		}
	}, goutil.InheritCancel)

	log.Info(ctx, log.TagAppDef, "create rabbitmq connection success", log.String("url", displayURL), log.String("name", name))
	return conn, nil
}

// dialContext returns the amqp.Config.Dial hook for one Dial call: a TCP dial
// bounded by the URI's connection_timeout (30s when unset) and canceled with
// ctx, plus the same handshake deadline the SDK's DefaultDial applies (cleared
// by the SDK once the AMQP connection is open).
func dialContext(ctx context.Context, url string) func(network, addr string) (net.Conn, error) {
	timeout := 30 * time.Second
	if u, err := amqp.ParseURI(url); err == nil && u.ConnectionTimeout != 0 {
		timeout = time.Duration(u.ConnectionTimeout) * time.Millisecond
	}
	return func(network, addr string) (net.Conn, error) {
		d := net.Dialer{Timeout: timeout}
		conn, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return conn, nil
	}
}

// Probe runs the opt-in startup connectivity probe (config Ping) in the
// starter's bean construction path, AFTER the driver has returned the complete
// connection. It confirms the AMQP channel layer is usable, not just the TCP
// handshake: the probe goes straight to the raw connection on purpose — a
// connectivity check, not business traffic. On failure it closes conn and
// returns an explained error, so the constructor aborts startup with the
// connection it just built already released.
func Probe(ctx context.Context, c ConnConfig, conn *amqp.Connection) error {
	if !c.Ping {
		return nil
	}
	displayURL := netutil.RedactURL(c.URL)
	ch, err := conn.Channel()
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "rabbitmq: open probe channel failed", log.String("url", displayURL))
		_ = conn.Close()
		return errutil.Explain(err, "failed to open probe channel: %s", displayURL)
	}
	if err := ch.Close(); err != nil {
		log.Warn(ctx, log.TagAppDef, "rabbitmq: close probe channel failed", log.String("url", displayURL), log.Err(err))
	}
	return nil
}

// Ping is the runtime health round trip: it fails fast when the connection is
// already closed, otherwise it opens and immediately closes a channel. Opening a
// channel requires an AMQP round trip on the existing connection, so a dead
// broker surfaces here; the dial itself happened at construction, so there is no
// dial budget to apply. amqp091 offers no context-aware channel open, so the
// open runs in a goroutine and the caller's context bounds the wait. Health
// indicators get a ctx with the actuator's check timeout; without a deadline one
// second is used, matching the other client starters. A timed-out open is
// abandoned — the SDK closes it when the connection eventually tears down.
func Ping(ctx context.Context, conn *amqp.Connection) error {
	if conn.IsClosed() {
		return errutil.Explain(nil, "rabbitmq: connection is closed")
	}
	pctx := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		pctx, cancel = context.WithTimeout(ctx, time.Second)
		defer cancel()
	}
	done := make(chan error, 1)
	goutil.Go(pctx, func(ctx context.Context) {
		ch, err := conn.Channel()
		if err != nil {
			done <- err
			return
		}
		done <- ch.Close()
	}, goutil.InheritCancel)
	select {
	case err := <-done:
		return err
	case <-pctx.Done():
		return pctx.Err()
	}
}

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
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// Connection-state values the counter and the log lines share.
const (
	connClosed    = "closed"
	connBlocked   = "blocked"
	connUnblocked = "unblocked"
)

// Dial creates a new *amqp.Connection from the connection-level configuration,
// with the construction logs. The TLS build, the amqp.Dial/DialConfig (which
// performs the TCP + AMQP handshake synchronously) and the connection-state
// bridge all live here, so a company driver composes this instead of rewriting
// them:
//
//	func (d CorpDriver) CreateConn(ctx context.Context, name string, config PublisherConfig, rt *outbound.Runtime) (*amqp.Connection, error) {
//		return common.Dial(ctx, name, config.ConnConfig, d.Observe)
//	}
//
// It does not probe: the opt-in startup probe runs in the direction bean
// constructors, after the driver has returned the complete connection.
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
	useTLS := tc != nil || strings.HasPrefix(strings.ToLower(c.URL), "amqps://")

	var conn *amqp.Connection
	if useTLS || c.Heartbeat > 0 || c.Vhost != "" {
		cfg := amqp.Config{
			Vhost:     c.Vhost,
			Heartbeat: c.Heartbeat,
		}
		if tc != nil {
			cfg.TLSClientConfig = tc
		}
		conn, err = amqp.DialConfig(c.URL, cfg)
	} else {
		conn, err = amqp.Dial(c.URL)
	}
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
	go func() {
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
	}()
	go func() {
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
	}()

	log.Info(ctx, log.TagAppDef, "create rabbitmq connection success", log.String("url", displayURL), log.String("name", name))
	return conn, nil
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
	go func() {
		ch, err := conn.Channel()
		if err != nil {
			done <- err
			return
		}
		done <- ch.Close()
	}()
	select {
	case err := <-done:
		return err
	case <-pctx.Done():
		return pctx.Err()
	}
}

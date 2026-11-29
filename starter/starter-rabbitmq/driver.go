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

// driver.go is the "construction seam" concept: the Driver interface +
// the bundled DefaultDriver, which owns the complete connection assembly (TLS
// build, amqp dial, the connection-state bridge and the opt-in startup probe).

package StarterRabbitMQ

import (
	"context"
	"strings"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Connection-state values the counter and the log lines share.
const (
	connClosed    = "closed"
	connBlocked   = "blocked"
	connUnblocked = "unblocked"
)

// Driver interface defines how to create a RabbitMQ connection (an
// *amqp.Connection). It is an OPTIONAL CONTAINER BEAN: a company or umbrella
// starter may provide its own Driver bean (its constructor returns
// StarterRabbitMQ.Driver); when none is present, the starter registers the
// bundled [DefaultDriver] as the default Driver bean (OnMissingBean), so the
// injected parameter is never nil. A custom driver may inject the configuration
// it needs.
//
// The two directions dial separately: each publisher/consumer entry owns its own
// connection — the directions never share a bean.
//
// CreateConn returns the connection COMPLETE: dialed, logged. name is the
// instance name, used by the construction logs. [DefaultDriver] is the base: a
// company driver embeds it and calls [DefaultDriver.Dial].
//
// At most one Driver bean is expected per process; per-instance differences are
// expressed through [PublisherConfig] / [ConsumerConfig].
type Driver interface {
	CreateConn(ctx context.Context, name string, c ConnConfig) (*amqp.Connection, error)
}

// DefaultDriver is the base driver. It owns the generic connection assembly —
// the TLS build, the amqp.Dial/DialConfig (which performs the TCP + AMQP
// handshake synchronously), the connection-state bridge and the opt-in startup
// probe — and is meant to be composed, not rewritten. Observe is the
// connection-state adapter the starter injects; nil uses the package default.
type DefaultDriver struct {
	Observe connstate.Observer
}

// Dial creates a new *amqp.Connection from the connection-level configuration,
// with the construction logs. A custom driver composes it:
//
//	func (d CorpDriver) CreateConn(ctx context.Context, name string, c ConnConfig) (*amqp.Connection, error) {
//		return d.DefaultDriver.Dial(ctx, name, c)
//	}
func (d DefaultDriver) Dial(ctx context.Context, name string, c ConnConfig) (*amqp.Connection, error) {
	log.Debug(ctx, log.TagAppDef, "creating rabbitmq connection", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("url", c.URL)}
	})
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
		log.Error(ctx, log.TagAppDef, err, "rabbitmq: dial failed", log.String("url", c.URL))
		return nil, errutil.Explain(err, "failed to dial rabbitmq: %s", c.URL)
	}

	// Bridge connection-level events into go-spring's log AND the connection
	// metric. NotifyClose fires once when the connection tears down;
	// NotifyBlocked fires whenever the broker throttles the publisher. Both
	// channels are closed by amqp091 on connection shutdown, so the goroutines
	// exit naturally without leaking.
	cctx := log.WithFields(ctx, log.String("url", c.URL))
	connState := connstate.NewCounter(rabbitmqSystem, d.Observe)
	closeCh := conn.NotifyClose(make(chan *amqp.Error, 1))
	blockCh := conn.NotifyBlocked(make(chan amqp.Blocking, 1))
	go func() {
		for e := range closeCh {
			if e == nil {
				log.Info(cctx, log.TagAppDef, "rabbitmq connection closed", connState.Record(ctx, connClosed)...)
				continue
			}
			log.Warn(cctx, log.TagAppDef, "rabbitmq connection closed", append(connState.Record(ctx, connClosed),
				log.Int("code", e.Code),
				log.String("reason", e.Reason),
				log.Bool("server", e.Server),
				log.Bool("recover", e.Recover))...)
		}
	}()
	go func() {
		for b := range blockCh {
			if b.Active {
				log.Warn(cctx, log.TagAppDef, "rabbitmq connection blocked", append(connState.Record(ctx, connBlocked),
					log.String("reason", b.Reason))...)
			} else {
				log.Info(cctx, log.TagAppDef, "rabbitmq connection unblocked", connState.Record(ctx, connUnblocked)...)
			}
		}
	}()

	// Confirm the AMQP channel layer is usable, not just the TCP handshake
	// (when Ping is enabled). The probe goes straight to the raw connection on
	// purpose: connectivity check, not business traffic.
	if c.Ping {
		ch, err := conn.Channel()
		if err != nil {
			log.Error(cctx, log.TagAppDef, err, "rabbitmq: open probe channel failed")
			_ = conn.Close()
			return nil, errutil.Explain(err, "failed to open probe channel: %s", c.URL)
		}
		if err := ch.Close(); err != nil {
			log.Warn(cctx, log.TagAppDef, "rabbitmq: close probe channel failed", log.Err(err))
		}
	}

	log.Info(cctx, log.TagAppDef, "create rabbitmq connection success", log.String("name", name))
	return conn, nil
}

// CreateConn dials with the base configuration.
func (d DefaultDriver) CreateConn(ctx context.Context, name string, c ConnConfig) (*amqp.Connection, error) {
	return d.Dial(ctx, name, c)
}

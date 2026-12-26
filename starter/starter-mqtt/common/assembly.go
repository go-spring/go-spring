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

// assembly.go holds the direction-neutral connection helpers: the shared dial
// each direction's Driver composes (broker URL, MQTT 5 options, TLS,
// credentials, connection lifecycle), the opt-in startup probe the direction's
// bean constructor runs after the Driver returns, and the runtime connectivity
// probe. The Driver interface and its default implementation belong to
// producer and consumer — a company may replace either side independently —
// but neither side re-implements how an MQTT connection is assembled.

package common

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// Connection-state values the counter and the log lines share.
const (
	connConnected    = "connected"
	connLost         = "lost"
	connConnectError = "connect_error"
)

// ErrNotConnected is returned by a call made before the first connection.
var ErrNotConnected = errors.New("mqtt: client is not connected")

// Dial starts one connection from the connection-level configuration and
// installs the direction's callbacks. It only constructs: the opt-in startup
// probe (Config.Ping) is the starter's lifecycle concern, run by the
// direction's bean constructor through [Probe] after Dial returns. Without
// that probe the connection is established asynchronously, surfacing problems
// on first use. onPublish is the direction's delivery callback list (empty
// for a publisher); onUp runs on every (re)connect once the manager is
// current. A custom driver composes it and keeps the returned manager private.
func Dial(ctx context.Context, name string, c ConnConfig, observe connstate.Observer,
	onPublish []func(paho.PublishReceived) (bool, error),
	onUp func(cm *autopaho.ConnectionManager)) (*autopaho.ConnectionManager, error) {
	displayBroker := netutil.RedactURL(c.Broker)
	log.Debug(ctx, log.TagAppDef, "creating mqtt client", func() []log.Field {
		return []log.Field{log.String("broker", displayBroker), log.String("name", c.ClientID)}
	})
	u, err := url.Parse(c.Broker)
	if err != nil {
		err = netutil.RedactURLInError(err, c.Broker)
		return nil, errutil.Explain(err, "mqtt: parse broker url %q", displayBroker)
	}

	// Connection-lifecycle events are counted as well as logged from this one
	// place, so the connection's health shows up both alongside app logs and on
	// a dashboard.
	connState := connstate.NewCounter(System, observe)

	cfg := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{u},
		KeepAlive:                     uint16(c.KeepAlive.Seconds()),
		CleanStartOnInitialConnection: c.CleanSession,
		ConnectTimeout:                c.ConnectTimeout,
		ConnectUsername:               c.Username,
		ConnectPassword:               []byte(c.Password),
		ClientConfig: paho.ClientConfig{
			ClientID:          c.ClientID,
			OnPublishReceived: onPublish,
		},
		OnConnectionUp: func(cm *autopaho.ConnectionManager, _ *paho.Connack) {
			if onUp != nil {
				onUp(cm)
			}
			log.Info(ctx, log.TagAppDef, "mqtt connected", append(connState.Record(ctx, connConnected),
				log.String("broker", displayBroker))...)
		},
		OnConnectionDown: func() bool {
			log.Warn(ctx, log.TagAppDef, "mqtt connection lost", connState.Record(ctx, connLost)...)
			return true // keep reconnecting
		},
		OnConnectError: func(err error) {
			log.Warn(ctx, log.TagAppDef, "mqtt connect failed", append(connState.Record(ctx, connConnectError),
				log.Err(netutil.RedactURLInError(err, c.Broker)))...)
		},
	}

	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "mqtt: build TLS failed", log.String("broker", displayBroker), log.String("name", name))
		return nil, errutil.Explain(err, "mqtt: build TLS")
	}
	if tlsCfg != nil {
		cfg.TlsCfg = tlsCfg
	}

	// The connection manager is owned by the bean, not by the startup ctx: it
	// must stay alive until Close, otherwise shutdown order (root ctx cancelled
	// before the server's Stop) would tear the broker link down before
	// unsubscribe runs.
	cm, err := autopaho.NewConnection(context.WithoutCancel(ctx), cfg)
	if err != nil {
		return nil, errutil.Explain(err, "mqtt: create connection")
	}
	log.Info(ctx, log.TagAppDef, "create mqtt client success", log.String("broker", displayBroker), log.String("name", name))
	return cm, nil
}

// probeConn is the slice of the connection the startup probe needs. Both
// *autopaho.ConnectionManager (a publisher's connection) and the consumer's
// manager satisfy it.
type probeConn interface {
	AwaitConnection(ctx context.Context) error
	Disconnect(ctx context.Context) error
}

// Probe runs the opt-in startup connectivity probe (Config.Ping): it waits
// once for the first broker connection, bounded by ping-timeout, and fails
// construction if it cannot connect, so a misconfigured broker URL, bad
// credentials or TLS mismatch surfaces at startup rather than on the first
// publish/consume. On failure it disconnects the manager with the caller's
// context uncancelled and a one-second bound. A driver only constructs; the
// direction's bean constructor calls Probe after the Driver has returned the
// connection.
func Probe(ctx context.Context, cm probeConn, c ConnConfig) error {
	if !c.Ping {
		return nil
	}
	if cm == nil {
		return ErrNotConnected
	}
	if err := awaitConnected(ctx, cm, c.PingTimeout); err != nil {
		displayBroker := netutil.RedactURL(c.Broker)
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		_ = cm.Disconnect(dctx)
		cancel()
		return errutil.Explain(netutil.RedactURLInError(err, c.Broker), "mqtt client connect failed: %s", displayBroker)
	}
	return nil
}

// awaitConnected blocks until the connection's first broker connection, bounded
// by timeout when non-zero.
func awaitConnected(ctx context.Context, cm probeConn, timeout time.Duration) error {
	waitCtx, cancel := ctx, context.CancelFunc(func() {})
	if timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()
	if err := cm.AwaitConnection(waitCtx); err != nil {
		return errutil.Explain(err, "mqtt: connect failed")
	}
	return nil
}

// Ping is the runtime connectivity probe behind an instance's health indicator:
// autopaho's AwaitConnection, bounded by the caller's context. It returns
// immediately while the connection is up (the manager's connUp channel is
// already closed); while the connection is down it blocks until autopaho
// re-establishes it or the budget runs out. Without a deadline the budget is
// one second, matching the other client starters. A nil manager (a standalone
// consumer before its first connection) reports ErrNotConnected.
func Ping(ctx context.Context, cm *autopaho.ConnectionManager) error {
	if cm == nil {
		return ErrNotConnected
	}
	timeout := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return ctx.Err()
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return cm.AwaitConnection(waitCtx)
}

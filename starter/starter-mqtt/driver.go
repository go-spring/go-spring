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

// driver.go is the "construction seam" concept: the Driver interface + the
// bundled DefaultDriver, which owns the generic connection assembly (broker
// URL, MQTT 5 options, TLS, credentials, connection lifecycle) over autopaho.
// It has one factory per direction: each publisher/consumer bean owns its own
// connection, and autopaho fixes the connection's callbacks at construction, so
// the outbound and inbound halves get their own connection type.

package StarterMQTT

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Connection-state values the counter and the log lines share.
const (
	connConnected    = "connected"
	connLost         = "lost"
	connConnectError = "connect_error"
)

// errNotConnected is returned by a call made before the first connection.
var errNotConnected = errors.New("mqtt: client is not connected")

// Driver interface defines how to create the two halves of an MQTT connection.
// It is an OPTIONAL CONTAINER BEAN: a company or umbrella starter may provide
// its own Driver bean (its constructor returns StarterMQTT.Driver); when none
// is present, the starter registers the bundled [DefaultDriver] as the default
// Driver bean (OnMissingBean), so the injected parameter is never nil. A
// custom driver is a bean, so it may inject the configuration/beans it needs —
// e.g. company config bound from a properties file at wiring time.
//
// CreatePublisher returns the outbound connection COMPLETE: dialed, the manager
// itself. CreateConsumer returns the inbound half's connection type, which also
// carries the inbound callbacks (delivery routing and the reconnect restore).
// The governance observer and the subscription registry belong to the
// direction beans, which attach them after they receive their connection.
//
// center supplies the container's service-governance capabilities (see
// [governance.Runtime]); it is one object rather than a parameter per capability
// so this interface — which every company driver implements — stays stable as
// capabilities are added. A driver that has no use for one of its authorities
// simply ignores it.
//
// The connection-lifecycle callbacks are part of the driver's assembly: autopaho
// takes them only at construction, so connection-layer reporting (log + metric,
// see [connstate.Counter]) cannot be layered on afterwards from the starter's
// side. A custom Driver that omits them therefore reports no connection events
// at all.
type Driver interface {
	CreatePublisher(ctx context.Context, name string, c ConnConfig, runtime *governance.Runtime) (*autopaho.ConnectionManager, error)
	CreateConsumer(ctx context.Context, name string, c ConnConfig, runtime *governance.Runtime) (*ConsumerConn, error)
}

// DefaultDriver is the base driver. It owns the generic connection assembly —
// the broker URL, client id, credentials, clean start, keep-alive, connect
// timeout, TLS, the connection-lifecycle log/counter bridge and the fail-fast
// first-connection wait — and is meant to be composed, not rewritten. Observe
// is the connection-state adapter; nil uses the package default.
type DefaultDriver struct {
	Observe connstate.Observer
}

// dial starts one connection from the connection-level configuration, installs
// the direction's callbacks, and waits for its first broker connection (bounded
// by connect-timeout). onPublish is the direction's delivery callback list
// (empty for a publisher); onUp runs on every (re)connect once the manager is
// current.
func (d DefaultDriver) dial(ctx context.Context, name string, c ConnConfig,
	onPublish []func(paho.PublishReceived) (bool, error),
	onUp func(cm *autopaho.ConnectionManager)) (*autopaho.ConnectionManager, error) {
	cctx := log.WithFields(ctx, log.String("broker", c.Broker), log.String("name", name))
	log.Debug(cctx, log.TagAppDef, "creating mqtt client", func() []log.Field {
		return []log.Field{log.String("name", c.ClientID)}
	})
	u, err := url.Parse(c.Broker)
	if err != nil {
		return nil, errutil.Explain(err, "mqtt: parse broker url %q", c.Broker)
	}

	// Connection-lifecycle events are counted as well as logged from this one
	// place, so the connection's health shows up both alongside app logs and on
	// a dashboard.
	connState := connstate.NewCounter(mqttSystem, d.Observe)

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
				log.String("broker", c.Broker))...)
		},
		OnConnectionDown: func() bool {
			log.Warn(ctx, log.TagAppDef, "mqtt connection lost", connState.Record(ctx, connLost)...)
			return true // keep reconnecting
		},
		OnConnectError: func(err error) {
			log.Warn(ctx, log.TagAppDef, "mqtt connect failed", append(connState.Record(ctx, connConnectError),
				log.Err(err))...)
		},
	}

	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "mqtt: build TLS failed")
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
	if err := awaitConnected(cctx, cm, c.ConnectTimeout); err != nil {
		dctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = cm.Disconnect(dctx)
		cancel()
		return nil, errutil.Explain(err, "mqtt client connect failed: %s", c.Broker)
	}
	log.Info(cctx, log.TagAppDef, "create mqtt client success")
	return cm, nil
}

// CreatePublisher dials the outbound half: no inbound callbacks are installed.
// Governance is not attached here: it belongs to the publisher, which owns its
// chain.
func (d DefaultDriver) CreatePublisher(ctx context.Context, name string, c ConnConfig, _ *governance.Runtime) (*autopaho.ConnectionManager, error) {
	return d.dial(ctx, name, c, nil, nil)
}

// CreateConsumer dials the inbound half and installs its callbacks: deliveries
// route into the consumer, and every reconnect asks it to restore its
// subscriptions.
func (d DefaultDriver) CreateConsumer(ctx context.Context, name string, c ConnConfig, _ *governance.Runtime) (*ConsumerConn, error) {
	cc := &ConsumerConn{}
	cm, err := d.dial(ctx, name, c,
		[]func(paho.PublishReceived) (bool, error){cc.onDelivery},
		func(*autopaho.ConnectionManager) {
			// The restore must outlive the constructor context: reconnects
			// happen long after startup. The manager itself never changes, so
			// only the subscriptions need restoring.
			cc.reconnected(context.Background())
		})
	if err != nil {
		return nil, err
	}
	cc.setConn(cm)
	return cc, nil
}

// awaitConnected blocks until the connection's first broker connection, bounded
// by timeout when non-zero. It is the starter's fail-fast connectivity check: a
// misconfigured broker URL, bad credentials or TLS mismatch surfaces at startup
// rather than on the first publish/consume.
func awaitConnected(ctx context.Context, cm *autopaho.ConnectionManager, timeout time.Duration) error {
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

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
// bundled DefaultDriver. The base driver owns the complete generic assembly —
// options, connect, the startup probe and construction logging — and a custom
// driver composes it by calling [DefaultDriver.Dial] with its own extra options.
// The direction beans assemble their governance on top of the connection the
// driver returns.

package StarterNATS

import (
	"context"

	"github.com/nats-io/nats.go"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/messaging/connstate"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Connection-state values the counter and the log lines share.
const (
	connDisconnected = "disconnected"
	connReconnected  = "reconnected"
	connClosed       = "closed"
)

// Driver interface defines how to create a NATS connection. It is an OPTIONAL
// CONTAINER BEAN: a company or umbrella starter may provide its own Driver bean
// (its constructor returns StarterNATS.Driver); when none is present, the
// starter registers the bundled [DefaultDriver] as the default Driver bean
// (OnMissingBean), so the injected parameter is never nil. A custom driver is a
// bean, so it may inject the configuration/beans
// it needs — e.g. company config bound from a properties file at wiring time.
//
// CreateConn returns the dialed *nats.Conn. The connection is complete when
// returned — options/auth/TLS applied, the startup probe done — and the
// direction beans keep it private and assemble their chains over it; it is never
// handed to applications. name is the instance name, used by the construction
// logs.
//
// center supplies the container's facilities (see [governance.Runtime]); it is
// one object rather than a parameter per capability so this interface — which
// every company driver implements — stays stable as capabilities are added. A
// driver that has no use for one of its authorities simply ignores it.
//
// At most one Driver bean is expected per process; every connection under
// ${spring.messaging.publisher|consumer} is built through it, and per-instance
// differences are expressed through [PublisherConfig] / [ConsumerConfig].
type Driver interface {
	CreateConn(ctx context.Context, name string, c ConnConfig, runtime *governance.Runtime) (*nats.Conn, error)
}

// DefaultDriver is the base driver. It owns the complete generic assembly and
// is meant to be composed, not rewritten: a company driver embeds it and calls
// [DefaultDriver.Dial] with its own extra options, inheriting the option
// assembly, the startup probe and the construction logging. Observe is the
// observability adapter the starter injects; nil uses the package default.
type DefaultDriver struct {
	Observe connstate.Observer
}

// Options assembles the generic connection options: the name/reconnect/timeout
// options, the async error/disconnect/reconnect/close handlers (which both log
// and count, see connStateCounter), the user/token/creds/nkey auth and TLS. A
// custom driver appends its own options after these and calls [DefaultDriver.Dial].
//
// nats.Conn's Set*Handler methods replace a slot rather than layering, so a
// custom driver cannot add handlers on top of these: it either keeps the base
// options or replaces the handlers outright.
func (d DefaultDriver) Options(ctx context.Context, c ConnConfig) ([]nats.Option, error) {
	// Connection-layer events are counted as well as logged, from this one
	// place (see connStateCounter for why the pair cannot be split).
	connState := connstate.NewCounter(natsSystem, d.Observe)
	opts := []nats.Option{
		nats.Name(c.Name),
		nats.MaxReconnects(c.MaxReconnects),
		nats.ReconnectWait(c.ReconnectWait),
		nats.Timeout(c.ConnectTimeout),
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
				log.String("url", nc.ConnectedUrl()))...)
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

// Dial gives a complete connection: the base [DefaultDriver.Options] plus extra,
// nats.Connect, the optional startup probe and the construction logs. A custom
// driver composes it:
//
//	func (d CorpDriver) CreateConn(ctx context.Context, name string, c ConnConfig, rt *governance.Runtime) (*nats.Conn, error) {
//		return d.DefaultDriver.Dial(ctx, name, c, nats.UserInfo(user, pass))
//	}
func (d DefaultDriver) Dial(ctx context.Context, name string, c ConnConfig, extra ...nats.Option) (*nats.Conn, error) {
	cctx := log.WithFields(ctx, log.String("url", c.URL), log.String("name", name))
	log.Debug(cctx, log.TagAppDef, "creating nats connection", func() []log.Field {
		return []log.Field{log.String("name", c.Name)}
	})
	opts, err := d.Options(cctx, c)
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "nats: create connection failed")
		return nil, errutil.Explain(err, "failed to create nats connection: %s", c.URL)
	}
	nc, err := nats.Connect(c.URL, append(opts, extra...)...)
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "nats connect failed", log.String("url", c.URL))
		return nil, errutil.Explain(err, "failed to connect nats: %s", c.URL)
	}
	if c.Ping && !nc.IsConnected() {
		err := errutil.Explain(nil, "nats: connection is not established")
		log.Error(cctx, log.TagAppDef, err, "nats: check connectivity at startup failed")
		_ = nc.Drain()
		return nil, errutil.Explain(err, "nats: startup connectivity check failed: %s", c.URL)
	}
	log.Info(cctx, log.TagAppDef, "create nats connection success")
	return nc, nil
}

// CreateConn dials NATS with the base options only. Governance is not applied
// here: it belongs to the direction beans, which own their chains.
func (d DefaultDriver) CreateConn(ctx context.Context, name string, c ConnConfig, _ *governance.Runtime) (*nats.Conn, error) {
	return d.Dial(ctx, name, c)
}

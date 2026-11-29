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

// driver.go is the "construction seam" concept of this starter: the Driver
// interface + the bundled DefaultDriver, which owns full client assembly
// (ClientOptions, authentication — mTLS / token — TLS, pulsar.NewClient and the
// optional startup probe). It mirrors starter-kafka's driver.go.

package StarterPulsar

import (
	"context"

	"github.com/apache/pulsar-client-go/pulsar"
	"go-spring.org/cloud/governance"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a Pulsar client (a pulsar.Client). It
// is an OPTIONAL CONTAINER BEAN: a company or umbrella starter may provide its
// own Driver bean (its constructor returns StarterPulsar.Driver); when none is
// present, the starter registers the bundled [DefaultDriver] as the default
// Driver bean (OnMissingBean), so the injected parameter is never nil. A custom
// driver is a bean, so it may inject the configuration/beans it needs — e.g.
// company config bound from a properties file at wiring time.
//
// CreateClient returns the client COMPLETE: dialed, probed when configured, and
// logged. Governance is not attached here: it belongs to the direction beans,
// which own their chains. [DefaultDriver] is the base: a company driver embeds
// it and calls [DefaultDriver.Dial].
//
// center supplies the container's service-governance capabilities (see
// [governance.Runtime]); it is one object rather than a parameter per
// capability so this interface — which every company driver implements — stays
// stable as capabilities are added. A driver that has no use for one of its
// authorities simply ignores it.
//
// At most one Driver bean is expected per process; every client under
// ${spring.messaging.publisher|consumer} is built through it, and per-instance
// differences are expressed through [PublisherConfig] / [ConsumerConfig].
type Driver interface {
	CreateClient(ctx context.Context, name string, c ConnConfig, runtime *governance.Runtime) (pulsar.Client, error)
}

// DefaultDriver is the base driver. It owns the generic client assembly —
// ClientOptions, authentication (mTLS / token), TLS, pulsar.NewClient, the
// optional startup probe and the construction logs — and is meant to be
// composed, not rewritten.
//
// The SDK keeps its own logger: pulsar's log.Logger interface has no caller and
// is swapped wholesale, so there is nothing to adapt faithfully. Its lines go to
// the SDK's sink outside go-spring's log pipeline.
type DefaultDriver struct{}

// Dial builds and probes a pulsar.Client from the connection-level
// configuration. A custom driver composes it:
//
//	func (d CorpDriver) CreateClient(ctx context.Context, name string, c ConnConfig, rt *governance.Runtime) (pulsar.Client, error) {
//		return d.DefaultDriver.Dial(ctx, name, c)
//	}
func (d DefaultDriver) Dial(ctx context.Context, name string, c ConnConfig) (pulsar.Client, error) {
	cctx := log.WithFields(ctx, log.String("url", c.URL), log.String("name", name))
	log.Debug(cctx, log.TagAppDef, "creating pulsar client", func() []log.Field {
		return []log.Field{log.Bool("ping", c.Ping)}
	})
	opts := pulsar.ClientOptions{
		URL:                        c.URL,
		OperationTimeout:           c.OperationTimeout,
		ConnectionTimeout:          c.ConnectionTimeout,
		TLSTrustCertsFilePath:      c.TLSTrustCertsFilePath,
		TLSCertificateFile:         c.TLSCertFile,
		TLSKeyFilePath:             c.TLSKeyFile,
		TLSAllowInsecureConnection: c.TLSAllowInsecure,
		TLSValidateHostname:        c.TLSValidateHostname,
	}

	// Authentication: prefer mTLS (cert+key) if both are set, else token.
	switch {
	case c.TLSCertFile != "" && c.TLSKeyFile != "":
		opts.Authentication = pulsar.NewAuthenticationTLS(c.TLSCertFile, c.TLSKeyFile)
	case c.Token != "" && c.TokenFromFile:
		opts.Authentication = pulsar.NewAuthenticationTokenFromFile(c.Token)
	case c.Token != "":
		opts.Authentication = pulsar.NewAuthenticationToken(c.Token)
	}

	cl, err := pulsar.NewClient(opts)
	if err != nil {
		log.Error(cctx, log.TagAppDef, err, "pulsar: create client failed")
		return nil, errutil.Explain(err, "failed to create pulsar client: %s", c.URL)
	}
	if c.Ping {
		if _, err = cl.TopicPartitions(c.HealthCheckTopic); err != nil {
			log.Error(cctx, log.TagAppDef, err, "pulsar: ping failed", log.String("topic", c.HealthCheckTopic))
			cl.Close()
			return nil, errutil.Explain(err, "pulsar broker probe failed on %s (topic=%s)", c.URL, c.HealthCheckTopic)
		}
	}
	log.Info(cctx, log.TagAppDef, "create pulsar client success")
	return cl, nil
}

// CreateClient dials with the base configuration. Governance is not attached
// here: it belongs to the direction beans, which own their chains.
func (d DefaultDriver) CreateClient(ctx context.Context, name string, c ConnConfig, _ *governance.Runtime) (pulsar.Client, error) {
	return d.Dial(ctx, name, c)
}

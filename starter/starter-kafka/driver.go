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
// (SASL/TLS/hooks/producer opts + kgo.NewClient). It mirrors starter-redigo's
// driver.go.

package StarterKafka

import (
	"context"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
	"github.com/twmb/franz-go/plugin/kotel"
	"go-spring.org/cloud/governance"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a Kafka client (a *kgo.Client). It is
// an OPTIONAL CONTAINER BEAN: a company or umbrella starter may provide its own
// Driver bean (its constructor returns StarterKafka.Driver); when none is
// present, the starter registers the bundled [DefaultDriver] as the default
// Driver bean (OnMissingBean), so the injected parameter is never nil. A custom
// driver is a bean, so it may inject the configuration/beans
// it needs — e.g. company config bound from a properties file at wiring time.
//
// The two directions are assembled separately: a publisher client carries no
// consumer group/topics, and a consumer client fixes group + topics at
// construction (a franz-go reality). Each method returns the client COMPLETE:
// dialed, probed when configured, and logged. name is the instance name, used by
// the construction logs.
//
// [DefaultDriver] is the base: a company driver embeds it, takes
// [DefaultDriver.BaseOptions], appends its own options and calls
// [DefaultDriver.Dial].
//
// runtime supplies the container's service-governance capabilities (see
// [governance.Runtime]). The bundled default ignores it — governance is applied
// one step up, by the direction bean that owns the returned client — but it
// stays in the interface so company drivers that need it keep a stable seam.
//
// At most one Driver bean is expected per process; every client under
// ${spring.messaging.publisher|consumer} is built through it, and per-instance
// differences are expressed through [PublisherConfig] / [ConsumerConfig].
type Driver interface {
	CreatePublisherClient(ctx context.Context, name string, c PublisherConfig, runtime *governance.Runtime) (*kgo.Client, error)
	CreateConsumerClient(ctx context.Context, name string, c ConsumerConfig, runtime *governance.Runtime) (*kgo.Client, error)
}

// DefaultDriver is the base driver. It owns the complete generic assembly —
// options, connect, the startup probe and construction logging — and is meant to
// be composed, not rewritten.
type DefaultDriver struct{}

// BaseOptions assembles the options both directions share: seed brokers, the
// kotel trace/metric hooks, the log bridge, SASL and TLS. A custom driver
// appends its own options after these and calls [DefaultDriver.Dial].
func (d DefaultDriver) BaseOptions(ctx context.Context, c ConnConfig) ([]kgo.Opt, error) {
	kt := kotel.NewKotel(
		kotel.WithTracer(kotel.NewTracer()),
		kotel.WithMeter(kotel.NewMeter()),
	)
	opts := []kgo.Opt{
		kgo.SeedBrokers(strings.Split(c.Brokers, ",")...),
		kgo.WithHooks(kt.Hooks()...),
	}
	if c.SASL.Enabled {
		mech, err := saslMechanism(c.SASL)
		if err != nil {
			return nil, err
		}
		opts = append(opts, kgo.SASL(mech))
	}
	if c.TLS.Enabled {
		tc, err := c.TLS.BuildClient()
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kafka: build TLS failed")
			return nil, errutil.Explain(err, "kafka: build TLS")
		}
		opts = append(opts, kgo.DialTLSConfig(tc))
	}
	return opts, nil
}

// Dial gives a ready client from fully assembled options (the base options plus
// whatever the caller appended): kgo.NewClient, the optional startup probe and
// the construction logs. A custom driver composes it:
//
//	opts, _ := d.BaseOptions(ctx, c.ConnConfig)
//	opts = append(opts, myOption)
//	return d.Dial(ctx, name, c.Brokers, opts, c.Ping, c.PingTimeout)
func (d DefaultDriver) Dial(ctx context.Context, name, brokers string, opts []kgo.Opt, ping bool, pingTimeout time.Duration) (*kgo.Client, error) {
	log.Debug(ctx, log.TagAppDef, "creating kafka client", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("brokers", brokers)}
	})
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "kafka: create client failed")
		return nil, errutil.Explain(err, "failed to create kafka client: %s", brokers)
	}
	if ping {
		pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
		defer cancel()
		if err := cl.Ping(pingCtx); err != nil {
			log.Error(ctx, log.TagAppDef, err, "kafka: ping failed")
			cl.Close()
			return nil, errutil.Explain(err, "failed to ping kafka: %s", brokers)
		}
	}
	log.Info(ctx, log.TagAppDef, "create kafka client success", log.String("name", name), log.String("brokers", brokers))
	return cl, nil
}

// CreatePublisherClient creates the producer client. Producer durability is a
// property of "publish", not a knob: require all in-sync replicas and keep
// franz-go's idempotent write (its default batch/compression settings apply).
func (d DefaultDriver) CreatePublisherClient(ctx context.Context, name string, c PublisherConfig, runtime *governance.Runtime) (*kgo.Client, error) {
	opts, err := d.BaseOptions(ctx, c.ConnConfig)
	if err != nil {
		return nil, err
	}
	opts = append(opts, kgo.RequiredAcks(kgo.AllISRAcks()))
	_ = runtime // governance is applied by the direction bean, one step up
	return d.Dial(ctx, name, c.Brokers, opts, c.Ping, c.PingTimeout)
}

// CreateConsumerClient creates the consumer client. Group and topics are
// fixed here, at construction — a franz-go client's consumer group and topics
// cannot change afterwards. Offsets are committed only when a record is
// explicitly MARKED: a record the governance layer refused is never committed,
// so it is redelivered instead of silently lost.
func (d DefaultDriver) CreateConsumerClient(ctx context.Context, name string, c ConsumerConfig, runtime *governance.Runtime) (*kgo.Client, error) {
	opts, err := d.BaseOptions(ctx, c.ConnConfig)
	if err != nil {
		return nil, err
	}
	opts = append(opts,
		kgo.ConsumerGroup(c.Group),
		kgo.ConsumeTopics(c.Topics...),
		kgo.AutoCommitMarks(),
	)
	_ = runtime // governance is applied by the direction bean, one step up
	return d.Dial(ctx, name, c.Brokers, opts, c.Ping, c.PingTimeout)
}

// saslMechanism builds the franz-go SASL mechanism from the configuration.
func saslMechanism(c SASLConfig) (sasl.Mechanism, error) {
	switch strings.ToLower(c.Mechanism) {
	case "", "plain":
		return plain.Auth{User: c.Username, Pass: c.Password}.AsMechanism(), nil
	case "scram-sha-256":
		return scram.Auth{User: c.Username, Pass: c.Password}.AsSha256Mechanism(), nil
	case "scram-sha-512":
		return scram.Auth{User: c.Username, Pass: c.Password}.AsSha512Mechanism(), nil
	default:
		return nil, errutil.Explain(nil, "unsupported kafka sasl mechanism: %q", c.Mechanism)
	}
}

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
// direction's Driver composes: the shared options (seeds, broker metric hooks,
// SASL, TLS), the client dial, and the optional startup probe. The Driver interface
// and its default implementation belong to producer and consumer — a company
// may replace either side independently — but neither side re-implements how a
// franz-go client is assembled.

package common

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
	"github.com/twmb/franz-go/plugin/kotel"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// brokerMetrics exposes only the broker-level hooks of kotel's meter
// (connections and bytes on the wire). kotel's tracer and its per-record
// produce/fetch counters are left out: the framework's messaging operations
// already emit one span and one set of metrics per call.
type brokerMetrics struct{ m *kotel.Meter }

func (b brokerMetrics) OnBrokerConnect(meta kgo.BrokerMetadata, d time.Duration, conn net.Conn, err error) {
	b.m.OnBrokerConnect(meta, d, conn, err)
}

func (b brokerMetrics) OnBrokerDisconnect(meta kgo.BrokerMetadata, conn net.Conn) {
	b.m.OnBrokerDisconnect(meta, conn)
}

func (b brokerMetrics) OnBrokerWrite(meta kgo.BrokerMetadata, key int16, n int, writeWait, timeToWrite time.Duration, err error) {
	b.m.OnBrokerWrite(meta, key, n, writeWait, timeToWrite, err)
}

func (b brokerMetrics) OnBrokerRead(meta kgo.BrokerMetadata, key int16, n int, readWait, timeToRead time.Duration, err error) {
	b.m.OnBrokerRead(meta, key, n, readWait, timeToRead, err)
}

// BaseOptions assembles the options both directions share: seed brokers, the
// kotel broker-level metric hooks, SASL and TLS. A direction's Driver appends
// its own options (the produce acks or the consumer group/topics) and calls
// [Dial].
func BaseOptions(ctx context.Context, c ConnConfig) ([]kgo.Opt, error) {
	opts := []kgo.Opt{
		kgo.SeedBrokers(strings.Split(c.Brokers, ",")...),
		kgo.WithHooks(brokerMetrics{m: kotel.NewMeter()}),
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
// whatever the direction appended): kgo.NewClient and the construction logs. It
// does not probe — the direction's bean constructor probes after the Driver
// returns.
func Dial(ctx context.Context, name, brokers string, opts []kgo.Opt) (*kgo.Client, error) {
	log.Debug(ctx, log.TagAppDef, "creating kafka client", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("brokers", brokers)}
	})
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "kafka: create client failed")
		return nil, errutil.Explain(err, "failed to create kafka client: %s", brokers)
	}
	return cl, nil
}

// Probe runs the optional startup probe in the starter's bean construction
// path, AFTER the driver has returned the complete client. When Ping is off it
// is a no-op. On failure it closes the just-built client and returns the
// explained error, so a half-configured broker never reaches first use.
func Probe(ctx context.Context, cl *kgo.Client, c ConnConfig) error {
	if !c.Ping {
		return nil
	}
	pingCtx, cancel := context.WithTimeout(ctx, c.PingTimeout)
	defer cancel()
	if err := cl.Ping(pingCtx); err != nil {
		log.Error(ctx, log.TagAppDef, err, "kafka: ping failed")
		cl.Close()
		return errutil.Explain(err, "failed to ping kafka: %s", c.Brokers)
	}
	return nil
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

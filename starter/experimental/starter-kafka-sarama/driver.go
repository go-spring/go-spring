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
// (version/SASL/TLS/producer opts + sarama.NewClient). It mirrors
// starter-kafka's driver.go.

package StarterKafkaSarama

import (
	"context"
	"strings"

	"github.com/IBM/sarama"
	"go-spring.org/cloud/governance"
	observability "go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a Kafka client (a sarama.Client). It is
// an OPTIONAL CONTAINER BEAN: a company or umbrella starter may provide its own
// Driver bean (its constructor returns StarterKafkaSarama.Driver); when none is
// present, starter-kafka-sarama falls back to the bundled [DefaultDriver] inside
// client assembly. A custom driver is a bean, so it may inject the
// configuration/beans it needs — e.g. company config bound from a properties
// file at wiring time.
//
// CreateClient returns the client COMPLETE. Kafka-sarama exposes the raw
// sarama.Client as its bean (no wrapper type), so the driver both builds it and
// attaches its governance: center supplies the container's service-governance
// capabilities (see [governance.Runtime]), and the driver indexes the
// executor it yields, keyed by the returned client, so the WrapSyncProducer /
// Consume seams can resolve it later. Nothing patches the client afterwards — a
// custom driver is expected to attach the executor from the center it is handed the
// same way (see AttachGovernance).
//
// center is one object rather than a parameter per capability so this interface —
// which every company driver implements — stays stable as capabilities are
// added. A driver that has no use for one of its authorities simply ignores it.
//
// At most one Driver bean is expected per process; every client under
// ${spring.kafka-sarama} is built through it, and per-instance differences are
// expressed through [Config].
type Driver interface {
	CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (sarama.Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct {
	Observe observability.Metrics
}

// CreateClient creates a new sarama.Client from the provided configuration. It
// owns full client assembly — the Kafka version negotiation, SASL mechanism,
// TLS transport and producer options — and, the moment the client is built,
// attaches its resilience executor from center (see AttachGovernance), so the driver
// returns a client that is complete. The startup broker-validation is the
// starter's lifecycle concern and runs afterwards (see newClient in client.go).
func (d DefaultDriver) CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (sarama.Client, error) {
	cfg := sarama.NewConfig()
	if c.Version != "" {
		v, err := sarama.ParseKafkaVersion(c.Version)
		if err != nil {
			return nil, errutil.Explain(err, "invalid kafka version: %s", c.Version)
		}
		cfg.Version = v
	}
	cfg.Producer.Return.Successes = true
	cfg.Consumer.Offsets.Initial = sarama.OffsetOldest

	if c.SASL.Enabled {
		if err := applySASL(cfg, c.SASL); err != nil {
			return nil, err
		}
	}

	if c.TLS.Enabled {
		tc, err := c.TLS.BuildClient()
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kafka sarama: build TLS failed")
			return nil, errutil.Explain(err, "kafka: build TLS")
		}
		cfg.Net.TLS.Enable = true
		cfg.Net.TLS.Config = tc
	}

	if err := applyProducer(cfg, c.Producer); err != nil {
		return nil, err
	}

	cl, err := sarama.NewClient(strings.Split(c.Brokers, ","), cfg)
	if err != nil {
		return nil, err
	}
	// Assemble fully here: attach the resilience executor to the client we just
	// built, so there is no later patching step for the container to remember.
	AttachObserver(cl, c.Brokers, d.Observe)
	return cl, nil
}

// applySASL configures cfg.Net.SASL fields for the requested mechanism.
// Unsupported mechanisms return an explicit error rather than silently
// falling back to PLAIN.
func applySASL(cfg *sarama.Config, c SASLConfig) error {
	cfg.Net.SASL.Enable = true
	cfg.Net.SASL.User = c.Username
	cfg.Net.SASL.Password = c.Password
	switch strings.ToLower(c.Mechanism) {
	case "", "plain":
		cfg.Net.SASL.Mechanism = sarama.SASLTypePlaintext
	case "scram-sha-256":
		cfg.Net.SASL.Mechanism = sarama.SASLTypeSCRAMSHA256
		cfg.Net.SASL.SCRAMClientGeneratorFunc = scramSHA256Generator
	case "scram-sha-512":
		cfg.Net.SASL.Mechanism = sarama.SASLTypeSCRAMSHA512
		cfg.Net.SASL.SCRAMClientGeneratorFunc = scramSHA512Generator
	default:
		return errutil.Explain(nil, "unsupported kafka sasl mechanism: %q", c.Mechanism)
	}
	return nil
}

// applyProducer translates ProducerConfig into cfg.Producer fields.
func applyProducer(cfg *sarama.Config, c ProducerConfig) error {
	if c.Compression != "" {
		codec, err := compressionCodec(c.Compression)
		if err != nil {
			return err
		}
		cfg.Producer.Compression = codec
	}
	switch strings.ToLower(c.RequiredAcks) {
	case "", "all":
		cfg.Producer.RequiredAcks = sarama.WaitForAll
	case "leader":
		cfg.Producer.RequiredAcks = sarama.WaitForLocal
	case "none":
		cfg.Producer.RequiredAcks = sarama.NoResponse
	default:
		return errutil.Explain(nil, "unsupported kafka required-acks: %q", c.RequiredAcks)
	}
	return nil
}

// compressionCodec maps a codec name to a sarama.CompressionCodec.
func compressionCodec(name string) (sarama.CompressionCodec, error) {
	switch strings.ToLower(name) {
	case "none":
		return sarama.CompressionNone, nil
	case "gzip":
		return sarama.CompressionGZIP, nil
	case "snappy":
		return sarama.CompressionSnappy, nil
	case "lz4":
		return sarama.CompressionLZ4, nil
	case "zstd":
		return sarama.CompressionZSTD, nil
	default:
		return sarama.CompressionNone, errutil.Explain(nil, "unsupported kafka compression: %q", name)
	}
}

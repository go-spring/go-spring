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

package StarterKafkaConsumer

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/traffic"
)

// TestInboundMiddlewareRunsHandler pins that a delivery runs through the
// consumer's inbound handle and reaches the handler.
func TestInboundMiddlewareRunsHandler(t *testing.T) {
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	inb, err := inbound.Over("kafka", "kafka:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	c := &Consumer{inb: inb, prop: traffic.NewDefaultPropagator(traffic.DefaultBinding())}
	ran := false
	err = inbound.Chain(func(context.Context) error {
		ran = true
		return nil
	}, c.inboundMiddleware(&kgo.Record{Topic: "t"}))(context.Background())
	if err != nil || !ran {
		t.Fatalf("consume: err=%v ran=%v", err, ran)
	}
}

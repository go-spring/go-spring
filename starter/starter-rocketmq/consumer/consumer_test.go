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

package StarterRocketMQConsumer

import (
	"context"
	"errors"
	"testing"

	"github.com/apache/rocketmq-client-go/v2/consumer"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	inboundobserve "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/traffic"
)

// TestConsumeResultOf pins the consume outcome mapping: success acks; a
// handler failure asks for redelivery and carries its error; a governance
// refusal asks for redelivery WITHOUT reporting an error, so a busy instance is
// not mistaken for a poisoned message.
func TestConsumeResultOf(t *testing.T) {
	if got, err := consumeResultOf(nil); got != consumer.ConsumeSuccess || err != nil {
		t.Fatalf("nil => (%v, %v), want (ConsumeSuccess, nil)", got, err)
	}
	boom := errors.New("boom")
	if got, err := consumeResultOf(boom); got != consumer.ConsumeRetryLater || !errors.Is(err, boom) {
		t.Fatalf("handler error => (%v, %v), want (ConsumeRetryLater, boom)", got, err)
	}

	// A real refusal: hold the bulkhead's only slot, then admit a second request.
	factories, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admission.NewManager(factories)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Apply(admission.Settings{Rules: []admission.Rule{{
		Service: "rocketmq:svc",
		Policy:  admission.Policy{MaxConcurrent: 1},
	}}}); err != nil {
		t.Fatal(err)
	}
	inb, err := inbound.Over("rocketmq", "rocketmq:svc", m, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	op := inboundobserve.MessagingServerOp(context.Background(),
		traffic.NewDefaultPropagator(traffic.DefaultBinding()), "rocketmq", "process", "t")

	started := make(chan struct{})
	release := make(chan struct{})
	go func() {
		_ = inb.Run(context.Background(), op, func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	rerr := inb.Run(context.Background(), op, func(context.Context) error { return nil })
	close(release)

	var ref *inbound.Refusal
	if !errors.As(rerr, &ref) {
		t.Fatalf("second request must be refused, got %v", rerr)
	}
	if got, cerr := consumeResultOf(rerr); got != consumer.ConsumeRetryLater || cerr != nil {
		t.Fatalf("refusal => (%v, %v), want (ConsumeRetryLater, nil)", got, cerr)
	}
}

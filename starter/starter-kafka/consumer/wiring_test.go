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
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/gs"
)

// fakeDriver builds a lazy franz-go consumer without touching a broker.
type fakeDriver struct{}

func (fakeDriver) CreateConsumerClient(context.Context, string, ConsumerConfig, *inbound.Runtime) (*kgo.Client, error) {
	return kgo.NewClient(kgo.SeedBrokers("127.0.0.1:1"), kgo.ConsumerGroup("g"), kgo.ConsumeTopics("t"))
}

// TestWiringRegistersConsumerAndHealth pins the Module's bean names and TagArg
// pairing: the server bean is named messaging.consumer.<name> and its health
// indicator resolves it by that full name.
func TestWiringRegistersConsumerAndHealth(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.messaging.consumer.a.backend", "kafka")
		app.Property("spring.messaging.consumer.a.brokers", "127.0.0.1:1")
		app.Property("spring.messaging.consumer.a.group", "g")
		app.Property("spring.messaging.consumer.a.topics", "t")
		app.Property("spring.messaging.consumer.a.driver", "fake")
		app.Provide(func() Driver { return fakeDriver{} }).Name("fake")
		app.Provide(func() messaging.Handler {
			return messaging.HandlerFunc(func(context.Context, string, *messaging.Message) error { return nil })
		})
	}).RunTest(t, func(ts *struct {
		Sub *Consumer         `autowire:"messaging.consumer.a"`
		Ind *health.Indicator `autowire:"kafka-consumer:a"`
	}) {
		if ts.Sub == nil {
			t.Fatal("consumer bean messaging.consumer.a is missing")
		}
		if ts.Ind == nil || ts.Ind.Name != "kafka-consumer:a" {
			t.Fatalf("health indicator = %#v, want kafka-consumer:a", ts.Ind)
		}
		// The probe must reach the consumer (a nil target panics).
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = ts.Ind.Probe(ctx)
	})
}

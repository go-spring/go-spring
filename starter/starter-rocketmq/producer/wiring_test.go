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

package StarterRocketMQProducer

import (
	"context"
	"testing"
	"time"

	rocketmq "github.com/apache/rocketmq-client-go/v2"
	"github.com/apache/rocketmq-client-go/v2/producer"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-rocketmq/common"
)

// fakeProducer embeds the SDK interface and only implements Shutdown, which
// the publisher's Close path calls.
type fakeProducer struct{ rocketmq.Producer }

func (fakeProducer) Shutdown() error { return nil }

type fakeDriver struct{}

func (fakeDriver) CreateProducer(context.Context, string, common.ConnConfig, *outbound.Runtime, ...producer.Option) (rocketmq.Producer, error) {
	return fakeProducer{}, nil
}

// TestWiringRegistersPublisherAndHealth pins the Module's bean names and
// TagArg pairing: the publisher and its health indicator both resolve.
func TestWiringRegistersPublisherAndHealth(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.messaging.publisher.a.backend", "rocketmq")
		app.Property("spring.messaging.publisher.a.name-servers", "127.0.0.1:9876")
		app.Property("spring.messaging.publisher.a.driver", "fake")
		app.Provide(func() Driver { return fakeDriver{} }).Name("fake")
	}).RunTest(t, func(ts *struct {
		Pub messaging.Publisher `autowire:"a"`
		Ind *health.Indicator   `autowire:"rocketmq-producer:a"`
	}) {
		if ts.Pub == nil {
			t.Fatal("publisher bean a is missing")
		}
		if ts.Ind == nil || ts.Ind.Name != "rocketmq-producer:a" {
			t.Fatalf("health indicator = %#v, want rocketmq-producer:a", ts.Ind)
		}
		// The probe must reach the publisher (a nil target panics).
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = ts.Ind.Probe(ctx)
	})
}

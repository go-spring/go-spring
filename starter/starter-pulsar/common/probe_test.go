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

package common

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/apache/pulsar-client-go/pulsar"
)

// fakePulsarClient is a stand-in for the client bean; TopicPartitions/Close let
// tests observe the starter startup probe without a broker.
type fakePulsarClient struct {
	pulsar.Client
	probeTopic string
	probeErr   error
	closed     bool
}

func (c *fakePulsarClient) TopicPartitions(topic string) ([]string, error) {
	c.probeTopic = topic
	if c.probeErr != nil {
		return nil, c.probeErr
	}
	return []string{topic}, nil
}

func (c *fakePulsarClient) Close() { c.closed = true }

// TestProbeClient covers the starter-side startup probe: off is a no-op, success
// looks up the health topic and leaves the client open, and failure closes the
// just-built client and returns the explained error.
func TestProbeClient(t *testing.T) {
	const topic = "persistent://public/default/__health_check"
	base := ConnConfig{URL: "pulsar://127.0.0.1:6650", HealthCheckTopic: topic}

	// Ping off: neither the lookup nor Close runs.
	off := &fakePulsarClient{}
	if err := Probe(context.Background(), "n", off, base); err != nil {
		t.Fatalf("probe off must be a no-op: %v", err)
	}
	if off.probeTopic != "" || off.closed {
		t.Fatalf("probe off touched the client: topic=%q closed=%v", off.probeTopic, off.closed)
	}

	// Ping on, broker reachable: lookup happens, client stays open.
	ok := &fakePulsarClient{}
	c := base
	c.Ping = true
	if err := Probe(context.Background(), "n", ok, c); err != nil {
		t.Fatalf("probe must pass on a reachable broker: %v", err)
	}
	if ok.probeTopic != topic || ok.closed {
		t.Fatalf("probe did not run cleanly: topic=%q closed=%v", ok.probeTopic, ok.closed)
	}

	// Ping on, broker unreachable: the looked-up client is closed and the error
	// carries the probe context.
	bad := &fakePulsarClient{probeErr: errors.New("dial refused")}
	err := Probe(context.Background(), "n", bad, c)
	if err == nil || !strings.Contains(err.Error(), "pulsar broker probe failed") {
		t.Fatalf("probe failure not explained: %v", err)
	}
	if !bad.closed {
		t.Fatal("probe failure must close the just-built client")
	}
}

func TestServiceLabelRedactsURL(t *testing.T) {
	got := ServiceLabel("pulsar://u:secret@h:6650")
	if got != "pulsar:pulsar://u:xxxxx@h:6650" {
		t.Fatalf("unexpected label %q", got)
	}
}

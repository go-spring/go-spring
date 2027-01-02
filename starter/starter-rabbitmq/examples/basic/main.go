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

package main

import (
	"context"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-rabbitmq/consumer"
	StarterRabbitMQProducer "go-spring.org/starter-rabbitmq/producer"
	"go-spring.org/stdlib/errutil"
)

const (
	queueName    = "hello"
	inboundQueue = "hello-inbound"
)

type recvHandler struct {
	received chan<- string
}

func (h *recvHandler) Handle(_ context.Context, topic string, m *messaging.Message) error {
	if topic == inboundQueue {
		select {
		case h.received <- string(m.Payload):
		default:
		}
	}
	return nil
}

type Service struct {
	Pub *StarterRabbitMQProducer.Publisher `autowire:"a"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	received := make(chan string, 4)
	gs.Provide(&recvHandler{received: received}).As[messaging.Handler]()
	gs.Provide(&Service{})

	smoke.Run(func(ctx context.Context, ts *struct {
		Service *Service `autowire:""`
	}) {
		runTest(ctx, ts, received)
	})
}

// publish declares the queue and sends a message onto it on the RAW connection.
// This example demonstrates AMQP itself (exchanges, QoS, manual acks), so it
// stays on the raw escape hatch: no messaging declaration, governance or
// observability applies here. Use the messaging Publisher bean for the governed path.
func (s *Service) publish(ctx context.Context, body string) error {
	ch, err := s.Pub.Conn().Channel()
	if err != nil {
		return err
	}
	defer ch.Close()
	if _, err = ch.QueueDeclare(queueName, false, false, false, false, nil); err != nil {
		return err
	}
	return ch.PublishWithContext(ctx, "", queueName, false, false, amqp.Publishing{
		ContentType: "text/plain",
		Body:        []byte(body),
	})
}

// consume declares the queue and pulls a single message from it. A raw ch.Get
// pull is not part of the instrumented driver path, so it runs unobserved here.
func (s *Service) consume() (string, error) {
	ch, err := s.Pub.Conn().Channel()
	if err != nil {
		return "", err
	}
	defer ch.Close()
	if _, err = ch.QueueDeclare(queueName, false, false, false, false, nil); err != nil {
		return "", err
	}
	msg, ok, err := ch.Get(queueName, true)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	return string(msg.Body), nil
}

// getWithTimeout pulls one message from queue, retrying until it arrives so
// runTest can never hang.
func getWithTimeout(ch *amqp.Channel, queue string, autoAck bool, timeout time.Duration) amqp.Delivery {
	var msg amqp.Delivery
	smoke.Retry(func() error {
		m, ok, err := ch.Get(queue, autoAck)
		if err != nil {
			return err
		}
		if !ok {
			return errutil.Explain(nil, "no message on queue %q", queue)
		}
		msg = m
		return nil
	}, timeout, "get from "+queue)
	return msg
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}, received <-chan string) {
	s := ts.Service

	// Feature 1: Default-exchange publish/consume on queue "hello".
	// Purge first so a leftover message from a previous run cannot poison this test.
	if ch, err := s.Pub.Conn().Channel(); err == nil {
		_, _ = ch.QueueDeclare(queueName, false, false, false, false, nil)
		_, _ = ch.QueuePurge(queueName, false)
		_ = ch.Close()
	}
	if err := s.publish(ctx, "value"); err != nil {
		smoke.Fail("PUBLISH failed: %v", err)
	}
	body, err := s.consume()
	if err != nil || body != "value" {
		smoke.Fail("CONSUME failed: err=%v, body=%v", err, body)
	}

	// Feature 2: Direct exchange + routing key binding.
	// Declare an auto-delete direct exchange, bind an auto-delete queue with
	// routing key "info", publish "routed", and read it back.
	routedBody, err := runDirectExchange(ctx, s)
	if err != nil || routedBody != "routed" {
		smoke.Fail("DIRECT EXCHANGE failed: err=%v, routed_body=%v", err, routedBody)
	}

	// Feature 3: QoS + manual ack.
	// Set channel prefetch to 1, consume with autoAck=false, then explicitly ack.
	ackedBody, err := runQosManualAck(ctx, s)
	if err != nil || ackedBody != "ack-me" {
		smoke.Fail("QOS/ACK failed: err=%v, acked_body=%v", err, ackedBody)
	}

	// Feature 4: managed Publisher.Publish (governed + observed path; emits OTel span).
	if err := s.Pub.Publish(ctx, queueName, &messaging.Message{Payload: []byte("governed")}); err != nil {
		smoke.Fail("managed PUBLISH failed: %v", err)
	}
	govBody, err := s.consume()
	if err != nil || govBody != "governed" {
		smoke.Fail("managed CONSUME failed: %v, body=%v", err, govBody)
	}

	// Feature 5: managed consumer (governed inbound path, registered by the
	// starter's messaging.consumer.<name> entry and its health indicator).
	if ch, err := s.Pub.Conn().Channel(); err == nil {
		_, _ = ch.QueueDeclare(inboundQueue, false, false, false, false, nil)
		_, _ = ch.QueuePurge(inboundQueue, false)
		_ = ch.Close()
	}
	if err := s.Pub.Publish(ctx, inboundQueue, &messaging.Message{Payload: []byte("inbound")}); err != nil {
		smoke.Fail("inbound PUBLISH failed: %v", err)
	}
	select {
	case body := <-received:
		if body != "inbound" {
			smoke.Fail("inbound CONSUME mismatch: body=%q", body)
		}
	case <-time.After(5 * time.Second):
		smoke.Fail("inbound CONSUME timed out")
	}

}

// runDirectExchange demonstrates a direct exchange bound to a queue with a
// routing key. Both the exchange and the queue are auto-deleted so the
// example stays self-contained.
func runDirectExchange(ctx context.Context, s *Service) (string, error) {
	ch, err := s.Pub.Conn().Channel()
	if err != nil {
		return "", err
	}
	defer ch.Close()

	const exchange = "logs_direct"
	const routingKey = "info"

	if err := ch.ExchangeDeclare(exchange, "direct", false, true, false, false, nil); err != nil {
		return "", err
	}
	q, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		return "", err
	}
	if err := ch.QueueBind(q.Name, routingKey, exchange, false, nil); err != nil {
		return "", err
	}
	if err := ch.PublishWithContext(ctx, exchange, routingKey, false, false, amqp.Publishing{
		ContentType: "text/plain",
		Body:        []byte("routed"),
	}); err != nil {
		return "", err
	}
	msg := getWithTimeout(ch, q.Name, true, 2*time.Second)
	return string(msg.Body), nil
}

// runQosManualAck demonstrates channel prefetch (Qos) combined with manual
// ack: the consumer must explicitly acknowledge each delivery.
func runQosManualAck(ctx context.Context, s *Service) (string, error) {
	ch, err := s.Pub.Conn().Channel()
	if err != nil {
		return "", err
	}
	defer ch.Close()

	const queue = "hello_ack"
	if _, err := ch.QueueDeclare(queue, false, true, false, false, nil); err != nil {
		return "", err
	}
	// Drain any leftover messages from previous runs.
	if _, err := ch.QueuePurge(queue, false); err != nil {
		return "", err
	}
	// Only one unacknowledged message at a time.
	if err := ch.Qos(1, 0, false); err != nil {
		return "", err
	}
	if err := ch.PublishWithContext(ctx, "", queue, false, false, amqp.Publishing{
		ContentType: "text/plain",
		Body:        []byte("ack-me"),
	}); err != nil {
		return "", err
	}
	msg := getWithTimeout(ch, queue, false, 2*time.Second)
	if err := msg.Ack(false); err != nil {
		return "", errutil.Explain(err, "ack failed")
	}
	return string(msg.Body), nil
}

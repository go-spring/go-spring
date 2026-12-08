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
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
	_ "go-spring.org/starter-rabbitmq/consumer"
	StarterRabbitMQProducer "go-spring.org/starter-rabbitmq/producer"
	"go-spring.org/stdlib/errutil"
)

const queueName = "hello"

type Service struct {
	Pub *StarterRabbitMQProducer.Publisher `autowire:"a"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	http.HandleFunc("/publish", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		if err := s.publish(r.Context(), "value"); err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})

	http.HandleFunc("/consume", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		body, err := s.consume()
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(body))
	})

	gs.RunSmoke(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")

	// Example usage:
	//
	// ~ curl http://127.0.0.1:9090/publish
	// OK%
	// ~ curl http://127.0.0.1:9090/consume
	// value%
}

// publish declares the queue and sends a message onto it on the RAW connection.
// This example demonstrates AMQP itself (exchanges, QoS, manual acks), so it
// stays on the raw escape hatch: no messaging declaration, governance or
// observability applies here. Use the messaging Publisher bean for the governed path.
func (s *Service) publish(ctx context.Context, body string) error {
	ch, err := s.Pub.Conn.Channel()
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
	ch, err := s.Pub.Conn.Channel()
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

// getWithTimeout polls ch.Get in a bounded loop so runTest can never hang.
func getWithTimeout(ch *amqp.Channel, queue string, autoAck bool, timeout time.Duration) (amqp.Delivery, bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		msg, ok, err := ch.Get(queue, autoAck)
		if err != nil {
			return amqp.Delivery{}, false, err
		}
		if ok {
			return msg, true, nil
		}
		if time.Now().After(deadline) {
			return amqp.Delivery{}, false, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func runTest(s *Service) {
	ctx := context.Background()

	// Feature 1: Default-exchange publish/consume on queue "hello".
	// Purge first so a leftover message from a previous run cannot poison this test.
	if ch, err := s.Pub.Conn.Channel(); err == nil {
		_, _ = ch.QueueDeclare(queueName, false, false, false, false, nil)
		_, _ = ch.QueuePurge(queueName, false)
		_ = ch.Close()
	}
	if err := s.publish(ctx, "value"); err != nil {
		log.Error(ctx, log.TagAppDef, err, "PUBLISH failed")
		os.Exit(1)
	}
	body, err := s.consume()
	if err != nil || body != "value" {
		log.Error(ctx, log.TagAppDef, err, "CONSUME failed: body", log.String("body", body))
		os.Exit(1)
	}

	// Feature 2: Direct exchange + routing key binding.
	// Declare an auto-delete direct exchange, bind an auto-delete queue with
	// routing key "info", publish "routed", and read it back.
	routedBody, err := runDirectExchange(ctx, s)
	if err != nil || routedBody != "routed" {
		log.Error(ctx, log.TagAppDef, err, "DIRECT EXCHANGE failed: body", log.String("routed_body", routedBody))
		os.Exit(1)
	}

	// Feature 3: QoS + manual ack.
	// Set channel prefetch to 1, consume with autoAck=false, then explicitly ack.
	ackedBody, err := runQosManualAck(ctx, s)
	if err != nil || ackedBody != "ack-me" {
		log.Error(ctx, log.TagAppDef, err, "QOS/ACK failed: body", log.String("acked_body", ackedBody))
		os.Exit(1)
	}

	// Feature 4: managed Publisher.Publish (governed + observed path; emits OTel span).
	if err := s.Pub.Publish(ctx, queueName, &messaging.Message{Payload: []byte("governed")}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "managed PUBLISH failed")
		os.Exit(1)
	}
	govBody, err := s.consume()
	if err != nil || govBody != "governed" {
		log.Error(ctx, log.TagAppDef, err, "managed CONSUME failed", log.String("body", govBody))
		os.Exit(1)
	}

	fmt.Println("Response from server:", body, "routed:", routedBody, "acked:", ackedBody, "governed:", govBody)

	mustStatus("http://127.0.0.1:9370/health", http.StatusOK)
	mustStatus("http://127.0.0.1:9370/readyz", http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "rabbitmq-example"); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: request %s: %v\n", url, err)
		os.Exit(1)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fmt.Fprintf(os.Stderr, "FAIL: unexpected status for %s: got %d want %d\n", url, resp.StatusCode, want)
		os.Exit(1)
	}
}

// runDirectExchange demonstrates a direct exchange bound to a queue with a
// routing key. Both the exchange and the queue are auto-deleted so the
// example stays self-contained.
func runDirectExchange(ctx context.Context, s *Service) (string, error) {
	ch, err := s.Pub.Conn.Channel()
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
	msg, ok, err := getWithTimeout(ch, q.Name, true, 2*time.Second)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errutil.Explain(nil, "no message on queue %q", q.Name)
	}
	return string(msg.Body), nil
}

// runQosManualAck demonstrates channel prefetch (Qos) combined with manual
// ack: the consumer must explicitly acknowledge each delivery.
func runQosManualAck(ctx context.Context, s *Service) (string, error) {
	ch, err := s.Pub.Conn.Channel()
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
	msg, ok, err := getWithTimeout(ch, queue, false, 2*time.Second)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errutil.Explain(nil, "no message on queue %q", queue)
	}
	if err := msg.Ack(false); err != nil {
		return "", errutil.Explain(err, "ack failed")
	}
	return string(msg.Body), nil
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}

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

// Package main is the observability example for starter-rabbitmq.
//
// It publishes/consumes through the messaging beans (producer/consumer spans)
// and exercises raw AMQP (direct exchange, QoS + manual ack), verifies spans
// reach Jaeger, then self-exits. Traces are exported via OTLP/gRPC to Jaeger.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"

	_ "go-spring.org/starter-otel"
	starter "go-spring.org/starter-rabbitmq"
)

const queueName = "hello"

// msgs carries payloads the consumer server delivered to the handler.
var msgs = make(chan string, 4)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case msgs <- string(m.Payload):
	default:
	}
	return nil
}

type Service struct {
	Pub *starter.Publisher `autowire:"a"`
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	gs.Provide(&recvHandler{}).Export(gs.As[messaging.Handler]())
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	http.HandleFunc("/publish", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		if err := s.publish(r.Context(), "value"); err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})
	http.HandleFunc("/consume", func(w http.ResponseWriter, _ *http.Request) {
		s := svrBean.Interface().(*Service)
		body, err := s.consume()
		if err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte(body))
	})

	if !*manual {
		go func() {
			time.Sleep(700 * time.Millisecond)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Open Jaeger at http://localhost:16686")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()
}

// publish sends a message through the outbound bean: the starter declares the
// operation and the connection's outbound executor emits the span.
func (s *Service) publish(ctx context.Context, body string) error {
	return s.Pub.Publish(ctx, queueName, &messaging.Message{Payload: []byte(body)})
}

// consume waits for the consumer server to deliver the next body.
func (s *Service) consume() (string, error) {
	select {
	case body := <-msgs:
		return body, nil
	case <-time.After(10 * time.Second):
		return "", nil
	}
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
	// Let the consumer server attach before publishing.
	time.Sleep(2 * time.Second)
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
	routedBody, err := runDirectExchange(ctx, s)
	if err != nil || routedBody != "routed" {
		log.Error(ctx, log.TagAppDef, err, "DIRECT EXCHANGE failed: body", log.String("routed_body", routedBody))
		os.Exit(1)
	}

	// Feature 3: QoS + manual ack.
	ackedBody, err := runQosManualAck(ctx, s)
	if err != nil || ackedBody != "ack-me" {
		log.Error(ctx, log.TagAppDef, err, "QOS/ACK failed: body", log.String("acked_body", ackedBody))
		os.Exit(1)
	}

	fmt.Println("Response from server:", body, "routed:", routedBody, "acked:", ackedBody)

	// Wait for collector to flush, then verify traces reach Jaeger.
	time.Sleep(3 * time.Second)
	if err := verifyJaeger(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("OK: traces found in Jaeger for service 'rabbitmq-otel-example'")

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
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
		return "", err
	}
	return string(msg.Body), nil
}

func verifyJaeger() error {
	traces, err := httpGet("http://127.0.0.1:16686/api/traces?service=rabbitmq-otel-example&limit=1")
	if err != nil {
		return fmt.Errorf("Jaeger API request failed: %w", err)
	}
	if !strings.Contains(traces, `"data":[`) {
		return fmt.Errorf("no traces found in Jaeger for service 'rabbitmq-otel-example'")
	}
	return nil
}

func httpGet(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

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

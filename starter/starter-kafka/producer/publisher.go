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

// publisher.go is the outbound entity: one messaging.Publisher bean per
// ${spring.messaging.publisher.<name>} entry, over its own franz-go client. It
// is a client, not a server — only Publish and Close, no lifecycle.
//
// Publish is fully general: topic is the target topic, chosen per call,
// and the produce is synchronous so a produce error is returned to the caller.
// It routes through the client's InnerPublisher chain (GuardedProduceSync), which
// emits the span, metrics and access log; a kafka client has no seam for the
// resilience executor, so nothing throttles or retries here.

package StarterKafkaProducer

import (
	"context"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/starter-kafka/common"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

// flushTimeout bounds the Close-time flush of buffered records. It is a
// shutdown budget, not a probe one — the startup ping uses the `ping-timeout` key.
const flushTimeout = 10 * time.Second

// Publisher sends envelopes to topics chosen per call through its producing
// chain.
type Publisher struct {
	// kafka is the underlying franz-go client, reached only inside this
	// package: the chain's tail and the flush-on-close. It is NOT exported —
	// producing through it would bypass the chain.
	kafka *kgo.Client

	// prop is the process traffic convention; each operation records its
	// traffic class.
	prop traffic.Propagator

	// chain is the produce chain ProduceSync runs through: identity over
	// governance over the raw adapter by default, so the default path is always
	// declared and protected. Reorganize it with [Publisher.SetPublishWrapper];
	// build-time only. It lives here, not on the client, so the Consumer never
	// carries a chain it does not use.
	chain InnerPublisher

	// publish is the full publish chain: the shared prepare layers over the
	// envelope terminal.
	publish messaging.PublishFunc

	closeOnce sync.Once
	closeErr  error
}

// SetPublishWrapper installs wrap over the producer's chain from now on. wrap
// is handed the current head and must return a layer that delegates down to it —
// a layer that cuts the call off would bypass the executor.
//
// Build-time only: call it after the publisher bean is constructed and before
// the first publish.
func (p *Publisher) SetPublishWrapper(wrap func(InnerPublisher) InnerPublisher) {
	p.chain = wrap(p.chain)
}

// NewPublisher assembles one outbound instance: the raw producer client (via
// the optional Driver bean) and its governance chain, attached HERE at the
// direction bean so the raw client stays direction-neutral: observe → rate
// limit/breaker → fault over the raw adapter, with the picker nil (Kafka owns
// addressing).
func NewPublisher(ctx context.Context, name string, c PublisherConfig, d Driver, runtime *outbound.Runtime) (*Publisher, error) {
	raw, err := d.CreatePublisherClient(ctx, name, c, runtime)
	if err != nil {
		return nil, err
	}
	// The driver only constructs; the startup probe belongs to this bean's
	// construction path, after the client is complete.
	if err := common.Probe(ctx, raw, c.ConnConfig); err != nil {
		return nil, err
	}
	pub := &Publisher{kafka: raw, prop: runtime.Traffic}
	serviceLabel := common.ServiceLabel(c.Brokers)
	pub.chain = newGovernedKafka(newRawKafka(raw),
		runtime.ExecutorFor("kafka", serviceLabel, nil, resilience.TimeoutRetry{Retry: c.Retry, Timeout: c.Timeout}), pub.prop, serviceLabel, c.RetryWrites)
	log.Info(ctx, log.TagAppDef, "create kafka publisher success", log.String("name", name), log.String("brokers", c.Brokers))
	pub.publish = messaging.PublishChain(pub.produceSync, messaging.EnsureID, messaging.LoadTest(pub.prop))
	return pub, nil
}

// produceSync is the publish chain's terminal: it turns the envelope into a
// record and produces it through the guarded chain.
func (p *Publisher) produceSync(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.chain.ProduceSync(ctx, common.ToRecord(ctx, topic, msg)).FirstErr()
}

// Publish produces msg synchronously to topic through the publish chain.
func (p *Publisher) Publish(ctx context.Context, topic string, msg *messaging.Message) error {
	return p.publish(ctx, topic, msg)
}

// ProduceSync produces raw records through the publish chain — the same
// governed path Publish uses, for callers that build franz-go records
// themselves. An empty batch declares no topic.
func (p *Publisher) ProduceSync(ctx context.Context, recs ...*kgo.Record) kgo.ProduceResults {
	return p.chain.ProduceSync(ctx, recs...)
}

// Ping reports whether the broker is reachable, through the underlying client.
// It is the capability a health indicator probes.
func (p *Publisher) Ping(ctx context.Context) error { return p.kafka.Ping(ctx) }

// Close tears the client down through the chain protocol: the head's
// Release() reaches the raw layer, which flushes buffered produce records
// (so in-flight messages are not dropped on shutdown) and closes the client.
// It is the gs destroy method.
func (p *Publisher) Close() error {
	p.closeOnce.Do(func() {
		p.closeErr = p.chain.Release()
	})
	return p.closeErr
}

// InnerPublisher is the seam a client's synchronous produces run through.
// franz-go delivers a concrete client and its hooks only observe (they do not
// wrap or reject), so this interface is the ONLY way to modify what happens
// under the promoted ProduceSync.
//
// The default chain is the identity layer over the governance layer over a raw
// adapter, and [Publisher.SetPublishWrapper] is where a custom layer goes:
// implement this interface (embed the head you are handed to inherit the
// methods you do not care about) and return your layer wrapping it. The chain
// under the layer keeps
// doing its job — the topics a layer rewrites are what the identity layer
// declares, and the executor still protects every produce.
//
// franz-go exposes two produce APIs: Produce (async, callback on completion)
// and ProduceSync (blocks for broker ack). Only the synchronous path rides the
// chain; the async path returns immediately so an executor around it would be
// meaningless.
//
// Release follows the chain protocol: [Publisher.Close] is the head's
// Release(); the raw layer flushes and closes the client.
type InnerPublisher interface {
	// ProduceSync produces recs synchronously, blocking until the broker
	// acknowledges.
	ProduceSync(ctx context.Context, recs ...*kgo.Record) kgo.ProduceResults
	// Release releases this layer's own resources, then tears down the layer under
	// it.
	Release() error
}

// rawKafka is the adapter layer: it makes the synchronous produce on the raw
// client. It injects the current trace context (the attempt context carries
// the producer span) into each record's headers before producing, so the
// consumer can continue the trace.
// [newRawKafka] builds it.
type rawKafka struct{ cl *kgo.Client }

// newRawKafka wraps a raw client as the chain's tail.
func newRawKafka(cl *kgo.Client) *rawKafka { return &rawKafka{cl: cl} }

// Release flushes buffered produce records and closes the raw client.
func (r *rawKafka) Release() error {
	ctx, cancel := context.WithTimeout(log.RootFields(), flushTimeout)
	defer cancel()
	flushErr := r.cl.Flush(ctx)
	r.cl.Close()
	if flushErr != nil {
		// A failed flush means buffered produce records were never delivered:
		// those messages are lost, so shutdown must not swallow the error.
		log.Error(ctx, log.TagAppDef, flushErr, "kafka: flush before close failed, buffered messages may be LOST")
		return flushErr
	}
	return nil
}

func (r *rawKafka) ProduceSync(ctx context.Context, recs ...*kgo.Record) kgo.ProduceResults {
	prop := otel.GetTextMapPropagator()
	for _, rec := range recs {
		prop.Inject(ctx, common.NewRecordCarrier(rec))
	}
	return r.cl.ProduceSync(ctx, recs...)
}

// governedKafka is the head layer: it names each produce — with the batch's
// topic (its first record's; an empty batch declares no topic) — and
// runs it through the client's governance executor (observe → rate
// limit/breaker → fault) over the raw adapter. The executor is the single
// emitter: it opens the span, records the durations and writes the access log
// from the declared operation, retries included. [newGovernedKafka] builds it.
type governedKafka struct {
	next        InnerPublisher
	exec        chain.Executor
	prop        traffic.Propagator
	service     string
	retryWrites bool
}

// newGovernedKafka builds the governed head over next.
func newGovernedKafka(next InnerPublisher, exec chain.Executor, prop traffic.Propagator, service string, retryWrites bool) *governedKafka {
	return &governedKafka{next: next, exec: exec, prop: prop, service: service, retryWrites: retryWrites}
}

// Release tears down the layer under it, then closes the executor this layer
// owns.
func (g *governedKafka) Release() error {
	err := g.next.Release()
	_ = g.exec.Close()
	return err
}

// ProduceSync runs the produce through the chain and returns its results. A
// failure — a wire error returned by the tail — is captured so its status is
// classified; the results themselves are always returned, so a caller's
// .FirstErr() reads the same error the executor saw. A refusal (rate limit or
// open breaker) never reaches the tail, so the sentinel is carried on every
// record and .FirstErr() surfaces it like a produce failure.
func (g *governedKafka) ProduceSync(ctx context.Context, recs ...*kgo.Record) kgo.ProduceResults {
	// A produce is a one-way hand-off to the broker: the producer edge.
	op := chain.MessagingOp(ctx, g.prop, trace.SpanKindProducer, common.System, "send", topicOf(recs))
	op.Observe.Log.Tag = common.AccessTag
	// Service is the identity a governance rule matches on.
	op.Service = g.service
	// A produce is not idempotent: a governance retry sends a second message.
	op.NoRetry = !g.retryWrites
	results, err := chain.Run(ctx, g.exec, op, func(callCtx context.Context, _ chain.Peer) (kgo.ProduceResults, error) {
		r := g.next.ProduceSync(callCtx, recs...)
		return r, r.FirstErr()
	})
	if err != nil && results == nil {
		results = make(kgo.ProduceResults, len(recs))
		for i, rec := range recs {
			results[i] = kgo.ProduceResult{Record: rec, Err: err}
		}
	}
	return results
}

// topicOf returns the topic of a produce batch: its topic when EVERY
// record in the batch shares one, and "" otherwise.
//
// A batch is one operation with one topic or with none. Taking the first
// record's topic would attribute a mixed batch to whichever topic happened to be
// first — a claim that reaches the span NAME and the governance rule key, not
// just a detail field, so a rule aimed at one topic would match a batch that
// only partially went there. An empty batch and a mixed one both declare no
// topic; a success line then stays at Info rather than naming a topic that
// was never the whole story.
func topicOf(recs []*kgo.Record) string {
	if len(recs) == 0 {
		return ""
	}
	topic := recs[0].Topic
	for _, r := range recs[1:] {
		if r.Topic != topic {
			return ""
		}
	}
	return topic
}

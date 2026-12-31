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

// starter.go is the gs registration + glue concept of this starter: it
// registers the per-instance webhook notifier group under "${spring.webhook}"
// (thin, mail-style: stateless per call, no destroy hook) and owns the
// Notifier send path — payload build, the operation declaration ([operation])
// and the emission it drives itself.
//
// A delivery does not go through the resilience executor — its transport has no
// seam for one — so this starter emits its own signals through
// [observability.OperationObserver], which produces exactly what the executor
// path would (the same span, metric names, labels and access log) and applies
// no governance. The vocabulary is the messaging family's: a delivery is a
// producer publish to a fixed external receiver (the span is a producer kind
// and the system is "webhook"), so messaging.system / messaging.operation
// describe it faithfully, and the metric prefix is messaging.client.

// Package StarterWebhook POSTs notifications to webhook receivers: one
// [Notifier] bean per entry under spring.webhook.<name>, named after the entry.
// Blank-importing the package declares the "webhook" component and binds
// [Config] for every entry.
//
// [Notifier.Send] builds the payload for the entry's `channel` (generic,
// dingtalk, feishu, wecom or slack) and POSTs it to `url` as a stateless
// request, so the bean has no destroy hook. `secret` enables signing where
// the channel supports it (DingTalk and Feishu); `timeout` bounds one POST.
// A delivery is observed (span, duration metrics, access log) but not
// governed: there is no retry, rate limit or circuit breaking on this path.
// A non-2xx answer, or a vendor business error returned with HTTP 200, counts
// as a failure.
package StarterWebhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	observability "go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
	"go-spring.org/stdlib/strutil"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("webhook",
		starter.Kind("webhook"),
		starter.Claims("${spring.webhook}", ""),
		starter.Config[Config](),
	)
	// Register one webhook notifier per entry under "${spring.webhook}". The
	// prefix names the implementation, so there is no `backend` discriminator:
	// every entry is an instance. A gs.Module is used
	// because the constructor takes the injected traffic propagator and metrics
	// factory alongside the config entry — its observer emits each delivery's
	// signals. Adding a second endpoint is a pure-config change. There is no
	// default singleton — select one by name (e.g. autowire:"alert").
	//
	// No destroy callback: each Send is a stateless HTTP request, so there is
	// nothing to release at shutdown.
	gs.Module(gs.OnProperty("spring.webhook"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.webhook}", func(name string, c Config) error {
			r.Provide(newNotifier, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
			).Name(name)
			return nil
		})
	})
}

// Notification is one outbound webhook message. Title is the headline (shown
// bold/markdown by most receivers), Text is the body.
type Notification struct {
	Title string
	Text  string
}

// Notifier POSTs notifications to one webhook endpoint in one channel's
// payload format. It is safe to hold as a bean: each Send is a stateless
// HTTP request, so no long-lived connection is kept between calls (hence no
// destroy hook is needed).
type Notifier struct {
	cfg    Config
	client *http.Client
	obs    *observability.OperationObserver
	prop   traffic.Propagator
}

// newNotifier builds a Notifier from config. There is deliberately no startup
// probe: the only universal probe would be a real POST, and sending a junk
// notification at boot is worse than failing on first use.
//
// A webhook delivery is emitted by this starter's own observer rather than
// routed through the resilience executor (see [operation]) — a delivery has no
// seam for one — so no runtime is injected here.
func newNotifier(ctx context.Context, name string, c Config, prop traffic.Propagator, obsFactory observability.Metrics) (*Notifier, error) {
	log.Debug(ctx, log.TagAppDef, "creating webhook notifier", func() []log.Field {
		return []log.Field{
			log.String("url", netutil.RedactURL(c.URL)),
			log.String("channel", c.Channel),
		}
	})

	// The tls block is the only way this starter leaves the default transport:
	// BuildClientTransport answers nil while the block is off, and a nil
	// Transport is the default one, so an untouched config behaves as before.
	tr, err := c.TLS.BuildClientTransport()
	if err != nil {
		return nil, errutil.Explain(err, "webhook: build tls")
	}

	// A webhook delivery does not route through the resilience executor — its
	// transport has no seam for one — so it emits its own signals. This is the
	// single composition point that builds that observer.
	obs := observability.NewOperationObserver("webhook", label.ServiceLabel("webhook", c.Channel, name), obsFactory)
	return &Notifier{
		cfg:    c,
		client: &http.Client{Timeout: c.Timeout, Transport: tr},
		obs:    obs,
		prop:   prop,
	}, nil
}

// Channel reports the payload format this notifier speaks.
func (n *Notifier) Channel() string { return n.cfg.Channel }

// Send delivers the notification: it builds the channel payload, declares the
// delivery's semantic identity ([operation]), and hands the POST to the
// starter's own observer, which emits the span, the duration metrics and the
// access log from it — exactly what the executor path would emit. There is no
// governance on this path: no retry, no rate limit, no circuit breaking.
func (n *Notifier) Send(ctx context.Context, notification *Notification) error {
	body, extra, err := buildPayload(n.cfg.Channel, notification, n.cfg.Secret, time.Now())
	if err != nil {
		return err
	}

	endpoint, err := withQuery(n.cfg.URL, extra)
	if err != nil {
		return errutil.Explain(netutil.RedactURLInError(err, n.cfg.URL), "webhook: invalid url %q", netutil.RedactURL(n.cfg.URL))
	}

	// The delivery's span, duration metrics and access log are emitted here, by
	// this starter's own observer — a webhook has no seam for the resilience
	// executor, so there is no governance on this path.
	return n.obs.Observe(ctx, operation(ctx, n.prop, n.cfg.Channel, endpoint), new(chain.Recorder), func(callCtx context.Context) error {
		return n.post(callCtx, endpoint, body)
	})
}

// post performs the HTTP POST and treats any non-2xx answer, or a vendor
// business error returned with HTTP 200 (DingTalk/WeCom "errcode", Feishu
// "code"/"StatusCode"), as an error. Channels without a business-code
// convention (generic, slack) judge success by the HTTP status alone.
func (n *Notifier) post(ctx context.Context, endpoint string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errutil.Explain(netutil.RedactURLInError(err, endpoint), "webhook: build request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return errutil.Explain(netutil.RedactURLInError(err, endpoint), "webhook: post failed")
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errutil.Explain(nil, "webhook: %s returned %s: %s", n.cfg.Channel, resp.Status, string(respBody))
	}
	if msg := businessError(n.cfg.Channel, respBody); msg != "" {
		return errutil.Explain(nil, "webhook: %s returned %s: %s", n.cfg.Channel, resp.Status, msg)
	}
	return nil
}

// businessError extracts the vendor business error from a 200 response body,
// or returns "" when the body reports success (or the channel has no
// business-code convention). Unparseable bodies are treated as success: the
// HTTP status already said OK.
func businessError(channel string, body []byte) string {
	var v struct {
		Errcode    *int   `json:"errcode"`
		Errmsg     string `json:"errmsg"`
		Code       *int   `json:"code"`
		Msg        string `json:"msg"`
		StatusCode *int   `json:"StatusCode"`
		StatusMsg  string `json:"StatusMessage"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return ""
	}
	switch channel {
	case "dingtalk", "wecom": // {"errcode":0,"errmsg":"ok"}
		if v.Errcode != nil && *v.Errcode != 0 {
			return fmt.Sprintf("errcode=%d errmsg=%q", *v.Errcode, v.Errmsg)
		}
	case "feishu": // {"code":0,"msg":"success"} or legacy {"StatusCode":0,"StatusMessage":"success"}
		if v.Code != nil && *v.Code != 0 {
			return fmt.Sprintf("code=%d msg=%q", *v.Code, v.Msg)
		}
		if v.StatusCode != nil && *v.StatusCode != 0 {
			return fmt.Sprintf("StatusCode=%d StatusMessage=%q", *v.StatusCode, v.StatusMsg)
		}
	}
	return ""
}

// withQuery appends extra query parameters (DingTalk's signed pair) to a URL.
// extra holds bare values: Encode escapes them once on the way out.
func withQuery(raw string, extra url.Values) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if len(extra) == 0 {
		return raw, nil
	}
	q := u.Query()
	for k, vs := range extra {
		for _, v := range vs {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// webhookSystem is the value the messaging.system label carries — the
// capability's name, not a per-instance choice.
const webhookSystem = "webhook"

// maxDetail bounds the destination host captured as per-call detail. A span or a
// log line has no use for more of it.
const maxDetail = 512

// accessTag is the static log tag for the webhook access log. It is registered
// here, at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterAppTag].
var accessTag = log.RegisterAppTag("webhook", "access")

// operation is the semantic identity of one webhook delivery.
//
// messaging.system, messaging.operation and the channel ride in Attrs: all three
// are bounded (one system, one verb, five channels), so all three may label a
// metric without multiplying the series. The destination host rides in Detail
// instead: it is drawn from config and varies per instance, so as a metric label
// it would multiply the series — Detail reaches the span and the log, where the
// target is exactly what makes a line worth reading, and never a label. A
// delivery that resolves no host (an unparseable URL) carries no detail at all,
// which is also what levels its success log at Info.
func operation(ctx context.Context, prop traffic.Propagator, channel, endpoint string) chain.Operation {
	o := chain.NewOperation(ctx, prop)
	// A delivery is a producer publish: the webhook endpoint is downstream
	// of us, and the direction is what keeps that edge visible once the
	// emitter opens the span.
	o.Observe.Span.Kind = trace.SpanKindProducer
	o.Request.System = webhookSystem
	o.Request.Action = "webhook.send"
	o.Observe = chain.Observe{
		Metric: chain.Metric{
			Name: "messaging.client",
			Attrs: []attribute.KeyValue{
				attribute.String("messaging.system", webhookSystem),
				attribute.String("messaging.operation", "send"),
				attribute.String("webhook.channel", channel),
			},
		},
		Span: chain.Span{Attrs: []attribute.KeyValue{
			attribute.String("messaging.system", webhookSystem),
			attribute.String("messaging.operation", "send"),
			attribute.String("webhook.channel", channel),
		}},
		Log: chain.Log{
			Tag: accessTag,
			Fields: []log.Field{
				log.String("messaging.system", webhookSystem),
				log.String("messaging.operation", "send"),
				log.String("webhook.channel", channel),
			},
		},
	}
	if host := hostOf(endpoint); host != "" {
		dest := strutil.Truncate(host, maxDetail)
		o.Observe.Span.Attrs = append(o.Observe.Span.Attrs, attribute.String("webhook.destination.host", dest))
		o.Observe.Log.Fields = append(o.Observe.Log.Fields, log.String("webhook.destination.host", dest))
		o.Observe.Log.QuietSuccess = true
	}
	return o
}

// hostOf extracts scheme://host for the span detail, keeping full endpoints —
// signed URLs with access tokens — out of telemetry.
func hostOf(endpoint string) string {
	if u, err := url.Parse(endpoint); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return ""
}

# starter-webhook

[English](README.md) | [中文](README_CN.md)

`starter-webhook` provides notification support for Go-Spring with zero
third-party dependencies: multi-instance webhook notifiers that POST a
notification in the receiver's own payload format — generic JSON,
DingTalk (钉钉), Feishu (飞书), WeCom (企业微信) or Slack — with optional
HMAC signing, per-send resilience (rate limit / circuit breaking / fault
injection) and per-delivery observability. Pair it with `starter-mail` for
email delivery.

## Installation

```bash
go get go-spring.org/starter-webhook
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-webhook"
```

### 2. Configure

The prefix names the implementation, so every entry under `spring.webhook` is an
instance; there is no `backend` discriminator.

```properties
# Generic receiver (self-built endpoints)
spring.webhook.ops.url=https://alerts.examples/basic/.com/hook
# Shared tls block (off by default); a receiver with a private certificate needs its CA:
# spring.webhook.ops.tls.enabled=true
# spring.webhook.ops.tls.ca-file=/etc/certs/internal-ca.pem
spring.webhook.ops.channel=generic

# DingTalk group robot (加签 secret optional)
# spring.webhook.ding.url=https://oapi.dingtalk.com/robot/send?access_token=xxx
# spring.webhook.ding.channel=dingtalk
# spring.webhook.ding.secret=SEC...

# Feishu / WeCom / Slack bots
# spring.webhook.feishu.url=https://open.feishu.cn/open-apis/bot/v2/hook/xxx
# spring.webhook.feishu.channel=feishu
# spring.webhook.feishu.secret=...
# spring.webhook.wecom.url=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxx
# spring.webhook.wecom.channel=wecom
# spring.webhook.slack.url=https://hooks.slack.com/services/XXX/YYY/ZZZ
# spring.webhook.slack.channel=slack
```

### 3. Inject

```go
type Service struct {
    Ops  *StarterWebhook.Notifier `autowire:"ops"`
    Ding *StarterWebhook.Notifier `autowire:"ding"`
}
```

### 4. Use

```go
err := s.Ops.Send(ctx, &StarterWebhook.Notification{
    Title: "deploy",
    Text:  "service api released",
})
```

`Title` is the headline (rendered bold/markdown by most receivers), `Text`
is the body. Non-2xx answers (and vendor error bodies) surface as errors.

## Core Features

- **Five channels, one API** — `generic`, `dingtalk`, `feishu`, `wecom`,
  `slack`; switching receiver is a config change, not a code change.
- **Signing** — `secret` enables DingTalk 加签 (timestamp+sign query pair)
  or the Feishu signature automatically.
- **Resilience** — every Send routes through the governance executor
  (`webhook:<name>:<channel>`), so a flapping endpoint gets circuit-broken
  instead of piling up. The resilience manager is required — the container
  always supplies it, so a client is never assembled without one.
- **Observability** — each Send **declares** its semantic identity (span
  `webhook.send`; metric prefix `messaging.client`; bounded labels
  `messaging.system`, `messaging.operation`, `webhook.channel`) and routes
  through the resilience executor, whose observe layer is the single
  **emitter**: the span, the `messaging.client.operation.duration` and
  `messaging.client.attempt.duration` histograms and one access log per
  delivery. The starter emits nothing itself. With `starter-otel` absent the
  OTel globals are no-ops.
- **Stateless by design** — no connections held, no health indicator, no
  destroy hook; see Design Notes below for why there is no startup probe.
- **TLS** — the shared `tls.*` block (`enabled`, `cert-file`, `key-file`,
  `ca-file`, `server-name`, `insecure-skip-verify`) covers the POST; off by
  default, the default transport is used untouched.

## Advanced Features

**Multiple notifiers** — any number of endpoints, mixed channels, selected
by bean name (see the config block above). The prefix names the implementation,
so every entry is an instance and is bound directly (`conf.BindEach`) — there is
no family-wide default bucket and no per-key fallback.

**Fan-out helper** — send the same notification through every channel you
hold; the notifiers are independent beans:

```go
for _, n := range []*StarterWebhook.Notifier{s.Ops, s.Ding} {
    _ = n.Send(ctx, note)
}
```

## Design Notes

* **No startup probe, on purpose.** The only universal webhook probe is a real
  POST, and a boot-time junk notification to a production chat channel is a worse
  failure mode than an error on the first send.
* **Fail timing without a probe.** An unknown `channel` fails fast at config
  binding (no network needed); a malformed `url` surfaces on the first send,
  with the endpoint in the message.
* **`200` with an error body is a vendor quirk.** Some DingTalk / Feishu setups
  answer `200` while the body carries an error; a non-2xx is always an error, and
  a `200`-with-error-body is caught only if the receiver returns a non-200.
  Channels that need body-level error parsing are a custom `buildPayload`
  extension.
* **Telemetry keeps tokens out.** The destination host rides the span and the log
  as `Detail`, never a metric label; full URLs (which carry tokens) never reach
  telemetry.

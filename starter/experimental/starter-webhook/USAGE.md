# starter-webhook Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `payload.go`,
`webhook_test.go`) and the self-contained [examples/basic/](examples/basic/) (spins its own local HTTP
receiver; smoke-verified with `go run .`, no docker). **This starter IS the component** —
payload formats and signing for generic/DingTalk/Feishu/WeCom/Slack are implemented here;
receiver-side setup is each platform's bot docs
([DingTalk](https://open.dingtalk.com/document/robots/custom-robot-access),
[Feishu](https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot),
[WeCom](https://developer.work.weixin.qq.com/document/path/91770),
[Slack](https://api.slack.com/messaging/webhooks)).

**Activation**: the prefix names the implementation, so every `spring.webhook.<name>`
entry is an instance and creates one `*Notifier` bean named `<name>`
(`conf.BindEach`); there is no `backend` discriminator. No entries → no beans.
There is deliberately **no startup probe** — the only universal
probe would be a real POST, and "sending a junk notification at boot is worse than failing on
first use" (source comment, starter.go newNotifier).

---

## 1. Complete worked project

An alerting service delivering to a DingTalk robot and a generic receiver, with governance
rate-limiting and observability. File tree (mirrors the smoke-verified [examples/basic/](examples/basic/)):

```
demo/
├── go.mod
├── main.go
├── alert.go
└── conf/
    └── app.properties
```

**go.mod** (module deps that matter):

```
require (
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-webhook    latest
    go-spring.org/starter-otel       latest   # optional: real span export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-webhook"
)

func main() { gs.Run() }
```

**alert.go** — the application's entire notification surface:

```go
package alert

import (
    "context"

    "go-spring.org/spring/gs"

    "go-spring.org/starter-webhook"
)

// Service injects named notifiers. Adding a channel is a pure config change
// plus another field — no starter code edit.
type Service struct {
    Alert  *StarterWebhook.Notifier `autowire:"alert"`  // dingtalk + 加签
    Report *StarterWebhook.Notifier `autowire:"report"` // generic receiver
}

func init() {
    gs.Provide(&Service{}).As[gs.Rooter]()
}

// Fire delivers one alert. Send builds the channel payload, signs it, declares
// the delivery's semantic identity and routes it through the resilience
// executor (rate limit / circuit breaking / fault injection when governance is
// armed); the executor's observe layer emits the span, metrics and access log.
func (s *Service) Fire(ctx context.Context, title, text string) error {
    return s.Alert.Send(ctx, &StarterWebhook.Notifier.Notification{Title: title, Text: text})
}
```

**conf/app.properties** — the complete, commented surface (examples/basic/ config extended):

```properties
# --- notifier "alert": DingTalk group robot with 加签 secret -----------------
# The prefix names the implementation; every entry is an instance.
spring.webhook.alert.url=https://oapi.dingtalk.com/robot/send?access_token=xxx
spring.webhook.alert.channel=dingtalk
spring.webhook.alert.secret=SEC...
spring.webhook.alert.timeout=5s

# --- notifier "report": plain JSON POST to a self-built receiver -------------
spring.webhook.report.url=http://127.0.0.1:18080/hook
spring.webhook.report.channel=generic
# Shared tls block (off by default). A receiver with a private certificate needs its CA:
# spring.webhook.report.tls.enabled=true
# spring.webhook.report.tls.ca-file=/etc/certs/internal-ca.pem

# --- observability (starter-otel) ---------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true

# --- governance (optional; service label webhook:alert:dingtalk) ------------
# (the file source is wired in source.go; no property key)
```

Other channels (from [examples/basic/conf/app.properties](examples/basic/conf/app.properties) comments):
`feishu` (`https://open.feishu.cn/open-apis/bot/v2/hook/xxx` + signing `secret`),
`wecom` (`https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxx`, secret ignored),
`slack` (`https://hooks.slack.com/services/XXX/YYY/ZZZ`, secret ignored).

**Verify** (isomorphic to the examples/basic/, which asserts the received payload):

```bash
cd examples/basic/ && go run .      # prints "Webhook delivered: map[...]" and self-exits
# against a real bot, simply check the group message; the receiver drill:
curl -s -X POST http://127.0.0.1:18080/hook ...   # or watch the span/metrics below
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-webhook
  └─ init(): gs.Module(OnProperty("spring.webhook")) → one
        r.Provide(newNotifier) per <name> entry
        [thin, mail-style: stateless per call, no destroy hook]

gs.Run()
  ├─ config bind: conf.BindEach("${spring.webhook}") → spring.webhook.<name>.* → Config
  │   for every entry (value tags; url and channel validated by expr)
  ├─ newNotifier:
  │    ├─ obs := observability.NewOperationObserver("webhook",
  │    │      label.ServiceLabel("webhook", c.Channel, name)) — this starter's own
  │    │      emitter; no governance center is injected (a delivery has no executor seam)
  │    └─ &http.Client{Timeout: c.Timeout} — per-notifier client, no pooling
  ├─ bean ready: *Notifier injected wherever `autowire:"<name>"` appears
  ├─ Run / serve: no background goroutines, no probe (rationale in §Activation)
  └─ SIGTERM: no destroy hook (each Send is a stateless HTTP request)
```

The resilience service label is `webhook:<name>:<channel>` — per instance **and** channel,
so two notifiers on the same URL but different names get independent breaker/limiter state
(contrast starter-s3, whose label is endpoint-only).

### 2.2 One delivery, layer by layer

`Notifier.Send(ctx, notification)` (starter.go:92):

1. **Payload build** — `buildPayload(channel, n, secret, time.Now())` (payload.go:39):
   - `generic`: `{"title":..., "text":...}` JSON POST.
   - `dingtalk`: markdown message (`msgtype=markdown`, body = title + "\n\n" + text); when a
     secret is set, the 加签 pair — `timestamp` (ms) + HMAC-SHA256(ts+"\n"+secret), base64 —
     is returned as **extra query parameters** and merged onto the URL by `withQuery`, which
     escapes the values once (a fresh signature per send, since the timestamp is `time.Now()`).
   - `feishu`: text message; when a secret is set the same HMAC computation is folded into
     the **body** (`timestamp` + `sign` fields).
   - `wecom` / `slack`: markdown / text messages, secret ignored.
   - Unknown channel → error `webhook: unknown channel ... (want generic|dingtalk|feishu|wecom|slack)`.
2. **Declaration** — `Send` declares the delivery's semantic identity
   (`chain.Operation`: span name `webhook.send`, metric prefix `messaging.client`,
   the bounded labels `messaging.system=webhook` / `messaging.operation=send` /
   `webhook.channel`, and the destination host — scheme://host only — as unbounded `Detail`)
   on the context via `chain.WithOperation`, then routes the POST through the
   notifier's resilience executor (`resilience.Run`). A send **declares**; it emits nothing
   itself.
3. **Executor + emission (the resilience layer)** — the POST closure runs through the
   governance executor under the service label: rate limit / circuit breaking / retry (if
   configured via governance) / fault injection when a governance rules source is armed; the
   resilience manager is required — the container always supplies it, so a client is never
   assembled without one. The observe wrapper on the executor chain is the single **emitter**:
   it opens the call span `webhook.send` (covering every attempt), records the call-level
   `messaging.client.operation.duration`, the per-attempt `messaging.client.attempt.duration`
   histogram (the downstream's own latency, per try), the in-flight
   `messaging.client.active_requests` gauge and the `resilience.client.calls` counter, and
   writes one access-log line per delivery under the `webhook`/`access` tag carrying the
   declared `messaging.*` / `webhook.channel` fields plus the host detail, `status` and
   `duration_ms`. The emitter levels the log: failure → Warn, success **with** detail → Debug,
   success without detail → Info; a delivery that resolves a host carries detail, so a
   successful send logs at Debug. A hand-built zero-value Notifier (tests) has no executor and
   `resilience.Run` posts directly — Send stays usable either way.
4. **POST** — `n.post`: `Content-Type: application/json`, client bounded by `timeout`;
   any non-2xx status is an error carrying the first 512 bytes of the body.

The span, the metrics and the access log all live **inside** the executor that `Send` routes
through, so a delivery is measured whether or not the caller ever held a span — there is no
caller-side bracket to remember. The starter no longer offers a `StartSendSpan` / `EndSpan`
helper: declaring the identity is this layer's whole job now.

Retry behavior: **no built-in retry**. Retries happen only if a retry policy for the
`webhook:<name>:<channel>` service is armed through the governance rules; without governance
a failed POST returns the error to the caller immediately. ⚠ DingTalk/Feishu report some
failures as HTTP 200 with an error body — `post` checks only the status code, so those are
treated as success (see suspect §6).

### 2.3 What startup validation catches (and what it doesn't)

`Config` validates `url` (non-empty) and `channel` (the enum) through its `expr` tags at bind
time, before `newNotifier` runs; `newNotifier` itself fails when the `tls` block cannot be
built (a half-set key pair, an unreadable file). It cannot catch a wrong URL format, an
expired access token, or a wrong secret (signature is computed, not verified by the
receiver) — those surface on first Send.

---

## 3. Per-key behavior reference

Prefix `spring.webhook.<name>.*` — all keys are ctor-bound into `Config` (config.go), i.e.
instance-prefixed (unlike starter-s3, there is no
wrapper-field tag here). The prefix names the implementation, so every entry is an
instance and is bound directly by `conf.BindEach`; there is no `backend`
discriminator.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `url` | string | — | **Required** (`expr:"$ != ''"`). POST target; for dingtalk usually carries the `access_token` query. | Missing/empty → bind-time validation error. Malformed → first Send fails `webhook: invalid url`. |
| `channel` | string | generic | `generic`\|`dingtalk`\|`feishu`\|`wecom`\|`slack`; selects payload builder + signing scheme + the resilience label's third segment. | Unknown value → bind-time validation error (expr). |
| `secret` | string | — | DingTalk 加签 (SEC...) or Feishu signing secret; **ignored** by generic/wecom/slack. | ⚠ Secret on the wrong channel is silently unused — unsigned messages get rejected by the receiver at Send time. |
| `timeout` | duration | 5s | Bounds one POST (`http.Client.Timeout`). | Too small → slow chat platforms produce client timeouts; the executor may retry (per governance policy) amplifying load. |
| `tls.enabled` | bool | false | Turns the shared `tls` block on for the POST. Off (or absent) leaves Go's default transport untouched. | On without usable material below → the handshake fails on every Send. |
| `tls.cert-file` / `tls.key-file` | string | — | PEM key pair the notifier presents when the receiver requires a client certificate. Both or neither. | Only one of the two set → constructor error `webhook: build tls`. Unreadable → same error. |
| `tls.ca-file` | string | — | PEM bundle of root CAs used to verify the receiver; empty uses the host's default root set. | Receiver with a private certificate and no `ca-file` → every Send fails `webhook: post failed` (unknown authority). |
| `tls.server-name` | string | — | Name checked against the receiver certificate when the URL dials by IP or an internal label. | Wrong name → handshake failure on every Send. |
| `tls.insecure-skip-verify` | bool | false | Skips receiver certificate verification. Local testing only. | ⚠ Silent MITM exposure in production. |

---

## 4. Verification & fault drills

### 4.1 Delivery drill (self-contained, same path as examples/basic/check.sh)

```bash
cd examples/basic/ && go run .    # receiver captures the POST; examples/basic/ asserts
                           # title=="deploy" && text=="examples/basic/ finished"
```

For a real bot: `Send(ctx, &Notification{Title:"smoke", Text:"hello"})` and check the group.

### 4.2 Payload/signature drill (dingtalk)

Point the notifier at a local receiver and inspect the request:

```bash
# receiver log: query carries timestamp=...&sign=... (HMAC of ts+"\n"+secret)
# two sends one second apart produce two different signatures (fresh time.Now()).
```

Recompute offline to verify: `base64(HMAC_SHA256(secret, ts+"\n"+secret))` — matches
`dingtalkSign` (payload.go:77).

### 4.3 Failure drill (no restart)

Start with a bad URL (e.g. port 1): every Send returns `webhook: post failed` with the
connection error, recorded on the emitted span (status Error, error event) and counted in
the executor's call counter by outcome. There is nothing to "drill hot" in the starter
itself; with a governance rules source configured, flipping the rule file arms a rate limit on
`webhook:alert:dingtalk` live — over-limit sends then fail fast with a limit-reject outcome
in the observability stream instead of reaching the platform.

### 4.4 Observability drill

With starter-otel imported, send once and read: span `webhook.send` (attributes
`messaging.system=webhook`, `messaging.operation=send`, `webhook.channel`, and the host as
detail — as in §2.2 step 2), the `messaging.client.operation.duration` and
`messaging.client.attempt.duration` histograms, the `messaging.client.active_requests` gauge
and the `resilience.client.calls` counter. Verify the redaction property: the span detail is
`webhook.destination.host=scheme://host`, never the signed URL.

### 4.5 Channel-matrix drill

The examples/basic/'s generic receiver can also stand in for slack/wecom/feishu payloads: flip
`channel` and Send; assert the received JSON shape against the builders in §2.2
(`msg_type`/`content` for feishu/wecom, `text` for slack). Unknown channel value fails at
startup through the `Config.Channel` expr validation.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup aborts: bind-time validation error on `channel` | typo in `channel` | One of generic/dingtalk/feishu/wecom/slack. |
| Startup aborts bind error on url | `spring.webhook.<name>.url` missing | Set it — required via expr tag. |
| First Send fails "invalid url" | malformed URL (e.g. spaces, bad scheme) | No startup network probe exists by design; fix the URL. |
| DingTalk rejects: sign mismatch | wrong/rotated secret, or clock skew >1h (timestamp in the signature) | Re-copy the 加签 secret; verify host clock. |
| DingTalk 200 but no message delivered | vendor error body (errcode) returned with HTTP 200 — not inspected by `post` | Check the platform bot logs; see suspect §6 (status-only success check). |
| `secret` set but messages unsigned | channel is generic/wecom/slack (secret ignored) | Only dingtalk/feishu sign. |
| Sends suddenly fail with limit-reject | governance rate limit on `webhook:<name>:<channel>` armed | Raise the limit or withdraw the rule (hot-reload). |
| Feishu rejects: timestamp invalid | signing timestamp too old (host clock) or secret mismatch | Same fix as the DingTalk sign row. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 10 (4 + the 6 shared `tls.*`) |
| Required | 1 (`url`) |
| Quickstart external deps | 0 (examples/basic/ runs its own receiver) |
| "Watch out" entries | 4 |

Design suspects (for the audit ledger; first one carried over from the previous edition):
- Channel payload builders live in the starter with no extension point for a new channel —
  adding one requires editing the starter; consider a channel registry.
- NEW: `post` treats any 2xx as success, but DingTalk/Feishu return vendor error bodies
  (`errcode`) with HTTP 200 — the doc comment in starter.go:116-117 claims these are caught,
  the implementation is not. Either parse the body for known channels or fix the comment.
- NEW: no built-in retry despite webhooks being a classic at-least-once case — retry exists
  only via governance policy, which is easy to leave unconfigured.


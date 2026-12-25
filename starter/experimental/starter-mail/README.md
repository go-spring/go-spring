# starter-mail

[English](README.md) | [中文](README_CN.md)

`starter-mail` provides an SMTP mailer wrapper based on
github.com/wneessen/go-mail. Send transactional email (notifications, alerts,
verification codes) from Go-Spring applications. The library is pure Go.

It sends only — there is no IMAP/POP3 receiving — and ships no template engine.
The caller renders the HTML body and passes the final string in, keeping full
control over templating.

## Installation

```bash
go get go-spring.org/starter-mail
```

## Quick Start

### 1. Import the `starter-mail` Package

Refer to the [main.go](examples/basic/wiring_test.go/main.go) file.

```go
import _ "go-spring.org/starter-mail"
```

### 2. Configure the Mailers

Define one or more named mailers under `spring.mail.<name>` in your project's
[configuration file](examples/basic/wiring_test.go/conf/app.properties). The prefix names the
implementation, so every entry is an instance; there is no `backend`
discriminator. The host is required and there is no
localhost fallback — a missing or unreachable server fails at startup.

```properties
spring.mail.notify.host=smtp.examples/basic/wiring_test.go.com
spring.mail.notify.port=587
spring.mail.notify.username=apikey
spring.mail.notify.password=${SMTP_PASSWORD}
spring.mail.notify.from=noreply@examples/basic/wiring_test.go.com
spring.mail.notify.tls.mode=starttls
```

### 3. Inject the Mailer

Refer to the [main.go](examples/basic/wiring_test.go/main.go) file. Each named instance is
registered as a `*Mailer` bean under that name. There is no default singleton —
select an instance by name; adding a second mailer is a pure-config change.

```go
import StarterMail "go-spring.org/starter-mail"

type Service struct {
    Notify *StarterMail.Mailer `autowire:"notify"`
}
```

### 4. Send an Email

Refer to the [main.go](examples/basic/wiring_test.go/main.go) file. Build a `Message` and call
`Send`. A plain-text body, an HTML body, or both (multipart/alternative) may be
supplied, along with multiple recipients and attachments.

```go
err := s.Notify.Send(ctx, &StarterMail.Message{
    To:      []string{"alice@examples/basic/wiring_test.go.com", "bob@examples/basic/wiring_test.go.com"},
    Cc:      []string{"carol@examples/basic/wiring_test.go.com"},
    Subject: "Welcome",
    Text:    "Plain-text fallback body.",
    HTML:    "<h1>Hello</h1><p>An <b>HTML</b> mail.</p>",
    Attachments: []StarterMail.Attachment{
        {Filename: "report.txt", Data: reportBytes},
    },
})
```

Each `Send` opens one connection, delivers all supplied messages, and closes it,
so no long-lived socket is held between calls (and no destroy hook is needed).

## Core Features

The [examples/basic/wiring_test.go](examples/basic/wiring_test.go/main.go) self-asserts sending against a live MailHog
server: one message with an HTML body, a plain-text alternative, an attachment,
and multiple recipients (To/Cc), then verifies delivery through MailHog's HTTP
API.

* **Multiple recipients**: `To`, `Cc`, and `Bcc` are address lists; at least one
  `To` is required.
* **HTML + attachments**: set `HTML` (optionally with `Text` as a fallback) and
  attach files by passing their bytes in `Attachments`.
* **Multiple mailers**: every entry under `spring.mail` becomes an independently
  configured `*Mailer` bean; inject them by name to send
  through different servers or from different senders. The prefix names the
  implementation, so every entry is an instance and is bound directly
  (`conf.BindEach`): there is no family-wide default bucket
  and no per-key fallback.
* **Opt-in startup probe**: a missing host or an unknown auth/TLS mode still
  fails fast at startup; an unreachable server is caught by the probe only when
  `ping=true` — otherwise it surfaces on the first send.

## Authentication and TLS

Authentication is enabled by setting `username` (and `password`). `auth-type`
selects the mechanism: `auto` (negotiate the strongest the server offers, the
default), `plain`, `login`, or `cram-md5`. With no `username` the mailer connects
anonymously.

`tls.mode` selects transport security:

* `starttls` (default): connect in plaintext then upgrade via STARTTLS; the
  connection fails if the server does not offer it. Typically port 587.
* `tls`: implicit TLS from the first byte (SMTPS), typically port 465.
* `none`: no encryption; for local test servers only.

## Configuration

Each mailer under `spring.mail.<name>` reads the following properties:

| Property | Default | Description |
| --- | --- | --- |
| `host` | (required) | SMTP server hostname. |
| `port` | `587` | SMTP server port. |
| `username` | `` | SMTP auth username; empty means anonymous. |
| `password` | `` | SMTP auth password. |
| `auth-type` | `auto` | Auth mechanism: `auto`/`plain`/`login`/`cram-md5`. |
| `from` | `` | Default sender used when a `Message` sets no `From`. |
| `timeout` | `10s` | Bounds the startup probe and each send's dial. |
| `ping` | `false` | Dial the server once at startup to catch a bad config early. |
| `ping-timeout` | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. |
| `tls.mode` | `starttls` | Transport security: `starttls`/`tls`/`none`. |
| `tls.insecure-skip-verify` | `false` | Disable certificate verification (testing only). |

## Design Notes

* **Retry is governance-only.** A resend delivers a second message, so the
  governance document must not configure a retry schedule for a mail label;
  call-site code cannot declare one either way.
* **Observability declares, it does not emit.** `Send` marks the operation with
  the `email.client` prefix and the recipient **count** as `Detail` (never the
  addresses or the subject — personal data); the resilience emitter produces the
  span, the duration histograms and the access log, and a failed send logs its
  detail at Warn.
* **`tls.mode` is a mode enum, not `enabled` + cert files.** SMTP has three wire
  behaviours (STARTTLS, implicit TLS, plaintext), which a boolean cannot express.
* **Body shape follows `Text` / `HTML`.** Both set → `multipart/alternative`; one
  set → that body; both empty → an empty plain-text body.
* **`insecure-skip-verify` still pins `ServerName`.** It is set from `host`, so a
  wildcard certificate keeps matching the name once verification is re-enabled.
* **No connection pooling.** SMTP servers routinely rate-limit per connection, so
  each `Send` dials fresh and closes — a pool is deliberately absent.

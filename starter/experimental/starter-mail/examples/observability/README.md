# starter-mail observability example

Shows the observability signals a mailer produces with no application-side
instrumentation: importing `starter-otel` and `starter-actuator` is the whole
wiring. The example sends one HTML mail with attachment through MailHog, then
self-asserts:

- the mailer's health and delivery verified on `/health` and `/readyz` on `:9370`;
- the OTel metrics endpoint on `:9370/metrics` serves Go runtime metrics;
- a mail send span is exported to stdout;
- the mail access log line is in the run output.

> Requires an SMTP service (MailHog). `check.sh` starts MailHog via docker compose.

## Run

```bash
./check.sh   # the smoke test
```

Manual mode keeps the server running:

```bash
docker compose up -d mailhog
go run . -manual
```

Sibling examples: `../basic` (minimal send + delivery check) and
`../governance` (governance hot reload).

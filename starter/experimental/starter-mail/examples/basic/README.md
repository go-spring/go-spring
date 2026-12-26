# starter-mail basic example

Minimal `starter-mail` usage: wire one `notify` mailer, send an email with
plain-text fallback, HTML body and an attachment, and verify delivery through
MailHog's HTTP API. Advanced topics have their own sibling examples.

> Requires an SMTP service (MailHog). `check.sh` starts MailHog via docker compose.

## Manual Testing

Start MailHog first:
```bash
docker compose up -d
```

Run the self-test without `-manual` so it sends and verifies the email:
```bash
cd starter/experimental/starter-mail/examples/basic
go run .
```

Then open `http://127.0.0.1:8025` to view the captured mail. The self-test prints `SMOKE OK` and exits when the round trip passes. With `-manual`, `smoke.Run` skips the self-test and only keeps the application running; press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts MailHog via docker compose, runs the example and verifies email sending, exit code 0 means pass.

Sibling examples cover the other topics: `../observability` and `../governance`.

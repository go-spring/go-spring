# starter-mail Example

Run this example to test email sending with `starter-mail`.

## Features

- **Email Sending**: Send emails via SMTP
- **Connection Verification**: Verify SMTP server connectivity

> Requires SMTP service (Mailpit/MailHog) running. `check.sh` starts Mailpit via docker compose.

## Manual Testing

Start Mailpit first:
```bash
# Start Mailpit
docker compose up -d
```

Run the self-test without `-manual` so it sends and verifies the email:
```bash
cd starter/experimental/starter-mail/examples/basic
go run .
```

Then open `http://127.0.0.1:8025` to view the captured mail. The self-test prints `SMOKE OK` and exits when the round trip passes. With `-manual`, `smoke.Main` skips the self-test and only keeps the application running; press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Mailpit via docker compose, runs the example and verifies email sending, exit code 0 means pass.

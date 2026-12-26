# starter-mail governance example

Shows outbound governance rules read from `conf/*.properties` through
`source.FileSource` beans and hot-reloaded into the running mailer:

- `conf/timeoutretry.properties` — timeout/retry: a tiny timeout expires the
  send context before SMTP is dialed, so the send fails with a governed
  timeout; restoring the rule lets sends through again. No retry schedule is
  configured for a mail label because a resend is a second email.
- `conf/breaker.properties` — circuit breaker: threshold 1 trips on one timeout
  failure, so the next send fast-fails with `chain.ErrCircuitOpen`; pushing a
  new rule resets the breaker table.
- `conf/ratelimit.properties` — rate limit: a tight rule pushed while running
  turns part of a burst away with `chain.ErrRateLimited`.

The smoke rewrites each file while the app runs, so it proves the rules take
effect without a restart. The rules name the mailer's real service label
`mail:notify`. This is **governance** hot reload; ordinary application
configuration hot reload uses `gs.Dync[T]` + `gs.RefreshProperties` and is
demonstrated by the `starter-config-*` examples.

> Requires an SMTP service (MailHog). `check.sh` starts MailHog via docker compose.

## Run

```bash
./check.sh
```

Sibling examples: `../basic` (minimal send + delivery check) and
`../observability` (health, metrics, traces, access logs).

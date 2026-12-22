# starter-lock-redis Example

Run this example to test Redis distributed lock with `starter-lock-redis`.

## Features

The example self-asserts each feature against a real Redis and exits non-zero on
the first failure:

1. **TryAcquire** succeeds on a free key and returns a fencing token
2. **Contention** — a second TryAcquire reports `ok=false`
3. **Release** — Unlock frees the key, closes `Lost()`, and re-acquire succeeds
4. **Blocking Acquire** returns immediately on a free key
5. **Key-prefix separation** — two lockers with different prefixes do not contend
6. **Idempotent Unlock** — a second Unlock is a no-op
7. **Token fencing** — after TTL expiry and takeover, the stale holder's Unlock
   returns `ErrNotHeld` and leaves the new owner's key intact
8. **Renew** — a renew interval shorter than the TTL keeps ownership past several TTLs
9. **Lost signal** — deleting the key out from under the holder closes `Lost()`
10. **Blocking Acquire under contention** — proceeds once the holder releases
11. **Concurrent TryAcquire** — exactly one of 16 racers wins

> Requires Redis service running. `check.sh` starts Redis via docker compose.
> Every key is namespaced by the run timestamp and deleted at the end.

## Manual Testing

Start Redis first:
```bash
# Start Redis
docker compose up -d
```

Run the self-test without `-manual`:
```bash
cd starter/starter-lock-redis/examples/basic
go run .
```

Expected self-test output:
```
Feature 1 OK: acquired starter-lock-redis:example:run-...-demo token= ...
Feature 2 OK: contention observed
...
Feature 11 OK: concurrent TryAcquire has exactly one winner
starter-lock-redis smoke test passed
```

With `-manual`, `smoke.Main` skips the self-test and keeps the application running; press Ctrl+C to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Redis via docker compose, runs the self-asserting example, and requires the
`starter-lock-redis smoke test passed` marker with exit code 0. It covers the real-Redis behavior
(contention, prefix isolation, fencing, renew, lost signal, concurrency); the parent module's
`go test ./...` covers only the observe-wrapping contract and needs no Redis.

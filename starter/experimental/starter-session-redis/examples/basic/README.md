# starter-session-redis Example

Demonstrates Redis session management.

## Features

- **Cross-Replica Sharing**: Replica A writes session, Replica B reads (shared Redis storage)
- **Key Layout & TTL**: the key is `<key-prefix><id>` and its TTL is the idle timeout
- **Key-Prefix Isolation**: a second store with another prefix over the same Redis cannot see the session
- **Session Rotation**: login rotates the id, the old key is deleted
- **Idle Expiry**: an idle session is removed by Redis itself
- **Store Contract**: loading an unknown id and deleting an absent key are not errors

> Requires a running Redis service. `check.sh` starts Redis via docker compose.
> Unit tests (`go test ./...` in the starter root) cover wiring only; this
> example is the real-Redis proof.

## Manual Testing

```bash
cd starter-session-redis/examples/basic/go.mod
go run . -manual
```

Expected output (`go run .`, no `-manual`):
```
A wrote session, cookie= ...
B read "alice" from the shared store: OK
Key layout, Redis TTL and key-prefix isolation: OK
Session id rotated on login, old id destroyed: OK
Session expired after idle timeout: OK
Store miss and idempotent delete: OK
starter-session-redis smoke test passed
```

Start Redis first:
```bash
# Start Redis
docker compose up -d

# Run the example
go run . -manual
```

Manual curl verification:
```bash
# Terminal 1: Start the service
go run . -manual

# Terminal 2: A writes session
curl -c /tmp/cookie http://127.0.0.1:9090/a/set?user=alice
# -> ok

# Terminal 2: B reads session (shared Redis)
curl -b /tmp/cookie http://127.0.0.1:9090/b/get
# -> alice
```

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Redis via docker compose, runs the self-asserting example, and
exits 0 only when the success marker is printed. This is the real-Redis
verification layer; `go test ./...` in the starter root covers wiring/contract
with substitutes and needs no Redis.
# starter-http-server Example

[English](README.md) | [中文](README_CN.md)

One configured instance, one `Server` bean, three routes behind the starter's middleware kit.
The starter owns the listener; the bean builds the server with `NewInstance` and registers
the routes on the mux it gets back. A static token validator stands in for an identity
provider, so no external service is involved.

## Verification

`check.sh` runs the example in-process: one server bean (`api`) built from `spring.http.api`
and a `Server` bean that registers `/api/me`, `/api/admin` and `/session` on
`Instance.ServeMux`. The example self-asserts every gate: a missing token and an invalid
token are rejected on `/api/me`, a valid token authenticates, the `admin` authority gates
`/api/admin`, and `/session` issues a CSRF cookie on GET, accepts a POST that echoes the
cookie token in the header and rejects a bare POST.

## Features

- **Single instance**: `spring.http.api` on :9090, one `gs.Server` bean named after the entry
- **`Server`**: the bean calls `NewInstance` and registers its routes on `Instance.ServeMux`,
  each wrapped by `Chain`
- **Bean named after the entry**: `spring.http.api` is served by the `Server` bean named
  `api`; an entry without a bean of its own fails construction
- **Middleware kit**: `Authenticate` and `Authorize` on the bearer routes, `CSRF` on the
  browser route

## Configuration

`conf/app.properties`:

```properties
spring.http.api.addr=127.0.0.1:9090
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-http-server/examples/basic
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i http://127.0.0.1:9090/api/me
# -> 401, no token

curl -H "Authorization: Bearer good-token" http://127.0.0.1:9090/api/me
# -> hello alice

curl -H "Authorization: Bearer good-token" http://127.0.0.1:9090/api/admin
# -> admin ok
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example
self-asserts every gate with `smoke.Main` and logs `smoke ok: all security gates verified`
at the end. Exit code 0 means pass. No external service is needed.

## Where to go next

- [`../`](../) — the starter's README, with the full middleware table and the observability
  signals `ServerPolicy` produces

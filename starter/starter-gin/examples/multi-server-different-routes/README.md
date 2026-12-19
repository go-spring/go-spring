# starter-gin Example

[English](README.md) | [中文](README_CN.md)

The **per-server** shape: two configured instances with different routes, each built by the
`Server` bean that carries its own name. A bean only ever serves the entry it is named
after, so neither instance can pick up the other's routes by accident. This is the shape for
servers whose routes differ: a `Server` bean never branches on the instance name it is handed. It runs without any backing service: the smoke client dials the two addresses
directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`), two
`Server` beans, and a direct-dial client. The assertions prove each instance was built by its own
`Server` bean; the script then requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.gin.api` on `127.0.0.1:18001` and `spring.gin.admin` on
  `127.0.0.1:18002`, one `gs.Server` bean per entry, each named after its entry
- **Named `Server` beans**: `api` and `admin`, each owning one instance's
  routes; the bean name is what ties it to `spring.gin.api` / `spring.gin.admin`
- **No selection key**: an entry is served by the bean of its own name and nothing else
- **Per-server proof**: each `Server` bean answers `/whoami` with its instance tag, which is how the
  self-test proves the right bean built each instance

## Server beans

```go
gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
gs.Provide(func() StarterGin.Server { return adminServer{} }).Name("admin")
```

## Configuration

`conf/app.properties`:

```properties
# Disable Go-Spring's built-in HTTP server so the gin servers own their ports.

# Two instances, each with a Server bean named after it (main.go).
spring.gin.api.addr=127.0.0.1:18001
spring.gin.admin.addr=127.0.0.1:18002
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-gin/examples/multi-server-different-routes
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://127.0.0.1:18001/whoami
# -> api

curl http://127.0.0.1:18002/whoami
# -> admin
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
with `smoke.Main` — it requests `http://127.0.0.1:18001/whoami` and
`http://127.0.0.1:18002/whoami` and fails unless they answer `api` and `admin` — and prints
`SMOKE OK` at the end; `check.sh` requires that marker, then verifies that ports 18001 and 18002
no longer accept connections after the graceful exit. Exit code 0 means pass. No external
service is needed.

## Contrast with the shared-routes example

The sibling [`examples/multi-server-shared-routes`](../multi-server-shared-routes/) registers
the same server type under both names — the shape for servers that share their assembly. This
example gives each instance a server type of its own.

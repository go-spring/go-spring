# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

The **per-server** shape: two configured instances with different routes, each built by its own
named `Driver` bean through the entry's `driver` key. There is no container-wide default —
selection is explicit config, so neither instance can pick up the other's routes by accident.
This is the shape for servers whose routes differ: a driver never branches on the instance name
it is handed. It runs without any backing service: the smoke client dials the two addresses
directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`), two named
`Driver` beans, and a direct-dial client. The assertions prove each instance ran its own
bean; the script then requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.hertz.api` on `127.0.0.1:18005` and `spring.hertz.admin` on
  `127.0.0.1:18006`, one `gs.Server` bean per entry, each named after its entry
- **Named `Driver` beans**: `api` and `admin`, each owning one instance's
  routes
- **Explicit selection**: each entry names its bean via `spring.hertz.<name>.driver`; with
  two named beans and no `driver` key, wiring is ambiguous and fails loud
- **Per-server proof**: each driver answers `/whoami` with its instance tag, which is how the
  self-test proves the right bean was selected

## Driver beans

```go
gs.Provide(func() StarterHertz.Driver { return apiDriver{} }).Name("api")
gs.Provide(func() StarterHertz.Driver { return adminDriver{} }).Name("admin")
```

## Configuration

`conf/app.properties`:

```properties
# Disable Go-Spring's built-in HTTP server so the hertz servers own their ports.
spring.http.server.enabled=false

# Two instances, each naming its own Driver bean. Selection is explicit
# config: with two named beans and the bundled default beside them, an empty
# driver key would be ambiguous and fail loud.
spring.hertz.api.addr=127.0.0.1:18005
spring.hertz.api.driver=api

spring.hertz.admin.addr=127.0.0.1:18006
spring.hertz.admin.driver=admin
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/multi-server-named-driver
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl http://127.0.0.1:18005/whoami
# -> api

curl http://127.0.0.1:18006/whoami
# -> admin
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
with `gs.RunSmoke` — it requests `http://127.0.0.1:18005/whoami` and
`http://127.0.0.1:18006/whoami` and fails unless they answer `api` and `admin` — and prints
`SMOKE OK` at the end; `check.sh` requires that marker, then verifies that ports 18005 and 18006
no longer accept connections after the graceful exit. Exit code 0 means pass. No external
service is needed.

## Contrast with the default-driver example

The sibling [`examples/multi-server-default-driver`](../multi-server-default-driver/) builds both
instances through one `Driver` named once in `spring.hertz.default-driver`, so neither entry needs a
`driver` key — the shape for servers that share their assembly. This example instead keeps one bean
per instance and selects it explicitly.

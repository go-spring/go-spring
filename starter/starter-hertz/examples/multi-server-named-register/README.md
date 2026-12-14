# starter-hertz Example

[English](README.md) | [中文](README_CN.md)

The **per-server** registration shape: two configured instances, each selecting its own named
`RegisterFunc` bean through the entry's `register-func` key. There is no single dispatching
function and no container-wide default — selection is explicit config, so neither instance can
pick up the other's routes by accident. It runs without any backing service: the smoke client
dials the two addresses directly.

## Verification

`check.sh` runs the example in-process: two server beans (`api`, `admin`), two named
`RegisterFunc` beans, and a direct-dial client. The assertions prove each instance ran its own
bean; the script then requires the `SMOKE OK` marker and confirms both listeners were released.

## Features

- **Multi-instance**: `spring.hertz.api` on `127.0.0.1:18005` and `spring.hertz.admin` on
  `127.0.0.1:18006`, one `gs.Server` bean per entry, each named after its entry
- **Named `RegisterFunc` beans**: `apiRegister` and `adminRegister`, each owning one instance's
  routes
- **Explicit selection**: each entry names its bean via `spring.hertz.<name>.register-func`; with
  two named beans and no `register-func` key, wiring is ambiguous and fails loud
- **Per-server proof**: each bean answers `/whoami` with its instance tag, which is how the
  self-test proves the right bean was selected

## RegisterFunc beans

```go
gs.Provide(func() StarterHertz.RegisterFunc {
	return func(_ string, s *StarterHertz.Server) error {
		s.Hertz().GET("/whoami", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "api") })
		return nil
	}
}).Name("apiRegister").Caller(1)

gs.Provide(func() StarterHertz.RegisterFunc {
	return func(_ string, s *StarterHertz.Server) error {
		s.Hertz().GET("/whoami", func(_ context.Context, c *app.RequestContext) { c.String(http.StatusOK, "admin") })
		return nil
	}
}).Name("adminRegister").Caller(1)
```

## Configuration

`conf/app.properties`:

```properties
# Disable Go-Spring's built-in HTTP server so the hertz servers own their ports.
spring.http.server.enabled=false

# Two instances, each naming its own RegisterFunc bean. Selection is explicit
# config: with two named beans and no register-func key, wiring would be
# ambiguous and fail loud.
spring.hertz.api.addr=127.0.0.1:18005
spring.hertz.api.register-func=apiRegister

spring.hertz.admin.addr=127.0.0.1:18006
spring.hertz.admin.register-func=adminRegister
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/multi-server-named-register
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

## Contrast with the dispatch example

The sibling [`examples/multi-server-dispatch`](../multi-server-dispatch/) uses one `RegisterFunc`
bean that dispatches on the `name` it is handed, so neither entry needs a `register-func` key.
This example instead keeps one bean per instance and selects it explicitly.

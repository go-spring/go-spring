# starter-luohua Basic Example

[English](README.md) | [中文](README_CN.md)

A minimal service that blank-imports starter-luohua. Luohua provides the SSO
validator, the error catalog and a propagator that turns business headers into
span attributes (it does not inject log fields); the application wires its
routes on top the way it would with any starter.

## What it teaches

- **Luohua's beans arrive by injection.** `Controller` takes a
  `security.TokenValidator`, the `*LuohuaSSO` and an `i18n.MessageSource`; the
  container wires them from `spring.luohua.identity` and `spring.luohua.i18n`.
- **`GET /token` is open.** It mints a luohua token for the demo user, carrying
  `orders:read`.
- **`GET /api/orders` is guarded** by the example's own gin adapter
  ([security_gin.go](security_gin.go)) over luohua's validator: no token is
  401, a token without the authority is 403, and a valid one answers with the
  subject and a message from the catalog.

## Configuration

`conf/app.properties`:

```properties
spring.gin.api.addr=127.0.0.1:18080
spring.luohua.identity.secret=example-secret
spring.luohua.identity.issuer=luohua
spring.luohua.i18n.default-locale=zh
```

## Manual Testing

Terminal 1, start the service and keep it running:

```bash
cd starter/starter-luohua/examples/basic
go run . -manual
```

Terminal 2:

```bash
curl -s http://127.0.0.1:18080/token                        # {"token":"..."}

curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:18080/api/orders   # 401

TOKEN=$(curl -s http://127.0.0.1:18080/token | sed -E 's/.*"token":"([^"]+)".*/\1/')
curl -s -H "Authorization: Bearer ${TOKEN}" http://127.0.0.1:18080/api/orders
```

The last call answers with the subject and the Chinese catalog message. Press
`Ctrl+C` in terminal 1 to stop the service.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example's unit tests, then builds and runs the example; the
example walks its own routes over HTTP, prints `SMOKE OK`, and exits non-zero on
failure. The script then asserts the port was released. No external service is
needed.

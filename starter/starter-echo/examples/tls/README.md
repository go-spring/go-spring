# starter-echo Example

[English](README.md) | [中文](README_CN.md)

One Echo server over mutual TLS. The certificates are generated at startup (`certs.go`), so
nothing secret is committed and nothing expires. TLS is plain starter configuration — the
instance's `spring.echo.tls.tls` block — and the `Driver` holds no TLS code at all.

## Verification

`check.sh` runs the example in-process: one server built from `spring.echo.tls` with
`cert-file`, `key-file` and `ca-file`, and three clients against it. The assertions cover a
client with the client certificate getting `200`, a client without one being rejected in the
handshake, and a plaintext request not reaching the route; the script then confirms the
listener was released.

## Features

- **TLS is configuration**: `tls.enabled`, `tls.cert-file` and `tls.key-file` turn the
  instance into an HTTPS server; the `Driver` mounts routes only
- **Mutual TLS**: `tls.ca-file` makes the server require and verify client certificates
- **Without a client certificate**: the handshake is rejected (`certificate required`) before
  any response exists
- **Plaintext**: an `http://` request to the TLS port never reaches the route; Go's HTTP
  server recognizes it and answers `400 Client sent an HTTP request to an HTTPS server.`
- **Certificates at startup**: a CA, a server leaf for `127.0.0.1` and a client leaf are
  written under `certs/` (gitignored), so the example ships no private key

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.echo.tls.addr=127.0.0.1:18444
spring.echo.tls.driver=api
spring.echo.tls.tls.enabled=true
spring.echo.tls.tls.cert-file=certs/server.crt
spring.echo.tls.tls.key-file=certs/server.key
spring.echo.tls.tls.ca-file=certs/ca.crt
```

## Manual Testing

Terminal 1, start the service and keep it running (it generates `certs/` first):
```bash
cd starter/starter-echo/examples/tls
go run . -manual
```

Terminal 2, call it with the generated client certificate:
```bash
curl --cacert certs/ca.crt --cert certs/client.crt --key certs/client.key \
  https://127.0.0.1:18444/ping
# -> pong

# Without the client certificate the handshake is rejected.
curl --cacert certs/ca.crt https://127.0.0.1:18444/ping
# -> curl: (56) OpenSSL SSL_read: certificate required
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 18444 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.

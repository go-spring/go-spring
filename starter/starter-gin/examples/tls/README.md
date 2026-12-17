# starter-gin Example

One server over mutual TLS. TLS is pure configuration — the `tls` block of the server's entry — so
the `Driver` mounts a plain route and contains no TLS code at all: `cert-file`/`key-file` is
the server pair, and `ca-file` makes the server require and verify client certificates.

The certificates are generated at startup (`certs.go`), so the example commits no private key and
nothing expires.

## Verification

`check.sh` runs the example in-process and the example asserts the server from three clients: with
the client certificate the HTTPS call gets 200; without one the server rejects the handshake
(`certificate required`); a plaintext HTTP request is answered by the TLS layer with 400 and never
reaches a handler. The script then requires the `SMOKE OK` marker and confirms the listener was
released.

## Features

- **Mutual TLS from config**: `spring.gin.tls.tls.enabled`, `cert-file`, `key-file` and `ca-file`
  on the server entry; no code
- **Client certificates required**: `ca-file` switches the server from TLS to mTLS
- **Plaintext refused**: the listener speaks TLS only
- **Generated certificates**: a CA, a server leaf for `127.0.0.1` and a client leaf, written under
  `certs/` on every start and kept out of the repository

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.gin.tls.addr=127.0.0.1:18443
spring.gin.tls.driver=api
spring.gin.tls.tls.enabled=true
spring.gin.tls.tls.cert-file=certs/server.crt
spring.gin.tls.tls.key-file=certs/server.key
spring.gin.tls.tls.ca-file=certs/ca.crt
```

The paths are relative to this example's directory. Leave out `ca-file` for one-way TLS, where the
server presents its certificate and clients verify it against their own root set.

## Manual Testing

Terminal 1, start the service and keep it running — it generates `certs/` before starting:
```bash
cd starter/starter-gin/examples/tls
go run . -manual
```

Terminal 2, call it. Trust the generated CA and present the client pair:
```bash
curl --cacert certs/ca.crt --cert certs/client.crt --key certs/client.key https://127.0.0.1:18443/ping
# -> pong

# Without the client certificate the handshake is rejected.
curl --cacert certs/ca.crt https://127.0.0.1:18443/ping
# -> curl: (56) ... certificate required

# Plaintext HTTP never reaches a handler.
curl http://127.0.0.1:18443/ping
# -> Client sent an HTTP request to an HTTPS server.
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
the three client cases with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 18443 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.

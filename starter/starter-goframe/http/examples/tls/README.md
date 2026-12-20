# starter-goframe/http TLS

[English](README.md) | [中文](README_CN.md)

TLS is native goframe code, so it is enabled on `Instance.HTTP`, the server
the `Server` bean builds with `NewInstance`. The starter binds only the address.

## What it teaches

**1. EnableHTTPS is the seam.** The `Server` bean calls
`instance.HTTP.EnableHTTPS(cert, key, tlsConfig)`; ghttp moves the configured
address to its HTTPS listener and drops the plaintext one at Start.

**2. Certificates are generated at startup.** `smoke/certs` writes a CA, a server
pair and an unrelated rogue CA. Nothing is committed and nothing expires.

**3. The self-test covers all three outcomes.** A client trusting the example CA
succeeds, a plaintext request is refused (`400 ... HTTPS server`), and a client
trusting the wrong CA fails certificate verification. A final trusted request
proves the server still works.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18443
spring.goframe-http.api.name=goframe-http-tls
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
curl --cacert certs/ca.crt https://127.0.0.1:18443/hello
curl -i http://127.0.0.1:18443/hello        # refused
curl --cacert certs/rogue-ca.crt https://127.0.0.1:18443/hello   # handshake fails
```

## Smoke test

```bash
./check.sh
```

The example self-asserts the trusted, plaintext and wrong-CA cases, prints
`SMOKE OK`, and the script checks the marker plus a graceful SIGTERM stop. No
external service is needed.

# starter-goframe/gRPC TLS

[English](README.md) | [中文](README_CN.md)

gRPC credentials are native `grpc.ServerOption`s, so they belong to the
`Server` bean, not to a starter config key.

## What it teaches

**1. The Server bean is the construction seam.** It loads the generated server
certificate, returns `grpc.Creds(credentials.NewTLS(...))` and hands it to
`NewInstance(config, opts...)`. It runs when the server is constructed, after
`main` wrote the certificates.

**2. Certificates are generated at startup.** `smoke/certs` writes a CA, a server
pair and an unrelated rogue CA; nothing is committed and nothing expires.

**3. The self-test covers both sides.** A client trusting the example CA
succeeds; a plaintext client cannot call the TLS listener; a final TLS call
proves the rejected attempt did not break the server.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-grpc.api.addr=127.0.0.1:18444
spring.goframe-grpc.api.name=goframe-grpc-tls
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
grpcurl -cacert certs/ca.crt -d '{"value":"world"}' \
  127.0.0.1:18444 example.v1.Greeter/Greet
```

## Smoke test

```bash
./check.sh
```

The example self-asserts the TLS call and the rejected plaintext call, prints
`SMOKE OK`, and the script checks the marker plus a graceful SIGTERM stop. No
external service is needed.

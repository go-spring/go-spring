# starter-dubbo TLS Example

One Triple service served over mutual TLS. The certificates are generated at startup, so the
example commits no private key and never expires.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. TLS is native configuration.** `spring.dubbo.global.config-file` hands
`conf/dubbogo.yaml` to the process-level instance, so TLS uses dubbo-go's own `tls_config` keys
and applies to every server the instance creates:

```yaml
dubbo:
  application:
    name: greeter-tls
  tls_config:
    ca-cert-file: certs/ca.crt       # enables mTLS on the server
    tls-cert-file: certs/server.crt
    tls-key-file: certs/server.key
    tls-server-name: localhost
```

**2. `WithCACertFile` means different things on the two sides.**

| Side | Option | Meaning |
| --- | --- | --- |
| server | `WithCACertFile` | the CA that signed **client** certificates; set, it turns on mTLS |
| server | `WithCertFile` / `WithKeyFile` | the server's own pair |
| client | `WithCACertFile` | the CA that signed the **server** certificate |
| client | `WithCertFile` / `WithKeyFile` | the client's own pair, presented when the server asks |
| client | `WithServerName` | the name checked against the server certificate's SANs |

**3. One-way TLS is the same configuration with one field removed**: drop the server's
`WithCACertFile` and the server stops asking for a client certificate; drop the client's pair and
the client presents none.

**4. The certificates are generated, not committed.** `certs.go` builds a CA, a server pair for
`localhost` / `127.0.0.1` and a client pair, and writes them under `certs/` (gitignored) before
`gs.RunSmoke` starts the application. Nothing in the example is a fixed secret.

## What the self-test asserts

- a client that presents the client pair and verifies the server against the CA succeeds over
  mutual TLS;
- a client that keeps the CA but presents no client certificate is rejected in the handshake
  (`tls: certificate required`).

The two clients are separate, so the second never reuses the first one's verified connection.

## Layout

- `idl/proto`: the generated Triple service
- `certs.go`: the certificate authority and the two leaf pairs
- `main.go`: the handler and the self-test
- `conf/app.properties`: the one server entry plus the native-file pointer
- `conf/dubbogo.yaml`: the native TLS configuration

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.tls.addr=127.0.0.1:20002
spring.dubbo.server.tls.driver=api
spring.dubbo.server.tls.protocol=tri
```

`conf/dubbogo.yaml`:

```yaml
dubbo:
  application:
    name: greeter-tls
  tls_config:
    ca-cert-file: certs/ca.crt
    tls-cert-file: certs/server.crt
    tls-key-file: certs/server.key
    tls-server-name: localhost
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-dubbo/examples/tls
go run . -manual
```

Terminal 2, call it with a mutually-authenticated client. TLS is a client-level option, and a
separate program has no container, so it builds its own client:
```go
cli, _ := client.NewClient(
    client.WithClientURL("127.0.0.1:20002"),
    client.WithClientTLSOption(
        tls.WithCACertFile("certs/ca.crt"),
        tls.WithCertFile("certs/client.crt"),
        tls.WithKeyFile("certs/client.key"),
        tls.WithServerName("localhost"),
    ),
)
svc, _ := greet.NewGreetService(cli)
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
// -> "Hello over mutual TLS from tls, Go-Spring!"
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
both directions above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 20002 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.

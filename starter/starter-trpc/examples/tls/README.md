# starter-trpc TLS Example

One tRPC service served over TLS, with the client authenticated as well — mutual TLS. The
certificates are generated at startup, so the example commits no private key and never expires.
The TLS side is configured entirely in `trpc_go.yaml`; Go-Spring provides the lifecycle.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. TLS is a service-entry key, not a starter key.** The server entry names its certificate pair
and the CA that signs client certificates:

```yaml
server:
  service:
    - name: trpc.helloworld.greet.GreetService
      ip: 127.0.0.1
      port: 8010
      tls_cert: certs/server.crt
      tls_key: certs/server.key
      ca_cert: certs/ca.crt      # require and verify a client certificate
```

**2. `ca_cert` means different things on the two sides.**

| Side | Field | Meaning |
| --- | --- | --- |
| server | `ca_cert` | the CA that signed **client** certificates; set, it turns on mTLS |
| client | `ca_cert` | the CA that signed the **server** certificate |
| client | `tls_cert` / `tls_key` | the client's own pair, presented when the server asks for one |
| client | `tls_server_name` | the name checked against the server certificate's SANs |

**3. One-way TLS is the same config with one field removed**: drop the server's `ca_cert` and the
server stops asking for a client certificate; drop the client's pair and the client presents none.

**4. Negatives need a fresh connection.** tRPC pools connections by target, so a second call with
a different TLS option would reuse the first connection and still succeed. The example passes
`client.WithDisableConnectionPool()` to force a new handshake per negative case.

**5. The certificates are generated, not committed.** `smoke/certs` builds a CA, a server pair for
`localhost` / `127.0.0.1` and a client pair, and writes them under `certs/` (gitignored) before
`trpc_go.yaml` is loaded. Nothing in the example is a fixed secret.

## What the self-test asserts

- the generated proxy calls with no option and succeeds over mutual TLS (address, pair and CA all
  from the file);
- a call that presents no client certificate is rejected in the handshake;
- a call that verifies the server against the wrong server name is rejected;
- the server still serves over mutual TLS after both rejections.

## Layout

- `idl/greet.proto`: the service
- `smoke/certs` (a shared package): the certificate authority and the two leaf pairs
- `main.go`: the handler and the self-test
- `trpc_go.yaml`: the server and client entries with their TLS fields

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-trpc/examples/tls
go run . -manual
```

Then call `trpc.helloworld.greet.GreetService/Greet` on `127.0.0.1:8010` with a tRPC client
configured for TLS; `certs/` holds the CA, the server pair and the client pair to point it at.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.

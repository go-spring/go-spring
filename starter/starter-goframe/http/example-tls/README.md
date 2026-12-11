# starter-goframe/http TLS Example

One goframe HTTP instance that speaks TLS only. The certificate pair is generated at startup, so
the example commits no private key and never expires. Go-Spring provides the lifecycle; TLS is
native ghttp configuration inside the `Driver`.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. TLS has no starter key.** The entry still has only `driver`, `addr` and `name`; the `Driver`
decides what the address means. A TLS listener is ordinary `ghttp.Server` configuration.

**2. Three calls, and what each one does.**

```go
svr.SetHTTPSAddr(c.Addr)                              // the HTTPS listener
svr.SetAddr("")                                       // no plaintext listener
svr.EnableHTTPS("certs/server.crt", "certs/server.key") // load the pair
svr.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}) // handshake policy
```

- `EnableHTTPS` returns nothing. When a file is missing it calls `Fatalf`, which exits the process —
  so `main` writes the certificates before the container starts.
- `SetTLSConfig` customizes the handshake and keeps the pair loaded by `EnableHTTPS`.
- ghttp starts a plaintext listener on `:0` by default. `SetAddr("")` removes it, so the configured
  address serves TLS only.

**3. ghttp can also serve both.** With `Address` and `HTTPSAddr` both set, ghttp listens on both:
plaintext on `addr`, TLS on `https-addr`. The opposite shorthand also exists: if only
`SetTLSConfig` is called (no `HTTPSAddr`), ghttp promotes `Address` to the HTTPS address and clears
the plaintext one. The example is explicit instead of relying on that promotion.

**4. Certificates are generated, not committed.** `certs.go` builds a CA, a server pair covering
`127.0.0.1` and `localhost`, and a second CA that signs nothing the server presents. `certs/` is
gitignored.

## What the self-test asserts

- an HTTPS request from a client trusting the generated CA succeeds and returns `Hello over TLS!`;
- a plaintext HTTP request to the same port is refused with `400 Client sent an HTTP request to an
  HTTPS server` (or a handshake error) and never reaches the handler;
- a client trusting the unrelated CA fails certificate verification in the handshake with
  `x509: certificate signed by unknown authority`;
- the trusted client still succeeds after the rejected handshakes;
- the listener is closed after `gs.RunSmoke` returns.

## Layout

- `certs.go`: the CA, the server pair and the rogue CA
- `main.go`: the TLS `Driver`, the handler and the self-test
- `conf/app.properties`: one goframe HTTP entry naming the TLS `Driver`

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-goframe/http/example-tls
go run . -manual
```

Terminal 2:
```bash
curl --cacert certs/ca.crt https://127.0.0.1:8443/hello
# -> Hello over TLS!

curl http://127.0.0.1:8443/hello
# -> 400 Client sent an HTTP request to an HTTPS server.
```

Press Ctrl+C to stop; the example then checks the listener is closed.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.

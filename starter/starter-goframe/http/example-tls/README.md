# starter-goframe/http TLS Example

One goframe HTTP instance that speaks TLS only. The certificate pair is generated at startup, so
the example commits no private key and never expires. Go-Spring provides the lifecycle and the
configured address; TLS is native ghttp configuration enabled inside the `RegisterFunc`.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. TLS has no starter key.** The entry still has only `addr` and `name`; the `RegisterFunc`
decides what the address means. A TLS listener is ordinary `ghttp.Server` configuration.

**2. One call enables HTTPS, and ghttp moves the address.**

```go
s.HTTP().EnableHTTPS("certs/server.crt", "certs/server.key",
	&tls.Config{MinVersion: tls.VersionTLS12})
```

- `EnableHTTPS` returns nothing. When a file is missing it calls `Fatalf`, which exits the
  process — so `main` writes the certificates before the container starts.
- The starter has already set the entry's `addr`. Enabling HTTPS makes ghttp move that address to
  the HTTPS listener and drop the plaintext one at `Start`, so the configured port serves TLS
  only. No separate `SetHTTPSAddr` / `SetAddr("")` is needed.
- The third argument is the handshake policy; it keeps the pair loaded by `EnableHTTPS`.

**3. ghttp can also serve both.** With `Address` and `HTTPSAddr` both set, ghttp listens on both:
plaintext on `addr`, TLS on `https-addr`. This example is deliberately TLS-only.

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
- `main.go`: the `RegisterFunc` that enables HTTPS, the handler and the self-test
- `conf/app.properties`: one goframe HTTP entry; the `RegisterFunc` turns it into a TLS listener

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

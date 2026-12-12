# starter-go-zero/rest TLS Example

[English](README.md) | [中文](README_CN.md)

One go-zero REST server over HTTPS. `rest.RestConf` has no starter key, so the
application's `OptionsFunc` sets `CertFile` / `KeyFile` before the native server
is constructed. go-zero's engine switches to HTTPS when either file is set. The
certificates are generated at startup into a temporary directory, so the example
commits no private key and never expires.

## What it shows

**1. TLS is a native `RestConf` field set by `OptionsFunc`.** The starter binds
only `addr` and `name`:

```go
gs.Provide(func() StarterGoZeroREST.OptionsFunc {
	return func(_ StarterGoZeroREST.Config, conf *rest.RestConf) error {
		conf.CertFile = tlsCertFiles.serverCert
		conf.KeyFile = tlsCertFiles.serverKey
		return nil
	}
})
```

`go-zero/rest/engine.go` checks the two fields in `engine.start`: when both are
empty it calls `StartHttp`, otherwise `StartHttps` / `ListenAndServeTLS`.

**2. The pieces have different owners.** `addr` / `name` come from
`spring.go-zero-rest`; the certificate paths come from the example, because
go-zero's native config has no starter binding for them:

```properties
spring.go-zero-rest.addr=0.0.0.0:8888
spring.go-zero-rest.name=greet-tls
```

**3. The certificates are generated, not committed.** `certs.go` builds a CA and
a server certificate for `localhost` / `127.0.0.1`, writes them under a fresh
`os.MkdirTemp` directory before wiring starts, and removes the directory when the
process returns. Nothing in the example is a fixed secret.

**4. A plaintext client is rejected.** The HTTPS listener answers a plain HTTP
request with `400` ("client sent an HTTP request to an HTTPS server"), so the
route is never reached. The self-test asserts a 200 would be the failure.

## What the self-test asserts

- an HTTPS client that trusts the generated CA gets `{"message":"Hi, world"}`;
- a plain `http://` request to the same port does not succeed (transport error
  or non-200);
- the application exits non-zero if either assertion fails.

## Manual testing

Terminal 1:

```bash
cd starter/starter-go-zero/rest/example-tls
go run . -manual
```

The program prints the temporary certificate directory. Terminal 2, using that
path:

```bash
CA=$(ls -dt /tmp/go-spring-go-zero-rest-tls-* | head -1)/ca.crt
curl --cacert "$CA" 'https://127.0.0.1:8888/greet?name=world'
# -> {"message":"Hi, world"}

curl -i 'http://127.0.0.1:8888/greet?name=world'
# -> HTTP/1.1 400 Bad Request ... Client sent an HTTP request to an HTTPS server.
```

Press `Ctrl+C` to stop.

## Smoke test

```bash
./check.sh
```

`check.sh` builds and runs the example, which generates the certificates,
performs both calls and asserts the results. Exit code 0 means pass; no external
service is needed.

# starter-go-zero/rest TLS Example

[English](README.md) | [中文](README_CN.md)

One go-zero REST server over HTTPS. TLS is a native `RestConf` field, so it lives
in `conf/api.yaml`; the starter adds no key and no code hook for it. The
certificates are generated into `certs/` before wiring, so nothing secret is
committed and nothing expires.

## What it teaches

**1. TLS is native configuration.** go-zero's engine switches to HTTPS when
`CertFile` and `KeyFile` are set, so they are written where go-zero's own
`main` would write them:

```yaml
Name: greet-tls
Mode: dev
Host: 127.0.0.1
Port: 8888
CertFile: certs/server.crt
KeyFile: certs/server.key
```

**2. The certificates are generated, not committed.** `certs.go` builds a CA
and a server certificate for `localhost` / `127.0.0.1` into `certs/` before
`gs.RunSmoke` wires the container. The directory is gitignored and regenerated
on every run.

**3. A plaintext client is rejected.** The HTTPS listener answers a plain HTTP
request with `400` ("client sent an HTTP request to an HTTPS server"), so the
route is never reached. A 200 would be the failure.

## Configuration

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.driver=api
spring.go-zero-rest.config-file=conf/api.yaml
```

## Manual testing

Terminal 1:

```bash
cd starter/starter-go-zero/rest/examples/tls
go run . -manual
```

Terminal 2, using the generated CA:

```bash
curl --cacert certs/ca.crt 'https://127.0.0.1:8888/greet?name=world'
# -> {"message":"Hi, world"}

curl -i 'http://127.0.0.1:8888/greet?name=world'
# -> HTTP/1.1 400 ... Client sent an HTTP request to an HTTPS server.
```

Press `Ctrl+C` to stop.

## Smoke test

```bash
./check.sh
```

`check.sh` builds and runs the example, which generates the certificates, makes
both calls, asserts the results and prints `SMOKE OK`. No external service is
needed.

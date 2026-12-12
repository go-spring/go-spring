# starter-go-zero/zrpc TLS Example

[English](README.md) | [中文](README_CN.md)

One go-zero zrpc server over TLS. `zrpc.RpcServerConf` has no TLS field, so the
`OptionsFunc` returns the native `grpc.Creds` `ServerOption`; the client uses
`zrpc.WithTransportCredentials`. The certificates are generated at startup into
a temporary directory, so the example commits no private key and never expires.

## What it shows

**1. TLS on the server is a native `grpc.ServerOption` returned by
`OptionsFunc`.** The starter binds only `addr` and `name`:

```go
gs.Provide(func() StarterGoZeroZRPC.OptionsFunc {
	return func(_ StarterGoZeroZRPC.Config, _ *zrpc.RpcServerConf) ([]grpc.ServerOption, error) {
		cert, _ := tls.LoadX509KeyPair(tlsCertFiles.serverCert, tlsCertFiles.serverKey)
		return []grpc.ServerOption{grpc.Creds(credentials.NewTLS(&tls.Config{
			Certificates: []tls.Certificate{cert},
		}))}, nil
	}
})
```

The `RegisterFunc` registers the service.

**2. TLS on the client is `zrpc.WithTransportCredentials`.** It is zrpc's alias
that ends in `grpc.WithTransportCredentials`:

```go
cli, _ := zrpc.NewClient(
	zrpc.RpcClientConf{Endpoints: []string{"127.0.0.1:8081"}, Timeout: 2000},
	zrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{RootCAs: pool})),
)
```

**3. The pieces have different owners.** `addr` / `name` come from
`spring.go-zero-zrpc`; the certificate paths and the transport credentials are
the example's, because the starter does not bind them:

```properties
spring.go-zero-zrpc.addr=0.0.0.0:8081
spring.go-zero-zrpc.name=greet-tls-rpc
```

**4. No protoc step.** The example declares its service by hand with
`grpc.ServiceDesc`, the same shape generated code uses, and uses the well-known
`wrapperspb.StringValue` message.

**5. The certificates are generated, not committed.** `certs.go` builds a CA and
a server certificate for `localhost` / `127.0.0.1`, writes them under a fresh
`os.MkdirTemp` directory before wiring starts, and removes the directory when the
process returns.

## What the self-test asserts

- a zrpc client with `zrpc.WithTransportCredentials` gets `"Hi, world"` over
  TLS;
- a plaintext zrpc client (no credentials) fails to invoke the method;
- the application exits non-zero if either assertion fails.

## Manual testing

Terminal 1:

```bash
cd starter/starter-go-zero/zrpc/example-tls
go run . -manual
```

The program prints the temporary certificate directory. Terminal 2, using that
path:

```bash
CA=$(ls -dt /tmp/go-spring-go-zero-zrpc-tls-* | head -1)/ca.crt
grpcurl -cacert "$CA" -d '{"value":"world"}' 127.0.0.1:8081 example.v1.Greeter/Greet
# -> {"value":"Hi, world"}
```

Press `Ctrl+C` to stop.

## Smoke test

```bash
./check.sh
```

`check.sh` builds and runs the example, which generates the certificates,
performs both calls and asserts the results. Exit code 0 means pass; no external
service is needed.

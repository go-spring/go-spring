# starter-go-zero/zrpc TLS Example

[English](README.md) | [中文](README_CN.md)

One go-zero zrpc server over TLS. `zrpc.RpcServerConf` has no TLS field, so the `Driver` adds the
native `grpc.Creds` `ServerOption` through `RpcServer.AddOptions`, and the client uses
`zrpc.WithTransportCredentials`. The certificates are generated at startup into a temporary
directory, so the example commits no private key and never expires.

## What it shows

**1. TLS on the server is a native `grpc.ServerOption`.** The starter binds only `addr`, `name` and
`driver`. A Driver that needs TLS follows the REPLACE shape: build the server with its register
callback, then add the option before the starter starts it:

```go
cert, _ := tls.LoadX509KeyPair(tlsCertFiles.serverCert, tlsCertFiles.serverKey)
svr := zrpc.MustNewServer(c.RpcServerConf(), func(s *grpc.Server) {
	s.RegisterService(&greeterServiceDesc, &greetingService{})
})
svr.AddOptions(grpc.Creds(credentials.NewTLS(&tls.Config{
	Certificates: []tls.Certificate{cert},
})))
return StarterGoZeroZRPC.NewServer(c, svr), nil
```

**2. TLS on the client is `zrpc.WithTransportCredentials`.** It is zrpc's alias that ends in
`grpc.WithTransportCredentials`:

```go
cli, _ := zrpc.NewClient(
	zrpc.RpcClientConf{Endpoints: []string{"127.0.0.1:8081"}, Timeout: 2000},
	zrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{RootCAs: pool})),
)
```

**3. The pieces have different owners.** `addr` / `name` come from
`spring.go-zero-zrpc.<name>`; the certificate paths and the transport credentials are the example's,
because the starter does not bind them:

```properties
spring.go-zero-zrpc.api.driver=tlsDriver
spring.go-zero-zrpc.api.addr=0.0.0.0:8081
spring.go-zero-zrpc.api.name=greet-tls-rpc
```

**4. No protoc step.** The example declares its service by hand with `grpc.ServiceDesc`, the same
shape generated code uses, and uses the well-known `wrapperspb.StringValue` message.

**5. The certificates are generated, not committed.** `certs.go` builds a CA and a server
certificate for `localhost` / `127.0.0.1`, writes them under a fresh `os.MkdirTemp` directory before
wiring starts, and removes the directory when the process returns.

## What the self-test asserts

- a zrpc client with `zrpc.WithTransportCredentials` gets `"Hi, world"` over TLS;
- a plaintext zrpc client (no credentials) fails to invoke the method;
- the application exits non-zero if either assertion fails.

## Manual testing

Terminal 1, start the server and keep it running:

```bash
cd starter/starter-go-zero/zrpc/example-tls
go run . -manual
```

The program prints the temporary certificate directory. Terminal 2, using that path:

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

`check.sh` builds and runs the example, which generates the certificates, performs both calls and
asserts the results. Exit code 0 means pass; no external service is needed.

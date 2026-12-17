# starter-go-zero/zrpc TLS Example

[English](README.md) | [中文](README_CN.md)

TLS in zrpc is not a `RpcServerConf` field: it is a `grpc.Creds` server option.
It therefore comes from the starter's native-options hook, `Driver`, while
the config file owns the rest of the server:

```go
// options is the native option list the server is built with.
func (apiDriver) options(c StarterGoZeroZRPC.Config) ([]grpc.ServerOption, error) {
	cert, err := tls.LoadX509KeyPair(serverCert, serverKey)
	if err != nil {
		return nil, err
	}
	return []grpc.ServerOption{grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
	}))}, nil
}
```

The certificates are generated before wiring, so nothing secret is committed.
A client uses `zrpc.WithTransportCredentials` and trusts the generated CA; a
plaintext client is rejected.

## What the self-test asserts

- a TLS client that trusts the generated CA gets `Hi, world`;
- a plaintext zrpc client cannot call the TLS listener;
- the process exits non-zero on either failure.

## Smoke test

```bash
./check.sh
```

No external service is needed.

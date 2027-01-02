# starter-kitex TLS Example

A standard thrift Kitex service served over TLS. On the server TLS is a config key: the `spring.kitex.tls` block
gives `NewInstance` a `tls.Listener` and switches the transport to gonet, so the `Server` bean only registers the
service. The client supplies a TLS-dialing `remote.Dialer` with the same transport. No registry, no docker. The
certificates are generated at startup, so nothing secret is committed.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. TLS on the server is three keys.** `conf/app.properties` turns the block on and points it at the generated
pair. The `Server` bean is the basic example's and adds no option:

```properties
spring.kitex.tls.enabled=true
spring.kitex.tls.cert-file=certs/server.crt
spring.kitex.tls.key-file=certs/server.key
```

**2. The transport is gonet on both sides.** Kitex's default netpoll server reads the socket's fd directly and
cannot see the TLS layer. With the block on, `NewInstance` switches the server to the gonet transport, which
accepts from a `tls.Listener` directly. The client has to pick gonet itself.

**3. The client needs a TLS dialer *and* the gonet transport.** `client.WithDialer` receives a
`remote.Dialer`; its `DialTimeout` opens a `tls.Conn` with the generated CA and `ServerName`
`localhost`:

```go
client.WithTransHandlerFactory(gonet.NewCliTransHandlerFactory()),
client.WithDialer(remote.SynthesizedDialer{DialFunc: func(network, address string, timeout time.Duration) (net.Conn, error) {
    conn, err := tls.DialWithDialer(&net.Dialer{Timeout: timeout}, network, address, cfg)
    if err != nil {
        return nil, err
    }
    return newTLSConn(conn), nil
}}),
```

gonet's transport extension asserts the connection implements its buffered reader/writer. gonet's
own dialer wraps a net.Conn that way, but the wrapper is unexported and a TLS dialer must hand back
the `tls.Conn` it created, so the example provides the small `tlsConn` wrapper using the public
`bufiox` constructors.

**4. A plaintext client is rejected in the handshake.** The server's TLS reader cannot parse thrift
bytes as a ClientHello, so it closes the connection; the client call fails instead of succeeding.

**5. Certificates are generated, not committed.** `smoke/certs` builds a CA and a server pair for
`localhost` / `127.0.0.1` and writes them under `certs/` (gitignored) before the application starts.

## What the self-test asserts

- a TLS client that trusts the generated CA and verifies `localhost` completes an Echo round trip;
- a plaintext client calling the same address fails instead of completing the handshake.

## Layout

- `idl/echo.thrift`: the service
- `kitex_gen/`: the generated stubs
- `smoke/certs` (a shared package): the certificate authority and the server pair
- `main.go`: the Server bean, the handler and the self-test
- `conf/app.properties`: the server's addr, name and `tls` block

## Manual Testing

Terminal 1, start the service and keep it running:

```bash
cd starter/starter-kitex/examples/tls
go run . -manual
```

The service listens on `127.0.0.1:8888`. A Kitex client must connect with the gonet transport and a
TLS dialer trusting `certs/ca.crt` with `ServerName` `localhost`; `certs/` holds the CA and the
server pair.

Press `Ctrl+C` to stop the service.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example; the example self-asserts the TLS round trip and the
plaintext client's rejection, and exits non-zero on failure. No external service is needed.

# starter-kitex Protobuf Example

[English](README.md) | [中文](README_CN.md)

One Kitex server configured under `spring.kitex`, serving one `EchoService`
generated from a **protobuf** IDL. Because the service is defined in protobuf,
the single port serves both protobuf transports at once — **KitexProtobuf**
(Kitex's own payload over TTHeader, the default) and **gRPC** (protobuf over
HTTP/2): the server sniffs each connection and dispatches accordingly, and the
client picks the wire protocol per call with `client.WithTransportProtocol`.
The application contributes one `Driver` bean that registers the generated
service on the server the starter builds. No registry and no docker.

## What it teaches

**1. One server, two transports.** Nothing protocol-specific is configured on
the server; the choice is the client's:

```go
cli, _ := echoservice.NewClient("echo-protobuf", client.WithHostPorts(addr))                 // KitexProtobuf
cli, _ := echoservice.NewClient("echo-protobuf", client.WithHostPorts(addr),
	client.WithTransportProtocol(transport.GRPC))                                             // gRPC
```

**2. The Driver registers the generated service.** The protobuf codegen adds
no compatible-unary middleware, so `compatible-unary-middleware` stays off
(the starter's default) — the opposite of the thrift examples:

```go
gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("api")

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	srv, err := StarterKitex.NewServer(c)
	if err != nil {
		return nil, err
	}
	if err := echoservice.RegisterService(srv.Server(), &EchoServiceImpl{}); err != nil {
		return nil, err
	}
	return srv, nil
}
```

**3. The self-test proves both transports.** It calls `Echo` once over each
and asserts the message round-trips.

## Configuration

`conf/app.properties`:

```properties
spring.kitex.addr=127.0.0.1:8894
spring.kitex.driver=api
spring.kitex.name=echo-protobuf
```

## Manual Testing

```bash
cd starter/starter-kitex/examples/protobuf
go run . -manual
```

The server listens on `:8894` and answers both KitexProtobuf and gRPC clients.

## Smoke Test

```bash
./check.sh
```

The example self-asserts one call per transport, prints `SMOKE OK`, and
`check.sh` asserts the listener is released afterwards. No external service is
needed.

## Regenerating the stubs

After editing `idl/echo.proto` (needs the `kitex` tool plus `protoc` and
`protoc-gen-go` on PATH):

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
./scripts/gen-code.sh
```

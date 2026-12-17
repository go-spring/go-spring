# starter-kitex Generic Call Example

[English](README.md) | [中文](README_CN.md)

The server is the ordinary thrift one: a generated `EchoService` registered on
the server the starter builds, exactly as in `examples/basic`. The client has
**no generated stubs at all** — it parses `idl/echo.thrift` at runtime, wraps it
in Kitex's JSON<->Thrift codec, and invokes the service by method name with a
JSON body. The wire bytes are the same TTHeader/Thrift either way, so the
generic client dials the plain server and the server needs no "generic" setup.

## What it teaches

**1. The generic client is built from the IDL file, not from Go code.**

```go
p, _ := generic.NewThriftFileProvider("idl/echo.thrift") // parse the IDL at runtime
g, _ := generic.JSONThriftGeneric(p)                     // JSON <-> Thrift codec
cli, _ := genericclient.NewClient("echo-generic", g, client.WithHostPorts(addr))
resp, _ := cli.GenericCall(ctx, "Echo", `{"message":"hi"}`) // resp is a JSON string
```

**2. The payload is the flat request struct as JSON**, and the response is the
flat response struct as JSON — the codec learns every method's shape from the
IDL, so no `EchoRequest` type exists in the client.

**3. The server side is unchanged from the thrift example.** Same `Driver`
registering the generated service, same `compatible-unary-middleware=true` for
a thrift-generated service. A gateway that proxies REST/JSON to an internal
thrift service is the real-world use: it never links the service's stubs.

## Configuration

`conf/app.properties`:

```properties
spring.kitex.addr=127.0.0.1:8895
spring.kitex.driver=api
spring.kitex.name=echo-generic
spring.kitex.compatible-unary-middleware=true
```

## Manual Testing

```bash
cd starter/starter-kitex/examples/generic
go run . -manual
```

The server listens on `:8895` and answers both typed thrift clients and the
generic one.

## Smoke Test

```bash
./check.sh
```

The example self-asserts one generic call against the in-process server,
prints `SMOKE OK`, and `check.sh` asserts the listener is released. No external
service is needed.

## Regenerating the server stubs

After editing `idl/echo.thrift` (the client reads the IDL directly, only the
server has stubs):

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```

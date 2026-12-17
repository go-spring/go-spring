# starter-goframe/gRPC Streaming

[English](README.md) | [中文](README_CN.md)

goframe adds no stream abstraction: a streaming service is registered on
`Server.GRPC()` exactly like a unary one, and grpcx's native stream tracing
wraps each stream.

## What it teaches

**1. One registrar for every RPC shape.** `stream.RegisterNumbersServer(s.GRPC(), ...)`
registers server-streaming `Count` and bidirectional-streaming `Talk`.

**2. Server streaming ends with EOF.** `Count(5)` sends 1..5 and returns; the
client's `Recv` loop ends with `io.EOF`.

**3. Bidirectional streaming interleaves.** `Talk` echoes each line as it
arrives and ends the stream when the client closes its side.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-grpc.numbers.addr=127.0.0.1:18121
spring.goframe-grpc.numbers.driver=api
spring.goframe-grpc.numbers.name=goframe-grpc-stream
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2: use `grpcurl` against `stream.Numbers/Count` and
`stream.Numbers/Talk`, or run `./check.sh` for the scripted client.

## Smoke test

```bash
./check.sh
```

The example drives both streaming modes with a real gRPC client, prints
`SMOKE OK`, and the script checks the marker plus a graceful SIGTERM stop. No
external service is needed.

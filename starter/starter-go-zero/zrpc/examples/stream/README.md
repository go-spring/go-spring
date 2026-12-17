# starter-go-zero/zrpc Streaming Example

[English](README.md) | [中文](README_CN.md)

A hand-written `grpc.ServiceDesc` with one server-streaming method (`Count`) and
one client-streaming method (`Sum`), registered through the application's
`Driver`. The client uses `grpc.ClientConn.NewStream` directly — no
generated stubs.

Streaming needs no starter feature. The native `conf/numbers.yaml` owns health
and timeout; the `Driver` registers the service; the client drives both
stream modes and asserts the ordered replies and the clean `io.EOF`.

## What the self-test asserts

- server streaming `Count(5)` delivers `1..5` in order and closes cleanly;
- client streaming `Sum(1..10)` answers `55` and the next receive is `io.EOF`.

## Configuration

```properties
spring.go-zero-zrpc.addr=127.0.0.1:8081
spring.go-zero-zrpc.driver=api
spring.go-zero-zrpc.config-file=conf/numbers.yaml
```

## Smoke test

```bash
./check.sh
```

No external service is needed.

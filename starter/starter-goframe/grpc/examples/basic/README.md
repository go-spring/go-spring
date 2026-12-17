# starter-goframe/gRPC Basic

[English](README.md) | [中文](README_CN.md)

Two configured gRPC entries with different behavior, each built by its own named
`Driver` bean (`driver.go`). A driver never branches on the instance name, so the
difference is two beans, selected per entry.

## What it teaches

**1. Entries are independent servers.** `spring.goframe-grpc.api` and
`spring.goframe-grpc.admin` become two `gs.Server` beans on two ports.

**2. One Driver per entry.** The `admin` Driver prefixes its instance's echo, so
a client can tell which entry answered; the `api` Driver does not.

**3. Business statuses pass through unchanged.** The reserved message `fail`
returns `codes.InvalidArgument` with its message intact.

**4. Shutdown releases both listeners.** The example asserts both ports are
closed after the container stops.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-grpc.api.addr=127.0.0.1:18001
spring.goframe-grpc.api.driver=api
spring.goframe-grpc.api.name=goframe-grpc-api
spring.goframe-grpc.admin.addr=127.0.0.1:18011
spring.goframe-grpc.admin.driver=admin
spring.goframe-grpc.admin.name=goframe-grpc-admin
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:18001 echo.EchoService/Echo
grpcurl -plaintext -d '{"message":"hello"}' 127.0.0.1:18011 echo.EchoService/Echo
grpcurl -plaintext -d '{"message":"fail"}' 127.0.0.1:18001 echo.EchoService/Echo
```

## Smoke test

```bash
./check.sh
```

The example self-asserts both entries and the business error over real gRPC
calls, prints `SMOKE OK`, and the script checks the marker plus graceful
SIGTERM stops on both ports. No external service is needed.

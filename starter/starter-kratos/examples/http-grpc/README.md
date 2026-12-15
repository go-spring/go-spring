# starter-kratos HTTP + gRPC Example

[English](README.md) | [中文](README_CN.md)

Runs `starter-kratos/http` and `starter-kratos/grpc` together in one Go-Spring
process, sharing a single `*Greeter` bean across both protocols.

## Smoke test

```bash
GOWORK=off go test ./...
GOWORK=off ./check.sh
```

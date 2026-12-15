# starter-goframe HTTP + gRPC 联合示例

[English](README.md) | [中文](README_CN.md)

在同一个 Go-Spring 进程中同时运行 `starter-goframe/http` 和 `starter-goframe/grpc`，
通过依赖注入让 HTTP 与 gRPC 共享同一个 `*Greeter` 单例 Bean。

## 运行冒烟测试

```bash
GOWORK=off go test ./...
GOWORK=off ./check.sh
```

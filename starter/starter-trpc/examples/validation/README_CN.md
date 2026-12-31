# starter-trpc 参数校验示例

把请求校验做成 tRPC-Go 的 filter：规则写在 `greet.proto` 的注解里，`trpc_go.yaml` 里声明的
`validation` filter 在 handler 之前执行。示例没有手写任何校验代码。

[English](README.md) | [中文](README_CN.md)

## 它讲了什么

**1. 规则在 IDL 里，紧挨着它约束的字段。**

```protobuf
import "validate/validate.proto";

message GreetRequest {
  string name = 1 [(validate.rules).string = {min_len: 1, max_len: 20}];
  int32 age = 2 [(validate.rules).int32 = {gte: 0, lte: 150}];
}
```

`protoc-gen-validate` 把它们生成为 `greet.pb.validate.go`：每个 message 上的
`Validate() error` 方法。filter 通过一个小接口调用它，所以请求类型不认识 filter，
filter 也不认识请求类型。

**2. 开启只需两行。** 匿名导入插件，并把 filter 名称写进配置：

```go
import _ "trpc.group/trpc-go/trpc-filter/validation"
```

```yaml
server:
  filter:
    - validation
```

写在某个 service entry 下就只对该服务生效；写在 `client.filter` 下则在客户端校验响应。

**3. 违反规则的请求到不了 handler。** filter 返回 `errs.RetServerValidateFail`（错误码 51），
错误信息里带字段名和规则：

```
invalid GreetRequest.Age: value must be inside range [0, 150]
```

**4. 错误码可配置。** `plugins.auth.validation.server_validate_err_code` 可以把 51 换成产品
自己的错误码空间；`enable_error_log` 会加一行本地日志。

**5. 边界是闭区间。** `gte: 0, lte: 150` 接受 0 和 150；自测覆盖了上边界。

## 重新生成

`idl/gen.sh` 先用 `trpc create` 生成桩代码，再用 `protoc-gen-validate` 生成
`greet.pb.validate.go`。第二步需要 protobuf 的 well-known types 在 include 路径上；
如果 `protoc` 不自带，设置 `PROTOBUF_INCLUDE`。

## 目录

- `idl/greet.proto`：带校验注解的服务定义
- `idl/proto/greet.pb.validate.go`：生成的 `Validate` 方法
- `main.go`：实现与自测
- `trpc_go.yaml`：`validation` filter 与服务条目

## 手动测试

终端 1 启动服务并保持运行：
```bash
cd starter/starter-trpc/examples/validation
go run . -manual
```

调用 `127.0.0.1:8011` 上的 `trpc.helloworld.greet.GreetService/Greet`：传空 `name`
会看到错误码 51，传合法值会看到问候语。

验证完毕后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成；退出码 0 表示通过。不需要任何外部服务。

# starter-trpc RESTful 示例

同一份 protobuf 服务，同时用三种协议对外提供，外加一个标准 HTTP 处理器。用哪种协议、监听哪个端口，全部由 `trpc_go.yaml` 决定，代码只注册一次。

[English](README.md) | [中文](README_CN.md)

## 学到什么

**1. 一套 PB，三种协议。** tRPC-Go 支持三种基于 HTTP 的服务形态：

| 形态 | yaml 里的 protocol | 路由从哪来 | 本示例的端口 |
| --- | --- | --- | --- |
| tRPC 协议 | `trpc` | 桩代码 | 8002 |
| 泛 HTTP RPC | `http` | 桩代码，URL 是 `/包名.服务名/方法名` | 8003 |
| RESTful | `restful` | proto 里的 `trpc.api.http` 注解 | 8004 |
| 标准 HTTP 服务 | `http_no_protocol` | 自己写的 handler，不需要 IDL | 8005 |

**tRPC 要求每个 service 条目使用不同的端口**，所以同一服务开三种协议就是三个条目。

**2. 代码只注册一次。** `pb.RegisterGreeterService(s, impl)` 会把服务描述交给 server 下的所有 service 条目，
每个条目各取所需：tRPC 和泛 HTTP 取一元 handler，RESTful 取生成的绑定。handler 本身完全不知道请求来自哪种协议，
框架把 HTTP 转码成同样的 protobuf 消息。

**3. HttpRule 决定字段从哪里来。** 三种来源可以在一个接口里同时出现：

```protobuf
rpc GreetFor(GreetForRequest) returns (HelloReply) {
  option (trpc.api.http) = {
    post: "/v1/users/{user}/greetings"   // user → URL 路径
    body: "text"                         // text → 请求体
  };                                     // style → 没被绑定的字段自动成为查询参数
};
```

- `body: "*"` 表示整个请求体就是请求消息
- `additional_bindings` 给同一个 RPC 追加别的路由
- `trpc create` 会根据注解生成 RESTful 桩代码，不需要额外参数

**4. RESTful 可以自己定成功状态码。** handler 里调用
`restful.SetStatusCodeOnSucceed(ctx, http.StatusCreated)`，响应就是 201。不设置默认 200。

**5. 业务错误码用 `errs.New`，三种协议各自承载。** 这是官方推荐的做法，框架据此识别业务失败：

| 协议 | 表现 |
| --- | --- |
| tRPC | 调用返回 error，`errs.Code(err)` 得到业务码 |
| 泛 HTTP RPC | HTTP 状态 200、响应体为空，业务码在响应头 `Trpc-Func-Ret` |
| RESTful | HTTP 状态 500，响应体是 `{"code":12001,"message":"..."}` |

注意两种 HTTP 的差别：泛 HTTP RPC 保持和 tRPC 一致（失败时 body 为空，错误放头部）；RESTful 则渲染成 HTTP 风格的错误响应。

**6. filter 对所有条目生效。** `server.filter` 里点名的 `recovery` 同时保护三种协议的 handler。

## 代码结构

- `idl/greet.proto`：服务定义和 HttpRule 注解。改完后运行 `./idl/gen.sh` 重新生成
- `main.go`：服务实现和自断言
- `trpc_go.yaml`：四个 service 条目

## 手动验证

```bash
cd starter/starter-trpc/examples/restful
go run . -manual
```

另开一个终端：

```bash
# RESTful
curl -XPOST -H"Content-Type: application/json" -d'{"name":"world"}' 127.0.0.1:8004/v1/hello
curl 127.0.0.1:8004/v1/hello/world
curl -XPOST -H"Content-Type: application/json" -d'"hi"' '127.0.0.1:8004/v1/users/Ada/greetings?style=loud' -i

# 泛 HTTP RPC：URL 就是服务名加方法名
curl -XPOST -H"Content-Type: application/json" -d'{"name":"world"}' 127.0.0.1:8003/trpc.helloworld.rest.Greeter/Hello

# 标准 HTTP
curl 127.0.0.1:8005/healthz
```

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

自断言覆盖三种协议的正常调用、RESTful 的路径/请求体/查询参数三种字段来源、201 状态码、业务错误码在三种协议下的表现，
以及标准 HTTP 处理器。不需要任何外部服务，退出码 0 表示通过。

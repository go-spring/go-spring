# starter-kitex 泛化调用示例

[English](README.md) | [中文](README_CN.md)

server 就是普通的 thrift 服务：生成的 `EchoService` 注册到 starter 构建的 server 上，与
`examples/basic` 完全一致。客户端则**完全没有生成的桩代码**——它在运行时解析
`idl/echo.thrift`，用 Kitex 的 JSON<->Thrift 编解码器包一层，按方法名 + JSON 负载调用。
两者在网络上流的是同一份 TTHeader/Thrift 字节，所以泛化客户端直接打普通 server，
server 侧不需要任何"泛化"改造。

## 展示内容

**1. 泛化客户端由 IDL 文件构建，而不是由 Go 代码构建。**

```go
p, _ := generic.NewThriftFileProvider("idl/echo.thrift") // 运行时解析 IDL
g, _ := generic.JSONThriftGeneric(p)                     // JSON <-> Thrift 编解码器
cli, _ := genericclient.NewClient("echo-generic", g, client.WithHostPorts(addr))
resp, _ := cli.GenericCall(ctx, "Echo", `{"message":"hi"}`) // resp 是 JSON 字符串
```

**2. 负载是扁平请求结构体的 JSON**，响应是扁平响应结构体的 JSON——编解码器从 IDL 学到每个
方法的形状，客户端里根本不存在 `EchoRequest` 这个类型。

**3. server 侧与 thrift 示例完全相同。** 同样是 `Driver` 注册生成的服务，同样因为服务由
thrift 生成而设 `compatible-unary-middleware=true`。把 REST/JSON 代理到内部 thrift 服务的
API 网关是它的真实场景：网关永远不链接服务的桩代码。

## 配置

`conf/app.properties`：

```properties
spring.kitex.addr=127.0.0.1:8895
spring.kitex.driver=api
spring.kitex.name=echo-generic
spring.kitex.compatible-unary-middleware=true
```

## 手动测试

```bash
cd starter/starter-kitex/examples/generic
go run . -manual
```

server 监听 `:8895`，同时应答带类型的 thrift 客户端和泛化客户端。

## 冒烟测试

```bash
./check.sh
```

示例对进程内的 server 做一次泛化调用自断言，打印 `SMOKE OK`；`check.sh` 随后断言
listener 已释放。不需要任何外部服务。

## 重新生成 server 桩代码

修改 `idl/echo.thrift` 后（客户端直接读 IDL，只有 server 有桩代码）：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./scripts/gen-code.sh
```

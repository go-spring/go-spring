# starter-kitex Protobuf 示例

[English](README.md) | [中文](README_CN.md)

在 `spring.kitex` 下配置一个 Kitex server，提供由 **protobuf** IDL 生成的 `EchoService`。
由于服务用 protobuf 定义，同一个端口同时服务两种 protobuf 传输——**KitexProtobuf**
（Kitex 自有的 TTHeader 载荷，默认）与 **gRPC**（HTTP/2 上的 protobuf）：server 嗅探每条
连接并据此分发，客户端通过 `client.WithTransportProtocol` 在每次调用时选择线上协议。
应用提供一个 `Driver` bean，把生成的服务注册到 starter 构建的 server 上。不使用注册中心，
也不需要 docker。

## 展示内容

**1. 一个 server，两种传输。** server 侧不配置任何协议相关项，选择权在客户端：

```go
cli, _ := echoservice.NewClient("echo-protobuf", client.WithHostPorts(addr))                 // KitexProtobuf
cli, _ := echoservice.NewClient("echo-protobuf", client.WithHostPorts(addr),
	client.WithTransportProtocol(transport.GRPC))                                             // gRPC
```

**2. Driver 注册生成的服务。** protobuf 代码生成不包含 compatible-unary 中间件，所以
`compatible-unary-middleware` 保持关闭（starter 默认）——与 thrift 示例相反：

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

**3. 自测覆盖两种传输。** 各调用一次 `Echo`，断言消息原样往返。

## 配置

`conf/app.properties`：

```properties
spring.kitex.addr=127.0.0.1:8894
spring.kitex.driver=api
spring.kitex.name=echo-protobuf
```

## 手动测试

```bash
cd starter/starter-kitex/examples/protobuf
go run . -manual
```

server 监听 `:8894`，同时应答 KitexProtobuf 与 gRPC 客户端。

## 冒烟测试

```bash
./check.sh
```

示例对每种传输各做一次调用自断言，打印 `SMOKE OK`；`check.sh` 随后断言 listener 已释放。
不需要任何外部服务。

## 重新生成桩代码

修改 `idl/echo.proto` 后（需要 `kitex` 工具以及 PATH 上的 `protoc` 与 `protoc-gen-go`）：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
./scripts/gen-code.sh
```

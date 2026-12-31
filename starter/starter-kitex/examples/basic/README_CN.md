# starter-kitex 基础示例

[English](README.md) | [中文](README_CN.md)

在 `spring.kitex` 下配置一个 Kitex server。starter 不注册服务、不装中间件：应用提供一个
名为 `kitex` 的 `Server` bean，在 starter 构建出的 server 上注册服务。不使用注册中心，
也不需要 docker，客户端直接连 `host:port`。

## 讲了什么

**一个 `Server` bean、一个服务、一次调用。** `Build` 拿到配置生成的 option，一个都不加，
在返回的实例上注册服务。中间件是[中间件示例](../middleware/)的主题。

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

## 配置

`conf/app.properties`：

```properties
spring.kitex.addr=127.0.0.1:8888
spring.kitex.name=echo-api
spring.kitex.compatible-unary-middleware=true
```

打开 `compatible-unary-middleware` 是因为 starter 自行构建原生 server，没有走会自动加上它的
生成版 `NewServer`。

## 手动验证

终端 1，启动服务并保持运行：

```bash
cd starter/starter-kitex/examples/basic
go run . -manual
```

服务监听 `127.0.0.1:8888`。用生成的 Kitex 客户端代码调用：echo 请求原样返回消息。验证完成后
`Ctrl+C` 退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例自断言一次调用，打印 `SMOKE OK`，失败时非零退出；脚本随后
断言端口已释放。不需要任何外部服务。

## 重新生成 Thrift 桩代码

修改 `idl/echo.thrift` 后：

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
go install github.com/cloudwego/thriftgo@latest
./idl/gen.sh
```

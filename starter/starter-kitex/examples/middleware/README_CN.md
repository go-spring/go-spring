# starter-kitex 中间件示例

[English](README.md) | [中文](README_CN.md)

展示 Kitex 在调用两侧的原生中间件。starter 什么都不安装：应用在 `Server` bean 里把
server 中间件交给 `NewInstance`，客户端在自己的选项里带上 client 中间件。

## 讲了什么

**1. Server 中间件是原生 `server.Option`。** `Server` bean 把三个中间件交给
`NewInstance`，由它追加到配置选项之后：

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	instance, err := StarterKitex.NewInstance(config,
		server.WithMiddleware(loggingMW),
		server.WithMiddleware(requestIDMW),
		server.WithMiddleware(blockMW),
	)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

**2. 中间件按给出的顺序嵌套。** 第一个在最外层，handler 在最里层；出来时每个再跑一遍。
示例记录一次调用的每一步，断言的正是这个顺序：

```
client > logging > requestID > block > handler block < requestID < logging < client <
```

**3. 中间件可以通过 context 给 handler 传东西。** `requestIDMW` 往 context 里放一个
id，handler 读出来，应答 `req-42: Go-Spring`。

**4. 中间件可以不经 handler 直接应答。** 遇到消息 `blocked`，`blockMW` 返回错误，
不调 `next`：

```
client > logging > requestID > block > block ! requestID < logging < client <
```

thrift 方法的请求是生成的 args 结构体，这里是 `*echo.EchoServiceEchoArgs`；声明的参数
是它的 `Req` 字段。

**5. Client 中间件是原生 `client.Option`。** 示例自己创建客户端并传
`client.WithMiddleware(clientMW)`。它包住整次调用，所以运行在 server 所做的一切之外，
策略属于调用方。

## 配置

```properties
spring.kitex.addr=127.0.0.1:8889
spring.kitex.name=echo-middleware
spring.kitex.compatible-unary-middleware=true
```

## 冒烟测试

```bash
./check.sh
```

示例自断言执行顺序、经 context 传过去的值和被拦截的请求，打印 `SMOKE OK`，`check.sh`
再断言端口已释放。无需外部服务。

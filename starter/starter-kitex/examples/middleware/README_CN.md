# starter-kitex 中间件示例

[English](README.md) | [中文](README_CN.md)

展示 Kitex 在调用两侧的原生中间件。starter 什么都不安装：应用通过
`Driver` 提供 server 中间件，通过客户端自己的选项提供 client 中间件。

## 讲了什么

**1. Server 中间件是原生 `server.Option`。** `Driver` 返回
`server.WithMiddleware(countingServerMW)` 与 TTHeader meta handler，starter
把它们追加到配置选项之后：

```go
gs.Provide(func(g *Greeter) StarterKitex.Driver { return &apiDriver{g: g} }).Name("api")

// options is the native option list the server is built with.
func (d *apiDriver) options(c StarterKitex.Config) ([]server.Option, error) {
	return []server.Option{
		server.WithMiddleware(countingServerMW),
		server.WithMetaHandler(transmeta.ServerTTHeaderHandler),
	}, nil
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, _ := d.options(c)
	srv, err := StarterKitex.NewServer(c, opts...) // the configured options, then these
	if err != nil {
		return nil, err
	}
	if err := echoservice.RegisterService(srv.Server(), &EchoServiceImpl{greeter: d.g}); err != nil {
		return nil, err
	}
	return srv, nil
}
```

**2. Client 中间件是原生 `client.Option`。** 示例自己创建客户端并传
`client.WithMiddleware(countingClientMW)`，策略属于调用方而不是 server。

**3. 两个计数器证明中间件执行。** 示例断言两侧计数都非零，说明中间件确实围绕
调用运行。

**4. 业务错误走 TTHeader。** `fail` 请求返回
`kerrors.NewBizStatusError(12001, ...)`；客户端用
`kerrors.FromBizStatusError` 读回，这需要两端都安装 TTHeader handler。

## 配置

```properties
spring.kitex.addr=127.0.0.1:8889
spring.kitex.driver=api
spring.kitex.name=echo-middleware
spring.kitex.compatible-unary-middleware=true
```

## 冒烟测试

```bash
./check.sh
```

示例自断言调用、两个中间件与业务错误，打印 `SMOKE OK`，`check.sh` 再断言端口
已释放。无需外部服务。

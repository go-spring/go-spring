# starter-go-zero/rest 示例

[English](README.md) | [中文](README_CN.md)

一个 go-zero REST server，遵循 starter 的模型：原生 `RestConf` 文件拥有全部
原生字段，entry 拥有 endpoint，`Server` bean 挂载路由。应用用真实 HTTP
客户端自断言，失败时以非零退出。

## 讲了什么

**1. 原生配置归原生。** `conf/api.yaml` 是 go-zero 配置，由 `conf.Load` 加载，
`Timeout`、内置中间件开关等 `RestConf` 字段都用 go-zero 自己的 key，starter
不再镜像一套：

```yaml
Name: greet
Mode: dev
Host: 127.0.0.1
Port: 8888
Timeout: 200
```

文件本身必须可独立加载（go-zero 要求 `Name`、`Host`、`Port`）；
`spring.go-zero-rest.addr` 随后覆盖 endpoint。

**2. Server bean 是被注入的 bean。** 它的构造函数拿到 handler bean，路由使用
注入的 `Greeter` 而不是包级全局；它的 `Build` 调 `NewInstance`，再在返回的
原生 server 上把路由挂上去：

```go
gs.Provide(func(g *Greeter) StarterGoZeroREST.Server { return &apiServer{g: g} }).Name("go-zero-rest")

func (d *apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	routes(instance.REST, d.g)
	return instance, nil
}
```

**3. 使用 go-zero 自己的响应工具。** `httpx.OkJson` 写成功响应；
`httpx.ErrorCtx` 走 `httpx.SetErrorHandler` 安装的进程级渲染器，把类型化业务
错误变成对应的状态码和 JSON body。

**4. 原生中间件、原生行为。** 文件里的 `Timeout: 200` 让 go-zero 的超时中间件
在 handler 返回前切断 `/slow` 并返回 500。starter 既不实现也不镜像超时。

**5. 优雅停止。** `check.sh` 以 manual 模式再跑一次二进制，发送 `SIGTERM`，
要求进程退出 0 且端口关闭。Go-Spring 的 `Stop` 执行 go-zero 的进程级 shutdown。

## 路由

| 路由 | 结果 |
| --- | --- |
| `GET /greet?name=world` | `200 {"message":"Hi, world"}` |
| `GET /fail` | `418 {"code":418,"message":"greeting refused"}` |
| `GET /slow` | 原生超时中间件返回 `500 {"message":"context deadline exceeded"}` |

## 配置

```properties
spring.go-zero-rest.addr=127.0.0.1:8888
spring.go-zero-rest.config-file=conf/api.yaml
```

## 手动验证

终端 1：

```bash
cd starter/starter-go-zero/rest/examples/basic
go run . -manual
```

终端 2：

```bash
curl 'http://127.0.0.1:8888/greet?name=world'
curl -i 'http://127.0.0.1:8888/fail'
curl -i 'http://127.0.0.1:8888/slow'
```

按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例、执行自断言、要求 `SMOKE OK` 标记，然后以 manual
模式再跑一次验证 `SIGTERM` 优雅停止。退出码 0 表示通过，无需外部服务。

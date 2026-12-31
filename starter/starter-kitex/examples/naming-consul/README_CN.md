# starter-kitex 服务发现示例（Consul）

一个 Kitex server 用同一个服务名注册到 Consul，调用方按服务名寻址，不写死地址。通过 Kitex 原生
`Stop` 停掉 server 即注销：resolver 随后列不出实例，调用也不再成功。

[English](README.md) | [中文](README_CN.md)

## 它教什么

**1. 提供方如何注册。** 注册是 `Server` bean 交给 `NewInstance` 的原生 server option：

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
	r, err := consul.NewConsulRegister(consulAddr())
	if err != nil {
		return nil, err
	}
	instance, err := StarterKitex.NewInstance(config, server.WithRegistry(r)) // 注册中心随原生 server 一起在构造期生效
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

Kitex 在 `Run` 开始服务后注册，在 `Stop` 内部注销，因此 starter 的生命周期同时驱动这两件事。
registry 注册的是它观测到的监听地址：`addr=:8888` 时即宿主机的非回环 IPv4，也就是 Consul TCP
健康检查探测的地址。

**2. 调用方如何发现。** 客户端只写服务名，不写地址：

```go
resolver, _ := consul.NewConsulResolver(consulAddr())
cli, _ := echoservice.NewClient(
    "echo-service",            // server 注册的服务名
    client.WithResolver(resolver),
)
```

`Resolve` 通过 Consul 健康接口取 passing 的实例；Kitex 会缓存结果并刷新（默认每 5s 一次），
因此被注销的实例会在 `Stop` 后不久从调用方视野中消失。

**3. 注销是 `Stop` 的职责。** 示例保存 `Server` bean 构建的原生 server 并调用其 `Stop`，
然后重新读 resolver：Consul 报告没有服务，客户端调用也不再成功。客户端仍会缓存端点若干秒，
所以断言会轮询到第一次失败，而不是要求立即失败。

**4. 注册地址必须能被 Consul 访问。** Consul 通过 TCP 健康检查探测每个实例，检查转 critical 后
将其从发现中移除。示例跑在宿主机上，注册宿主机的 LAN IPv4，Compose 管理的 Consul 容器能访问它。
若容器化 Consul 下注册 `127.0.0.1`，Consul 实际是在探测自己。

## 配置

`conf/app.properties`：

```properties
spring.kitex.addr=:8888
spring.kitex.name=echo-service
spring.kitex.compatible-unary-middleware=true
```

`name` 既是发布的服务名，也是调用方解析的名字。`CONSUL_ADDR`（默认 `127.0.0.1:8500`）指向
Consul HTTP API。

## 手工验证

先启动 Consul，再以 manual 模式运行示例：

```bash
docker-compose -f docker-compose.yml up -d consul
CONSUL_ADDR=127.0.0.1:8500 go run . -manual
```

服务以 `echo-service` 注册；用
`curl http://127.0.0.1:8500/v1/health/service/echo-service?passing` 可以看到它。按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 启动 Consul、运行示例，断言服务按名应答，然后断言停掉原生 server 后它被注销、
调用不再成功。需要 docker；没有 docker 时优雅跳过。退出码 0 表示通过。

## 值得知道的边界

- **一个进程一个 server。** Kitex 的模型是每进程一个 server，因此本示例只证明注册、按名解析与
  注销。多实例负载均衡需要多个进程注册同一个服务名，无法用一个 `spring.kitex` 配置块演示。
- **registry 需要可达地址。** `NewConsulRegister` 会对监听地址安装 TCP 健康检查。回环地址只在
  Consul 与宿主同网络命名空间时可用。
- **调用方视图有缓存。** Kitex 约每 5s 刷新一次缓存解析；在这个窗口内，调用仍可能打到刚停掉的实例。
- **一个 protobuf 提供方，两种传输。** 服务定义改用 protobuf 时，同一个 Kitex server 在同一个端口上
  同时支持 KitexProtobuf（Kitex 自己的负载 + TTHeader，默认）与 gRPC（HTTP/2 上的 protobuf）：
  server 按连接嗅探协议，调用方每次调用用 `client.WithTransportProtocol` 选择传输。提供方代码
  不变——Server bean 仍是 `NewInstance(config)` + `RegisterService`。

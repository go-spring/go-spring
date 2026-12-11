# starter-kitex 服务发现示例（Consul）

同一个 Kitex 服务以两个实例运行。两者用同一个服务名注册到 Consul，调用方按服务名寻址：resolver 返回两个
实例，Kitex 的负载均衡把调用分摊到两者。停掉其中一个实例时 Kitex 的 `Stop` 会将其注销，调用方随后只会命中
另一个。

[English](README.md) | [中文](README_CN.md)

## 它教什么

**1. 提供方如何注册。** 注册是 Driver 传入的原生 server option：

```go
r, _ := consul.NewConsulRegister(consulAddr())
opts = append(opts, server.WithRegistry(r))

svr := server.NewServer(opts...)
echoservice.RegisterService(svr, &EchoServiceImpl{instance: name})
```

Kitex 在 `Run` 开始服务后注册，在 `Stop` 内部注销，因此 starter 的生命周期同时驱动这两件事。registry 注册的是
它观测到的监听地址：`addr=:8891` 时即宿主机的非回环 IPv4，也就是 Consul TCP 健康检查探测的地址。

**2. 调用方如何发现。** 客户端只写服务名，不写地址：

```go
resolver, _ := consul.NewConsulResolver(consulAddr())
cli, _ := echoservice.NewClient(
    "echo-service",            // 两个实例共同注册的服务名
    client.WithResolver(resolver),
)
```

`Resolve` 通过 Consul 健康接口取 passing 的实例；Kitex 会缓存结果并刷新（默认每 5s 一次），因此被注销的实例
会在 `Stop` 后不久从调用方视野中消失。

**3. 负载均衡默认生效。** resolver 返回两个实例后，Kitex 的负载均衡在两者之间分配调用。响应携带配置条目名
（`a` 或 `b`），冒烟测试因此能证明两个实例都被命中，而不是相信负载均衡的统计。

**4. 注销是 `Stop` 的职责。** 示例通过 Kitex 原生 `Stop` 停掉实例 `b`，再读一次 resolver：只剩一个实例，
随后五次调用全部由 `a` 应答。客户端仍会缓存端点若干秒，所以刚停掉的实例可能让某次调用失败；断言容忍这种失败，
只在 `b` 应答或始终没有调用成功时失败。

**5. 注册地址必须能被 Consul 访问。** Consul 通过 TCP 健康检查探测每个实例，检查转 critical 后将其从发现中
移除。示例跑在宿主机上，注册宿主机的 LAN IPv4，Compose 管理的 Consul 容器能访问它。若容器化 Consul 下注册
`127.0.0.1`，Consul 实际是在探测自己。

## 配置

`conf/app.properties` 在同一个服务名下有两个条目：

```properties
spring.kitex.a.driver=kitexRegistryDriver
spring.kitex.a.addr=:8891
spring.kitex.a.name=echo-service
spring.kitex.b.driver=kitexRegistryDriver
spring.kitex.b.addr=:8892
spring.kitex.b.name=echo-service
```

条目名 `a`/`b` 标识实例并出现在响应里；`name` 是两者共同注册、调用方解析的服务名。`CONSUL_ADDR`
（默认 `127.0.0.1:8500`）指向 Consul HTTP API。

## 手工验证

先启动 Consul，再以 manual 模式运行示例：

```bash
docker-compose -f docker-compose.yml up -d consul
CONSUL_ADDR=127.0.0.1:8500 go run . -manual
```

两个实例都以 `echo-service` 注册；用
`curl http://127.0.0.1:8500/v1/health/service/echo-service?passing` 可以看到它们。按 `Ctrl+C` 停止。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 启动 Consul、运行示例，断言两个实例都应答，然后断言停掉 `b` 后它被注销、只有 `a` 应答。需要 docker；
没有 docker 时优雅跳过。退出码 0 表示通过。

## 值得知道的边界

- **一个进程承载两个实例。** Kitex 没有“一进程一个框架配置文件”的模型，`${spring.kitex.<name>}` 各条目并行
  运行，因此示例用一个进程演示两个独立注册的 server。
- **registry 需要可达地址。** `NewConsulRegister` 会对监听地址安装 TCP 健康检查。回环地址只在 Consul 与宿主
  同网络命名空间时可用。
- **调用方视图有缓存。** Kitex 约每 5s 刷新一次缓存解析；在这个窗口内，调用仍可能打到刚停掉的实例。

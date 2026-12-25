# 服务注册与发现(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一组围绕 **注册中心** 的可运行示例,展示 Go 微服务社区里常见的几种注册中心,
每种都用 **一个 provider + consumer** 以 Go-Spring 的方式接线。这里的重点不是
RPC 框架、也不是协议,而是 **注册中心本身**:provider 启动时把服务 *注册* 进发现
中心;consumer 完全不知道 provider 的 `host:port`,而是从同一个注册中心 *发现* 一
个存活地址。

每个示例都是自包含的 Go module,自带只拉起该注册中心的 `docker-compose.yml`,
可单独运行。

## 有哪些注册中心

| 注册中心 | 示例 | 框架 | 发现驱动 | 默认地址 | 说明 |
| --- | --- | --- | --- | --- | --- |
| **Consul** | [`consul/`](consul) | Kitex(protobuf) | `registry-consul` | `127.0.0.1:8500` | HashiCorp;DNS/HTTP 发现,带主动 TCP 健康检查。 |

dubbo-go 的注册中心示例(etcd、Nacos、ZooKeeper、Polaris)已随其 starter 一起迁移到
[`starter/starter-dubbo/examples/discovery-*`](../../starter/starter-dubbo/) 与
[`examples/discovery-zookeeper`](../../starter/starter-dubbo/examples/discovery-zookeeper)。
Consul 留在本目录,因为 dubbo-go 没有 Consul 注册扩展,它通过 Kitex 演示。

## 注册中心与框架如何配合

注册中心是与框架无关的基础设施,区别只在于每个 RPC 框架如何接入它。

- **dubbo-go** 原生提供 etcd、Nacos、ZooKeeper、Polaris(以及更多)的注册中心
  扩展。切换注册中心是 **纯配置** 的事:改原生 `dubbogo.yaml` 的 `registries:` 块即可
  —— 四个 `starter-dubbo` 发现示例的应用代码逐字节完全一致。正因如此,它们最适合
  拿来横向对比注册中心。
- **Kitex** 通过可插拔的 `kitex-contrib` resolver/registrar 做发现。dubbo-go 没
  有 Consul 扩展,所以 Consul 用 Kitex 演示,借助
  `github.com/kitex-contrib/registry-consul`,在 `provider/server.go` 里显式接线
  (没有对应 starter)。

## Kubernetes 原生发现(无注册步骤)

在 Kubernetes 里没有独立的注册中心可注册:平台已经把每个 Pod 注册在 Service 之后。
因此这里的发现是 **纯客户端** 的——把 Service 名解析成存活的 Pod 端点——与上面
「先注册再发现」的示例形态不同,这也是它做成可复用 **starter** 而非本目录下 demo 的
原因:[`starter/starter-discovery-k8s`](../../starter/starter-discovery-k8s)。它以
两种模式实现 `cloud/discovery`:headless Service DNS(零依赖、免 RBAC)与
EndpointSlice informer(实时,client-go + `get/list/watch endpointslices` RBAC)。
该 starter 自带 K8s manifest 与示例;本目录下不提供 docker-compose demo,因为该机制
需要真实集群,而非单个容器。

## 每个示例的统一结构

```
                ┌──────────────┐
     注册       │   注册中心   │     发现
  ┌────────────▶│              │◀────────────┐
  │             └──────────────┘             │
  │ 服务名                                    │ 解析出存活的 provider 地址
  │                                          │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀───────── RPC ─────────│  consumer  │
│ gs.Run()   │                        │ 一次性调用 │
│ 长期运行   │──────────────────────▶│ 断言后退出 │
└────────────┘                        └────────────┘
```

- **provider** 长期运行:`gs.Run()` 驱动其生命周期,收到 SIGTERM 关停时会从注册
  中心注销。
- **consumer** 无服务端:按服务名发现 provider,发起一次调用,对回显值做断言,然
  后退出 —— 因此它的退出码就是冒烟测试的结果。
- provider 与 consumer 各自 `chdir` 到自身目录并加载各自的
  `conf/app.properties`,两者不共享配置文件。

## 运行任意示例

```bash
cd etcd            # 或 nacos / zookeeper / polaris / consul

docker compose up -d          # 只拉起该注册中心
go run ./provider &           # 长期运行,注册服务
go run ./consumer             # 发现、调用、断言、退出

# 或者一次性冒烟测试(拉起 → 调用 → 拆除):
bash scripts/smoke-test.sh
```

每个示例都是可运行的 demo,**不是** 可复用的 starter 模块。与注册中心无关的 RPC
机制(协议、代码生成、可观测)请见
[`starter-dubbo/examples`](../../starter/starter-dubbo/examples) 和
[`starter-kitex/examples`](../../starter/starter-kitex/examples) 下的框架示例。

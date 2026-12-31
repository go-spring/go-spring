# starter-trpc 名字服务示例（北极星 Polaris）

用北极星做名字服务，比 Consul 多两样：按权重负载均衡，以及对故障实例的熔断。
示例跑在一份 fork 过的 Polaris Go SDK 上，原因见下面的「SDK 的 fork」。

[English](README.md) | [中文](README_CN.md)

## 设计了什么

两个 Greeter 实例注册到 Polaris，`a` 权重 1，`b` 权重 9。consumer 用 `polarismesh://` 目标按服务名调用，
按 `SCENARIO` 环境变量跑三个场景：

| 场景 | 做法 | 断言 |
| --- | --- | --- |
| `weights` | 调用 100 次 | 约 10 次到 `a`、90 次到 `b`（加权随机） |
| `failover` | `docker-compose kill` 掉 `b`（SIGKILL，来不及反注册），持续调用 | 先有一段失败，熔断器对 `b` 打开后连续 20 次成功 |
| `recover` | 重新启动 `b`，持续调用 | 熔断器半开、探测成功后关闭，两个实例都重新应答 |

熔断参数在 `consumer/trpc_go.yaml` 里调快了（1 秒检查、连续 3 次错误打开、2 秒后半开），
为的是几秒内能观察到，而不是默认的半分钟。

## 学到什么

**1. 北极星的注册和发现是两个插件。** 服务端配 `plugins.registry.polarismesh`（心跳、地址、服务及权重），
service 条目写 `registry: polarismesh`；调用方配 `plugins.selector.polarismesh`，target 写 `polarismesh://服务名`。

**2. 负载均衡默认是加权随机**（`polaris_wr`），实例的权重在注册时声明。还支持一致性哈希、环哈希、Maglev，
按调用传 `client.WithBalancerName` 选择。

**3. 熔断发生在调用方，不需要在服务端配规则。** selector 每次调用后向熔断器上报结果，实例连续失败达到阈值就被打开。
`report_any_err_to_selector: true` 让复用连接上的读错误也算失败，官方示例也是这么配的。

**4. 一次发现最多等多久，由 `timeout` 决定，单位毫秒。** 默认 1 秒，超时后 SDK 还会重试一次。
进程启动后的第一次发现（先建连，再取实例和规则）经常不够，所以调用方设了 `timeout: 3000`，
它同时关掉了会把等待翻倍的那次重试。`message_timeout` 是另一回事：SDK 等连接上单条消息的时长。

**5. Polaris SDK 会往工作目录写日志和缓存**，key 是 `log_dir` 和 `persistDir`。只读挂载下会失败，
而且插件清理时的空指针 panic 会把真实错误盖住，表现为一个看不懂的 panic。

**6. Polaris 的 OpenAPI 需要先登录拿 token**，服务端镜像自带的账号是 `polaris` / `polaris`。

## SDK 的 fork

已发布的 polaris-go v1.8.0 每次发现都会向服务端要两样已发布服务端不认识的东西：泳道规则和就近路由规则。
要这两样没有开关，而且 SDK 要等齐所有请求才返回实例列表。最新发布的服务端 v1.18.1 两样都不应答，
所以用已发布的 SDK 每次发现都超时——注册是好的，SDK 自己的 quickstart 对这个服务端也一样失败。

因此 `go.mod` 把 `github.com/polarismesh/polaris-go` 替换成 `github.com/lvan100/polaris-go`，
它是 v1.8.0 加两处改动：

- 发现时不再要泳道规则和就近路由规则。代价是这个示例里泳道路由和就近路由不生效。
- 加权随机按权重选。原来的查找差了一：排第一的实例多拿一份，权重为 1 的实例排在末尾时永远选不到，
  在这个示例里表现为 20:80 甚至 0:100，而不是 10:90。

这个示例的依赖就一直走这个 fork，这行 `replace` 不等上游发版。

## 冒烟测试

```bash
./check.sh
```

脚本交叉编译出 Linux 二进制，依次跑上面三个场景。它启动的是 Polaris 冒烟检查所用的
`polarismesh/polaris-server:v1.19.0-alpha.0-main`，数据存在内置数据库里，不需要 MySQL 和 Redis。
需要 docker；没有 docker 时自动跳过。

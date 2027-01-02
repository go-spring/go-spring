# starter-discovery-consul 使用说明

精简版(client 家族格式)。概览见 [README.md](README.md)。锚定 [examples/basic/](examples/basic/)(docker-compose +
`check.sh`)。**Consul 语义(健康检查、TTL、catalog)见 [Consul 官方文档](https://developer.hashicorp.com/consul/docs)**
——本文只写绑定面。

**模型**:`spring.discovery` 是**带 backend 的能力表**——`spring.discovery.<name>.*` 下 `backend=consul` 的每个条目描述一个 Consul
agent,成为名为 `<name>` 的后端 bean(`starter.go`);写了别的 backend 的条目不会绑定到这里。一个名字对应一个条目,bean 名不跨后端冲突。该 bean 同时实现命名体系的
两半:`registration.Registry`(写侧——由传递依赖自动引入的
[cloud/governance/controlplane/registration](../../cloud/governance/controlplane/registration) 核心之 `discoveryServer` 收集,跨后端注册进
**每一个**已配置中心)与 `discovery.Discovery`(读侧——消费方按 bean 名引用,如
`discovery=main`;bean 惰性)。读写共享该条目的客户端,永不分裂。没有默认/无名条目。
注册仅在设置 `spring.registration.service-name` 后激活——纯消费方应用只配连接条目、不注册任何
实例。多中心(双注册、跨后端混搭)就是多配几个条目。

## 1. 快速开始

前置依赖:一个 Consul agent(examples/basic/ 自带 docker-compose)。

```properties
spring.discovery.main.backend=consul
spring.discovery.main.address=127.0.0.1:8500
spring.registration.service-name=orders
spring.registration.addr=10.0.0.1:8080
```

blank-import + `gs.Run()`。注册器用 TTL 心跳保活;`PreStop` 反注册。

## 2. 全量配置参考

### `spring.discovery.<name>.*`(连接,每条目 11 key)

条目名自选,成为后端 bean `<name>`。模块以 `OnProperty("spring.discovery")` 为条件——表存在即运行,
但只有 `backend=consul` 的条目会产出 bean;缺 `backend` 的条目启动时报 `backend is required`。

| Key | 类型 | 默认值 | 说明 |
|-----|------|--------|------|
| `backend` | string | — | 每条目必填,取 `consul`;写别的值归对应 starter |
| `address` | string | — | 每条目必填 |
| `scheme` | string | http | |
| `datacenter` | string | ""(用 agent 的) | |
| `token` | string | "" | |
| `namespace` | string | ""(Enterprise) | |
| `ttl` | duration | 15s | TTL check 间隔；心跳在 `ttl/2`（默认 7.5s） |
| `deregister-critical-after` | duration | 1m | 0 = 关闭;agent 卡死时可见性很快消失 |
| `ping` | bool | false | 构造期对 agent 探活一次(`Catalog().Services`,预算取自 `ping-timeout`),不可达即启动失败;默认关,尚未就绪的 agent 不阻塞启动 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算（一次拨号 + TLS 握手 + 鉴权 + 一个最简请求）；只在握手确实慢时调大。 |
| `health` | bool | true | 贡献名为 `discovery-consul:<name>` 的 `health.Indicator` bean,探针用一次 catalog 列表探 agent(与启动探活同一检查)。仅当有采集方(如 starter-actuator)注入时才实例化。 |

### `spring.registration.*`(实例,5 key)

| Key | 类型 | 默认值 | 说明 |
|-----|------|--------|------|
| `service-name` / `addr` | string | "" | 注册时启动期必填;`service-name` 即注册意图信号 |
| `id` | string | 派生 `ServiceName-Addr` | ⚠ 同 addr 不同服务会撞 ID |
| `weight` | int | 100;负数存为 1 | 0 = 摘流,Register 与 `UpdateWeight` 同语义 |
| `metadata` | map | 空 | |

### 发现 —— 按条目 bean 名引用(零配置)

发现**无需任何自有配置**:每个条目的后端 bean 本身就是 `cloud/discovery.Discovery`,名为
`<name>`(`starter.go`),client 按 bean 名引用(`discovery=main`)。
该 bean 惰性——纯 provider 从不解析、从不付费;纯消费方只配连接条目(不设
`service-name`/`addr`),不注册任何实例。多 agent 发现就是多个条目:引用哪个条目就从哪个
agent 读。条目的 `tag` 会在 Consul 查询侧收窄结果；调用侧的固定 scheme
（`Scheme`）在本地对缓存快照收窄，动态元数据选择则由 loadbalance 每次读取时施加。

解析语义:只查 **passing** 实例(不健康不进快照);每个已解析服务一条后台 blocking
query(index 长轮询)保鲜,后续 Resolve 读缓存;`Meta["scheme"]` → `Endpoint.Scheme`,
`Weights.Passing` → 权重,无服务地址时回退节点地址。

## 3. bean 与运维

- 模块经 `conf.BindByBackend[ConsulConfig](p, "${spring.discovery}", "consul")` 绑定,只有 `backend=consul` 的条目按本 schema 校验;每条目一个后端 bean `<name>`(共享该条目 `*api.Client`;Consul 客户端无需关闭,
  Destroy 只停 discovery 半边的后台查询)。
- `discoveryServer` 来自 [cloud/governance/controlplane/registration](../../cloud/governance/controlplane/registration) 核心(传递依赖),
  `Registries []registration.Registry` 切片收集所有后端的 registry。
- `UpdateWeight(ctx, w)` 以 `Weights.Passing = w` 逐中心 upsert(0 = 摘流透传;未注册时报错)。
- 运行期日志带专属 tag `_app_discovery_consul`（`log.RegisterAppTag("discovery", "consul")`），
  经 `logger.<name>.tag=_app_discovery_consul` 单独调级（与 discovery-etcd/nacos 一致）。
- 可观测性：注册与发现经 OTel 全局产出指标——未引入 `starter-otel` 时全部 no-op。`register`、`deregister`、`update_weight` 各有一个 client span 与一条 `discovery.operation.duration`（标签 `system`/`operation`/`service`/`status`）；`discovery.registration.attempts_total` 按 `reason` 与 `status` 计数；`discovery.instance.registered` gauge 在发布中为 1、否则为 0——自愈失败会落在这里，而不只是出现在日志里。发现半边把每次后台缓存同步上报到 `discovery.sync_total`，并维持 `discovery.cache.age_seconds`（距上次确认新鲜的秒数），watch 死掉时表现为持续爬升，而不是静默返回陈旧地址。 `reason` 取 `initial`（初次发布）与 `self_heal`（后台重注册）。
- 启动探测(`ping=true`):每条目构建时 `Catalog().Services`(预算取 `ping-timeout`,默认 1500ms),`address` 配错启动即失败。
- 心跳 `UpdateTTL` 失败会升级:连续失败记日志并重注册(upsert)自愈。

## 4. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key | 每条目 11(连接,含 `backend`)+ 实例 5(`spring.registration.*`) |
| 必填 | 每条目 2(`backend`、`address`)+ Run 期 2(`service-name`、`addr`,仅注册需要) |
| quickstart 前置外部依赖 | 1(consul;docker 门控) |
| "注意/坑"条数 | 5 |

设计嫌疑:无日志 tag(与 nacos/etcd 不一致);派生 ID 撞号语义;`Weights.Warning: 1`
硬编码;blocking query 的 `WaitTime`(5m)与失败重试间隔(5s)不可配。

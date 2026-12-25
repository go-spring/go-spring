# starter-discovery-etcd 使用说明 — 参考手册

详细使用文档,概览见 [README.md](README.md)。所有行为声明均对照 starter 源码(`starter.go`、
`config.go`、`registry.go`、`discovery.go`、`registry_test.go`)与可运行的
[examples/basic/wiring_test.go/](examples/basic/wiring_test.go/)(`examples/basic/wiring_test.go/check.sh` = 单测 + docker 门控 etcd 端到端)核对。
**etcd 自身语义(lease、watch、KV、auth)见 [etcd 官方文档](https://etcd.io/docs/)**——
本文只写 go-spring 的增量。

**模型**:配置是**带 `backend` 值的能力表**(与 `spring.lock` / `spring.gorm` 同形)——
每个 `backend=etcd` 的 `spring.discovery.<name>.*` 条目描述一个 etcd 集群,
成为名为 `<name>` 的后端 bean(`starter.go`)。该 bean 同时实现命名体系的两半:
`registration.Registry`(写侧——由传递依赖自动引入的 [cloud/discovery](../../cloud/discovery)
核心之 `discoveryServer` 收集,跨后端注册进**每一个**已配置中心)与 `discovery.Discovery`
(读侧——消费方按 bean 名引用,如 `discovery=main`;bean 惰性,纯 provider 从不为读侧
付费)。读写共享该条目的客户端与键前缀,永不分裂。没有默认/无名条目。注册仅在设置
`spring.registration.service-name` 后激活——纯消费方应用只配连接条目、不注册任何实例。
多中心(双注册、跨后端混搭)就是多配几个条目:两个条目 + service-name,每个中心都拿到实例。
它不开端口——导出的 `gs.Server`(在 cloud/governance/controlplane/registration 核心)只为把注册接进应用生命周期。

---

## 1. 完整工程示例

一个 **provider**(本 starter + 一个被服务端口)和一个 **consumer**(任何按名解析的
discovery 感知 client starter)。文件树:

```
demo/
├── go.mod
├── main.go
├── provider.go
└── conf/
    └── app.properties
```

**前置依赖**(唯一外部系统):一个 etcd 节点——

```bash
docker run -d --name etcd -p 127.0.0.1:2379:2379 \
  gcr.io/etcd-development/etcd:v3.5.15 etcd --listen-client-urls http://0.0.0.0:2379 \
  --advertise-client-urls http://0.0.0.0:2379
curl -fsS http://127.0.0.1:2379/health        # {"health":"true",...}
```

**go.mod**:

```
require (
    go-spring.org/spring                   v1.3.x
    go-spring.org/starter-discovery-etcd    latest
    go-spring.org/starter-redigo           latest   // 任一 discovery 感知的 client starter
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-discovery-etcd"
)

func main() { gs.Run() }
```

**provider.go** —— 持有 discovery server 以驱动运行期权重变更(可选):

```go
package main

import (
    "context"

    "go-spring.org/cloud/discovery"
    "go-spring.org/spring/gs"
)

func init() {
    // 注册器 bean 名为 "discoveryServer",导出为 gs.Server。
    // 需要运行期摘流/恢复时注入它;否则可省略本文件。
    gs.Provide(func(s *registration.Server) *Drainer {
        return &Drainer{srv: s}
    })
}

type Drainer struct{ srv *registration.Server }

// Drain 不停进程就把实例摘出负载均衡:在每个中心的同一个 lease 上改写存储权重
// (不重注册、key 不消失)。
func (d *Drainer) Drain(ctx context.Context) error { return d.srv.UpdateWeight(ctx, 0) }
func (d *Drainer) Restore(ctx context.Context) error { return d.srv.UpdateWeight(ctx, 100) }
```

**conf/app.properties**(逐字取自 `examples/basic/wiring_test.go/conf/app.properties`):

```properties
spring.app.name=discovery-etcd-example

# 每个条目一个 etcd 集群;每个启用的条目成为后端 bean "<name>",
# 同时服务注册(经 cloud/governance/controlplane/registration 核心)与发现。
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=127.0.0.1:2379
spring.discovery.main.ttl=10s
spring.discovery.main.key-prefix=/services/

# 广告的实例(后端无关,所有中心共享;换注册后端是换 blank-import,不是改配置)。
spring.registration.service-name=orders
spring.registration.addr=127.0.0.1:8080
spring.registration.weight=100
spring.registration.metadata.zone=cn-north
spring.registration.metadata.version=v1

# 消费侧:零配置。client starter 按条目的 bean 名引用:
# spring.redis.demo.service-name=orders
# spring.redis.demo.discovery=main
```

**验证**(与 `examples/basic/wiring_test.go/check.sh` 同构):

```bash
go run ./examples/basic/wiring_test.go          # 日志: registered "orders" at 127.0.0.1:8080
                          #       discovered endpoint=127.0.0.1:8080 weight=100 ...
etcdctl get /services/orders/ --prefix
# /services/orders/orders-127.0.0.1:8080
# {"service_name":"orders","addr":"127.0.0.1:8080","weight":100,"metadata":{...}}
```

---

## 2. 装配与时序

### 2.1 bean 生命周期时间线

```
import starter-discovery-etcd（传递引入 starter-discovery）
  ├─ 每个 backend=etcd 的 ${spring.discovery.<name>} 条目(BindByBackend,enabled=true):
  │      gs.Provide(newEtcdBackend).Name("<name>")
  │      Module 条件: OnProperty("spring.discovery")——任一后端都可能填充这张表
  │      .As[discovery.Discovery]().As[registration.Registry]() + Destroy(Close)
  │
  ├─ cloud/governance/controlplane/registration 核心: gs.Provide(NewServer).Name("discoveryServer")
  │      条件: OnProperty("spring.registration.service-name")   [starter-discovery/starter.go]
  │      Registries []registration.Registry——容器以切片注入收集每个后端 bean 的
  │      registry(etcd、zookeeper……混搭)
  │
gs.Run()
  ├─ 绑定: ${spring.discovery} → 每个 backend=etcd 条目一份 EtcdConfig(BindByBackend;
  │        缺 `backend` 的条目在此报 `backend is required`);
  │        ${spring.registration} → Server.Config 字段
  ├─ newEtcdBackend(每条目): clientv3.New + 对 endpoints[0] 做 Status 探活——
  │      不可达/认证错的集群在此直接启动失败,而非等到首次 Register;每条目一次
  │                                                        [starter.go]
  ├─ 每个后端的 discovery 半边(惰性)首次使用时经该条目客户端解析
  ├─ Runner 启动 → 就绪信号触发
  ├─ discoveryServer.Run: 校验 service-name/addr + 至少一个 registry
  │      等待 <-sig.TriggerAndWait()(就绪门:所有 server 起来后才注册)
  │      向每个中心 Register → 日志 `registered "orders" at ... in N discovery center(s)`
  ├─ 稳态: 每中心一条 keep-alive goroutine 持续续约(clientv3 默认 ≈ TTL/3)
  └─ SIGTERM: PreStop 最先反注册(先于 pre-stop 延迟、先于任何 server 停止)
         → 在途请求继续排空时 discovery 已不再分发本实例
         Stop 是幂等兜底                              [starter-discovery/starter.go]
```

设计理由(源码注释):注册绑定应用就绪——"实例在应用就绪后才发布……这一顺序让滚动重启
零损"(starter-discovery/starter.go);崩溃安全从不依赖 Deregister——lease TTL 自动清 key,
"self-healing without a reaper"(starter.go)。

### 2.2 注册写入语义

- key = `<key-prefix><service-name>/<instance-id>`,id 取配置 `id`,否则派生
  `<service-name>-<addr>` —— 重启覆盖同一 key(registry.go)。
- value = JSON `instanceValue{service_name, addr, weight, metadata}`
  (registry.go)。
- Register 时负权重归一为 1;**0 原样透传即摘流信号**,两条写路径同语义,配置
  `weight=0` 即注册一个已摘流实例(registry.go)。
- `Register` = Grant(整秒 TTL) → `Put(key, val, WithLease)` → `KeepAlive` goroutine
  必须排干续约通道,否则 lease 死亡(registry.go)。同实例重注册会先注销旧
  lease(registry.go)。
- `ttlSeconds()` 向上取整到整秒、最小 1s;`TTL<=0` 静默变 15s(config.go)。

### 2.3 DISCOVERY 链路(消费侧)

`etcdDiscovery.Resolve`(discovery.go):

1. 某服务的第一次 Resolve 做一次**全量快照**(`Get`+`WithPrefix`,由调用方 ctx 约束)
   并写入缓存,随后启动后台 watcher(`clientv3.Watch(bgCtx, prefix, WithPrefix())`)。
2. watch 通道上每个 etcd 事件都触发一次**全新全量快照**(不是增量)写入缓存;刷新失败
   保留旧快照——"陈旧地址好过没有地址"。
3. 之后的 Resolve 都是对缓存(未过滤全集)的内存拷贝;消费方在构造期用
   构造期传入固定 scheme,每次读取用 `discovery.FilterByMetadata` 施加
   metadata selector。
4. 每个 KV 从 registry 的 JSON 解码;`Healthy` 恒为 true——**key 存在即健康信号**
   (lease 过期删 key)(文件头注释 29-32 行)。畸形 payload 跳过并 Warn,不打断快照。
5. `Services` 按 key 布局枚举服务名。

下游,loadbalance `Pool` 消费这些快照并在每次 Pick 做 **weight-0 过滤**:
`excludeDrained` 丢弃 `Weight == 0` 端点,全部摘流时回退全集,防未归一化
快照把池打黑洞(cloud/governance/dataplane/outbound/loadbalance/pool.go:97-99,122-135)。

### 2.4 DRAIN 链路 —— UpdateWeight(0)

`Server.UpdateWeight(ctx, 0)`(starter-discovery `starter.go`)→ 守卫:从未注册 →
报错 `discovery: instance not registered yet` → 逐中心的 `etcdRegistry.UpdateWeight`
(registry.go):

- 查 key 对应的 `hold`(leaseID + 上次 payload);无 hold → 解释性报错
  (registry.go;单测见 registry_test.go)。
- 用新权重序列化**完整 instanceValue** 并 `Put` **到既有 lease 上**
  (`clientv3.WithLease(h.leaseID)`)——"不 grant、不 revoke、不重建 keep-alive,实例
  在更新中途从不离开 discovery,watcher 只是看到同一 key 的新值"
  (registry.go)。
- 与 Register 不同,`UpdateWeight` 对 **0 原样放行**(只有 Register 钳位)——0 进入
  存储的 JSON,进而进入消费端 pool 的 `excludeDrained`。

消费侧纯靠后台刷新感知:etcd 事件 → 快照刷新(weight 在 payload 里)→
下一次 Resolve 可见 → pool 在所有策略下过滤 0 权端点。`UpdateWeight(ctx, 100)` 恢复。同 lease 热更新
在 `registry_test.go` 的 `TestUpdateWeightHotReloadLive` 对真实 etcd 端到端验证
(watch 分布 9:1 → 1:9 翻转,全程无 Register)。

### 2.5 TTL / keep-alive 机制 —— 及已知脆弱点

- 每实例每中心一个 lease,TTL 整秒(默认 15s;examples/basic/wiring_test.go 10s)。keep-alive goroutine 唯一
  职责是排干 clientv3 的续约通道——"the returned channel must be drained or the lease
  will not be renewed"(registry.go)。续约节奏是 clientv3 的(≈ TTL/3),本 starter
  不提供配置。
- **keep-alive 失联自愈**:若 lease 在服务端死亡(etcd 重启/压缩、lease 被带外 revoke),
  keep-alive 通道关闭,watcher goroutine 以指数退避(基数 1s 翻倍、封顶 1min)重跑
  publish 步骤(重新 grant lease + 重写上次 payload),直到实例重新注册——条目总能自行
  回来,无需运维干预(`watchKeepAlive`,registry.go)。
- Deregister = 取消 keep-alive + revoke lease(key 立即删除,不等 TTL)
  (registry.go)。停机反注册失败仅 Warn,key 等 TTL 过期(starter-discovery
  `starter.go`)。

---

## 3. 逐 key 行为参考

### 3.1 `${spring.discovery.<name>.*}` —— 每集群条目(config.go)

每条目一个 etcd 集群;条目名自选,成为后端 bean `<name>`。表下任一条目存在即激活模块
(`OnProperty("spring.discovery")` 是前缀匹配,其他后端的条目同样会激活);只有 `backend=etcd`
的条目经 `BindByBackend[EtcdConfig]` 绑定,并在 `ping=true` 时于启动期探活。写明其他后端的
条目不会按本表校验。

| key | 类型 | 默认值 | 行为与联动 | 配错后果 |
|-----|------|--------|-----------|----------|
| `backend` | string | — | 每个条目必填;`etcd` 即选中本 starter。跨所有后端一个名字只对应一个条目,bean 名不会在后端之间冲突。 | 未设:启动失败并报 `backend is required`,指明该条目;写了别的后端 → 不是本 starter 的条目(这里什么都不建) |
| `enabled` | bool | true | 设为 `false` 可关闭该条目而无需删除:不建客户端、不注册、不发现、无健康指标。 | `false` → 该条目不贡献任何 bean;注册仍进其余中心 |
| `endpoints` | []string | — | 每条目必填。`ping=true` 时启动对 `endpoints[0]` 做 `Status` 探活。 | 未设:条目构造期报错(`endpoints is required`);`ping=true` 且不可达:启动失败 `discovery-etcd: startup probe failed`(starter.go) |
| `username` / `password` | string | "" | etcd 认证凭据。 | 开 auth 的集群未配 →(`ping=true` 时)启动探活失败 |
| `dial-timeout` | duration | 5s | 约束 client dial 与 `ping=true` 时的启动探活超时。 | 过小 → 慢网络下启动偶发失败 |
| `ttl` | duration | 15s | lease TTL;向上取整到整秒、最小 1s。⚠ `<=0` 静默变 15s,不是绑定期报错。 | 过长 → 崩溃驱逐延迟到 ~TTL;0 不会禁用任何东西 |
| `key-prefix` | string | `/services/` | 所有 key 的前缀(读写共享)。⚠ 必须与消费方引用的条目一致——耦合只有文档约束、从不校验。 | 不一致 → provider 正常注册、consumer 什么都发现不了,双方都"成功" |
| `tls.*` | security | 关 | 共享 `cloud/security` 子表:`enabled`、`cert-file`、`key-file`、`ca-file`、`server-name`、`insecure-skip-verify`。 | CA 错 →(`ping=true` 时)启动探活失败 |
| `ping` | bool | false | 构造期对集群探活一次(`Status` 打 `endpoints[0]`),不可达即启动失败。默认关,故尚未就绪的集群不会阻塞启动,连通性问题在首次使用时暴露。 | — |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：一次拨号 + TLS 握手 + 鉴权 + 一个最简请求。只在握手确实慢时调大；服务端没起来应该关 `ping`，而不是拉长等待。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `health` | bool | true | 贡献名为 `discovery-etcd:<name>` 的 `health.Indicator` bean,探针打 `endpoints[0]`(与启动探活同一检查)。仅当有采集方(如 starter-actuator)注入时才实例化。 | `false` → 集群健康对 readiness 探针不可见 |

两个条目 = 两个中心 = 双注册(discoveryServer 会注册进两者)。跨后端混搭(etcd 条目 +
zookeeper 条目同进程)同理——registry 收集与后端无关。

### 3.2 `${spring.registration.*}` —— 广告的实例(starter-discovery `config.go`)

| key | 类型 | 默认值 | 行为与联动 | 配错后果 |
|-----|------|--------|-----------|----------|
| `service-name` | string | "" | 逻辑名;构成 key 段,也是消费方解析/watch 的名字。**它的存在即注册意图信号**——设置即向每个中心注册,不设 = 纯消费方。 | 空 → 纯消费方;设了却没有任何中心条目 → Run 报 `discovery: ${spring.registration.service-name} is set but no discovery center is configured` |
| `addr` | string | "" | 广告的 `host:port`。从不猜测。 | 设了 service-name 却空 addr → 同样 Run 报错;Register 也有 RequireField 守卫(registry.go) |
| `id` | string | "" | 实例 id 覆盖;空则派生 `<service-name>-<addr>`,重启覆盖同一 key。⚠ 跨进程重复 id 会互相覆盖 lease 持有。 | 两进程同名+同地址 → 只剩一条 key,lease 互踩 |
| `weight` | int | 100 | 存储权重;负权重写入时归一为 1(registry.go)。0 = 摘流,启动期即生效。 | 负权重静默变 1,不报错 |
| `metadata` | map[string]string | 空 | 任意属性(zone、version);`scheme` 是保留 key,驱动消费侧 scheme 过滤(discovery.go)。 | `scheme` 值错 → 实例被 scheme 限定查询过滤掉 |

### 3.3 发现 —— 按条目 bean 名引用(零配置)

不再存在 discovery 配置路径。每个启用条目的后端 bean 本身就是一个
`cloud/discovery.Discovery`,名为 `<name>`,共享该条目客户端(`starter.go`)。
client starter 按 bean 名引用(`spring.http-client.instances.<n>.discovery=main`)。
该 bean 惰性——纯 provider 从不解析、从不为读侧付费。纯消费方只配连接条目(不设
`service-name`/`addr`),不注册任何实例。多集群发现就是多个条目:引用哪个条目的集群就
从哪读——不必是你注册进去的条目。

---

## 4. 验证与故障演练

所有演练用 `etcdctl`(或 v3 curl API)对着 §1 环境。key:
`/services/orders/orders-127.0.0.1:8080`。

1. **注册 → 解析**:`go run .`(examples/basic/wiring_test.go 模式)打出 `registered "orders" at 127.0.0.1:8080`
   与 `discovered endpoint=127.0.0.1:8080 weight=100 metadata=map[...]`——单进程闭环
   (examples/basic/wiring_test.go/main.go:86-111)。原始视角:

   ```bash
   etcdctl get /services/orders/ --prefix
   # value JSON: {"service_name":"orders","addr":"...","weight":100,...}
   ```

2. **Weight=0 摘流与恢复**:examples/basic/wiring_test.go 以 `-manual` 运行,调用 `UpdateWeight(ctx, 0)`
   (经 §1 的 Drainer)。同 key、新 JSON、同 lease:

   ```bash
   etcdctl get /services/orders/orders-127.0.0.1:8080    # "weight":0
   # 消费 pool 的下一个 watch 快照丢弃该端点(excludeDrained)
   # 恢复: UpdateWeight(ctx, 100) → 权重回升,端点重新进入轮转
   ```

   由 `TestUpdateWeightHotReloadLive` 活体断言(registry_test.go:134-213)。

3. **手工改权重 vs 进程内状态**:`etcdctl put /services/orders/orders-127.0.0.1:8080
   '{"service_name":"orders","addr":"127.0.0.1:8080","weight":7}'`(未带 lease——key 变
   永久!)。watcher 看到 7,但进程内后续 `UpdateWeight` 会覆盖它(嫌疑 #6),且手工 key
   崩溃后永不过期。此演练用于理解,不用于运维。

4. **优雅停机反注册**:`kill <pid>` → PreStop revoke lease → key 立即消失:

   ```bash
   etcdctl get /services/orders/ --prefix     # 空
   ```

5. **崩溃 / TTL 过期(实例丢失)**:`kill -9 <pid>` → 无 revoke;最后一次续约后 ~TTL
   key 消失(默认 15s,examples/basic/wiring_test.go 10s)。现场观看:

   ```bash
   etcdctl watch /services/orders/ --prefix   # 过期时对该 key 触发一个 DELETE 事件
   ```

6. **lease 死亡自愈**:应用运行期间重启 etcd 容器(或先
   `etcdctl get <key> -w json | jq .kvs[0].lease` 拿到 lease id 再
   `etcdctl lease revoke <id>`):key 在 TTL 后消失,随后 registry 的 keep-alive watcher
   带退避重跑 publish 步骤,key 回来(`watchKeepAlive`,registry.go)——无需运维干预、
   无需重启进程。消费方经 watch 短暂驱逐,随后端点回归。

7. **刷新降级**:服务已缓存后短暂断掉 etcd(如 iptables drop 2379):刷新 Get 失败
   → Warn `discovery-etcd: snapshot %q failed (waiting for watch)` 且返回 nil——"陈旧地址
   好过没有地址";事件恢复后缓存照常刷新。

8. **坏集群快速失败**:某条目 `endpoints=127.0.0.1:9999` 且 `ping=true` 启动 → 直接失败
   `discovery-etcd: startup probe failed for 127.0.0.1:9999`(starter.go)——
   不会留下静默运行期缺口。

运行期日志带 tag `_app_discovery_etcd`:`creating etcd discovery`、`registering
service=...`、`registered %q at %s`、`deregister %q`(失败 Warn)、`registered etcd
discovery backend name=...`。经 `logger.<name>.tag=_app_discovery_etcd` 单独调级。

可观测性：注册与发现经 OTel 全局产出指标——未引入 `starter-otel` 时全部 no-op。`register`、`deregister`、`update_weight` 各有一个 client span 与一条 `discovery.operation.duration`（标签 `system`/`operation`/`service`/`status`）；`discovery.registration.attempts_total` 按 `reason` 与 `status` 计数；`discovery.instance.registered` gauge 在发布中为 1、否则为 0——自愈失败会落在这里，而不只是出现在日志里。发现半边把每次后台缓存同步上报到 `discovery.sync_total`，并维持 `discovery.cache.age_seconds`（距上次确认新鲜的秒数），watch 死掉时表现为持续爬升，而不是静默返回陈旧地址。 `reason` 取 `initial`（初次发布）与 `self_heal`（后台重注册）。

---

## 5. 排障表

| 症状 | 原因 | 处置 |
|------|------|------|
| 启动报 `discovery: ${spring.registration.service-name} and ${spring.registration.addr} are required` | 设了 `service-name` 但没设 `addr` | 两个都设上(starter-discovery `starter.go`) |
| 启动报 `... is set but no discovery center is configured` | 设了 `service-name` 但没有任何 `spring.discovery.<name>` 条目 | 至少配一个 `backend=etcd` 且带 `endpoints` 的条目 |
| 启动报某条目 `backend is required` | `spring.discovery.<name>` 条目漏了 `backend` | 补上 `spring.discovery.<name>.backend=etcd`(或你本意的后端);报错会指明条目 |
| 启动报 `startup probe failed`(仅 `ping=true` 时) | etcd 不可达 / TLS 错 / 缺认证 | 修该条目的 `endpoints`/`tls.*`/凭据;探活就是启动期证明 |
| provider 正常,consumer 解析不到 | provider 注册的条目与 consumer 引用的条目 `key-prefix` 不一致 | 两边对齐(默认 `/services/`);该不一致从不校验 |
| consumer 引用 `main` 找不到 bean | 条目名不同、条目缺失,或其 `backend` 不是 `etcd` / `enabled=false` | bean 名是裸条目名;核对 key 与 `backend` |
| 实例短暂消失后回归 | lease 死亡(etcd 重启、带外 revoke)后自愈循环完成重注册 | 无需处置——自愈(演练 6);频繁出现则检查 etcd 健康 |
| consumer 仍路由到已摘流实例 | pool 只看到全 0 权端点而回退全集(pool.go:97-99),或快照陈旧 | 检查是否所有端点都被摘;确认 watch 已推 0 权快照 |
| 重启后残留重复 key | 此前手工 `etcdctl put` 写了无 lease 的永久 key | 删除手工 key;永远不要手写实例 key |
| UpdateWeight 报 `discovery: instance not registered yet` | 在 Run 注册前调用(或 Run 失败) | 在 `registered` 日志出现后再调用 |
| 两进程只剩一条 etcd key | 同名+同地址 → 同派生 id | 每实例设独立 `spring.registration.id` |
| 消费日志出现 `skip malformed instance` Warn | 服务前缀下有非 JSON value | 清掉坏 key(手工写入、别的工具写入) |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key | 每条目 8 个(含 `backend` 与共享 `tls.*`)+ 实例 5 个(`spring.registration.*`) |
| 必填 | 每条目绑定期 2(`backend`、`endpoints`)+ Run 期 2(`service-name`、`addr`,仅注册需要) |
| quickstart 前置外部依赖 | 1(etcd;examples/basic/wiring_test.go docker 门控) |
| "注意/坑"条数 | 6 |

设计嫌疑清单(已按 backend 值模型更新):

1. provider 注册的条目与 consumer 引用的条目之间 `key-prefix` 耦合只有文档约束、从不校验
   (单条目内两半共享一个 prefix;跨条目不一致仍可能)。
2. ~~lease keep-alive 死亡 = TTL 后静默消失~~ 已解决:keep-alive watcher 以指数退避
   重注册(`watchKeepAlive`,registry.go)。
3. 后台刷新失败有日志,但 etcd 长期不可达时会一直服务陈旧快照。
4. `ttl<=0` 静默变 15s,而不是绑定期报错。
5. README 的 weight 行暗示配置 `weight:=0` 可摘流——实际永远存 1(被钳位);摘流只有
   `UpdateWeight` 一条路。
6. 在注册中心手改权重对 watcher 可见,但进程内后续 `UpdateWeight` 会覆盖手改(无调和)。

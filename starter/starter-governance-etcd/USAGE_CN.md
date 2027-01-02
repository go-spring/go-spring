# starter-governance-etcd 使用参考

[English](USAGE.md) | [中文](USAGE_CN.md)

详细使用参考。概览见 [README_CN.md](README_CN.md)。下面的行为均可对照 starter 源码
（`starter.go`、`governance_test.go`）、共享传输层
[`cloud/governance/capability/source`](../../cloud/governance/capability/source)
以及可运行的[示例](examples/basic/)验证。

**激活**：任意 `spring.governance.source` 属性都会武装条件模块（`gs.OnProperty` 是**前缀**匹配）。
随后 `backend` 仲裁由哪个已导入的 source starter 接管该块；当它为 `etcd` 时，为
`spring.governance.source.key` 表里出现的每个根注册一个 `source.Source[T]` bean。
没有该属性的空 import 不注册任何东西。

---

## 1. 完整示例项目

选择规则放在独立 etcd key 中并支持热更新的服务。

**conf/app.properties** —— 全部 bootstrap 配置：

```properties
spring.governance.source.backend=etcd
spring.governance.source.endpoints=127.0.0.1:2379
spring.governance.source.app-name=demo
```

传输块由所有根共享。每个根的文档 key 默认为 `/<app-name>/governance/<root>.yaml`；显式写
`key.<root>` 时覆盖默认。默认推导出的 key 缺失时该根保持未配置；显式配置的 key 缺失则启动失败。

**选择文档**（启动前写入 `/demo/governance/loadbalance.yaml`）：

```yaml
balancer: round_robin
request-failures: 5
services:
  - service: demo:service
    balancer: least_conn
```

**观察选择结果**（通过客户端 starter 注入的 runtime）：

```go
type demo struct {
    Center *outbound.Runtime `autowire:""`
}

// 一个 service 只有一条 chain；每次 Pick 读取当前 selection。
chain, err := d.Center.LoadBalance.Chain(
    func(context.Context) ([]discovery.Endpoint, error) {
        return []discovery.Endpoint{{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1}}, nil
    }, "demo:service")
fmt.Println(chain.Selection().Balancer) // 推送前 round_robin，推送后 least_conn
```

**验证**（本地 etcd，见 `examples/basic/docker-compose.yml`）：

```bash
docker compose up -d
etcdctl put /demo/governance/loadbalance.yaml "$(cat loadbalance.yaml)"   # 应用启动前写入
go run .
etcdctl put /demo/governance/loadbalance.yaml 'balancer: least_conn'
# 无需重启：下一次 Pick 解析为 least_conn
```

可运行的[示例](examples/basic/)就是这一形状：先写入 `round_robin`，一秒后发布 `least_conn`，
轮询 chain 的 selection，观察到翻转后自行退出。`examples/basic/check.sh` 用 docker compose 包装。

---

## 2. 装配与时序

### 2.1 Source 契约

`source.Source` 只有两个方法，二者都携带文档的版本与来源：

```go
type Snapshot[T any] struct {
    Value   T      // 文档
    Version string // 源定义、不透明：这里用 etcd 的 ModRevision
    Source  string // "etcd:<key>"
}

type Source[T any] interface {
    Snapshot() Snapshot[T]
    Subscribe(cb func(ctx context.Context, snapshot Snapshot[T]))
}
```

投递是串行且只向前的；中心依赖这两条保证。

### 2.2 生命周期

```
import starter-governance-etcd
  └─ gs.Module(gs.OnProperty("spring.governance.source"))
        ├─ 绑定 ${spring.governance.source.backend}；不是 etcd 就让位
        ├─ 绑定 ${spring.governance.source}（endpoints 由 expr 校验必填）
        ├─ Provide etcdHub               ← 所有根共享的一个 client
        │      .Destroy(etcdHub.Close)
        └─ BindEach ${spring.governance.source.key}：root → key
             └─ 每个根 Provide 一个 EtcdSource[T]
                  .Init((*EtcdSource[T]).Init)     ← 打开该根的 watch
                  .Destroy((*EtcdSource[T]).Close) ← 只取消 watch
  ├─ etcdHub：clientv3.New(...)，由各 source 共享
  ├─ 每个 EtcdSource：初始 Get（5s）填充自己的快照
  ├─ 每个根的中心装配：构造期采用 Snapshot()
  └─ SIGTERM 时：先销毁各 source（取消 watch），再销毁 hub（关闭 client）
```

### 2.3 一次发布的完整路径

1. `etcdctl put <key> <document>` 写入新值；etcd 分配新的 `ModRevision`。
2. watch 流投递 PUT。内容与上一次完全相同则忽略。
3. `source.Parse` 把文档绑定到 `loadbalance.Settings`。解析失败会在
   `_app_governance_etcd` 下记日志，保留 last good，不推送。
4. 成功时推送 `Snapshot{Value, Version: "<ModRevision>", Source: "etcd:<key>"}`。
5. 中心跳过已应用的版本，否则应用新的 selection，并记录 `applied/seen/state` 供 `/governance` 展示。

**DELETE** 不是 PUT，会被忽略：last good 文档继续生效。要"什么都不配置"，发布一个不含 key 的文档（或 `balancer: ""`）。

---

## 3. 配置项

传输块位于 `spring.governance.source` 下（精确匹配）：

| Key | 默认值 | 行为 | 配错后果 |
|-----|--------|------|----------|
| `backend` | —（**必填**） | 必须为 `etcd`；其他值让本 starter 让位 | 缺失 → 启动绑定失败 |
| `endpoints` | —（**必填**） | 单个地址或逗号分隔的集群列表 | 为空 → 启动绑定失败 |
| `app-name` | `""` | 应用身份，用于推导各根的默认 key | 任一根没有显式条目时必填 |
| `username` / `password` | `""` | etcd 认证；空表示匿名 | 凭据错误 → 初始 `Get` 失败 → 启动失败 |
| `dial-timeout` | `5s` | 初始拨号上限 | 过小 → 慢集群启动抖动 |
| `tls.*` | 关闭 | starter-etcd 的共享 TLS 配置块 | CA/证书错误 → 拨号或 `Get` 失败 |
| `format` | key 扩展名，否则 `properties` | `yaml` / `json` / `properties` / `toml`，所有根共用 | 已知但不匹配的格式 → 解析错误 |

定位表位于 `spring.governance.source.key` 下（精确匹配）：

| Key | 默认值 | 行为 | 配错后果 |
|-----|--------|------|----------|
| `loadbalance` / `timeoutretry` / `ratelimit` / `circuitbreaker` / `admission` / `fault` | `/<app-name>/governance/<root>.yaml` | 该根文档所在的 etcd key；显式条目覆盖默认 key | 未知根名 / 空值 / 无条目且无 `app-name` → 装配失败 |

### 文档结构

文档是 `loadbalance.Settings`：

```yaml
balancer: round_robin          # 所有服务的默认选择
request-failures: 5            # 离群摘除阈值
zone-aware: true
services:                      # 按服务覆盖，按列表顺序首个匹配生效
  - service: redis:cache       # 与客户端注册的 label 精确匹配
    balancer: consistent_hash
    consistent-hash-replicas: 200
    match:                     # 可选的 metadata 选择器
      version:
        prefix: v2.
```

没有 `spring.governance.*` 包装，也没有"必须包含某个 key"的规则：`key` 表里的地址已经标识了根，
文档内容就是该根自己的配置——省略的 key 保持零值，什么都不绑定就什么都不配置。每个根有自己的文档类型
（`loadbalance.Settings`、`resilience.TimeoutRetrySettings`、`resilience.RateLimitSettings`、
`resilience.BreakerSettings`、`admission.Settings`、`fault.Document`），放在自己的 key 上。

`consistent_hash` 与 `zone-aware` 的路由输入来自调用方而不是文档：应用在调用前用
`chain.WithOptions(ctx, chain.Options{HashKey: k})` 绑定亲和 key、或用 `chain.Options{Zone: z}`
绑定 zone，负载均衡 executor 每轮读取它。starter 不会替调用方派生 key。没有绑 key 时
`consistent_hash` 退化为 round_robin，没有绑 zone 时 `zone-aware` 直通给底层策略。

---

## 4. 验证与故障演练

### 4.1 冷加载

```bash
etcdctl put /demo/governance/loadbalance.yaml "$(cat governance.yaml)"
go run .        # 启动；初始 Get 填充快照
```

### 4.2 watch 推送（热更新）

```bash
go run . &
etcdctl put /demo/governance/loadbalance.yaml 'balancer: least_conn'
```

无需重启；chain 下一次 `Selection().Balancer` 就是 `least_conn`。

### 4.3 坏值保留 last good

```bash
etcdctl put /demo/governance/loadbalance.yaml 'balancer: no_such_strategy'
```

预期：root 记一条 `loadbalance: config apply failed` Error 日志（`log.TagAppDef`，不是 `_app_governance_etcd` 专属 tag）；selection 保持上一版；不推送。
`/governance` 显示 `state: failed`，`seen` 为坏版本的 ModRevision，`applied` 为 last good。

### 4.4 缺失 key / 坏种子导致启动失败

| 演练 | 预期 |
|------|------|
| 显式配置的 key 启动前不存在 | `governance etcd source: key <key> is empty` |
| 由 app-name 推导的 key 启动前不存在 | 不报错；该根保持未配置 |
| 文档无法解析 | 构造期 `source.Parse` 错误 |
| etcd 不可达 | `governance etcd source: get <key> failed` |

### 4.5 删除 key

`etcdctl del <key>` 触发 DELETE，source 忽略，last good 继续生效。要配置为空，发布空文档。

### 4.6 冒烟

```bash
cd examples/basic/ && ./check.sh    # 需要 docker：compose 起 etcd，运行自断言示例
```

---

## 5. 排障

| 现象 | 可能原因 | 处理 |
|------|----------|------|
| selection 一直不变 | (a) 文档字节相同或内容相等；(b) 文档无法解析；(c) 另一个 source 已占用该 root 的唯一 source 槽位 | 查看 `_app_governance_etcd`；只配置一个 source |
| `/governance` 显示 `state: failed`、`seen != applied` | 最后一次推送被拒绝，上一版仍在服务 | 看 `error`，修好文档后重新推送 |
| 启动失败 `key <key> is empty` | 启动前没有写入 key | 先写入 key |
| 启动失败 `get <key> failed` | 集群不可达，或需要认证但没配凭据 | 检查 `endpoints` / `username` / `password` |
| 无扩展名的 key 解析失败 | 格式推断回退到 `properties` | 设置 `spring.governance.source.format` |

---

## 6. 设计健康度

| 指标 | 值 |
|------|-----|
| 配置项 | 1 个传输块（`backend`、endpoints、认证、超时、TLS、格式）+ 1 张定位表（`key.<root>`） |
| 必填 | `backend`、`endpoints`，以及 `app-name` 或至少一条 `key.<root>` |
| Quickstart 外部依赖 | 1（etcd，提供 compose 文件） |
| "注意"项 | 2（每个配置的根一个 watch、watch 断档无观测） |

设计疑点：

- **watch 断档无观测**：watch 被丢弃/压缩或认证刷新被拒绝时没有日志或指标；DELETE 被静默忽略。
- **一传输多 source**：adapter 共享一个 etcd client，每个配置的根各开一个 watch，符合传输层"一 root 一 key"的规则；watch 数量等于 `key` 表里的根数。

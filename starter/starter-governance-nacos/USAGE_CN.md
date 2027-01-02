# starter-governance-nacos 使用参考

[English](USAGE.md) | [中文](USAGE_CN.md)

详细使用参考。概览见 [README_CN.md](README_CN.md)。下面的行为均可对照 starter 源码
（`starter.go`、`governance_test.go`）、共享传输层
[`cloud/governance/capability/source`](../../cloud/governance/capability/source)
以及可运行的[示例](examples/basic/)验证。

**Nacos 3.2+**：v1 HTTP API 已移除；本 starter 的读取/监听走 SDK 的 gRPC 路径，2.x/3.x 均可。
本文中的 `curl` 命令只适用于 Nacos 2.x；3.x 请用控制台或 SDK。

**激活**：任意 `spring.governance.source` 属性都会武装条件模块（`gs.OnProperty` 是**前缀**匹配）。
随后 `backend` 仲裁由哪个已导入的 source starter 接管该块；当它为 `nacos` 时，为
`spring.governance.source.data-id` 表里出现的每个根注册一个 `source.Source[T]` bean。
没有该属性的空 import 不注册任何东西。

---

## 1. 完整示例项目

选择规则放在独立 Nacos dataId 中并支持热更新的服务。

**conf/app.properties** —— 全部 bootstrap 配置：

```properties
spring.governance.source.backend=nacos
spring.governance.source.server=127.0.0.1:8848
spring.governance.source.app-name=demo
```

传输块由所有根共享。每个根的文档 dataId 默认为 `<app-name>-governance-<root>.yaml`；显式写
`data-id.<root>` 时覆盖默认。默认推导出的 dataId 缺失时该根保持未配置；显式配置的 dataId 缺失则启动失败。

**选择文档**（启动前发布）：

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

**验证**（本地 Nacos，见 `examples/basic/docker-compose.yml`）：

```bash
docker compose up -d
# 通过 Nacos HTTP open API 发布种子文档
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=demo-governance-loadbalance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: round_robin'
go run .
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=demo-governance-loadbalance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: least_conn'
# 无需重启：下一次 Pick 解析为 least_conn
```

可运行的[示例](examples/basic/)就是这一形状：先发布 `round_robin`，一秒后发布 `least_conn`，
轮询 chain 的 selection，观察到翻转后自行退出。`examples/basic/check.sh` 用 docker compose 包装。

---

## 2. 装配与时序

### 2.1 Source 契约

`source.Source` 只有两个方法，二者都携带文档的版本与来源：

```go
type Snapshot[T any] struct {
    Value   T      // 文档
    Version string // 源定义、不透明：这里用内容哈希
    Source  string // "nacos:<group>/<dataId>"
}

type Source[T any] interface {
    Snapshot() Snapshot[T]
    Subscribe(cb func(ctx context.Context, snapshot Snapshot[T]))
}
```

投递是串行且只向前的；中心依赖这两条保证。Nacos 的变更回调不暴露 revision，
因此版本用短内容哈希；相同内容重复发布会去重，不推送。

### 2.2 生命周期

```
import starter-governance-nacos
  └─ gs.Module(gs.OnProperty("spring.governance.source"))
        ├─ 绑定 ${spring.governance.source.backend}；不是 nacos 就让位
        ├─ 绑定 ${spring.governance.source}（server 由 expr 校验必填）
        ├─ Provide nacosHub               ← 所有根共享的一个 client
        │      .Destroy(nacosHub.Close)
        └─ BindEach ${spring.governance.source.data-id}：root → dataId
             └─ 每个根 Provide 一个 NacosSource[T]
                  .Init((*NacosSource[T]).Init)     ← 安装该根的监听
                  .Destroy((*NacosSource[T]).Close) ← 只移除监听
  ├─ nacosHub：NewConfigClient(...)，由各 source 共享
  ├─ 每个 NacosSource：GetConfig 填充自己的快照
  ├─ 每个根的中心装配：构造期采用 Snapshot()
  └─ SIGTERM 时：先销毁各 source（移除监听），再销毁 hub（关闭 client）
```

### 2.3 一次发布的完整路径

1. 配置发布改变 dataId 内容；Nacos 把新内容回调给监听器。
2. 内容与上一次完全相同则忽略（Nacos 重连时可能重推）。
3. `source.Parse` 把文档绑定到 `loadbalance.Settings`。解析失败会在
   `_app_governance_nacos` 下记日志，保留 last good，不推送。
4. 成功时推送
   `Snapshot{Value, Version: <内容哈希>, Source: "nacos:<group>/<dataId>"}`。
5. 中心跳过已应用的版本，否则应用新的 selection，并记录 `applied/seen/state` 供 `/governance` 展示。

删除 dataId 不会以监听事件的形式上报；last good 文档继续生效。要"什么都不配置"，发布一个不含 key 的文档（或 `balancer: ""`）。
⚠ 与其余三家（consul/etcd/k8s 保留上一版）不同，nacos 上发布**空内容**会被解析成零值并推送，等于真的清空该 root 的规则——不要拿空文档当"暂停更新"。

---

## 3. 配置项

传输块位于 `spring.governance.source` 下（精确匹配）：

| Key | 默认值 | 行为 | 配错后果 |
|-----|--------|------|----------|
| `backend` | —（**必填**） | 必须为 `nacos`；其他值让本 starter 让位 | 缺失 → 启动绑定失败 |
| `server` | —（**必填**） | 单个地址或逗号分隔的集群列表 | 为空 → 启动绑定失败 |
| `app-name` | `""` | 应用身份，用于推导各根的默认 dataId | 任一根没有显式条目时必填 |
| `group` | `DEFAULT_GROUP` | 定位所有文档的 group | group 错误 → 种子 `GetConfig` 失败 |
| `namespace` | `""` | namespace id；空表示 `public` | namespace 错误 → 种子失败 |
| `username` / `password` | `""` | Nacos 认证；空表示匿名 | 凭据错误 → 种子/监听失败 |
| `timeout` | `5s` | 每次 Nacos API 调用上限 | 过小 → 慢服务端启动抖动 |
| `scheme` / `context-path` / `grpc-port` | SDK 默认 | 网关场景的服务端选项 | 配置错误 → 拨号失败 |
| `format` | dataId 扩展名，否则 `properties` | `yaml` / `json` / `properties` / `toml`，所有根共用 | 已知但不匹配的格式 → 解析错误 |

定位表位于 `spring.governance.source.data-id` 下（精确匹配）：

| Key | 默认值 | 行为 | 配错后果 |
|-----|--------|------|----------|
| `loadbalance` / `timeoutretry` / `ratelimit` / `circuitbreaker` / `admission` / `fault` | `<app-name>-governance-<root>.yaml` | 该根文档所在的 dataId；显式条目覆盖默认 dataId | 未知根名 / 空值 / 无条目且无 `app-name` → 装配失败 |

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

没有 `spring.governance.*` 包装，也没有"必须包含某个 key"的规则：`data-id` 表里的地址已经标识了根，
文档内容就是该根自己的配置——省略的 key 保持零值，什么都不绑定就什么都不配置。每个根有自己的文档类型
（`loadbalance.Settings`、`resilience.TimeoutRetrySettings`、`resilience.RateLimitSettings`、
`resilience.BreakerSettings`、`admission.Settings`、`fault.Document`），放在自己的 dataId 上。

`consistent_hash` 与 `zone-aware` 的路由输入来自调用方而不是文档：应用在调用前用
`chain.WithOptions(ctx, chain.Options{HashKey: k})` 绑定亲和 key、或用 `chain.Options{Zone: z}`
绑定 zone，负载均衡 executor 每轮读取它。starter 不会替调用方派生 key。没有绑 key 时
`consistent_hash` 退化为 round_robin，没有绑 zone 时 `zone-aware` 直通给底层策略。

---

## 4. 验证与故障演练

### 4.1 冷加载

```bash
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=demo-governance-loadbalance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: round_robin'
go run .        # 启动；初始 GetConfig 填充快照
```

### 4.2 发布推送（热更新）

```bash
# 应用运行时，用同样的 curl 形状发布 least_conn
```

无需重启；chain 下一次 `Selection().Balancer` 就是 `least_conn`。

### 4.3 坏值保留 last good

发布 `balancer: no_such_strategy`。预期：root 记一条 `loadbalance: config apply failed`
Error 日志（`log.TagAppDef`，不是 `_app_governance_nacos` 专属 tag）；
selection 保持上一版；不推送。`/governance` 显示 `state: failed`，`seen` 为坏内容哈希，
`applied` 为 last good 哈希。

### 4.4 缺失 dataId / 坏种子导致启动失败

| 演练 | 预期 |
|------|------|
| 显式配置的 dataId 启动前不存在 | 种子 `GetConfig` 失败 → 启动错误 |
| 由 app-name 推导的 dataId 启动前不存在 | 不报错；该根保持未配置 |
| 文档无法解析 | 构造期 `source.Parse` 错误 |
| Nacos 不可达 | `governance nacos source: get <group>/<dataId> failed` |

### 4.5 冒烟

```bash
cd examples/basic/ && ./check.sh    # 需要 docker：compose 起 nacos，运行自断言示例
```

---

## 5. 排障

| 现象 | 可能原因 | 处理 |
|------|----------|------|
| selection 一直不变 | (a) 文档字节相同或内容相等；(b) 文档无法解析；(c) 另一个 source 已占用该 root 的唯一 source 槽位 | 查看 `_app_governance_nacos`；只配置一个 source |
| `/governance` 显示 `state: failed`、`seen != applied` | 最后一次发布被拒绝，上一版仍在服务 | 看 `error`，修好文档后重新发布 |
| 启动失败（种子） | dataId 缺失、group/namespace 错误、或需要认证但没配凭据 | 检查 `data-id`、`group`、`namespace`、凭据 |
| 监听一直装不上 | Nacos 不可达或认证被拒 | 检查 server 与凭据；安装会在后台重试 |
| 无扩展名的 dataId 解析失败 | 格式推断回退到 `properties` | 设置 `spring.governance.source.format` |

---

## 6. 设计健康度

| 指标 | 值 |
|------|-----|
| 配置项 | 1 个传输块（`backend`、server、group/namespace、认证/超时、服务端选项、格式）+ 1 张定位表（`data-id.<root>`） |
| 必填 | `backend`、`server`，以及 `app-name` 或至少一条 `data-id.<root>` |
| Quickstart 外部依赖 | 1（Nacos，提供 compose 文件） |
| "注意"项 | 2（版本是内容哈希而非服务端 revision） |

设计疑点：

- **没有原生 revision**：Nacos 不会把 revision 暴露给变更回调，因此版本是内容哈希。
  它能识别相同的重复发布，但无法对两个不同文档排序。
- **一传输多 source**：adapter 共享一个 Nacos client，每个配置的根各装一个监听，符合传输层"一 root 一 key"的规则；监听数量等于 `data-id` 表里的根数。

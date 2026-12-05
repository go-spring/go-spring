# starter-governance-nacos 使用参考

[English](USAGE.md) | [中文](USAGE_CN.md)

详细使用参考。概览见 [README_CN.md](README_CN.md)。下面的行为均可对照 starter 源码
（`starter.go`、`governance_test.go`）、共享传输层
[`cloud/governance/capability/source`](../../cloud/governance/capability/source)
以及可运行的[示例](example)验证。

**激活**：任意 `source.nacos.*` 属性都会武装条件模块（`gs.OnProperty` 是**前缀**匹配），
并注册一个 `source.Source[loadbalance.Settings]` bean。没有该属性的空 import 不注册任何东西。

---

## 1. 完整示例项目

选择规则放在独立 Nacos dataId 中并支持热更新的服务。

**conf/app.properties** —— 全部 bootstrap 配置：

```properties
source.nacos.server=127.0.0.1:8848
source.nacos.data-id=governance.yaml
```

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
    Center *governance.Runtime `autowire:""`
}

// 一个 service 只有一条 chain；每次 Pick 读取当前 selection。
chain, err := d.Center.LoadBalance.Chain(ctx,
    func(context.Context) ([]discovery.Endpoint, error) {
        return []discovery.Endpoint{{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1}}, nil
    }, "demo:service")
fmt.Println(chain.Selection().Balancer) // 推送前 round_robin，推送后 least_conn
```

**验证**（本地 Nacos，见 `example/docker-compose.yml`）：

```bash
docker compose up -d
# 通过 Nacos HTTP open API 发布种子文档
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=governance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: round_robin'
go run .
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=governance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: least_conn'
# 无需重启：下一次 Pick 解析为 least_conn
```

可运行的[示例](example)就是这一形状：先发布 `round_robin`，一秒后发布 `least_conn`，
轮询 chain 的 selection，观察到翻转后自行退出。`example/check.sh` 用 docker compose 包装。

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
  └─ gs.Module(gs.OnProperty("source.nacos"))
        ├─ 绑定 ${source.nacos.*}（server / data-id 由 expr 校验必填）
        └─ Provide NacosSource
             .Init((*NacosSource).Init)       ← 安装变更监听
             .Destroy((*NacosSource).Close)   ← 移除监听 + 关闭 client
  ├─ NewNacosSource：GetConfig 填充快照
  ├─ 选择中心装配：构造期采用 Snapshot()
  └─ SIGTERM 时：center Destroy → NacosSource.Close()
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

---

## 3. 配置项

全部位于 `source.nacos` 下（精确匹配）：

| Key | 默认值 | 行为 | 配错后果 |
|-----|--------|------|----------|
| `server` | —（**必填**） | 单个地址或逗号分隔的集群列表 | 为空 → 启动绑定失败 |
| `data-id` | —（**必填**） | 存放文档的 dataId，也是格式推断来源 | 为空 → 启动绑定失败 |
| `group` | `DEFAULT_GROUP` | 定位 dataId 的 group | group 错误 → 种子 `GetConfig` 失败 |
| `namespace` | `""` | namespace id；空表示 `public` | namespace 错误 → 种子失败 |
| `username` / `password` | `""` | Nacos 认证；空表示匿名 | 凭据错误 → 种子/监听失败 |
| `timeout` | `5s` | 每次 Nacos API 调用上限 | 过小 → 慢服务端启动抖动 |
| `scheme` / `context-path` / `grpc-port` | SDK 默认 | 网关场景的服务端选项 | 配置错误 → 拨号失败 |
| `format` | dataId 扩展名，否则 `properties` | `yaml` / `json` / `properties` / `toml` | 已知但不匹配的格式 → 解析错误 |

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

没有 `spring.governance.*` 包装，也没有"必须包含某个 key"的规则：文档省略的 key 保持零值，什么都不绑定就什么都不配置。

---

## 4. 验证与故障演练

### 4.1 冷加载

```bash
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=governance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: round_robin'
go run .        # 启动；初始 GetConfig 填充快照
```

### 4.2 发布推送（热更新）

```bash
# 应用运行时，用同样的 curl 形状发布 least_conn
```

无需重启；chain 下一次 `Selection().Balancer` 就是 `least_conn`。

### 4.3 坏值保留 last good

发布 `balancer: no_such_strategy`。预期：`_app_governance_nacos` 下出现 Error 日志；
selection 保持上一版；不推送。`/governance` 显示 `state: failed`，`seen` 为坏内容哈希，
`applied` 为 last good 哈希。

### 4.4 缺失 dataId / 坏种子导致启动失败

| 演练 | 预期 |
|------|------|
| 启动前 dataId 不存在 | 种子 `GetConfig` 返回空/失败 → 启动错误 |
| 文档无法解析 | 构造期 `source.Parse` 错误 |
| Nacos 不可达 | `governance nacos source: get <group>/<dataId> failed` |

### 4.5 冒烟

```bash
cd example && ./check.sh    # 需要 docker：compose 起 nacos，运行自断言示例
```

---

## 5. 排障

| 现象 | 可能原因 | 处理 |
|------|----------|------|
| selection 一直不变 | (a) 文档字节相同或内容相等；(b) 文档无法解析；(c) 另一个 source 已占用该 root 的唯一 source 槽位 | 查看 `_app_governance_nacos`；只配置一个 source |
| `/governance` 显示 `state: failed`、`seen != applied` | 最后一次发布被拒绝，上一版仍在服务 | 看 `error`，修好文档后重新发布 |
| 启动失败（种子） | dataId 缺失、group/namespace 错误、或需要认证但没配凭据 | 检查 `data-id`、`group`、`namespace`、凭据 |
| 监听一直装不上 | Nacos 不可达或认证被拒 | 检查 server 与凭据；安装会在后台重试 |
| 无扩展名的 dataId 解析失败 | 格式推断回退到 `properties` | 设置 `source.nacos.format` |

---

## 6. 设计健康度

| 指标 | 值 |
|------|-----|
| 配置项 | 5 组（`server`、`data-id`、group/namespace、认证/超时、服务端选项、格式） |
| 必填 | 2（`server`、`data-id`） |
| Quickstart 外部依赖 | 1（Nacos，提供 compose 文件） |
| "注意"项 | 2（版本是内容哈希而非服务端 revision） |

设计疑点：

- **没有原生 revision**：Nacos 不会把 revision 暴露给变更回调，因此版本是内容哈希。
  它能识别相同的重复发布，但无法对两个不同文档排序。
- **一个 source 对应一个 root**：本 adapter 只喂选择 root。若要让 Nacos 驱动多个 root，需要每个 root 一个 source（各自一个 dataId），符合传输层"一 root 一 key"的规则。

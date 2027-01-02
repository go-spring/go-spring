# starter-config-nacos 使用说明 — 参考手册

详细使用参考。概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照 starter 源码
（`starter.go`、`starter_test.go`、`fake_client_test.go`）、
核心 import 文法（`spring/conf/provider/provider.go:74-104`）、refresh 链路
（`spring/gs/internal/gs_app/app.go`）以及 docker 门控冒烟验证过的
[examples/basic/](examples/basic/)。**Nacos 自身语义（dataId / group / namespace、服务端部署、控制台
使用）见 [Nacos 官方文档](https://nacos.io/en/docs/v2/guide/user/config-history/)** —— 本文只写
go-spring 的增量。

**Nacos 3.2+**：v1 HTTP API 已移除；本 starter 的读取/监听走 SDK 的 gRPC 路径，2.x/3.x 均可。
本文中的 `curl` 命令只适用于 Nacos 2.x；3.x 请用控制台或 SDK。

**激活方式**——只有单一角色：只要 `spring.config.import` 出现 `nacos:` 条目即生效（blank
import 在 `init()` 里注册 provider：`starter.go:49`）。没有 `enabled` 开关。

nacos 治理规则源现已独立为 `go-spring.org/starter-governance-nacos` 模块（`spring.governance.source` 及其 `data-id.<root>` 定位表）。

---

## 1. 完整工程示例

一个配置托管在 Nacos 的服务：一个可热更新字段。目录结构
（与冒烟验证过的 [examples/basic/](examples/basic/) 同构）：

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
└── docker-compose.yml          # 本地开发用的 nacos
```

**go.mod**（关键依赖）：

```
require (
    github.com/nacos-group/nacos-sdk-go/v2 v2.3.2   // 传递引入
    go-spring.org/spring                v1.3.x
    go-spring.org/starter-config-nacos  latest
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-config-nacos"
)

// Demo 绑定来自 Nacos dataId 的动态字段。
// 只有 gs.Dync[T] 会热更新；普通字段保持启动时的值。
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}

func init() {
    // .As[gs.Rooter]() 导出：即使没有其它 bean 注入它，容器也会实例化。
    gs.Provide(&Demo{}).As[gs.Rooter]()
}

func main() { gs.Run() }
```

**conf/app.properties**——实际用到的完整配置面：

```properties
# 从 Nacos 配置服务端导入配置。"optional:" 允许 dataId 尚不存在时也能启动；
# 一旦发布，值会被填充，且经 provider 的 change listener 实时刷新。
spring.config.import=optional:nacos:127.0.0.1:8848/gs-config-demo?group=DEFAULT_GROUP&format=properties
```

**docker-compose.yml**（照抄 examples/basic/ 的——注意 gRPC 端口 `9848`；v2 SDK 在主端口 +1000 上
走 gRPC，只暴露 8848 会连不上）：

```yaml
services:
  nacos:
    image: nacos/nacos-server:v2.4.3
    environment:
      MODE: "standalone"
    ports:
      - "127.0.0.1:8848:8848"
      - "127.0.0.1:9848:9848"
```

**验证**（冷加载 → 不重启热更新）：

```bash
docker compose up -d
# 等待就绪（Nacos 启动慢，约 1-3 分钟）
curl -fsS http://127.0.0.1:8848/nacos/v1/console/health/readiness

# 通过 HTTP open API 初始化 dataId
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
     -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=demo.message=hello-v1'
# 必须输出：true

go run .          # 应用启动；日志出现 "load nacos config success"（data_id=gs-config-demo group=DEFAULT_GROUP）

# 热更新：发布新版本；应用的 gs.Dync 字段不重启即更新
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
     -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=demo.message=hello-v2'
# 观察应用日志/字段；自动化形式见 ./examples/basic/check.sh
```

[examples/basic/](examples/basic/main.go) 把这个闭环自动化（发布 + 最多 15 秒轮询 + 断言），
`examples/basic/check.sh` 是 docker 门控的冒烟门禁。

---

## 2. 装配与时序

### 2.1 import 何时解析——早于 bean，以及为什么

```
blank-import starter-config-nacos
  └─ init(): conf.RegisterProvider("nacos", newNacosCtrl())      starter.go:49

gs.Run()
  ├─ App.Start(): app.p.Refresh()                                     app.go "Start"
  │    └─ 加载 conf/app.properties → 读到 spring.config.import
  │         └─ conf.Load("optional:nacos:...")                        provider.go:74
  │              ├─ 剥 "optional:" 前缀 → optional=true                provider.go:85
  │              ├─ 剥 "nacos:" 前缀 → 查 provider 表                  provider.go:89
  │              └─ nacosCtrl.Load(optional, source)                  starter.go:263
  │                   ├─ parseSource → configSource                   starter.go:142
  │                   ├─ clientFor（按 server|ns|user|pass 缓存）      starter.go:237
  │                   ├─ registerWatch（去重；读之前装好）             watch.go:96
  │                   ├─ GetConfig → reader.Read(format) → flatten    starter.go:303
  │                   └─ key 合入分层属性存储
  ├─ IoC 容器装配
  ├─ Runners → Servers → 就绪
```

import 在**任何 bean 装配之前**解析：所有 bean 的 `value:"${...}"` 标签绑定的是**合并后**
的属性存储——远程 key 必须先就位，绑定才能看到。推论：provider 本身不能是注入 bean，
它是 `init()` 里注册的包级 controller；变更时经进程级门面 `gs.RefreshProperties(ctx)`
触达刷新，完全不需要 bean 装配。app 启动前门面返回错误，提前触发的刷新是安全 no-op。

### 2.2 监听 / 热更新链路

```
Nacos 推送 dataId 变更
  └─ SDK OnChange（registerWatch 安装，按 client+group+dataId 去重）
       └─ listen 的 OnChange 回调                                      watch.go:117
            └─ conf.Refresh → gs.RefreshProperties(ctx)（app 启动前返回错误）
                 └─ App.RefreshProperties(ctx)                            app.go:247
                      ├─ 重新加载全部来源：文件、env、命令行参数，并重放每个
                      │   spring.config.import 条目（→ 再次 nacosCtrl.Load——
                      │   这正是 listener 注册必须去重的原因；
                      │   TestListenerRegisteredOncePerSource 钉死）
                      ├─ 按优先级合并、原子校验（不做部分更新）
                      └─ 传播：只有 gs.Dync[T] 字段热更新
```

**没有按 key 的变更回调**：一次推送会重新拉取整个 dataId（以及所有其它来源），每个
`gs.Dync[T]` 重新解析自己的 `${...}` 表达式。普通 `value` 字段的值永远是启动时的；
`OnProperty` 条件只在启动时评估。

listener 在拉取**之前**被无条件注册。若 `ListenConfig` 只在 `GetConfig` 成功后才安装，
`optional:` 导入遇上尚不存在的 dataId 时会提前返回、永远装不上 listener——之后再发布也
不会触发刷新。正是这个顺序保证了 `optional:` 导入在 dataId 出现后仍能热更新
（starter.go:323）。`ListenConfig` 失败时打一条 Error、放弃这个 source 的热更新
（和 file provider 同形，不重试）。

### 2.3 治理规则推送链路（已移出）

nacos 治理规则源现已独立为 `go-spring.org/starter-governance-nacos` 模块（`spring.governance.source` 及其 `data-id.<root>` 定位表）。

---

## 3. 逐 key 行为参考

### 3.1 import 字符串文法

核心文法（provider.go:74-104）：`[optional:]<provider>:<path>`——先剥 `optional:` 前缀，
再取 provider 名，第一个 `:` 之后的全部是 path。`nacos` 的 path 形如
`<host>:<port>/<dataId>?<query>`（按 `nacos://` URL 解析，starter.go:149）。每个 import
条目一个 dataId；多条 import 在 `spring.config.import` 里并列。加载的配置里存在固定的
`spring.config.nacos.*` 块时，path 只写 `<dataId>`，共享 `Settings`（集群 `server` 列表、
`tls.*`、`scheme`、`context-path` 等）从该前缀平铺绑定；显式查询参数仍覆盖对应字段。

| 部分 / 参数 | 类型 | 默认值 | 行为与联动 | 配错后果 |
|---|---|---|---|---|
| `optional:` | 前缀 | 无（即 required） | 位于整个 source 串最前、`nacos:` 之前。dataId 缺失**或内容为空**时跳过该来源（warn 日志），放行启动；拉取失败（连不上、鉴权失败、服务端报错）无论是否 `optional:` 都启动失败（starter.go:303）。 | 不写时 dataId 缺失或服务端宕机会中止启动——生产通常应该如此，bootstrap 配置则相反。 |
| `host:port` | string | — | **必填**。`host:port`，或逗号分隔的地址列表（与共享 `server` 键同形）；端口在创建 client 时校验。 | 端口缺失或非数字（`nohost/dataId`、`1.2.3.4:x/dataId`）→ 启动报错 `create nacos config client ... failed: address ... must be host:port`。 |
| `dataId` | string | — | **必填**。第一个 `/` 之后的路径段；同时驱动格式推断。 | 缺失（`...8848` 无 path）→ 启动报错 `missing data id`。 |
| `group` | string | `DEFAULT_GROUP` | query 参数（starter.go:166）。Nacos group 语义见官方文档。 | group 错 → "config not found"；配了 `optional:` 则退化为静默跳过——用启动日志 `load nacos config success` 核对。 |
| `namespace` | string | 空（public） | 填 namespace **id** 而非名称。参与 client 缓存 key，不同 namespace 得到不同 client。 | 填了名称 → 空配置（同 group 错的失败形态）。 |
| `username` / `password` | string | 空 | 服务端鉴权；同样参与 client 缓存 key。 | 开鉴权的服务端上缺失 → 启动时 GetConfig 报错（`optional:` 不豁免）。 |
| `format` | string | dataId 扩展名，否则 `properties` | reader 支持的格式：`properties` / `yaml` / `toml` / `json`。无扩展名的 dataId 默认 properties（starter.go:179）。 | 内容/格式不符 → 启动报错 `parse nacos config ... as <fmt> failed`（`TestLoadParseErrorPropagates` 钉死）。 |
| `timeoutMs` | uint64 | `5000` | 每个 source 的 SDK 请求超时（starter.go:183）。非数字在解析期被拒。 | 过小 → 慢 Nacos 下启动抖动。 |

老式 URL 形态里**没有** `endpoint` 参数、authority 只能是单个 `host:port`；集群地址、TLS
及其它共享 `Settings` 字段通过 `spring.config.nacos.*` 块配置。

### 3.2 治理属性 key（已移出）

nacos 治理规则源现已独立为 `go-spring.org/starter-governance-nacos` 模块（`spring.governance.source` 及其 `data-id.<root>` 定位表）。

---

## 4. 验证与故障演练

所有演练使用第 1 节的 open API 发布命令，观察日志 tag `_app_config_nacos`
（经 `logger.config_nacos.*` 调级）。

### 4.1 冷加载

```bash
# 启动前：dataId 已存在且 demo.message=hello-v1
go run . 2>&1 | grep config_nacos
# → "load nacos config success"（Info，data_id=gs-config-demo group=DEFAULT_GROUP）
```

### 4.2 监听推送（热更新）

```bash
curl -fsS -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
     -d 'dataId=gs-config-demo&group=DEFAULT_GROUP&content=demo.message=hello-DRILL'
# 数秒内 gs.Dync[string] 字段观察到 "hello-DRILL"，无需重启
```

只有 `gs.Dync[T]` 字段会变。自动化形式：`cd examples/basic/ && ./check.sh`（docker 门控、
自断言、60 秒看门狗）。

### 4.3 治理规则推送（已移出）

nacos 治理规则源现已独立为 `go-spring.org/starter-governance-nacos` 模块（`spring.governance.source` 及其 `data-id.<root>` 定位表）。

### 4.4 畸形 dataId / source 串

| 演练 | 结果 |
|---|---|
| `nacos:onlydata`（无 `/`） | 启动报错 `missing data id`（被解析为 host `onlydata`，无路径） |
| `nacos:/app.yaml`（无 host） | 启动报错 `missing nacos server address` |
| `nacos:127.0.0.1:8848`（无 dataId） | 启动报错 `missing data id` |
| `...?timeoutMs=abc` | 启动报错 `invalid timeoutMs`（解析期拒绝） |
| `spring.config.nacos.*` 块 + `nacos:127.0.0.1:8848/app` | 启动报错 `invalid nacos data id ...`（块模式下路径只写 data id） |
| required 导入 + dataId 不存在 | 启动报错 `get nacos config ... failed` / `is empty` |
| `optional:` + dataId 不存在或为空 | warn 日志，应用照常启动但缺这些 key |
| `optional:` + 拉取失败（服务端宕机、鉴权失败） | 启动报错 `get nacos config ... failed`——`optional:` 不豁免 |

### 4.5 Nacos 服务端宕机

- **启动时 + required 导入** → 启动中止（GetConfig 报错）。
- **启动时 + optional 导入** → 同样启动中止（GetConfig 报错）：`optional:` 只豁免 dataId
  不存在/为空，不豁免拉取失败。
- **启动后** → SDK 持续重连；不会触发刷新；`gs.Dync` 值保持最后好值（配置过期风险，
  见第 5 节）。listener 状态没有健康指示器或指标：过期只能从 `config_nacos` 日志沉寂
  侧面发现。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|---|---|---|
| 启动报 `unsupported provider type nacos` | 未 blank-import starter（provider 在 `init()` 注册） | 加 `_ "go-spring.org/starter-config-nacos"`。 |
| 启动报 `missing nacos server address` / `missing data id` | source 串缺 `host:port` 或缺 `/dataId` 路径 | 修 `spring.config.import`；文法是 `[optional:]nacos:host:port/dataId?...`。 |
| 启动报 `create nacos config client ... failed`，端口通但 SDK 报错 | gRPC 端口（主端口+1000，即 9848）未暴露 | 同时暴露 8848 **和** 9848（v2 SDK 走 gRPC）。 |
| 启动报 `get nacos config ... failed`，服务端开了鉴权 | 缺 `username`/`password` query 参数 | 补上；它们也参与 client 缓存 key。 |
| 应用启动但缺 key，warn `optional config ... (skipped)` | `optional:` 下 group/namespace 写错 | 修 group / 用 namespace **id**；到 Nacos 控制台核对。 |
| 配置只加载一次，之后不刷新 | listener 注册失败（有日志），或服务端重启后只暴露了 8848（gRPC 重监听失败） | 检查 9848 暴露与 SDK 日志；字段必须是 `gs.Dync[T]`——普通 `value` 字段永不热更。 |
| `parse nacos config ... as yaml failed` | `format`（显式或按扩展名推断）与内容不符 | 发布匹配内容或显式设 `format=`；注意无扩展名 dataId 默认 properties。 |
| 网络抖动后值不动了 | SDK 重连后重投字节相同配置 → 有意的 no-op | 发布真正变更的文档；用控制台历史核对。 |

---

## 6. 设计体检表与嫌疑清单

| 指标 | 数值 |
|---|---|
| import 串参数 | 7（另 2 个必填部分） |
| quickstart 前置外部依赖 | 1（Nacos 服务端） |
| "注意/坑" 条数 | 5（gRPC 端口、namespace-id、仅 Dync、无 endpoint/集群、optional 吞掉错 group） |

嫌疑清单（供设计裁决）：

- **仅单 server 地址形态**：无集群列表 / `endpoint` 参数；每个 client 由单个 `host:port`
  构建（starter.go:221）。集群部署需要外部 VIP。
- **刷新粒度**：一个 dataId 变更触发全部来源与 import 的整体重载——正确但偏重；
  listener 去重是保障其安全的关键。
- **无 listener 存活信号**：无健康指示器/指标；listener 静默死亡只能表现为配置过期。
- **examples/basic/ 配置里的死 key**：`examples/basic/conf/app.properties` 中曾出现的
  `spring.nacos.ip-addr` / `spring.nacos.port` 在本 starter 内无任何绑定（兄弟 starter 约定
  的残留）→ 已删除。
- **`optional:` 把错 group 当跳过**：optional 导入里 group 拼错与"尚未发布"在启动时无法区分。

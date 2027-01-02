# starter-config-apollo 使用手册

深度使用参考。概览见 [README.md](README.md)。所有行为声明均对照源码核验：
starter 本体（`starter.go`、`starter_test.go`）、gs 核心（`spring/conf/provider/provider.go`、
`spring/gs/internal/gs_conf/conf.go`、`spring/gs/internal/gs_app/app.go`）以及带 `check.sh`
冒烟脚本的可运行 [examples/basic/](examples/basic/)。**Apollo 自身语义（namespace、cluster、meta server、
portal 操作、access key）见 [Apollo 官方文档](https://www.apolloconfig.com/#/design/apollo-introduction)** ——
本文只写 go-spring 的增量。

**激活方式**：blank import 即注册 `apollo` 配置 provider（`starter.go`）。在
`spring.config.import` 出现 `apollo:` 条目之前 starter 不做任何事；没有 `enabled` key、
没有属性前缀、无可注入 bean。

---

## 1. 完整工程示例

一个真实服务：从 Apollo 冷加载 namespace、portal 发布后热刷新 `gs.Dync` 字段、
并经 HTTP 暴露该值用于验证。与冒烟验证过的 [examples/basic/](examples/basic/)（mock Apollo 服务 +
冷加载与热更新断言）同构，扩展为真实 Apollo 与 HTTP 探针。文件树：

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    github.com/apolloconfig/agollo/v4 v4.4.0   // starter 传递引入
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-echo    latest        // 任意 server starter 均可
    go-spring.org/starter-config-apollo latest
)
```

**main.go**：

```go
package main

import (
    "context"
    "net/http"

    "github.com/labstack/echo/v4"
    "go-spring.org/cloud/governance/dataplane/inbound"
    "go-spring.org/spring/gs"
    StarterEcho "go-spring.org/starter-echo"
    _ "go-spring.org/starter-config-apollo" // 注册 "apollo" provider
)

// Demo 持有来自 Apollo 的可热刷新属性。
// value tag 是顶层绝对 key：${demo.message:=none} 绑定拍平后的 key
// `demo.message`（不管它从哪个 source 导入），缺省回退 "none"。
type Demo struct {
    Message gs.Dync[string] `value:"${demo.message:=none}"`
}

// apiServer 是条目 spring.echo.server 的 Server bean：用 NewInstance 标准装配并挂路由。
type apiServer struct {
    demo *Demo
}

func newAPIServer(demo *Demo) StarterEcho.Server { return &apiServer{demo: demo} }

func (s *apiServer) Build(ctx context.Context, name string, cfg StarterEcho.Config,
    runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
    inst, err := StarterEcho.NewInstance(cfg)
    if err != nil {
        return nil, err
    }
    // .Value() 始终返回最新刷新值。
    inst.Echo.GET("/message", func(c echo.Context) error {
        return c.JSON(http.StatusOK, map[string]string{
            "message": s.demo.Message.Value(),
        })
    })
    return inst, nil
}

func init() {
    gs.Provide(newAPIServer).Name("server")
    gs.Provide(&Demo{}).As[gs.Rooter]()
}

func main() { gs.Run() }
```

**conf/app.properties** —— 上述代码用到的完整带注释配置面：

```properties
# 导入一个 Apollo namespace。语法见 §3：所有参数都写在 import 字符串里，
# 不存在属性前缀。
#   optional:                 namespace 为空/缺失时跳过而非致命
#   apollo:                   starter 注册的 provider 名
#   127.0.0.1:8080            Apollo meta/config server 地址（host:port）
#   /application              每个 import 条目恰好一个 namespace
#   ?appId=demo&cluster=default&secret=...&format=properties
#
# 多条目：逗号分隔；key 冲突时后加载的覆盖先加载的（与文件 import 同规则，
# conf.go）。
spring.config.import=optional:apollo:127.0.0.1:8080/application?appId=demo&format=properties

# 验证探针用 server（端口必须显式配置——不设默认值）。
spring.echo.server.addr=:8002
```

**前置依赖**（一个外部系统）：import 字符串所指地址可达的 Apollo config service，
含 app `demo`、cluster `default`、已发布 namespace `application`。本地最快的起法是
Apollo 官方 [Quick Start docker-compose](https://www.apolloconfig.com/#/zh/deployment/quick-start-docker)；
CI/离线场景可用 starter examples/basic/ 内置的 mock Apollo（`apollo.go`），它实现 agollo
驱动的端点：`/services/config`、`/configfiles/json/{appId}/{cluster}/{namespace}`
（冷加载）、`/notifications/v2`（长轮询）、`/configs/{appId}/{cluster}/{namespace}`
（收到通知后的回拉）——冷加载与热更新都能覆盖，且免 docker。

**验证（冷加载）**：

```bash
go run . &
curl -s :8002/message            # {"message":"hello-from-apollo"}（或你发布的值）
grep 'load apollo namespace success' <日志流>   # msg="load apollo namespace success" namespace=..
```

**验证（热加载）**：在 Apollo portal 修改 `application` namespace 的 `demo.message`
并发布；在 agollo notification long-poll 周期内触发刷新，无需重启：

```bash
curl -s :8002/message            # 新值，进程未动
```

examples/basic/ 自带的冒烟门（与 `examples/basic/check.sh` 同构）：

```bash
cd examples/basic/ && ./check.sh && echo SMOKE-OK   # 示例自检（poolflow.go）通过后打印 == OK ==
```

---

## 2. 装配与时序

### 2.1 import 何时解析 —— pre-bean，以及为什么重要

`spring.config.import` 在 gs 加载应用属性阶段处理，即 `App.Start` 的第 2 步
（`gs_app/app.go`），**早于** IoC 容器装配：

```
blank-import starter-config-apollo
  └─ init(): conf.RegisterProvider("apollo", newApolloCtrl())   starter.go
gs.Run() → App.Start()
  ├─ 1. 挂载 gs.RefreshProperties / gs.AppStarted 门面目标
  ├─ 2. app.p.Refresh() —— 加载 app.properties，展开 spring.config.import     gs_conf/conf.go
  │       └─ conf.Load(source) → 前缀拆分 [optional:]<provider>:<path>        provider.go
  │             └─ apolloCtrl.Load(optional, path)                             starter.go
  │                   ├─ parseSource → url.Parse("apollo://"+path)            starter.go
  │                   ├─ clientFor → agollo.StartWithConfig（每元组一个）     starter.go
  │                   ├─ registerListener（先于 fetch——"a later change
  │                   │   is never missed"，starter.go）                   starter.go
  │                   └─ GetConfigContent → reader.Read(format) → flatten     starter.go
  ├─ 3. initLog
  ├─ 4. IoC 容器装配
  ├─ 5. Runners，6. Servers → 就绪
```

这个顺序是承重的：Apollo 的 key 在 **bean 绑定之前**就落入属性层，因此普通
`value:` 字段绑定 Apollo key 与绑定本地文件 key 完全同构——下游零特判。代价是：
required（非 `optional:`）import 失败（namespace 空、format 错、server 不可达）会在
第 2 步、任何 bean 尚不存在时中止启动——这正是 fail-fast 契约。这也意味着
`spring.config.import` 每次 Refresh 都会重新走一遍管线（见 2.2）。

import 嵌套：只处理一层——被导入 source 内部声明的 `spring.config.import` 会被静默
忽略（`gs_conf/conf.go`）。source 字符串在加载前支持 `${...}` 占位符解析
（`conf.go`），因此 `apollo:${APOLLO_ADDR:=127.0.0.1:8080}/application?appId=demo`
合法，是把地址挡在配置文件之外的受支持方式。重复的 import 条目在加载前去重
（`conf.go`）。

### 2.2 watch / 热刷新路径

agollo 自带配置变更通知 long-poll（`/notifications/v2`，见
[Apollo 配置设计](https://www.apolloconfig.com/#/zh/design/apollo-design)）。starter
把这些事件桥进 gs 的刷新链。只有 OnChange（内容真的变了）会触发刷新；agollo
在每次配置拉取时都会派发 OnNewestChange，listener 有意忽略它，避免一次发布
双触发全量刷新：

```
Apollo 发布 → agollo long-poll 触发 ChangeEvent / FullChangeEvent
  → apolloListener.OnChange（OnNewestChange 为空实现）          starter.go
    → obsconf.Refresh / gs.RefreshProperties                    starter.go
      → gs.RefreshProperties(ctx)                                  gs_app/app.go
        → App.RefreshProperties：先 guard "app not started yet"，随后
          重载全部 source（文件、env、cmd args、所有 import）、按层优先级
          合并、传播进容器                                      gs_app/app.go
            → 所有 gs.Dync[T] 字段原子更新
```

该路径两个值得记住的性质：

- **启动前是 no-op。** app 启动前到达的事件碰到的 `gs.RefreshProperties(ctx)` 会返回
  错误，被无害丢弃（由 `TestListenerChangeFiresRefresh` 钉死，`starter_test.go`）
  ——初始加载已捕获该状态（`starter.go`）。
- **整应用刷新，而非按 namespace。** 一个 key 变更会重载*所有* source，因此绑定
  本地文件的 Dync 字段在同一窗口内的文件改动也会被重读。只有 `gs.Dync[T]` 会重新
  绑定；普通 `value:` 字段仅启动期生效（gs 不存在 per-key callback）。监听器按
  source 去重注册（`TestListenerRegisteredOncePerSource`，`starter_test.go`），
  刷新引发的重复 Load 不会堆叠监听器。

### 2.3 一次冷加载逐层走读

`optional:apollo:127.0.0.1:8080/application?appId=demo`：

1. `conf.Load` 剥掉 `optional:` → `optional=true`；按第一个 `:` 拆分 → provider
   `apollo`、path `127.0.0.1:8080/application?appId=demo`（`provider.go`）。
2. `parseSource` 前缀 `apollo://` 后 `url.Parse`：host、path 里的 namespace、query
   参数；补默认 cluster=`default`、format 取 namespace 扩展名否则 `properties`
   （`starter.go`）。
3. `clientFor` 构造缓存 key `server|appId|cluster|secret|namespace`；未命中则
   `agollo.StartWithConfig` 创建 client，`IsBackupConfig: false`（不落本地缓存文件）、
   `MustStart: false`（首次同步失败也返回 client，监听总挂得上）、
   指向 `http://<server>`（`starter.go`）。scheme 是固定的：import 字符串只贡献 host，
   agollo v4.4.0 没有证书选项——URL scheme 为 `https` 时它自己设 `InsecureSkipVerify`
   （`protocol/http/request.go`）——所以 starter 不提供 https，也没有 TLS key。
4. 先注册 change listener，再 `GetConfigContent` 取内容；内容为空时向服务端
   `configfiles/json` 端点探测一次：服务端明确回答不存在/为空（404 或 200 空内容）才按空
   处理（optional 跳过、required 报错），探测失败（连不上、鉴权失败、5xx 等）一律报错
   （`starter.go`）。
5. `reader.Read(format, content)` 解析、`flatten.Flatten` 把嵌套格式拍平成 dotted key，
   该 map 作为 app 层 source 并入分层存储（`starter.go`、
   `gs_conf/conf.go`）。

---

## 3. 逐 key 行为参考

### 3.1 import 字符串语法

形态（核心语法 `provider.go`，apollo 细则 `starter.go`）：

```
[optional:]apollo:<host>[:<port>]/<namespace>?appId=<id>[&cluster=<c>][&secret=<s>][&format=<f>]
```

`spring.config.import` 接受逗号分隔列表；按序解析，key 冲突时后条目覆盖前条目。

| 组成 | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|------|------|--------|-------------|----------|
| `optional:` | flag | 缺省 | 服务端明确回答 namespace 不存在或为空时打 warn `skip empty optional apollo namespace` 并跳过，不贡献任何 key；拉取失败（连不上、鉴权失败、服务端报错）和 client 创建失败一律报错，`optional:` 不豁免。 | 不加时不存在/为空也是启动错误——预期中的 fail-fast；若 namespace 会晚些创建则反直觉。 |
| `apollo` | 名字 | — | starter init 注册的 provider key。 | 拼错 → 启动报 `unsupported provider type ...`（`provider.go`）。 |
| host[:port] | string | — | Apollo meta/config server；以 `http://<host>` 传给 agollo——裸 HTTP，没有 TLS key（见 §2.3）。占位符（`${APOLLO_ADDR}`）先行解析。 | 缺失（source 以 `/` 开头）→ `missing apollo server address in ...`（`starter.go`）。地址错 → 拉取失败，无论 required 还是 `optional:` 都启动失败。 |
| namespace | string | — | 每个 import 条目恰好一个 namespace。其文件扩展名决定默认 format。 | 缺失 → `missing namespace in ...`（`starter.go`）。访问非公开 namespace 鉴权失败 → 拉取失败，`optional:` 不豁免。 |
| `appId` | string | — | 必填，无默认。 | 缺失 → `missing appId in ...`（`starter.go`）。 |
| `cluster` | string | `default` | 参与client 缓存 key——同 appId+namespace 在两个 cluster 是两个 client、两个 import，不去重。 | 拼错会读到另一个（可能为空的）cluster；它不存在/为空且带 `optional:` 时安静跳过，否则启动报错。 |
| `secret` | string | 空 | 受保护 namespace 的 access key。⚠ 落进 import 字符串，随之进入配置文件与加载层日志。 | 受保护 namespace 缺失/错误 → 鉴权失败 → 启动报错，`optional:` 不豁免。 |
| `format` | string | namespace 扩展名，否则 `properties` | 显式解析器覆盖（`properties`/`yaml`/`yml`/`json`/`toml`，`reader.Read` 所支持者）。`TestParseSourceFormatOverride` 钉死。 | 与实际内容不符 → `parse apollo namespace %s as %s failed`（`starter.go`）；即使 `optional:` 也启动报错（parse 失败永不 optional）。 |

支持的格式以 `spring/conf/reader` 为准；未知值在 `reader.Read` 内报错。

### 3.2 属性 key

starter 模块自身绑定的属性 key 为**零**——没有 `apollo.*` 前缀、没有 `enabled`
开关、没有 client 池配置；模块树里唯一的 `value:` tag 是 examples/basic/ 的演示字段：

| key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `spring.config.import` | list | 空 | 声明于 `app.properties`/profile 文件；逗号分隔；只展开一层；支持占位符。整个 starter 由它驱动。 | 缺失 → starter 完全不生效。Apollo namespace 内嵌套声明的 import 被静默忽略。 |
| `pool.*`（examples/basic/） | string | — | 仅 examples/basic/：namespace 文档里的 `pool.max-idle` / `pool.max-conn-age` 经 `Pool` 的 `gs.Dync[PoolConfig]`（`value:"${pool}"`）整体绑定，演示 Dync 绑定。 | — |

从 namespace 导入的 key 是**顶层绝对 key**——namespace 条目 `demo.message=hi` 直接
绑定 `${demo.message}`；没有实例前缀，且（依 no-relaxed-binding 拍板）匹配是精确的。

---

## 4. 验证与故障演练

所有演练假设 §1 工程指向真实 Apollo（演练 4.1/4.2 也可用 examples/basic/ 的 mock）。

### 4.1 冷加载

```bash
go run . &
curl -s :8002/message                          # 已发布的值
grep -E 'load apollo namespace success' <log>  # msg= 带 namespace=..
cd examples/basic/ && ./check.sh                       # CI 门：冷加载 + 热更新标记
```

examples/basic/ 自包含：在 `127.0.0.1:18080` 起 mock Apollo（`apollo.go`）、导入
`optional:apollo:127.0.0.1:18080/application?appId=demo&format=properties`，用
`poolflow.go` 的五步场景验证 `pool.max-idle` / `pool.max-conn-age` 的冷加载与热更新，
失败非零退出（`main.go`）。mock 的 `/notifications/v2` 会持有每次长轮询，直到自己的
notification id 前进，因此「发布 → 通知 → 回拉 → 刷新」这条链与演练 4.2 所依赖的
机制完全一致。

### 4.2 watch 推送（热加载，免重启）

1. 应用运行中，`curl -s :8002/message` → 记下当前值。
2. Apollo portal 修改 `demo.message` 并发布。
3. notification long-poll 周期内再 curl → 新值；进程从未重启。刷新会重载*所有*
   source（§2.2），同一窗口内本地文件的改动也会被绑定该文件的 Dync 字段读到。
4. 反证：普通（非 Dync）`value:` 字段不动——仅启动期绑定。

### 4.3 畸形 namespace / format

```properties
spring.config.import=apollo:127.0.0.1:8080/app.json?appId=demo
```

在 `app.json` 发布非 JSON 内容 → 启动失败
`parse apollo namespace app.json as json failed`（`TestLoadParseErrorPropagates`，
`starter_test.go`）。注意 `optional:` 不能软化 parse 错误，也不能软化拉取失败——
只有服务端明确回答不存在或内容为空的 namespace 是 optional 的（`starter.go`）。

### 4.4 optional 与 required 对比

- required、namespace 缺失/为空：启动中止，`apollo namespace %s is empty`。
- 同一 source 加 `optional:`：warn 一行 `skip empty optional apollo namespace`，
  启动继续，字段落在 `:=` 默认值（demo 中为 `none`）——由
  `TestLoadOptionalSkipsOnMissingOrEmptyNamespace` 钉死（`starter_test.go`）。
  监听器在判断之前已装好，之后 namespace 建出来并发布会触发刷新
  （`TestOptionalMissingNamespaceStillWatchesWithRealClient`）。
- 拉取失败（server 不可达、鉴权失败、服务端报错、内容已存在但 client 没同步上）
  无论 `optional:` 与否都启动失败（`TestLoadFetchFailureIsNotSkippedByOptional`）；
  client 创建失败同样不豁免。
- 语法错误（缺 appId / host / namespace）无论 `optional:` 与否都失败
  （`TestParseSourceMissingAppID`）。

### 4.5 Apollo server 宕机

- **启动期**：agollo client 创建或拉取失败 → 启动报错（`create apollo client for ... failed`
  或探测/空 namespace 错误），`optional:` 不豁免。这是 fail-fast 契约；starter 没有重试
  循环。agollo client 以 `MustStart: false` 创建，启动后后台继续重试，server 恢复后下一次
  成功 poll 会触发 listener。
- **运行期**：agollo 按自身节奏重试（其日志，非 gs 的）；gs 侧症状就是*配置滞留*
  ——Dync 值不再移动。没有健康指示器、没有指标、连接丢失不产生 gs 日志（见 §6）。
  server 恢复后下一次成功 poll 触发 listener，值追平。
- `IsBackupConfig: false`（`starter.go`）意味着没有本地缓存文件桥接宕机期重启：
  宕机中重启会失败。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动报 `unsupported provider type apollo` | 未 blank-import starter | 加 `_ "go-spring.org/starter-config-apollo"`。 |
| `missing appId in ...` / `missing namespace in ...` / `missing apollo server address` | import 字符串语法错误 | 修 source 字符串；语法见 §3.1。 |
| 启动失败 `apollo namespace X is empty` | namespace 不存在或未发布 | 发布 namespace；若预期晚创建则标 `optional:`。 |
| 启动失败 `probe apollo namespace X ... failed` | server 不可达、鉴权失败（`secret` 错/缺）、服务端报错 | 检查地址、`secret` 与 Apollo 服务端状态；`optional:` 不豁免拉取失败。 |
| 启动失败 `apollo namespace X did not sync` | 服务端有内容但 agollo 首次同步没落地 | 查 agollo 日志与网络；重启重试。 |
| 启动失败 `parse apollo namespace X as Y failed` | `format`（或 namespace 扩展名）与内容不符 | 修 `format=` 或 namespace 名；`optional:` 不覆盖 parse 错误。 |
| 字段停在 `:=` 默认值，日志有 `optional ... empty (skipped)` | appId/cluster 拼错指向不存在或空的 namespace 且带 `optional:` | 核对 appId/cluster；`optional:` 下拼错就是安静失败。 |
| 热刷新不达 | (a) 字段不是 `gs.Dync[T]`；(b) agollo long-poll 未达 server；(c) 事件发生在装配前 | 只有 Dync 会刷新；查 agollo 自身日志的 poll 错误；装配前事件被有意丢弃（§2.2）。 |
| 本地文件的值被覆盖 | import 层优先级：后导入覆盖先导入；app 文件与 import 分层见 `gs_conf/conf.go` | 调整 import 顺序 / 改名冲突 key。 |
| Apollo 宕机中重启失败 | 无本地备份（`IsBackupConfig: false`），`optional:` 不豁免拉取失败 | 恢复 Apollo 后重启。 |
| 第二个 namespace 的值缺失 | 一个 import 条目一个 namespace | 再加一条逗号分隔的 import 条目。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key（source 参数 + 属性） | 5 个 source 参数 + 1 个属性（`spring.config.import`） |
| 其中必填 | 3 个 source 参数（host、namespace、appId） |
| quickstart 前置外部依赖 | 1（Apollo；examples/basic/ 的 mock 可去掉） |
| "注意/坑"条数 | 5（secret 落文件、optional 安静跳过、parse 永不 optional、整应用刷新、无备份配置） |

设计嫌疑清单（沿用上一版并扩充）：

- secret 写在 import 字符串里落进配置文件——不像 vault（token-file、env）没有带外
  凭证通道；只有占位符间接（`${APOLLO_SECRET}`）可用 → 候选补 env 兜底。
- 无 governance `Source` 接入（nacos/etcd 已有）→ 若治理规则要放 Apollo 则是功能缺口。
- agollo 连接无健康指示器 / 指标 / 专属日志 tag：运行期 server 挂掉对 gs 可观测性
  不可见（只有配置滞留）。
- 每个 (server, appId, cluster, secret, namespace) 元组一个 agollo client
  （`starter.go`）——namespace 多则 long-poll 连接多；agollo 本身支持多
  namespace client → 候选合并。
- `optional:` 只豁免「服务端确认不存在或为空」，不再把拉取失败当成空；空内容的判定依靠
  一次额外的 `configfiles/json` 探测（`probeNamespace`），正常有内容的路径不多发请求。
- 每次 namespace 变更刷新整个属性集（任意 key、任意 source）——粗粒度但简单；
  低变更频率下无碍，值得观察。

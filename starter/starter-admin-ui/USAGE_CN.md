# starter-admin-ui 使用说明 — 参考手册

详细使用参考。概览见 [README_CN.md](README_CN.md)。所有行为声明均经 starter 源码核对
(`starter.go`、`config.go` 与内嵌 HTML 模板)并锚定可自断言的 [examples/basic/](examples/basic/)
(`examples/basic/check.sh`,零外部依赖——它自己拉起两个 fake actuator)。actuator 端点语义
属于 starter-actuator——这里只讲 dashboard server 接线。

**激活条件**:blank import;bean 条件只检查 `spring.admin-ui.addr`(无默认,配置即激活),
与 `starter-actuator` 契约一致。不配 `addr` 就没有 admin-ui server bean;删掉 addr 即
关闭,没有 `enabled` 开关。

**鉴权**:
- **入口鉴权(访问看板)**:`spring.admin-ui.token`(Bearer)或
  `spring.admin-ui.username` + `spring.admin-ui.password`(HTTP Basic),由共享的
  `cloud/security.Guard` 实现。只配 `username`/`password` 其一会在启动期校验报错;
  全不配且 `addr` 绑定非 loopback 接口时启动打 WARN。
- **轮询鉴权(访问开启了鉴权的 actuator)**:可选配置 `spring.admin-ui.poll-token`
  (Bearer)或 `spring.admin-ui.poll-username` + `spring.admin-ui.poll-password`
  (HTTP Basic),与 `starter-actuator` 鉴权契约对齐。

---

## 1. 完整工程示例

一个为两个 actuator 实例提供聚合 dashboard 的进程。文件树(与 `examples/basic/` 同构):

```
demo/
├── go.mod
├── main.go
└── conf/
    └── app.properties
```

**go.mod**(关键依赖):

```
require (
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-admin-ui   latest
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-admin-ui"
)

func main() { gs.Run() }
```

应用就这么多:starter 的 `init()` 声明 `starter.Component("admin-ui", ...)` 并注册
`NewServer` 为 `admin-ui` bean,将 `${spring.admin-ui}` 绑定进 `Config` 并导出
为 `gs.Server`。

**conf/app.properties**——完整注释配置面(取自 examples/basic/):

```properties
# 监听地址——配置即激活;删掉 addr 即关闭(没有 enabled 开关)。
# 与主 HTTP server(:9090)、actuator(:9370)、pprof(:9981)互不冲突,四者可共存。
spring.admin-ui.addr=:9280

# 可选:共享 tls 块,同时作用于看板监听和轮询两侧。开启后看板走 HTTPS
# (cert-file/key-file 必填);轮询用 ca-file 校验 https 实例。
# spring.admin-ui.tls.enabled=false
# spring.admin-ui.tls.cert-file=
# spring.admin-ui.tls.key-file=
# spring.admin-ui.tls.ca-file=

# 可选的看板入口鉴权(cloud/security.Guard):Bearer token,或 HTTP Basic
# (username + password)。全不配且 addr 非 loopback 时启动打告警。示例用的是 token。
spring.admin-ui.token=example-token

# 可选的轮询目标鉴权,发往开启了鉴权的 actuator 实例:
# spring.admin-ui.poll-token=actuator-token
# spring.admin-ui.poll-username=ops
# spring.admin-ui.poll-password=pw

# UI 轮询的 actuator base URL(下标形式;逗号分隔也可)。
# /healthz、/readyz、/startupz、/info、/components 由 UI 自行拼接。
spring.admin-ui.instances[0]=http://127.0.0.1:19371
spring.admin-ui.instances[1]=http://127.0.0.1:19372

# 轮询节奏与单请求超时(均须 > 0)。页面也按此节奏经 <meta http-equiv="refresh"> 自动刷新。
spring.admin-ui.interval=1s
spring.admin-ui.timeout=500ms

# 页面标题——按环境标注 dashboard。
spring.admin-ui.title=Go-Spring Admin
```

**验证**(与 `examples/basic/main.go runTest` 同构):

```bash
go run . -manual &
curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/ | grep -E '19371|19372|pill up'
curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/api/status | python3 -m json.tool
```

杀掉一个 fake actuator(`lsof -ti:19371 | xargs kill`),一个 `interval` 内即可看到
该行翻成红色 DOWN 药丸并附错误信息。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-admin-ui
  └─ init():
       - starter.Component("admin-ui", Kind("admin-ui"), Claims("${spring.admin-ui}", ""), Config[Config]())
       - gs.Provide(NewServer, gs.TagArg("${spring.admin-ui}")).Name("admin-ui")
           .Condition(OnProperty("spring.admin-ui.addr"))
           .As[gs.Server]()

gs.Run()
  ├─ 配置绑定与 Validate():${spring.admin-ui} → Config(expr 与 Validate() 启动期快速失败)
  ├─ NewServer(cfg):构建共享 http.Client(克隆 http.DefaultTransport 保留代理,MaxIdleConnsPerHost=5 复用长连接;tls.enabled 时带客户端 TLS)
  ├─ Server.Run(ctx, sig):
  │    1. net.Listen(addr)            — 端口冲突在就绪屏障前快速失败;tls.enabled 时包 tls.NewListener
  │    2. pollCtx, cancel := WithCancel(ctx)
  │    3. newHandler(ctx):GET /{$} 与 GET /api/status,外包 security.Guard;
  │       非 loopback 无凭证时打 WARN
  │    4. <-sig.TriggerAndWait()      — 与其他 gs.Server 一致,过了就绪屏障才开始服务
  │    5. s.refresh(seedCtx)          — 同步种子轮询,上限为一个 Timeout;放在屏障之后,
  │                                     实例不可达不会推迟整个应用的就绪
  │    6. go pollLoop(pollCtx); Serve
  ├─ 稳态:一个 poller 协程;handler 在 RWMutex 下读最新快照
  └─ SIGTERM:Stop(ctx) → 取消 pollCtx(立即打断在途请求) → 等 <-done → http.Server.Shutdown(ctx)
```

### 2.2 一次轮询周期(refresh → pollOne)

1. Ticker 每 `interval` 触发(绑定期 `expr` 保证 `> 0`)。
2. `refresh` **并行轮询全部实例**。
3. 每实例 `pollOne` **并行发起五个独立 GET**:
   - `/healthz`(探针:接受 `200`/`503`;失败置 `Health=DOWN` + `Error`)
   - `/readyz`(探针:接受 `200`/`503`;抽取按名排序的 `components`;支持 `UP`/`DEGRADED`/`DOWN`/`OUT_OF_SERVICE`)
   - `/startupz`(探针:接受 `200`/`503`)
   - `/info`(2xx,尽力而为;解析 `go`、`module.path`/`version` 以及 `vcs["vcs.revision"]`/`vcs["vcs.time"]`)
   - `/components`(2xx,尽力而为;解析声明的 `starter.Component` 目录并按名排序)
   单次响应体上限 1 MiB。探针端点若返回 `401`/`404` 等非 `200`/`503` 状态码,会直接报错
   (`HTTP 401 from ...`),不会静默显示 `UNKNOWN`。
4. 结果按 base URL 排序(表格顺序稳定),在 `RWMutex` 下原子发布为快照。
5. `GET /` 与 `GET /api/status` 在 `RLock` 下拷贝快照渲染,永不阻塞在轮询上。

### 2.3 停机走读

`Stop(ctx)`:调用 `stopCancel()` 立即取消 `pollCtx` 并打断所有在途 HTTP 请求,等待
`<-done`(受 `ctx` 约束),再由 `http.Server.Shutdown(ctx)` 排空在途页面请求。

---

## 3. 逐 key 行为参考

从 `spring.admin-ui` 树绑定(`schema.json` 由 `gs-schema` 自动校验)。

| Key | 类型 | 默认 | 行为/联动 | 配错的后果 |
|-----|------|------|----------|-----------|
| `addr` | string | 无(必填) | **激活 key**(`$ != ''`),与主(:9090)、actuator(:9370)、pprof(:9981)错开。 | 不设 → 无 server bean。端口冲突 listen 期快速失败;非 loopback 无凭证打 WARN。 |
| `tls.*` | 共享块 | `enabled=false` | 两侧共用:`enabled=true` 时看板监听 HTTPS(`cert-file`/`key-file` 必填);轮询 https 实例用 `ca-file`/`server-name`/`insecure-skip-verify`(配置的 cert/key 也作为客户端证书出示)。 | `enabled=true` 缺证书/文件不可读 → 启动失败(`admin-ui: tls`)。 |
| `token` | string | `""` | 入口 `Authorization: Bearer <token>`,优先于 `username`/`password`。 | 非 loopback 不设 → 打 WARN;看板可匿名读取。 |
| `username` / `password` | string | `""` | 入口 HTTP Basic 鉴权(失败返回 `WWW-Authenticate` 挑战)。 | 只设其一 → 启动校验失败(`Config.Validate`)。 |
| `poll-token` | string | `""` | 轮询目标时携带的 `Authorization: Bearer <poll-token>`,优先于 `poll-username`/`poll-password`。 | 不匹配 → 目标返回 `HTTP 401`,行内直接显示错误。 |
| `poll-username` / `poll-password` | string | `""` | 轮询目标时携带的 HTTP Basic 凭证。 | 只设其一 → 启动校验失败(`Config.Validate`)。 |
| `instances` | []string | 空 | actuator base URL(`http`/`https`,必须含 host,禁止内嵌凭证)。空值允许(显示空态)。⚠ 静态:无发现。 | 非法 URL、缺协议头或含 `user:pass@` → 启动校验失败(`Config.Validate`)。不可达 → DOWN 行附错误文本。 |
| `interval` | duration | `10s` | 轮询周期(`> 0`),同时驱动 `<meta refresh>`(下限 1s)。 | `<= 0` → 绑定报错。过低 + 实例多 ⇒ `5N/interval` req/s。 |
| `timeout` | duration | `3s` | 单端点 HTTP 超时(`> 0`);单实例 5 端点并发拉取。 | `<= 0` → 绑定报错。过低 ⇒ 慢 actuator 易抖动。 |
| `title` | string | `Go-Spring Admin` | 渲染进 `<title>` 与页头。 | 纯外观。 |

---

## 4. 验证与故障演练

### 4.1 dashboard 渲染(对应 examples/basic/ `runTest`)

```bash
body=$(curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/)
echo "$body" | grep -c 'pill up'          # >= 2
echo "$body" | grep 'redis:alpha'         # readiness 逐组件行
echo "$body" | grep 'rev: deadbeef'       # 短 revision 展示
```

### 4.2 JSON 轮询端点

```bash
curl -s -H "Authorization: Bearer example-token" http://127.0.0.1:9280/api/status
```

### 4.3 实例宕机与鉴权不匹配演练

- 杀掉目标(`lsof -ti:19371 | xargs kill`):一个 `interval` 内该行标红(`row-down` +
  红色 `DOWN` 药丸 + 连接错误),顶部汇总同步更新。
- 目标开启 `spring.actuator.token` 但看板未配 `poll-token`:该行显示 `DOWN` 与
  `error: HTTP 401 from ...`;补齐 `poll-token` 后恢复 `UP`。

### 4.4 部分失败与降级演练

- `503 {"status":"OUT_OF_SERVICE"}` 渲染橙色 `OUT_OF_SERVICE` 药丸。
- `200 {"status":"DEGRADED","components":...}` 渲染琥珀色 `DEGRADED` 药丸、淡黄行底色
  (`row-degraded`),并在顶部汇总计入 `DEGRADED`。
- 空 `instances` 优雅降级为 "No instances configured" 空态。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动报错 `instances[i]` 非法 | 缺少 `http://`/`https://`、有空条目或在 URL 中写了 `user:pass@` | 改为标准 `http(s)://host:port`,凭证改用 `poll-token` 或 `poll-username`/`poll-password`。 |
| 启动报错 `interval` / `timeout` | 值 `<= 0` 被 `expr:"int($) > 0"` 拒绝 | 改为正时长(如 `10s` / `3s`)。 |
| 行显示 DOWN 且 `HTTP 401` | 目标 actuator 开启了鉴权 | 配置 `spring.admin-ui.poll-token` 或 `poll-username`/`poll-password`。 |
| 全部行 DOWN 且 `connection refused` | 端口写错——actuator 在 `:9370`,不在应用端口 | 把 `instances` 指向 actuator 管理端口。 |
| 启动失败:`failed to listen` | 端口冲突 | 换 `addr`,或删掉 `addr` 关闭 admin-ui。 |
| Components 列显示 "—" | 目标 `/readyz` 没有 `components` map | 未注册 health indicator 时的预期行为。 |
| Declared components 列收起 | 使用原生 `<details>` 折叠以保持行高紧凑 | 点击 `<N> components` 即可展开查看。 |

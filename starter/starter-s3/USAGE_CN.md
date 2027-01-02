# starter-s3 使用说明 — 参考手册

深度使用文档。概览见 [README_CN.md](README_CN.md)。所有行为声明均对照源码
（`starter.go`、`config.go`、`driver.go`、`client.go`、
`s3_test.go`）与可运行的 [examples/basic/](examples/basic/)（经 docker-compose 的 MinIO 冒烟验证）核实。
**对象存储操作语义（bucket/object API、保留策略、版本化）见
[minio-go 官方文档](https://github.com/minio/minio-go)** —— 本文只写 go-spring 的增量：
配置、装配、可选启动 fail-fast、逐请求可观测、resilience、健康检查。

**激活条件**：`gs.OnProperty("spring.s3")` 门控一个 gs.Module；`spring.s3` 前缀即
实现名，因此每个 `spring.s3.<name>` 条目都是一个实例，创建一个名为 `<name>` 的
`*Client` bean，外加一个名为 `s3:<name>` 的健康指示器。没有 `backend` 判别字段。
不配置则不装配。

starter 通过 **minio-go** 说 S3 协议，因此一套配置面原生覆盖 MinIO 与 AWS S3，
也覆盖其他云的 S3 兼容端点（Aliyun OSS、Tencent COS 等）——兼容性说明见 README。

---

## 1. 完整工程示例

一个向 MinIO 存对象、带健康探测、逐请求可观测与治理防护的服务。文件树
（对应冒烟验证过的 [examples/basic/](examples/basic/)）：

```
demo/
├── go.mod
├── main.go
├── storage.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    github.com/minio/minio-go/v7   latest   # 传递依赖，由 starter 引入
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-s3       latest
    go-spring.org/starter-actuator latest   # 可选：readiness 端点
    go-spring.org/starter-otel     latest   # 可选：真实 span/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-s3"
)

func main() { gs.Run() }
```

**storage.go** —— 应用的全部存储面：

```go
package storage

import (
    "context"

    "github.com/minio/minio-go/v7"
    "go-spring.org/spring/gs"

    "go-spring.org/starter-s3"
)

// Service 注入一个命名 client。*Client 就是全部表面：它内嵌裸 *minio.Client，
// 每个 SDK 方法（PutObject、GetObject、StatObject……）因此原样提升。第二个端点
// 是纯配置变更加一个字段。
type Service struct {
    Client *StarterS3.Client `autowire:"a"`
}

func init() {
    gs.Provide(&Service{}).As[gs.Rooter]()
}

// Put 演示一次上传；声明/resilience transport 装在 client 内部，
// 因此这次调用已被声明、span、metric、访问日志与治理覆盖（见 §2.3）。
func (s *Service) Put(ctx context.Context, bucket, key string, b []byte) error {
    _, err := s.Client.PutObject(ctx, bucket, key,
        bytes.NewReader(b), int64(len(b)), minio.PutObjectOptions{ContentType: "text/plain"})
    return err
}
```

**conf/app.properties** —— 完整注释配置（在 examples/basic/ 配置上扩展）：

```properties
# --- s3 client "a"（每个 spring.s3.<name> 条目一个实例）-----------------------
spring.s3.a.endpoint=127.0.0.1:9000        # host:port，不带 scheme
spring.s3.a.access-key-id=minioadmin
spring.s3.a.secret-access-key=minioadmin
spring.s3.a.region=us-east-1
spring.s3.a.use-ssl=false
# path 风格对拒绝 virtual-host 寻址的 S3 兼容云更友好。
spring.s3.a.bucket-lookup=path
# 连接池（共享 pool 块，映射到 HTTP transport）：
#   max-active   每主机在途连接上限，超出的请求排队等待
#   max-idle     每主机 keep-alive 空闲深度，0 表示不驻留
#   max-lifetime 此处无对应项（net/http 按空闲时长退役连接），被丢弃
spring.s3.a.pool.max-active=20
spring.s3.a.pool.max-idle=10

# 同集群的第二个 client，展示多实例装配
spring.s3.b.endpoint=127.0.0.1:9000
spring.s3.b.access-key-id=minioadmin
spring.s3.b.secret-access-key=minioadmin

# --- actuator（把 s3:<name> 指示器并入 readiness）----------------------------
spring.actuator.addr=:9370

# --- governance（可选：s3:<endpoint> 服务下的 retry/limiter/breaker/fault）----
# (the file source is wired in source.go; no property key)
```

本地依赖：`cd examples/basic/ && docker compose up -d`（MinIO :9000/:9001，另有 `initbucket`
任务创建 `go-spring-example` 桶）。

**验证**（与 examples/basic/check.sh 的断言同构）：

```bash
go run .                                                  # examples/basic/ 打印 "Object round trip OK:"
curl -i :9370/readyz ; curl -s :9370/readyz | grep -o 's3:a[^,}]*'   # 指示器健康
curl -s :9370/metrics | grep -E 's3.*client|duration' | head        # 逐请求指标（需 otel）
mc ls local/go-spring-example                              # 若有 mc，经 compose 网络查看
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-s3
  └─ init(): gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")
        —— 无条件注册内置 Driver bean，应用自己的 Driver bean 与它并存
     gs.Module(gs.OnProperty("spring.s3"), ...) —— 用 Module，是为了给每个实例的
        *Client 配一个同名 health.Indicator，并在注册处附带诊断信息

gs.Run()
  ├─ flatten.WithoutMapKeys(p, "spring.s3", []string{"default-driver"})
  ├─ conf.BindEach(p, "${spring.s3}", func(name, c)) → 每个实例名一份 Config
  ├─ 每个实例：
  │    ├─ r.Provide(newClient, gs.ContextArg(), gs.ValueArg(name), gs.ValueArg(c), gs.TagArg(c.Driver))
  │    │      .Name(name).Destroy((*Client).Close)
  │    │      —— runtime *outbound.Runtime 按类型注入
  │    ├─ c.Health 为 true 时：
  │    │    r.Provide(func(w *Client) *health.Indicator {
  │    │        return &health.Indicator{Name: "s3:" + name, Probe: w.Probe}
  │    │    }, gs.TagArg(name)).Name("s3:" + name)
  │    ├─ newClient：Driver bean（必填——始终存在；条目按名选择：
  │    │      `spring.s3.<name>.driver = <bean 名>`；留空表示容器中唯一的
  │    │      Driver bean，仅当只有内置 DefaultDriver 时成立；应用自己的 Driver
  │    │      必须命名并显式指定，否则启动报歧义错；指定的 bean 不存在则启动失败）
  │    │      → d.CreateClient(ctx, name, cfg, runtime)：
  │    │        静态凭据 + region + bucket-lookup + minio.Options.Transport 上的
  │    │        DynamicTransport(NewTransport(pool))（连接池来自条目的 pool 块）
  │    │      → NewClient 构建 *Client 包装体：
  │    │        serviceLabel = "s3:<endpoint>"；exec =
  │    │        runtime.ExecutorFor("s3", serviceLabel, nil, cfg.TimeoutRetry)；
  │    │        NewTransport 的 PoolStats 经 runtime.PoolObserver 注册（pool=<label>）；
  │    │        resilience.NewRoundTripper 经 operation 构造请求身份后进 executor；
  │    │        另建 raw 探针 client（同一 base 连接池），最后 Swap 装入传输层
  │    ├─ 仅 ping=true：context.WithTimeout(cp, PingTimeout) 调 client.Probe(ctx)——
  │    │      保留 raw client 直连连接池（不过 executor）的 ListBuckets；
  │    │      失败则 client.Close() 并中止启动
  ├─ Run / 服务：readyz 并入每个 s3:<name> 指示器（需 starter-actuator）
  └─ SIGTERM：pool observer 的 PreStop 一次性注销全部池指标；Close() 关闭空闲连接
        并释放 resilience executor；minio 侧无会话可关
```

### 2.2 DynamicTransport 为何存在（源码理由）

minio-go 在构造时把 `http.Transport` 固定进 `minio.Options` 且不提供 setter，而
真正的 transport（声明 + resilience）由包装体在 client 存在**之后**装配。因此
`DefaultDriver.CreateClient` 装一个薄的 `DynamicTransport`——基于
`atomic.Pointer[roundTripperBox]` 的原子 RoundTripper 间接层（接口不能直接放进
`atomic.Pointer`，外面套一层 box；活动 tripper 是多种具体类型之一，且每个请求无锁读取）——
并返回建立其上的 `*Client` 包装体：`NewClient` 换入声明 + resilience 栈
（`resilience.NewRoundTripper`，其执行器来自注入的 `*outbound.Runtime` 的
`runtime.ExecutorFor("s3", "s3:<endpoint>", nil, cfg.TimeoutRetry)`）。换入之前，请求直通其下的
连接池（`Transport`，由 `DefaultDriver` 按条目的 `pool` 块构建——net/http 自带的池，活跃计数以家族的
`connpool.PoolStats` 形状上报，并注册到 runtime 的 pool observer）。

### 2.3 一次上传的逐层走读

`PutObject(ctx, bucket, key, ...)`：

1. `Client.PutObject` 即裸 `*minio.Client` 的方法（提升而来），后者用 SigV4 静态凭据签名，经配置的
   transport 发 HTTP 请求——即被换入的 resilience transport。
2. Resilience round-tripper（client.go）：经 `operation` 构造请求身份——`db.system=s3`、
   `db.operation=PUT`（有界，成为指标标签）、`db.statement=/bucket/key`（逐调用明细），
   span 名 `"PUT /bucket/key"`——并在 `Execute` 入口**显式**传给 executor，使发射的信号覆盖
   每次尝试（含重试）；若在执行器之内逐次构造身份则无人读取。
3. 请求进入构造期由构造函数下传的
   `*outbound.Runtime`（`*resilience.Manager` / `*clientfault.Manager` bean）为服务
   `s3:<endpoint>` 构建的 executor——配好
   治理规则源后 retry / rate-limit / circuit-breaker / bulkhead 生效（经治理
   中心可热切换）；resilience manager 必填、容器始终提供，不存在 unmanaged/仅观测的兜底。
   `*clientfault.Manager`（nil 安全）可为演练注入失败。该 executor 是唯一发射点：开启调用 span、记录调用级
   `db.client.operation.duration`、每次重试的尝试级 `db.client.attempt.duration`，并写
   一条访问日志——覆盖整次调用，含重试（minio-go 自身无 OTel 钩子）。
   minio-go 自身默认会在内部重试请求错误：`minio.MaxRetry` 是包级变量（默认 10），没有
   per-client 开关，重试循环还包在这条治理 transport 外面——不关的话治理拒绝（限流、熔断、
   调用超时）会被 minio 再打最多 10 次，每次重新进入 resilience 层。重试策略归治理配置，
   所以 starter 在 `init()` 里设 `minio.MaxRetry = 1`；这是进程级设置，同进程内其他 minio
   客户端也受影响，需要别的值可在晚于 starter 包的 `init` 或 `main` 里覆盖。
4. 响应回卷：发射器写出 span 属性、指标与访问日志行，经 `_app_s3_access` tag 按 log 包
   原生级别——错误 Warn、带明细（URL path）的成功 Debug、纯成功 Info；
   minio-go 把 object info 返回给调用方。

### 2.4 健康检查

`Client.Probe`（client.go）用 `ListBuckets` 探测——同时验证端点可达
**与**凭据被接受。它是唯一的探活实现：`newClient` 里的启动探测与健康指示器都调用它。
指示器在 `starter.go` 里按实例以 `s3:<name>` 注册为
`health.Indicator`，因此引入 starter-actuator 的应用无需额外接线即可把 S3 readiness
并入 `/readiness`。探测**不走**治理 executor：`Client.Probe` 使用保留的原始
`minio.Client`，直接走同一个底层连接池（不经过 `DynamicTransport`），豁免由构造保证
——限流再紧、熔断打开、放火规则都不会把活着的 client 报成死，探测流量也不进家族指标
而不是事后过滤（与 redis 探针同形）。

---

## 3. 逐 key 行为参考

ctor 绑定的 `Config` key（config.go）带前缀 `spring.s3.<name>.*`。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `driver` | string | — | 指定装配 client 的 `Driver` bean 名。留空则取 `spring.s3.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 指定不存在的 bean → 启动报错。 |
| `spring.s3.default-driver` | string | `""` | | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `endpoint` | string | — | **必填**（`expr:"$ != ''"`）。`host:port`，不带 scheme；带路径、scheme 或 host 为空在绑定期报错。 | 缺失/为空 → 启动期绑定校验报错。 |
| `access-key-id` | string | — | **必填**；静态 SigV4 凭据。 | 缺失 → 启动报错；错误 → 首次使用时（`ping=true` 时为 ListBuckets 探测）拒绝启动。 |
| `secret-access-key` | string | — | **必填**；静态 SigV4 凭据。 | 同上。 |
| `session-token` | string | — | 可选第三要素（临时凭据）。 | 永久凭据配过期 token → 首次使用时（`ping=true` 时为启动探测）签名被拒。 |
| `region` | string | us-east-1 | 传给 minio.Options 的 bucket region。 | region 错误 → region 敏感端点上出现签名/重定向错误（对不敏感的 MinIO 可能过了探测、之后按桶失败）。 |
| `use-ssl` | bool | false | 对端点启用 HTTPS（`minio.Options` 的 `Secure`），决定是否用 TLS。配合 `tls` 块配置证书校验；不配 `tls` 时由主机根证书库校验服务端。 | 对只收 TLS 的端点配 false（或对明文端点配 true）→ 启动探测失败。 |
| `tls.*` | block | `tls.enabled=false` | 共享 `security.TLSConfig` 块：`tls.enabled`、`tls.cert-file`/`tls.key-file`、`tls.ca-file`、`tls.server-name`、`tls.insecure-skip-verify`。启用后映射到连接池的 `TLSClientConfig`（`driver.go` 里建好池后挂上），覆盖私有 CA、mTLS、peer 名校验与跳过校验；是否走 HTTPS 仍由 `use-ssl` 决定。`tls.enabled=true` 与 `use-ssl=false` 冲突，`Config.Validate` 在绑定期拒绝。 | 证书/CA 文件读不到或解析失败 → 启动报 `s3: tls`；`tls.enabled=true` 且 `use-ssl=false` → 绑定报冲突。 |
| `bucket-lookup` | string | auto | `auto` \| `virtual-host`/`dns`（别名，`BucketLookupDNS`）\| `path`。 | 部分 S3 兼容云只支持 path 风格 → 风格错导致逐请求寻址失败；未知值 → 启动报错列出合法值。 |
| `ping` | bool | `false` | 启动连通探活：true 时构造期在 `ping-timeout` 预算内调 `Client.Probe`（一次 `ListBuckets`，走保留的 raw client 直连同一 base 连接池、旁路治理 executor），出错则启动失败并释放 client，恢复 fail-fast。默认关闭，使尚未就绪的端点不阻塞启动。 | `ping=true` 且端点错/凭据被拒 → 启动报 "failed to reach s3 endpoint …"。 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：一次拨号 + TLS 握手 + 鉴权 + 一个最简请求。只在握手确实慢时调大；服务端没起来应该关 `ping`，而不是拉长等待。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `pool.max-active` | int | `10` | 每主机在途连接上限（`MaxConnsPerHost`）；超出的请求等待下一次释放。 | 大上传占满连接时小请求排队；上限只排队、不拒绝。 |
| `pool.max-idle` | int | `5` | 每主机 keep-alive 空闲深度（`MaxIdleConnsPerHost`）；超出的直接关闭。`0` 不驻留——每请求重新拨号。 | 负载下设 `0` → 每请求一次拨号，`connpool.acquire.total{outcome="dialed"}` 持续攀升。 |
| `pool.max-lifetime` | duration | `2m` | 接受但**丢弃**：net/http 按连接空闲多久（90s）退役，不看总年龄。 | 此处无效果；轮换连接由空闲超时负责。 |
| `timeout` | duration | `0` | 整次 `Execute` 的墙钟预算（含重试与退避），入口一个 context deadline 覆盖所有阶段；留 0 时静态基线按 `Conservative` 取 3s；推送规则优先。 | 太小 → 调用被 `chain.ErrCallTimeout` 截断。 |
| `connect-timeout` | duration | `0` | 每轮**建连**预算：经 `chain.RoundFrom` 在 `Transport` 的 `DialContext` 读取，取 `min(connect-timeout, 30s 静态拨号上限, 本轮剩余预算)`；留 0 时按 `Conservative` 取 1s；只收紧不放宽。TLS 握手另有 10s 静态上限。 | 太小 → 正常慢建连失败；黑洞端点按预期快速失败。 |
| `retry-writes` | bool | `false` | 解除写请求的不重试保护：HTTP PUT/POST/DELETE/PATCH（PutObject、DeleteObject、分片上传、桶管理）才按重试策略重试；读（GET/HEAD）不受限。请求体是一次性流（无 `GetBody`）时 HTTP 适配器仍不重放，与该键无关。 | 默认写请求不重试；设为 true 后重复副作用由配置者负责。 |
| `retry.*` | group | 全 0 | 静态重试基线：`max-retries`（额外尝试次数，0 = 不重试）、`initial-interval`、`multiplier`、`max-interval`、`randomization-factor`、`retry-budget`（仅标签级规则，限制执行器中同时在途的重试数）。只对允许重试的调用生效：读（GET/HEAD）按策略重试，写（PUT/POST/DELETE/PATCH）需 `retry-writes=true`；`NoRetry` 的调用只跑一次。推送规则优先。 | 对写请求配重试且开 `retry-writes` → 重复发送。 |
| `health` | bool | `true` | 本实例是否贡献 `health.Indicator`（名 `s3:<name>`）供 actuator 就绪/启动探测。置 false 可把该实例排除在聚合健康报告之外。 | `health=false` → `/readiness` 无 `s3:<name>` 组件。 |

> minio-go 的内部重试由 starter 装配关成一次（进程级 `minio.MaxRetry = 1`，见 §2.3），
> 不在配置 key 里，也不能按实例配置。

---

## 4. 验证与故障演练

### 4.1 对象往返演练（与 examples/basic/check.sh 同路径）

```bash
cd examples/basic/ && docker compose up -d && go run .   # 自断言 put→read→stat→remove，打印 marker
curl -s :9370/readyz | grep -o '"s3:a[^"]*":[^,}]*'   # 指示器 UP（需 actuator）
```

examples/basic/ 在 GetObject 后自断言 `bytes.Equal(got, content)`——任何传输层损坏都会失败。

### 4.2 fail-fast 演练（`ping=true`）

把 `spring.s3.a.secret-access-key=wrong` 并置该实例 `ping=true`：启动中止，报
`failed to reach s3 endpoint ...`（底层是签名不匹配）。探测（ListBuckets）的存在
就是让凭据/端点错误到不了首次使用；默认 `ping=false` 时它们改为在首次对象操作暴露。

### 4.3 健康演练

应用运行中停掉 MinIO（`docker compose stop minio`）：`curl :9370/readyz` 里 `s3:a`
组件翻 DOWN（探测 = ListBuckets）。重启后恢复——指示器按次探测，不复位锁定。

### 4.4 可观测演练

引入 starter-otel 后做一次上传并读信号：名为 `PUT /go-spring-example/hello.txt`
的 client span（属性 `db.system=s3`、`db.operation=PUT`、`db.statement` 带 URL path，
截断至 512 字节）、`db.client.operation.duration` 时长直方图、尝试级
`db.client.attempt.duration` 直方图与 `db.client.active_requests` 仪表、以及
`_app_s3_access` tag 下的访问日志行——错误的操作 Warn、带 URL path 参数的成功
Debug、纯成功 Info。连接池经共享的 `connpool.*` 指标上报，标签 `pool="s3:<endpoint>"`：
`connpool.conn.active` / `connpool.conn.idle` 水位对照 `connpool.conn.limit`，
`connpool.acquire.total` 按 outcome（`hit` = 复用驻留连接、`dialed`、`failed`；
`exhausted` 不上报——被 `max-active` 挡住的请求在 net/http 内部静默排队）。
`db.operation` 是 HTTP 方法（有界，作指标标签）；`db.statement`
是 URL path（逐调用，仅进 span 与日志）。

### 4.5 fault/resilience 演练（需治理：一个已配置的规则源）

按端点服务标签 `s3:127.0.0.1:9000` 配置治理规则：给该服务写一条 `fault.rules[]`（`rate`）让一部分
上传经 executor 失败——可通过 resilience 层的 outcome span/计数观测。
改回规则文件即撤火（经治理 source 热切换）。写请求（PUT/POST/DELETE/PATCH）默认 `NoRetry`，
只有 `retry-writes=true` 才按治理 `retry.*` 重试；即便放开，HTTP 适配器也不会重放请求体是
一次性流（无 `GetBody`，如 `PutObject` / `UploadPart` 的流式 body）的请求，所以这类上传仍只尝试一次。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动中止 "failed to reach s3 endpoint" | 端点宕机、端口错、`use-ssl` 不匹配、凭据错误 | 探测错误带底层原因（签名不匹配 ⇒ 凭据；connection refused ⇒ 端点/ssl）。 |
| 启动中止 "unknown bucket-lookup" | 风格字符串非法 | auto / virtual-host / dns / path 之一。 |
| 构造报 "client transport is not swappable" | 自定义 Driver 没把 `DynamicTransport` 交给 `NewClient`，栈装不进去 | 把给 `minio.Options.Transport` 的那个 `NewDynamicTransport(base)` 一并传入——不交付不受治理的 client。 |
| 对 MinIO 正常、某云上 404/重定向 | 该云不支持 virtual-host 寻址 | `bucket-lookup=path`。 |
| 应用正常但 readyz DOWN | 启动后凭据轮换失效 | 指示器是活探测；刷新凭据 / 重启。 |
| 两实例容器报健康 bean 重复键 | （历史）指示器未加 `.Name` 注册 | 现行代码注册 `s3:<name>`——自建 starter 时沿用该模式。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 17 个顶层 key（含 `pool` / `tls` / `retry` 嵌块）+ `retry` 的 6 个子键 |
| 其中必填 | 3（endpoint、access-key-id、secret-access-key） |
| quickstart 前置外部依赖 | 1（MinIO / 任意 S3 端点） |
| "注意/坑" 条数 | 5 |

设计嫌疑清单（前两条沿用上一版）：
- client 装配是 `Driver` 容器 bean（内置 DefaultDriver 无条件注册，公司 bean 与它
  并存；条目经 `driver` 按名选择）；driver 与 wrapper 之间的 dynamicTransport
  握手是隐式的。
- `bucket-lookup` 对同一模式接受 "virtual-host" 与 "dns" 两个别名——配置面轻度冗余。
- 健康探测与 fail-fast 探测同为 ListBuckets，现只在 `Client.Probe` 定义一处，
  探测豁免由保留的原始 client（`Client.raw`，走 base 连接池）保证；
  健康指示器与 `newClient` 的启动探测都委托给它。

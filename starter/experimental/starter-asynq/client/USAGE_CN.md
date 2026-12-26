# starter-asynq/client 使用说明 — 参考手册

详细使用参考。概览：[README_CN.md](README_CN.md)。文中行为都已对照 client 包源码核验
（`starter.go`、`client.go`、`driver.go`、`config.go`、`health.go`）。**asynq 自身的语义——
任务类型、重试、调度、队列——见 [asynq 官方文档](https://github.com/hibiken/asynq)**；
本文只写 go-spring 的增量（装配、观测、健康检查）。

**激活条件**：任意 `spring.asynq.client.<name>` 子树（`gs.OnProperty("spring.asynq.client")`）。
前缀即实现名，所以每个条目都是一个实例，直接经 `conf.BindEach` 绑定；没有 `backend`
判别字段。一个实例产出一个生产者 `*Client`。worker `*Server` 是
`spring.asynq.server.<name>` 下的另一个条目，由导入
`go-spring.org/starter-asynq/server` 注册。

---

## 1. 装配与时序

### 1.1 bean 生命周期时间线

```
import go-spring.org/starter-asynq/client
  └─ init: gs.Module(gs.OnProperty("spring.asynq.client"))         [starter.go]
        └─ conf.BindEach("${spring.asynq.client}", per <name>):
             ├─ expr 校验 Config（addr != '' —— 在 BIND 阶段失败）
             ├─ Provide(newClient).Name(<name>).Destroy            [总是]
             └─ 除非 health=false → Provide(health.Indicator).Name("asynq-client:"+<name>).
                As[health.Indicator]()
gs.Run()
  ├─ bean 装配：应用 bean 按实例名注入 *Client
  └─ 构造 newClient：解析 RedisConnOpt，再由 NewClient 固定服务标签
       （label.ServiceLabel("asynq", addr)），用注入的 *outbound.Runtime 构建治理
       executor —— 没有 Init 钩子
```

### 1.2 源码注释中的设计理由

- **driver 只构造**：内置 `DefaultDriver` 只从 `Config` 构建 `asynq.RedisConnOpt`；
  自定义 `Driver` 只替换本方向的连接组装。
- **健康检查每次用新建的 Redis 客户端发 Redis 自己的 `PING`**（health.go），验证可达性不与
  producer/worker 生命周期耦合，也不依赖任何 asynq 队列被登记过。

### 1.3 一次入队逐层走读

1. 应用调用**包装体**的 `Client.Enqueue(ctx, task, opts...)`。不要直接调用被提升的
   `*asynq.Client.Enqueue` —— 只有包装体会让调用走 executor。
2. starter **声明**本次操作的语义（`operation("enqueue", task.Type())`：span 名
   `enqueue`，`messaging.system`/`messaging.operation` 标签，任务类型作为
   `messaging.destination.name` 明细），并在其上标注服务标签 `asynq:<addr>`。
3. 入队在 `NewClient` 用注入的 `*outbound.Runtime` 构建的 **executor** 下运行：
   针对 `asynq:<addr>` 的限流、熔断、超时/重试与故障规则作用于每次调用。observe
   包装层发射 span、调用级 `messaging.client.operation.duration`、尝试级
   `messaging.client.attempt.duration` 直方图、`messaging.client.active_requests`
   gauge、`resilience.client.calls` 计数器和 `_app_asynq_access` 访问日志。
4. `Client.EnqueueContext` 把任务写入 Redis（队列/优先级由 asynq opts 决定）。

---

## 2. 逐 key 行为参考

实例前缀：`spring.asynq.client.<name>.*`；前缀即实现名，每个条目都是一个实例，直接经
`conf.BindEach` 绑定。没有 `backend` 判别字段。

| 键 | 类型 | 默认 | 行为/交互 | 配错后果 |
|----|------|------|-----------|----------|
| `spring.asynq.client.<n>.addr` | string | — | Redis `host:port`；同时构成治理服务标签 `asynq:<addr>`。必填（`expr:"$ != ''"`）。 | 缺失 → 绑定期启动报错。 |
| `..username` / `..password` | string | 空 | Redis ACL 认证。 | 错误 → 运行期入队失败而非启动期（健康检查能探出）。 |
| `..db` | int | 0 | Redis 数据库索引。 | client 与 server 条目 db 不一致 → 任务入队但不会被消费。 |
| `..tls.*` | block | off | 共享 security（`enabled`、`cert-file`、`key-file`、`ca-file`、`server-name`、`insecure-skip-verify`）；开启时 DefaultDriver 构建 TLS RedisClientOpt。 | TLS 配置不全 → bean 构造期 driver 报错。 |
| `..health` | bool | true | 为实例注册 `asynq-client:<name>` 健康指示器（用新建客户端发 Redis `PING`）；false 让该实例不卷入聚合健康。 | false → 无指示器 bean，不再上报该 Redis 的就绪。 |
| `..driver` | string | `""` | 按名指定装配该实例的 Driver bean。留空则取 `spring.asynq.client.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver`（始终注册）时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。指定的 bean 不存在则启动失败。 | 存在多个 `Driver` bean 而留空 → 启动歧义报错（`found 2 beans for tag "" and type ...`）；每实例按名选定一个。 |
| `..default-driver` | string | `""` | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `..timeout` / `..connect-timeout` / `..retry.*` | timeout/retry 块 | 保守下限 | 静态超时/重试基线，构造时种入治理 executor（`resilience.TimeoutRetry`）；推送的治理规则始终优先。 | 超时过小 → 入队以超时哨兵失败。 |

---

## 3. 验证与故障演练

### 3.1 健康检查

实例级 indicator `asynq-client:<name>` 发送 Redis `PING`：

```bash
docker stop asynq-redis
curl -s :9370/healthz | grep asynq-client     # 翻 DOWN；重启后恢复
docker start asynq-redis
```

### 3.2 治理

入队路径在 `NewClient` 为服务 `asynq:<addr>` 构建的 executor 下运行（§1.3 第 3 步），
所以推送的规则——超时/重试、熔断、限流、故障注入——无需重启即可作用于
`Client.Enqueue`。`examples/governance` 接入 FileSource 并针对 Redis 验证
超时/熔断/限流热更新。

---

## 4. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 提升的 `EnqueueContext` 绕过治理 | 直接调用了内嵌的 `*asynq.Client` | 改用包装体的 `Enqueue`（client.go），让 executor 生效。 |
| 能入队但健康 DOWN | Redis 不可达或 ACL 拒绝 `PING` | 确认 Redis 可达且允许 `PING`。 |
| 启动报错 `found 2 beans for tag "" and type "...asynq.Driver"` | 应用注册了自己的 `Driver`，但有条目的 `driver` 留空；内置 `DefaultDriver` 也始终注册，容器不会替用户挑一个 | 给 bean 起名（`.Name("corp")`）并选用它：写一次 `spring.asynq.client.default-driver = corp`，或在要经它构建的实例上写 `spring.asynq.client.<name>.driver = corp`。 |

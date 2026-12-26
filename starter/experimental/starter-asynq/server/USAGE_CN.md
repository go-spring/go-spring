# starter-asynq/server 使用说明 — 参考手册

详细使用参考。概览：[README_CN.md](README_CN.md)。文中行为都已对照 server 包源码核验
（`starter.go`、`server.go`、`driver.go`、`config.go`、`health.go`）。**asynq 自身的语义——
任务类型、重试、调度、队列——见 [asynq 官方文档](https://github.com/hibiken/asynq)**；
本文只写 go-spring 的增量（装配、生命周期、健康检查）。

**激活条件**：任意 `spring.asynq.server.<name>` 子树（`gs.OnProperty("spring.asynq.server")`）。
前缀即实现名，所以每个条目都是一个实例，直接经 `conf.BindEach` 绑定；没有 `backend`
判别字段。一个实例产出一个 worker `*Server`，导出为 `gs.Server`。生产者 `*Client` 是
`spring.asynq.client.<name>` 下的另一个条目，由导入
`go-spring.org/starter-asynq/client` 注册。

---

## 1. 装配与时序

### 1.1 bean 生命周期时间线

```
import go-spring.org/starter-asynq/server
  └─ init: gs.Module(gs.OnProperty("spring.asynq.server"))         [starter.go]
        └─ conf.BindEach("${spring.asynq.server}", per <name>):
             ├─ expr 校验 Config（addr != '' —— 在 BIND 阶段失败）
             ├─ Provide(NewServer).Name("asynq.server."+<name>).
             │    .Destroy((*Server).Destroy).As[gs.Server]()
             └─ 除非 health=false → Provide(health.Indicator).Name("asynq-server:"+<name>).
                As[health.Indicator]()
gs.Run()
  ├─ bean 装配：应用 bean 按 "asynq.server.<name>" 注入 *Server
  ├─ 构造 NewServer：解析 RedisConnOpt，构建 asynq.NewServer(connOpt,
  │    Config{Concurrency, Queues, ShutdownTimeout}) —— 没有 Init 钩子
  ├─ Rooter Init 阶段：应用 Service.Init 注册 handler（mux 延迟创建；也可稍后注册，
  │  但 worker 开始消费后 handler 集合即固定）
  ├─ Server.Run：srv.Start(mux)，sig.TriggerAndWait() → 就绪，然后阻塞在
  │    <-ctx.Done()
  └─ SIGTERM 时：Server.Stop → srv.Shutdown() 在 shutdown-timeout 内排空在飞任务
```

### 1.2 源码注释中的设计理由

- **`Run` 用 `Start` + 等待 ctx，绝不用 `asynq.Server.Run`**：asynq 的辅助方法会自装
  信号处理器，"would race gs's graceful-shutdown signal handling"（server.go）。信号
  处理权留在 gs。
- **handler 错误/panic 归 asynq**：server 刻意不装 ErrorHandler/recover 包装——handler
  内的错误与 panic 由 asynq 恢复并重试，starter 不把自己的上报塞进热路径。
- **健康检查每次用新建的 Redis 客户端发 Redis 自己的 `PING`**（health.go），验证可达性不与
  producer/worker 生命周期耦合，也不依赖任何 asynq 队列被登记过。

### 1.3 一次任务逐层走读（取任务 → 执行）

1. worker 的 `ServeMux` 将任务类型匹配到已注册 pattern（`:` 用于中间件作用域分组），
   在 `concurrency` 个槽位之一上调用你的 `HandlerFunc`。
2. handler 返回 nil → 完成。返回 error → **进入 asynq 的重试域**（默认 25 次指数退避——
   见 [asynq retries](https://github.com/hibiken/asynq#retries)）；starter 不加任何东西。
3. handler 内 panic 由 asynq 自己的 guard 恢复并同样重试。

---

## 2. 逐 key 行为参考

实例前缀：`spring.asynq.server.<name>.*`；前缀即实现名，每个条目都是一个实例，直接经
`conf.BindEach` 绑定。没有 `backend` 判别字段。

| 键 | 类型 | 默认 | 行为/交互 | 配错后果 |
|----|------|------|-----------|----------|
| `spring.asynq.server.<n>.addr` | string | — | Redis `host:port`。必填（`expr:"$ != ''"`）。 | 缺失 → 绑定期启动报错。 |
| `..username` / `..password` | string | 空 | Redis ACL 认证。 | 错误 → 运行期 worker 失败而非启动期（健康检查能探出）。 |
| `..db` | int | 0 | Redis 数据库索引。 | client 与 server 条目 db 不一致 → 任务入队但不会被消费。 |
| `..tls.*` | block | off | 共享 security（`enabled`、`cert-file`、`key-file`、`ca-file`、`server-name`、`insecure-skip-verify`）；开启时 DefaultDriver 构建 TLS RedisClientOpt。 | TLS 配置不全 → bean 构造期 driver 报错。 |
| `..concurrency` | int | 10 | worker：并发处理任务上限。 | 过低 → 队列积压。 |
| `..queues` | map[string]int | 空 → asynq "default":1 | 队列 → 优先级权重（越高越常被处理）。⚠ 投递侧 `asynq.Queue(...)` 选项必须指向已配置的队列（或回退 default），否则 worker 取不到。 | 投到未列出的队列 → 任务永久 pending。 |
| `..shutdown-timeout` | duration | 8s | worker 排空上限（`srv.Shutdown()`）；传给 `Stop` 的 ctx 不被使用——排空由该 timeout 兜底（server.go）。 | 过短 → 发布时在途任务被弃。 |
| `..health` | bool | true | 为实例注册 `asynq-server:<name>` 健康指示器（用新建客户端发 Redis `PING`）；false 让该实例不卷入聚合健康。 | false → 无指示器 bean，不再上报该 Redis 的就绪。 |
| `..driver` | string | `""` | 按名指定装配该实例的 Driver bean。留空则取 `spring.asynq.server.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver`（始终注册）时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。指定的 bean 不存在则启动失败。 | 存在多个 `Driver` bean 而留空 → 启动歧义报错（`found 2 beans for tag "" and type ...`）；每实例按名选定一个。 |
| `..default-driver` | string | `""` | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |

---

## 3. 验证与故障演练

### 3.1 健康检查

实例级 indicator `asynq-server:<name>` 发送 Redis `PING`：

```bash
docker stop asynq-redis
curl -s :9370/healthz | grep asynq-server     # 翻 DOWN；重启后恢复
docker start asynq-redis
```

### 3.2 失败重试（asynq 域）

让 handler 失败一次（例如首次投递返回错误）：

```go
if atomic.AddInt32(&tries, 1) == 1 { return fmt.Errorf("boom") }
```

任务按 asynq 的重试策略重跑（默认 25 次指数退避）——观察：

```bash
redis-cli -n 1 keys '*'                  # asynq 在 Redis 里保存重试状态
grep -c "boom" <log>                     # handler 错误经 asynq 日志出现
```

### 3.3 退出排空

启动一个慢 handler（sleep 3s），投一个任务，在运行中 `kill -TERM`：worker 在
`shutdown-timeout`（默认 8s）内排空后退出；timeout 短于任务时长则放弃该任务（asynq
会在下次投递时重试——asynq 语义）。

---

## 4. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 容器报 bean `asynq.server.a` 不存在 | 没有 `spring.asynq.server.a` 条目 | 补上条目（如 `spring.asynq.server.a.addr=...`）或去掉注入。 |
| 任务投了没人跑 | worker 条目缺失；投到 `queues` 之外的队列；client 与 server 条目不同 `db` | 对齐配置；用 `asynq.Queue("<已列出>")` 投递。 |
| 任务能跑但健康 DOWN | Redis 不可达或 ACL 拒绝 `PING` | 确认 Redis 可达且允许 `PING`。 |
| 发布丢任务 | `shutdown-timeout` 短于在途任务 | 调到高于最长任务时长。 |
| 启动报错 `found 2 beans for tag "" and type "...asynq.Driver"` | 应用注册了自己的 `Driver`，但有条目的 `driver` 留空；内置 `DefaultDriver` 也始终注册，容器不会替用户挑一个 | 给 bean 起名（`.Name("corp")`）并选用它：写一次 `spring.asynq.server.default-driver = corp`，或在要经它构建的实例上写 `spring.asynq.server.<name>.driver = corp`。 |

# 项目状态：未发布

[English](STATUS.md) | [中文](STATUS_CN.md)

Go-Spring **尚未发布**。整个体系——`stdlib`、`log`、`spring`、`cloud`、各 starter
与工具链——仍处于打磨阶段。API、包边界和配置契约都可能在没有兼容期的情况下变更。

## 允许破坏性变更

这一阶段，**正确性与原则优先于向后兼容**：

- 优先选择符合项目原则的设计，而不是为了保留旧 API 而妥协。
- 当一次较大规模的破坏性变更能消除一类 bug 或恢复一条边界时，允许直接做。不要为了保住未发布的形态而加 shim、别名或弃用层。
- 修改 API 时，在同一次变更里更新工作区内所有调用点、测试和文档；整个工作区必须作为一个整体编译并通过测试。
- 在变更说明里写清原因：由哪条原则或哪个缺陷驱动、删掉了什么。未发布代码不需要兼容性说明。

文档中其他位置的稳定性表述——例如"神圣核心不做破坏性改动"——描述的是**发布后**的承诺，不适用于当前的打磨阶段。

项目正式发布时，上一节的兼容性口径将由版本与兼容性策略替代，其余各节继续保留。

## 各家族的状态

状态按家族记，不按单个 starter 记。每条都带登记日期，**取用前先对着当前代码核一遍**；过了日期的条目要重新确认，不把它当成现状。

| 范围 | 状态（登记日期） | 依据 |
|---|---|---|
| server 族，15 个 starter 带 `Server` 接口 | 已对齐：每个条目由与自己同名的 `Server` bean 构建，starter 不注册默认实现（2026-12-19 全部对齐，2026-12-29 复核数量） | `ARCHITECTURE_CN.md` §6.5，`starter/DESIGN_CN.md` §2.1 |
| client 族，21 个 starter 带 `Driver` 接口 | Driver 范式：内置 `DefaultDriver`，`${driver}` 留空时取唯一候选，多候选报错（2026-12-16 定，2026-12-29 复核数量） | `ARCHITECTURE_CN.md` §6.1 |
| 示例与冒烟 | 示例的 `main.go` 共 257 个，全部已经用 `cloud/smoke` 的 `smoke.Run`，其中 7 个长驻的 dubbo provider 在回调里仍然调用 `gs.Run`（2026-12-29 计数） | `ENVIRONMENT_CN.md` |
| 入站治理 | HTTP/RPC 族未接入，先不做，恢复、不删（2026-12-27 暂缓） | `KNOWN_ISSUES_CN.md` |
| 实验区 | `starter/experimental` 21 个模块，`cloud/experimental` 5 个（batch、contract、loadtest、session、transaction），`gs/experimental` 3 个（gs-gui、gs-k8s、gs-serve）；语义是「维护者尚未审核」（2026-12-29 计数） | `ARCHITECTURE_CN.md` §6.9 |
| 文档 | `website/` 还有 4 个文件写着旧的 Driver 配置（2026-12-29 计数）；成对文档以中文版为准，`PRINCIPLES_CN.md` 暂时只有中文 | — |
| 依赖与版本 | `cloud` 依赖 `stdlib` 里未发布的包，依赖它的模块 `go mod tidy` 跑不通；版本基线有存量漂移（2026-12-25） | `ENVIRONMENT_CN.md`，`KNOWN_ISSUES_CN.md` |

## 进行中和待决的事

这一节回答「现在做到哪了、还有什么没定」，它不是缺陷清单。缺陷和已知失败在 [KNOWN_ISSUES_CN.md](KNOWN_ISSUES_CN.md)。

### 未完成的框架项(2026-09-06 扩展审计遗留)


来自 2026-09-06「扩展特化」全仓审计的**仍 open 低优先项**。都**不阻断扩展**,属遗留打磨。**2026-10-06 复核:仍成立**,但部分文件路径已迁移(见各条注)。

- **F-5 `cloud/scheduling` 缺 bean 缝**:`scheduling.Server.Run` 里无条件 `NewScheduler(s.Observer)`,私有无 `OnMissingBean`。已判分布式/编排调度排除(转 `starter-xxljob`)。**触发条件 = 第二个进程内后端落地**才加 `Scheduler autowire:"?"`——勿为单一实现预开抽象。
  - *注(2026-12-22):`starter-scheduler` 已并入 `cloud/scheduling/starter.go`(`scheduling.Server`)——单实现、无第三方依赖,不值得单独立 starter;`NewScheduler()` 仍无条件调用,条目仍成立。*
- **`starter-grpc` 的扩展缝是包级 registry**:`RegisterBalancer` 等走包级注册 + RWMutex(init 期注册、wiring 期读),进程级共享、无法逐 server 组合(对照 redigo 折叠单 wrap / gin 的 bean 形)。experimental 阶段可接受,**转正前宜改 bean 缝**。
  - *注(2026-10-06):原记录写的 `UseUnaryInterceptor` **在代码里不存在**(全仓零命中)。grpc 实际导出的是拦截器构造器(`AccessLogUnaryInterceptor` / `LoadTest...` / `Fault...` / `Recover...` / `Metrics...` / `Tracing...`,各有 Unary/Stream)加 `RegisterBalancer` 这一族。*

- **F-6 出站并发隔离（client-side bulkhead）未实现**（2026-10-17）。`Policy` 没有
  `MaxConcurrent` / `BulkheadQueueDuration`，`defaultExecutor` 的 `serviceState` 也不再持有
  信号量；入站 `admission.Policy` 的 bulkhead 不受影响。此前 executor 里残留了一套无人调用、
  `sem` 永为 nil 的死代码，已于 2026-10-17 删除。
  - *为什么暂缓*：收口面不是障碍——受治理出站调用都汇聚到 `chain.Executor.Execute`，且
    `serviceState` 已按解析出的规则 key 分桶，天然支持“每下游不同上限”。真正的难点是语义：
    (a) **重入**：A→B→A 在等待模式下会死锁，Go 没有可重入信号量，默认必须 fail-fast；
    (b) **槽要跨全部重试持有**，否则重试会放大并发；
    (c) 与连接池（`MaxConnsPerHost` / `SetMaxOpenConns`）职责重叠，两层队列会让延迟不可解释；
    (d) Σ 各 key 上限没有全局约束，需要配置校验或可选全局兜底；
    (e) 没有 per-key in-flight / rejected 指标，上限只能靠猜。
  - *保留的词汇*：`chain.ErrBulkheadFull` 与 adapter 的映射保留——自带 isolation 规则的后端
    （如 sentinel 外部规则）仍可能产生它。
  - *触发条件*：出现「某个慢下游拖垮调用方 goroutine」的真实案例，或明确需要按下游 fail-fast
    卸载时再做。
  - *实现时的最小形状*：per-key fail-fast 信号量（默认不排队）→ 复用 `capability/bulkhead`
    `cloud/bulkhead` 共享 → 顺序 bulkhead → rate → breaker → 跨重试持有 → 补 per-key 指标 →
    全局安全网按需再加；排队模式必须带 deadline 并在文档声明不可重入。
  - *2026-12-05 决策：不做自适应并发上限（gradient / Vegas）*。这类"用延迟信号取代配置
    上限"的实现只在 Netflix `concurrency-limits`（Java）和 Envoy 的 adaptive concurrency
    filter（实验特性）里成型；Go 生态只有系统负载式主动限流（go-zero shedding 按 CPU、
    Sentinel system 规则按 load/CPU/RT），机制不同；kratos / go-zero / kitex / dubbo-go
    都没有 gradient 式并发控制。因此本项触发时仍按上面的"最小形状"做静态 fail-fast
    bulkhead，不把自适应并发列入计划；将来若要做，上限改为观测量是正确形状，但需
    in-flight / latency 指标先行。

- **F-7 `gs.Lazy` 槽位的销毁顺序无保证**（2026-11-21）。`Lazy[T]` 解析时（`injecting.go` 的
  Step 3）通过 `getBean` 构造/填充目标，但 `lazyRef` 不记录持有槽位的 bean，`beanDepMap`
  里因此没有 `owner → target` 这条依赖边；`getSortedDestroyers` 对两者的销毁顺序没有约束。
  后果：若持有方（或注入方）的 `Close` 依赖这个延迟依赖，可能在它已被销毁之后才执行。
  - *为什么暂缓*：槽位表达的正是“构造期不需要、运行期才用”的依赖，绝大多数 `Close`
    只释放自身资源；目前没有真实案例。
  - *修复形状*：`lazyRef` 增加 owner（`*gs_bean.BeanDefinition`），解析成功后
    `stack.beanDepMap[owner].dependOn(target)`，让销毁排序覆盖这条边。
  - *触发条件*：出现持有方 `Close` 需要访问其 Lazy 依赖的真实代码路径。

- **F-8 discovery 客户端的健康探针一次只覆盖一个端点**（2026-11-24）。`Client.Probe`
  直连 pick 一个端点发 PING（不走治理链）；discovery 多端点时 readiness 的回答是
  "选中的那个端点活着"，且 `Pick` 跳过已摘除端点，探针永远探活着的那个——它验证的
  是"还有端点可挑"，不是"端点面健康"。
  - *为什么暂缓（2026-11-24 决策）*：调研结论是客户端库派（Lettuce/Jedis/go-redis）
    全都不做主动全量探测（靠拓扑刷新 + 被动证据），"探全量"是代理/网格派（Envoy
    per-host 主动检查 + HDS 子集 + no-traffic 降频）的做法，属增强而非客户端库标配
    缺口。探针 settle 按普通证据计臂，周期探针轮换打到坏端点时仍能摘除，单端点探针
    的剩余缺陷是低流量下其他坏端点证据不足。
  - *做了会有价值的场景*：低流量时段需要快速摘除多个坏端点、或需要"回轮转前先验
    一下"的主动恢复确认（Envoy 主动检查的主要职责）。
  - *实现时的最小形状*：`Probe` 语义保持单轮不动（readiness 报"能否服务"）；新增
    长间隔 `ProbeAll` sweep——读 resolver 当前快照、逐端点探针轮、按结果 `Complete`；
    间隔分档抄 Envoy 的 no-traffic interval（有业务流量的端点少探）。
    放 loadbalance 层（家族无关），不放 redis 家族。

- **F-9 架构规则不可执行（ArchUnit 式体检未做）**（2026-12-05）。`ARCHITECTURE.md`
  里的分层与禁令靠文档纪律、`go test` 与示例冒烟执行，
  其中一批规则是可机器判定、却没进 `go test` 的：foundation（`stdlib`/`log`）不
  import 任何第三方；`spring` 只 import `log`/`stdlib`；`cloud` 中 import `spring`
  的包 == {resilience, loadbalance, clientfault, serverfault, governance}；
  starter 不 import starter、`cloud`/`spring` 不 import starter；capability 包不
  import controlplane 根；每个 `examples/basic/main.go` blank-import 的 starter 集合 ==
  其 `go.mod` require 的 `go-spring.org/starter-*` 集合（"配置没生效"整类问题）。
  - *为什么暂缓（2026-12-05 用户决策）*：当前文档 + 既有单测 + 已落地的
    `scripts/check-examples.sh` 的全量冒烟已覆盖大部分接线错误，新增工具面与 CI 接线的收益暂不划算。
  - *触发条件*：分层/禁令出现一次"文档写着、代码违反、长期没人发现"的真实事故，
    或 import 白名单要加第五个例外时。
  - *实现时的最小形状*：`scripts/archtest`（`package main`，`go run`，与 `bomtool`
    同款）对每个 workspace 模块 `go list -deps`，断言上述各项；先例 ArchUnit、
    `go-arch-lint`、fitness functions。~300 行，一次投入。

- **F-10 自适应重试预算未实现（静态 `RetryBudget` 兜底）**（2026-12-05）。
  `Retry.RetryBudget` 是跨服务共享的静态在途上限（`int`，0 = 关），能防"重试打满
  线程池"，防不了**重试风暴**：下游变慢 → 每个请求都超时 → 每个请求都重试 →
  下游流量 ×(1+MaxRetries) → 更慢。gRPC 的 `retryThrottling`（token 桶，成功补
  `tokenRatio`）、Envoy 的 `retry_budget`、Finagle 的 `RetryBudget`、Kitex 的
  RetryBreaker 都把预算做成由成功率驱动的反馈量；kratos / go-zero / dubbo-go 只有
  静态 `retries`——这是 RPC 基础设施层的能力，不是 Go 应用框架的标配。
  - *为什么暂缓（2026-12-05 用户决策）*：仓内没有真实的重试风暴案例；静态预算
    已覆盖大多数框架的实际需求。
  - *触发条件*：出现"重试把下游打得更慢"的真实案例，或明确需要按下游健康度
    自动收缩重试量时。
  - *实现时的最小形状*：`RetryBudget` 从 `int` 改为 `{MaxTokens, TokenRatio}`
    （配置破坏性变更）→ per-service token 桶：成功 +ratio、重试 -1、不足则放弃
    重试并记 `ErrRetryBudgetExceeded`。先例 gRPC `retryThrottling`、Google SRE
    "Adaptive Retry Budgeting"。

- **F-11 "一个表达式语言"收敛未做（ANTLR 保留）**（2026-12-05）。复核更正：
  gs 并不存在两套并行的表达式语言——字段值校验（`conf` 的 `expr:"..."`）与 bean
  条件（`gs_cond.EvalExpr`）已经是同一个 expr-lang；`log/expr` 的 ANTLR 解析的是
  **日志配置值的内联构造语法**（`appender! = "FileAppender { path = ..., level = ... }"`，
  由 `log.RefreshConfig` 展开成扁平 map），既不是过滤语法，也不是求值语言。
  - *为什么暂缓（2026-12-05 用户决策）*：仅去掉 ANTLR 依赖（手写递归下降 ~100 行）
    收益不足；统一配置语言要把解析上移到 `spring/conf`/starter 并改配置模型，
    改动面大且无消费者拉动。
  - *触发条件*：`log/` 的第三方依赖成为实际问题（供应链/体积/审计），或配置模型
    换代需要顺带收敛时。
  - *若做的最小形状*：优先 A——保持 `!Type{...}` 语法不变，手写解析器替换 ANTLR，
    让 foundation 回到零第三方依赖；B（日志配置改走 conf 嵌套绑定）只在配置模型
    换代时考虑。

- **F-12 机制型 starter 未声明 `starter.Component`（C5）——2026-12-30 关闭。**
  6 个 config-center（`apollo`、`consul`、`etcd`、`k8s`、`nacos`、`vault`）、
  `starter-governance-sentinel` 和 `starter-gateway` 现在都用 `starter.Component` 加
  `ConfigSchema` 摘要做了声明，`/components` 能列出它们。它们仍留在
  `check-schemas.sh` 的 MANUAL 名单里：`schema.json` 继续手写，脚本只核对声明
  （`gs-schema -json`）。
  - *为什么文件继续手写*：它们带 `default` 值，gs-schema 的静态 `schemaLiteral` 不读这个字段；
    gateway 的路由表用了 `additionalProperties`，`starter.Schema` 里没有对应字段。
    改成从声明生成，这两样都会丢。

---

### 待决的产品 / 适配项


以下几项不是缺陷,是**尚未拍板或环境受阻**的产品决定;原先只记在会话记忆里,迁到这里长期留档。

- **Seata AT 适配：两个挂起项**（2026-12-01，commit `f615ea691`）。① TC 冒烟被 docker 代理卡住,未跑通;② XID 跨进程/跨框架的接缝三方案未拍板,倾向 `propagate.Marker` 组合。AT 数据源打开即同步注册 TC,TC 不在线则 bean 构造失败。
- **对象存储只保留 `starter-s3`**（2026-12-01 调研结论,待用户拍板）。TOS/OSS/COS 均可走 S3 兼容协议,Azure Blob 单独适配不值得;建议不接其它厂商,新增走 S3 兼容 provider。
- **Redis 压测隔离目标未实现**（范围待拍板）：按命令词维护一张 spec 表,由 `traffic.Kind` 触发声明式改写,给测试 key 加前缀;写命令 TTL 只对 SET 家族原生生效,其余靠 sweeper 封顶 4h。
- **experimental 三组已排期毕业**：gRPC / OAuth2·JWT / 事务。已排期,不要催促或重复提名。

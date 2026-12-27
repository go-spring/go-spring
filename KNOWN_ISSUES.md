# 未结案缺陷与待办

本文件是**维护者面向**的清单,只收**未解决的问题**:未定位的缺陷、仍开放/明确不修的框架项、以及受阻的待办。纯事实(机制说明、版本参数、既有设计决策)不入此文件——它们是规约或常识,归各自的模块文档。**唯一例外是第五节「明确不做与已删除组件」**:它记录已关闭的提案,目的是避免同一件事被反复提出。

落档日期:2026-10-06。**里面的判断都带日期,取用前先对着当前代码核一遍**——同期已发现多批记忆内容与代码脱节。

---

## 一、未结案的缺陷

### 1.1 `starter-http/client` 开 resilience 后对直连后端 100% 失败(未定位)

发现于 2026-08-12,给 http-client 接 fault(放火)时端到端验证撞见,**根因至今未定位**。

**现象**:开 resilience 后对直连后端 100% 请求失败、熔断器秒开;关 resilience(plain transport)则 0 错误。

**复现**:`starter-http/client/examples/load/go.mod`,conf 设 `spring.http-client.load.resilience.enabled=true`(任意 error-threshold / max-retries / timeout)+ 内嵌后端 `127.0.0.1:18080`(curl 直连正常返回 200)。

**当时的判断**:不是 fault 接线引入的(fault off 时路径等价)。怀疑是 resilience 的 RoundTripper 与 httpx 声明式 transport(`fixedHostTransport` → `otelhttp` → `DefaultTransport`)交互的问题——疑似把成功 200 误计为失败,或重试导致后端拒连,从而熔断秒开。影响的是 http-client 的 resilience 整体可用性,不止 fault。

**排查方向**:对比包与不包 httpx transport 时 breaker 的 success/failure 计数(RoundTripper 的返回值 + 5xx 判定)。

**⚠ 现状待重新确认(2026-10-06)**:当年的 `cloud/governance/dataplane/outbound/resilience/roundtripper.go` **已不存在**,机制演进为 `cloud/governance/dataplane/outbound/resilience/adapter_http.go` 的 `NewRoundTripper(base, exec, service, prop, nil)`(现在 gateway 等在用)。**这条缺陷是否仍在,只能真跑 `example-load` 才能判定**——本轮整理时未跑。

### 1.2 失败路径双层记日志：深层先记一次、最外层再记一次（已知，暂时接受现状）（2026-12-25）

**现状**：启动/刷新失败路径上，starter 在较深层的位置先记一条 `log.Error` 再 `return err`，错误到达最外层边界后中央日志再记一次——`gs.startApp`（`spring/gs/app.go`）记启动错误，`obsconf.Refresh`（`cloud/observability/conf/conf.go`）记属性刷新错误。同一条错误因此可能打两遍。范围：Server bean 构造失败约 19 处（F-R05-2）和 config starter `Load` 失败分支约 29 处（F-R21-4）。

**当前决定（2026-12-25）**：暂时接受现状。深层第一次记录不要求恰好是 error 产生位置；最外层再次记录时如果产生重复，视为正常现象，不按缺陷清理。原因是这里存在一个权衡：一方面希望错误日志只在最终失败处记一次，另一方面深层日志带有的来源位置与上下文字段（error 抽象当前只能承载文本，没有结构化的错误字段通道）以及「return error 不能假设外层一定会处理/记录」的担忧，暂时没有更轻的机制可以替代；在机制未定前不强行只留一层。

**触发条件**（将来重新讨论）：中央日志需要携带来源/上下文字段的场景变多，或重复日志对排障/告警造成实际噪声，或引入可随 error 传递的结构化上下文载体时，再统一收口（可把深层上下文并入 `errutil.Explain`，删深层 `log.Error`）。

---

## 二、未完成的框架项(2026-09-06 扩展审计遗留)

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

- **F-12 7 个机制型 starter 未声明 `starter.Component`（C5）**（2026-12-21 复核）。
  缺声明的是 6 个 config-center（`apollo`、`consul`、`etcd`、`k8s`、`nacos`、`vault`）
  以及 `starter-governance-sentinel`；因此 `/components` 和
  gs-schema 静态 catalog 看不到它们，`check-schemas.sh` 也把这 7 家放在 MANUAL 中跳过。
  - *复核校正*：这 7 家的 `schema.json` 只用 `title`、`type`、`description`、`properties`
    （含 `default`），现有 `starter.Schema` 已经能表达；真正需要
    `patternProperties`/`additionalProperties` 扩展的是另外 3 家 MANUAL：
    `batch`、`gateway`、`lua-filter`。迁移前有一个前置缺口：gs-schema 的静态
    `schemaLiteral` 尚未读取 `starter.Schema.Default`，直接迁移会丢默认值。
  - *建议拆分*：6 个 config provider 加 governance-sentinel 可直接用
    `starter.Component` + `ConfigSchema` 迁移。batch、gateway、
    lua-filter 继续暂缓，等 Schema 扩展后再做。（`starter-scheduler` 已于
    2026-12-22 并入 `cloud/scheduling`，不再是 starter，从本条移除。）

---

## 三、其它已知失败与受阻项

### HTTP/RPC 族未接入站治理（F-R31-1、F-R05-3，2026-12-27 暂缓）

12-08（`9a2d45f12`）删掉 gin/echo 的入站适配器后没有替代，限流/隔离/故障注入的入站规则对 HTTP/RPC 服务不生效，目前只有六个消息消费者（kafka、mqtt、nats、pulsar、rabbitmq、rocketmq）通过 `Inbound.Run` 在用。`cloud/governance/dataplane/inbound/inbound.go` 的 `Before`/`After` 拆分形、`render.go`、`observe` 缺 HTTP op 构造器，以及 `starter/starter-http/server/server_policy.go`（12-08 后零调用）都留着，配套的 `admission/README.md` 已改成实话（只有消息消费者在驱动准入，没有 HTTP/RPC starter 接线）。

- **当前决定（2026-12-27）**：先不做，恢复、不删，等入站设计定了再回来接适配器。
- **做时的最小形状**：`Inbound.Run` 的 `fn` 改成 `func(ctx, *Observation) error`，拆分的 `Before`/`After` 形就可以去掉；`observe` 补 `HTTPServerOp`；HTTP 适配器做成内核里一份共享的 `func(in *Inbound, prop, next http.Handler) http.Handler`，不按 net/http 族各写一份；接一个族并补一个示例。详见 `cloud/governance/dataplane/inbound/admission/README.md`。
- **触发条件**：入站治理设计明确，或需要给 HTTP/RPC 服务上限流/隔离/故障注入规则时。

### 可观测门禁 `scripts/check-observability.sh` 历史漂移(2026-12-17 登记)

门禁与代码漂开,`check-all.sh` 的 observability 项长期红。已修:声明族识别补上 `chain.{DB,Messaging,HTTP}Op()` 构造器与内联 `chain.Observe{}` 两种形态(DB 族曾报"未扫到任何成员——整族静默熄灭",email 同)、正向清单的"插桩迹象"补上 `chain.*Op(`/`observability.ServerObserve{`(http-server、milvus 曾被误报)、删除已闭合的 mongodb 登记缺口段。**未修(约 40 条,8 段,每条都要分辨"门禁过期"还是"代码真退化")**:发射点路径仍指 `observe/client.go`(现为 `emitter.go`);discovery 四后端的 `RegisterAttempt` Reason 规则扫错位置;config 七后端的 `observability.RefreshConf`/`config_<backend>` 规则(API 已不存在);连接状态指标扫 starter 而代码在 `cloud/messaging/connstate`;委托段 ants/http-client/transaction-* 的接线模式已换形(transaction-at-gorm 需确认可观测是否真的丢了);cloud 三处"身份类日志键无同名属性"。

### 结构性坑与端口

- ~~gs 内置 `SimpleHttpServer` 默认 `:9090` 与 starter-otel prometheus exporter 默认端口相撞~~ —— 已解决(2026-12-04;2026-12-17 起内置 server 整体移除,net/http server 改由 `starter-http/server` 按条目配置,无默认端口):保留 `SimpleHttpServer` 的 `:9090`,`spring.observability.metrics.port` 默认改为 `9464`(OTel Prometheus exporter 惯例),两者可共存。`metrics.port=0` 仍可把 `/metrics` 交给 starter-actuator 托管。
- 治理 `ExecutorFor` 首次调用若早于 GoLive(provider 注册)会落 noop(懒解析),测试要等就绪。`spring.resilience.driver` 现为静态 gs 属性(启动期经 `gs.TagArg` 按 bean 名注入 Driver),`app.Property` 与 conf 文件均可设置。
- ~~`starter-goframe` 及 contrib/goframe 系 4 个模块编译失败是上游 `otelmetric v2.10.2` × `contrib/instrumentation/runtime` 的版本冲突~~ —— 已解决(2026-12-08):`starter-goframe` 改成纯 server 库,不再依赖 otelmetric 与 prometheus exporter,冲突随之消失;goframe 四个 example 已回到 go.work `use`。(2026-12-17:contrib/goframe 系 4 个双进程示例已删除——能力全部由 `starter-goframe` 的 examples 覆盖,http 侧补了 `naming-etcd`。)

### 待补跑

- `starter-milvus` 的 docker 冒烟**未跑通**:`milvusdb/milvus:v2.4.2` 在当前网络不可得(Docker Hub 超时、daocloud 403、1ms.run not found、xuanyuan 429)。代码 / 构建 / 单测全绿,`check.sh` 已就绪——网络恢复后补跑。

---

## 四、待决的产品 / 适配项

以下几项不是缺陷,是**尚未拍板或环境受阻**的产品决定;原先只记在会话记忆里,迁到这里长期留档。

- **Seata AT 适配：两个挂起项**（2026-12-01，commit `f615ea691`）。① TC 冒烟被 docker 代理卡住,未跑通;② XID 跨进程/跨框架的接缝三方案未拍板,倾向 `propagate.Marker` 组合。AT 数据源打开即同步注册 TC,TC 不在线则 bean 构造失败。
- **对象存储只保留 `starter-s3`**（2026-12-01 调研结论,待用户拍板）。TOS/OSS/COS 均可走 S3 兼容协议,Azure Blob 单独适配不值得;建议不接其它厂商,新增走 S3 兼容 provider。
- **Redis 压测隔离目标未实现**（范围待拍板）：按命令词维护一张 spec 表,由 `traffic.Kind` 触发声明式改写,给测试 key 加前缀;写命令 TTL 只对 SET 家族原生生效,其余靠 sweeper 封顶 4h。
- **experimental 三组已排期毕业**：gRPC / OAuth2·JWT / 事务。已排期,不要催促或重复提名。


---

## 五、明确不做与已删除组件（防重提案）

本节记录**已经关闭的提案**。列在这里意味着:不为它加代码、不恢复已删组件、不再当成缺口感;若未来环境或需求真的变了,先更新本节再动工。

### 明确不做（产品/能力）
- 进程内事件总线：不做；Bean 顺序靠 `DependsOn`。
- 分布式 ID：不做；业务自选 snowflake/leaf。
- WebSocket 能力层：不设；用各框架自带能力。
- 参数校验能力层（`cloud/validation`/validator）：不做；归 http-gen 生成期。
- 延迟消息 / 事务消息统一抽象：不做；指向各 MQ starter 原生能力。
- 限流不按 metadata 选规则；metadata 只能是桶 key 维度。
- 入向 server `Config` 不加 `shutdown-timeout`；排空靠请求级超时 + 部署侧 grace period。
- 出站放火并发上限、探针全量探测：见 F-6 / F-8（已暂缓，别再当缺口）。
- gs-schema `-docs` 校验、Redis 脚本 EVALSHA 去重、gorm 未认领 backend 校验：暂缓。
- 服务治理不接 `gs_dync`/`RefreshProperties`，动态化只走 capability/source。

### 已删除组件（勿复活）
- `starter-go-redis` 及所有 go-redis 依赖：已删，只保留 redigo。
- Kafka sarama 版：已删，只保留 franz-go，并拆成 producer/consumer 两个 starter。
- `starter-memcached`：已删；复活需先有 Dapr 式 state-store 抽象。
- `cloud/websocket` 与 gorilla/coder starter：已删。
- 旧版出站 `PoolObserver` 与 connpool 事件缝（与现行的 `outbound.Runtime.PoolObserver` / `connpool.Observer` 指标缝无关）、`resilience` server 侧 Driver：已删，不复活。

### 家族边界（别再提议合并/恢复）
- RPC server：kitex/go-zero 单实例，dubbo 一 Instance 多 Server，goframe/grpc/thrift 多实例，trpc 进程级特例；没有 server 纯库，`ServiceRegister` 已删。
- discovery/lock/gorm/session 用能力表 `spring.<capability>.<name>.backend=...`；其余 `BindEach` 家族不跟进。
- lock 无 `instances`/`default` 层；gorm 的 `backend` 不进 Config。

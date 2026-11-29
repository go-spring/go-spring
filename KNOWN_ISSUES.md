# 未结案缺陷与待办

本文件是**维护者面向**的清单,只收**未解决的问题**:未定位的缺陷、仍开放/明确不修的框架项、以及受阻的待办。纯事实(机制说明、版本参数、既有设计决策)不入此文件——它们是规约或常识,归各自的模块文档。

落档日期:2026-10-06。**里面的判断都带日期,取用前先对着当前代码核一遍**——同期已发现多批记忆内容与代码脱节。

---

## 一、未结案的缺陷

### 1.1 `starter-http-client` 开 resilience 后对直连后端 100% 失败(未定位)

发现于 2026-08-12,给 http-client 接 fault(放火)时端到端验证撞见,**根因至今未定位**。

**现象**:开 resilience 后对直连后端 100% 请求失败、熔断器秒开;关 resilience(plain transport)则 0 错误。

**复现**:`starter-http-client/example-load`,conf 设 `spring.http-client.load.resilience.enabled=true`(任意 error-threshold / max-retries / timeout)+ 内嵌后端 `127.0.0.1:18080`(curl 直连正常返回 200)。

**当时的判断**:不是 fault 接线引入的(fault off 时路径等价)。怀疑是 resilience 的 RoundTripper 与 httpx 声明式 transport(`fixedHostTransport` → `otelhttp` → `DefaultTransport`)交互的问题——疑似把成功 200 误计为失败,或重试导致后端拒连,从而熔断秒开。影响的是 http-client 的 resilience 整体可用性,不止 fault。

**排查方向**:对比包与不包 httpx transport 时 breaker 的 success/failure 计数(RoundTripper 的返回值 + 5xx 判定)。

**⚠ 现状待重新确认(2026-10-06)**:当年的 `cloud/governance/dataplane/outbound/resilience/roundtripper.go` **已不存在**,机制演进为 `cloud/governance/dataplane/outbound/resilience/adapter_http.go` 的 `NewRoundTripper(base, exec, service, nil)`(现在 gateway 等在用)。**这条缺陷是否仍在,只能真跑 `example-load` 才能判定**——本轮整理时未跑。

---

## 二、未完成的框架项(2026-09-06 扩展审计遗留)

来自 2026-09-06「扩展特化」全仓审计的**仍 open 低优先项**。都**不阻断扩展**,属遗留打磨。**2026-10-06 复核:仍成立**,但部分文件路径已迁移(见各条注)。

- **F-5 `starter-scheduler` 缺 bean 缝**:`Server.Run` 里无条件 `scheduling.NewScheduler()`,私有无 `OnMissingBean`(同族 lock 用 `Lockers map[string]lock.Locker autowire:"?"` 真 bean 缝)。已判分布式/编排调度排除(转 `starter-xxljob`)。**触发条件 = 第二个进程内后端落地**才加 `Scheduler autowire:"?"`——勿为单一实现预开抽象。
  - *注(2026-10-06):路径已从 `starter/experimental/starter-scheduler` 变为 `starter/starter-scheduler`;`NewScheduler()` 仍无条件调用,条目仍成立。*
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

---

## 三、其它已知失败与受阻项

### 结构性坑与端口

- gs 内置 `SimpleHttpServer` **默认开启**且 addr 默认 `:9090`,与 starter-otel prometheus exporter 的 `spring.observability.metrics.port=9090` 必然撞端口(`bind: address already in use`)。不需要 HTTP 的 example 加 `spring.http.server.enabled=false`;两者都要就错开 `spring.http.server.addr` 或 `metrics.port`。`metrics.port=0` 把 `/metrics` 交给 starter-actuator 托管,未引 actuator 会打 WARN(2026-09-13)。
- 治理 `ExecutorFor` 首次调用若早于 GoLive(provider 注册)会落 noop(懒解析),测试要等就绪。`spring.resilience.driver` 现为静态 gs 属性(启动期经 `gs.TagArg` 按 bean 名注入 Driver),`app.Property` 与 conf 文件均可设置。
- `starter-goframe` 及 contrib/goframe 系 4 个模块编译失败是上游 `otelmetric v2.10.2` × `contrib/instrumentation/runtime` 的版本冲突(`Version` 由 func 变 const),**已知且明确不修**,全仓 `go build` 直接忽略;2026-08-14 起 12 个 goframe 模块已从 go.work `use` 移除,单独 build 用 `GOWORK=off`(2026-08-13)。

### 待补跑

- `starter-milvus` 的 docker 冒烟**未跑通**:`milvusdb/milvus:v2.4.2` 在当前网络不可得(Docker Hub 超时、daocloud 403、1ms.run not found、xuanyuan 429)。代码 / 构建 / 单测全绿,`check.sh` 已就绪——网络恢复后补跑。

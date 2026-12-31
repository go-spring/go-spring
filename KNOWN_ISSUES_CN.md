# 未结案缺陷与已知失败

[English](KNOWN_ISSUES.md) | [中文](KNOWN_ISSUES_CN.md)

本文件是**维护者面向**的清单,只收**未解决的问题**:未定位的缺陷、已知失败、以及受阻的待办。纯事实(机制说明、版本参数、既有设计决策)不入此文件——它们是规约或常识,归各自的模块文档。项目进度和待决的事项在 [STATUS_CN.md](STATUS_CN.md),已经关闭的提案在 [ARCHITECTURE_CN.md](ARCHITECTURE_CN.md) §4.1。

落档日期:2026-10-06。**里面的判断都带日期,取用前先对着当前代码核一遍**——同期已发现多批记忆内容与代码脱节。

---

## 一、未结案的缺陷

### 1.1 `starter-http/client` 开 resilience 后对直连后端 100% 失败(未定位)

发现于 2026-08-12,给 http-client 接 fault(放火)时端到端验证撞见,**根因至今未定位**。

**现象**:开 resilience 后对直连后端 100% 请求失败、熔断器秒开;关 resilience(plain transport)则 0 错误。

**复现**:`starter-http/client/examples/load/go.mod`,conf 设 `spring.http-client.load.resilience.enabled=true`(任意 error-threshold / max-retries / timeout)+ 内嵌后端 `127.0.0.1:18080`(curl 直连正常返回 200)。

**当时的判断**:不是 fault 接线引入的(fault off 时路径等价)。怀疑是 resilience 的 RoundTripper 与 http-client 声明式 transport(`fixedHostTransport` → `otelhttp` → `DefaultTransport`)交互的问题——疑似把成功 200 误计为失败,或重试导致后端拒连,从而熔断秒开。影响的是 http-client 的 resilience 整体可用性,不止 fault。

**排查方向**:对比包与不包 http-client transport 时 breaker 的 success/failure 计数(RoundTripper 的返回值 + 5xx 判定)。

**⚠ 现状待重新确认(2026-10-06)**:当年的 `cloud/governance/dataplane/outbound/resilience/roundtripper.go` **已不存在**,机制演进为 `cloud/governance/dataplane/outbound/resilience/adapter_http.go` 的 `NewRoundTripper(base, exec, service, prop, nil)`(现在 gateway 等在用)。**这条缺陷是否仍在,只能真跑 `example-load` 才能判定**——本轮整理时未跑。

### 1.2 失败路径双层记日志：深层先记一次、最外层再记一次（已知，暂时接受现状）（2026-12-25）

**现状**：启动/刷新失败路径上，starter 在较深层的位置先记一条 `log.Error` 再 `return err`，错误到达最外层边界后中央日志再记一次——`gs.startApp`（`spring/gs/app.go`）记启动错误，`obsconf.Refresh`（`cloud/observability/conf/conf.go`）记属性刷新错误。同一条错误因此可能打两遍。范围：Server bean 构造失败约 19 处（F-R05-2）和 config starter `Load` 失败分支约 29 处（F-R21-4）。
再往下一层也有同样的形状：消息族 `common` 包的 `Options` 构建 TLS 失败时打一条日志，`Dial` 拿到它返回的错误后再打一条（nats、kafka、rabbitmq、mqtt）。排查清单里的 R06-1 和 R19-10 于 2026-12-30 并入本条结案：单独修哪一处都容易，缺的是一条规则来说明该由哪一层打日志，规则定下来之前一处都不删。

**当前决定（2026-12-25）**：暂时接受现状。深层第一次记录不要求恰好是 error 产生位置；最外层再次记录时如果产生重复，视为正常现象，不按缺陷清理。原因是这里存在一个权衡：一方面希望错误日志只在最终失败处记一次，另一方面深层日志带有的来源位置与上下文字段（error 抽象当前只能承载文本，没有结构化的错误字段通道）以及「return error 不能假设外层一定会处理/记录」的担忧，暂时没有更轻的机制可以替代；在机制未定前不强行只留一层。

**触发条件**（将来重新讨论）：中央日志需要携带来源/上下文字段的场景变多，或重复日志对排障/告警造成实际噪声，或引入可随 error 传递的结构化上下文载体时，再统一收口（可把深层上下文并入 `errutil.Explain`，删深层 `log.Error`）。

---

## 二、已知失败与受阻项

### 存量失败（不是回归，2026-12-18 登记）

- `starter-grpc/client` 的 `TestPicker_RotatesAndEvictsFailingInstance`。
- gin 和 echo 的 observability 示例冒烟。
- `scripts/versions.sh check`：这个门禁已经年久失修，2026-12-30 定先搁置、以后再说。它到处报版本漂移（2026-12-30 实测 1495 处，2026-12-25 是 290 个 module 共 1151 处；例如 otel 1.45.0 高于基线 1.43.0），结果说明不了手上的改动有没有问题。验证时不跑它，它的输出也不报。`check-all.sh` 里还留着这一项，所以那一行会是红的，略过即可。
- 可观测门禁 `scripts/check-observability.sh` 不在 `check-all.sh` 里，见下面「可观测门禁」一节。
- `scripts/gofmt-all.sh --check` 报 9 个文件（2026-12-30 实跑）：`starter/starter-dubbo/examples/{discovery-etcd,discovery-nacos,discovery-polaris,observability-stack}/idl/proto` 下生成的 `greet.pb.go` 和 `greet.triple.go`，以及 `gs/gs-http-gen/lib/pathidl/parser_test.go`。生成文件要重新跑生成器来修，不手改。
- `scripts/check-driver-name.sh` 报五个 gorm 驱动（2026-12-30 实跑）：`starter-gorm-clickhouse`、`-mysql`、`-postgresql`、`-sqlite`、`-sqlserver` 的 `driver.go` 接收 `name`，但接口注释里没有 OPAQUE 契约。
- `scripts/check-build-all.sh` 报 `log/benchmarks/fields`，错误是 `go: no main packages to build`（2026-12-30 实跑）。这个模块只有 benchmark，脚本编译的是 main 包。

这些项不要跑，也不要当成新问题来报。要把其中哪一项说成新问题之前，先和基线提交比一下。

---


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
- dubbo 示例的端口被占用时仍报启动成功(2026-12-30 实跑:`starter-dubbo/examples/stream` 和 `basic` 同时起,都用 20000)。驱动打了 `server serve failed with err: listen tcp 127.0.0.1:20000: bind: address already in use`,应用照样打印 `application started successfully`,进程不退。冒烟失败是因为打到了另一个示例的服务上报 `unimplemented: HTTP status 404 Not Found`,而不是绑定错误。只实跑了这一对,其它 RPC starter 是否同样没有核实。未修。
- ~~`starter-goframe` 及 contrib/goframe 系 4 个模块编译失败是上游 `otelmetric v2.10.2` × `contrib/instrumentation/runtime` 的版本冲突~~ —— 已解决(2026-12-08):`starter-goframe` 改成纯 server 库,不再依赖 otelmetric 与 prometheus exporter,冲突随之消失;goframe 四个 example 已回到 go.work `use`。(2026-12-17:contrib/goframe 系 4 个双进程示例已删除——能力全部由 `starter-goframe` 的 examples 覆盖,http 侧补了 `naming-etcd`。)

### 待补跑

- `starter-milvus` 的 docker 冒烟**未跑通**:`milvusdb/milvus:v2.4.2` 在当前网络不可得(Docker Hub 超时、daocloud 403、1ms.run not found、xuanyuan 429)。代码 / 构建 / 单测全绿,`check.sh` 已就绪——网络恢复后补跑。

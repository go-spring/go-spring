# Go-Spring 架构与边界

[English](ARCHITECTURE.md) | [中文](ARCHITECTURE_CN.md)

这是一份**权威地图**，它说明每个顶层目录放什么、**不能**放什么，以及新代码是怎么被路由到正确位置的。它的职责是防止仓库跑偏。当你不确定某样东西*该放哪*、或者*该不该存在*的时候，以本文档为准。

它是地图，不是百科。各模块的内部设计规则在各自的 `DESIGN.md` 里，本文档只链接、不复述，因为每条规则应当只有一个家。可以看 [AGENTS_CN.md](AGENTS_CN.md) 「约定维护」里的「链接而非重复」。

## 1. 分层模型

仓库的**根目录没有 `go.mod`**，每个子项目都拥有自己的 module 和依赖图。模块被组织成若干层，**依赖只能单向流动，永不反向**：

```
   基础层            核心层          生态层            集成层            工具层
 ┌──────────┐   ┌──────────┐   ┌──────────┐   ┌──────────────┐   ┌─────────┐
 │ stdlib/  │──▶│          │──▶│  cloud/  │──▶│   starter/   │   │   gs/   │
 │ log/     │   │ spring/  │   │          │   │  starter-*   │   │  gs-*   │
 └──────────┘   └──────────┘   └──────────┘   └──────────────┘   └─────────┘
       │              │               │                │
       └──────────────┴───────────────┴────────────────┘
                            ▲
                被示例与模板消费(反向永不依赖)
        contrib/   layout/            (+ website/ docs/ scripts/ skills/)
```

下面是已经核实过的依赖事实，不可违反：

- `stdlib/` **零三方依赖**，只用标准库。它是一个通用工具库，可以看作是对 Go 标准库的补齐，里面是类型、编解码、集合这些东西。工具之外，它也承载**无生态依赖的纯语义件**，比如 `httpsvr` 和 `httpclt`。
  新增子包要满足的条件，以及工具包怎么按它包装的标准库包来命名，只写在 [stdlib/README_CN.md](stdlib/README_CN.md) 里，比如 `timeutil` 对应 `time`。
- `log/` 依赖 `stdlib/`，外加一个 ANTLR 解析器，用来解析它自己的配置语法。它是基础模块，不属于 `spring`。
- `spring/` 在仓内只依赖 `log/` 和 `stdlib/`，并且**只含纯核心**：一边是 `gs`，也就是 IoC 容器和生命周期；另一边是 `conf`，也就是分层配置引擎。此外只有一个很小的 `starter` 包，它让每个 starter 在自己的 `init()` 里用 `starter.Component` 一次声明完组件名、配置族和 `Config`。里面不含三方业务包，也不含能力家族。
- `cloud/`，也就是模块 `go-spring.org/cloud`，是**生态抽象库**：治理运行时 `cloud/governance`（控制面、数据面和组合根），以及 cache、discovery、lock、messaging、scheduling、actuator、
  security、traffic 等能力家族。能力抽象本身不要求容器，但拥有默认 bean 的包会在自己的 `starter.go`
  里用 `gs` 注册，比如 `cloud/cache`、`cloud/discovery`、`cloud/lock`、`cloud/scheduling`、`cloud/experimental/batch`。其中 `cloud/scheduling` 和 `cloud/experimental/batch` 还把各自唯一的 `Server` / runner 一并折入；可互换的后端（如 `starter-lock-*`、`starter-batch-redis`）仍把各自的 gs 接线留在 starter 里。
  因此它依赖 `stdlib`、`log` 和 `spring`，但是**不依赖任何 `starter`**。治理运行时内部的平面布局见
  [cloud/governance/README_CN.md](cloud/governance/README_CN.md)。
- `starter-*` 与 `gs-*` 位于上层，所以可以引入三方包。
- 下层模块不得 import 上层。`starter` import 另一个 `starter`，或者 `spring`、`cloud` 去 import
  `starter`，都是分层违规。全仓的口径是这样：抽象进 cloud，三方 SDK 与 gs 接线进 starter，纯语义进 stdlib。

**内部依赖靠 `go.work` 解析，不要在 `go.mod` 里 `require` 仓内模块**——`go mod tidy` 会去代理拉取然后 404。内部模块也不进 `versions.yaml`，那是三方依赖的版本基线。完整的模块清单可以看 [go.work](go.work) 的 `use` 列表。

## 2. 目录职责矩阵

| 目录 | 层 | 用途（一句话） | 属于这里 | **不**属于这里 | 深入阅读 |
|---|---|---|---|---|---|
| `stdlib/` | 基础 | 零依赖的通用工具（对 Go 标准库的补齐） | 纯 Go 工具——类型、编解码、集合、哈希、文本…… | 任何三方 import；能力抽象 / driver 注册表（它们在 `cloud/`）；容器/DI 逻辑 | [stdlib/README_CN.md](stdlib/README_CN.md) |
| `log/` | 基础 | 结构化日志模型、配置语法、适配器 | 日志模型、appender、字段编码、日志配置解析器 | 业务日志；对 `spring` 的硬依赖 | [log/README_CN.md](log/README_CN.md) |
| `spring/` | 核心 | IoC 容器、依赖注入、应用生命周期、分层配置引擎——纯核心（`gs` + `conf`） | Bean 模型、注入、启停状态机、配置绑定/刷新 | 三方业务包；能力抽象（在 `cloud/`）；接真实后端的集成代码 | [spring/README_CN.md](spring/README_CN.md) |
| `cloud/` | 生态 | 能力抽象：治理、discovery、cache、lock、messaging、scheduling…… | 可脱离容器使用的生态接口 + driver 缝；拥有默认 bean 的包自带的 `starter.go` 默认装配 | 任何 `starter` import；三方 SDK | [cloud/](cloud/) 各家族文档 |
| `starter/` | 集成 | 每个三方服务/框架一个 module，接入 IoC 容器 | 遵循五形态的 `starter-*` 模块；家族设计指南 | 业务逻辑；部署脚手架；跨 starter 的共享 helper 包 | [starter/DESIGN_CN.md](starter/DESIGN_CN.md) |
| `gs/` | 工具 | 开发工具：脚手架（`gs`）、治理规则文档工作台（`gs-console`）、schema 校验（`gs-schema`）、代码生成（`gs-http-gen`）、mock（`gs-mock`） | 作用*于*项目的 CLI/codegen/工具；实验区 `gs/experimental/` | 运行时框架代码；任何被运行中应用 import 的东西 | [gs/README.md](gs/README.md) |
| `contrib/` | 示例 | starter 示例表达不了的可运行示例 | 跨 starter 契约测试与两进程 e2e（`conformance/`） | starter 示例能表达的东西（归 `starter/<family>/examples/`）；可复用模块（那些应成为 `starter-*`）；部署脚手架 | [contrib/DIRECTORY_CONVENTIONS.md](contrib/DIRECTORY_CONVENTIONS.md) §0 |
| `layout/` | 模板 | `gs init` 生成的项目骨架 | 模板文件、agent 规则、各协议 IDL 布局 | 框架实现；任何不该被复制进用户项目的东西 | [layout/DESIGN.zh.md](layout/DESIGN.zh.md) |
| `website/` | 站点 | 文档站点**源码**（Node.js） | Markdown 内容、站点配置、资源 | 构建产物（那是 `docs/`） | — |
| `docs/` | 站点 | **已发布**的站点产物（GitHub Pages；含 `CNAME`） | 生成的 HTML/资源 | 手写源码（去 `website/` 改） | — |
| `scripts/` | 运维 | 仓库维护脚本 | 模块检查、发布、历史审计 | 应用运行时代码；单项目构建脚本 | — |
| `skills/` | agent | 随仓库分发的 agent 技能（如 `gs`） | 技能定义 | 运行时框架代码 | — |

## 3. 新代码该放哪？（判定指引）

自上而下读，第一个命中的就是答案。

1. **它是可运行示例或参考应用、不打算被 import 吗？**
   - 演示某个 starter 怎么用 → `starter/<family>/examples/<feature>/`。
   - starter 示例表达不了的（两进程 e2e、跨 starter 契约测试）→ `contrib/`。
2. **它是否集成某个特定三方服务/框架**，比如 Redis、GORM、Kafka、某个 Web/RPC 框架、配置中心？
   如果是，那么放 `starter/` 下的 `starter-*` 模块。形态从
   [starter/DESIGN_CN.md §2](starter/DESIGN_CN.md) 里选定，因为形态决定了生命周期、端口和配置前缀的行为。
3. **它是开发期工具吗**，比如脚手架、codegen、mock、GUI，也就是作用*于*项目、而不是运行在项目内的东西？
   如果是，那么放 `gs/gs-*`。
4. **它是容器、DI、生命周期或配置这一类的逻辑吗？** 如果是，那么放 `spring/`，也就是 `gs` 或 `conf` 的子包。
   **它是能力抽象吗**，也就是接口加 driver 缝，比如 cache、治理、discovery，并且没有三方业务依赖？
   如果是，那么放 `cloud/`。若它需要三方 import，那么抽象留在 `cloud`，具体后端与 gs 接线放进 `starter`。
5. **它是可复用的通用工具吗**，比如类型、编解码、集合，并且**零三方依赖**、不涉及框架或能力的关注点？
   如果是，那么放 `stdlib/`。如果它是日志，那么放 `log/`。
6. **它是文档吗？** 如果是，那么在 `website/` 里写，永远不要手改 `docs/`。

有两个陷阱会反复出现：

- 有人说「我就加个两个 starter 共用的小 helper」。先查有没有现成的自然归宿——`cloud/security`（TLS 配置）、
  `cloud/actuator/health.Indicator`（健康指示器）、`stdlib/errutil.RequireField`/`RequireAny`（fail-fast 校验）——有就直接 import。
  没有就各 starter 内联。一个共享包只有在它的性质指向一个真实的家时才成立，而不是因为两个 starter 碰巧共用了一段代码；
  理由见 [starter/DESIGN_CN.md §3](starter/DESIGN_CN.md) 的「现阶段容忍重复优先于过早抽象」。
- 有人说「这个抽象需要 Redis 客户端，我放 stdlib 吧」。这是不行的，而且两处都错。它不是纯工具，它是能力
  抽象，家在 `cloud/` 而不是 `stdlib/`。并且它一旦需要三方 import，就不能待在任何一个基础层。
  正确的做法是，**抽象和 driver 缝放 `cloud/`，具体后端与 gs 接线放 `starter`**，
  可以参考 `cloud/cache`、`cloud/lock`、`cloud/discovery`。

## 4. 范围红线（非目标）

这些是刻意划定的边界。越过它们是跑偏，不是进步。

- **`stdlib/` 保持零依赖。** 基础层的价值就在于任何模块都能用它，而不用继承一张依赖图，所以哪怕只加一个三方 import，都会毁掉这个价值。
- **`spring/` 不是 Web 框架。** 内置 HTTP Server 刻意**不**提供框架级 context 对象、参数绑定与返回值自动序列化、路由分组或优先级、模板渲染。这些能力属于 Web 框架 `starter`，比如 gin、echo、hertz。可以看 [OUTLINE.md](OUTLINE.md) 五里的「内置 HTTP Server」。
- **`starter-*` 只做集成。** 一个 starter 把*一个*三方服务或框架接入容器和生命周期，里面不含业务逻辑、部署脚手架，也不含跨 starter 的抽象。
- **`contrib/` 是示例，不是产品。** 它们只为冒烟测试和集成演示而存在。不要加部署脚手架，比如 `build.sh`、`bootstrap.sh` 或者额外的 `script/` 目录；除了源码，只保留 [contrib/DIRECTORY_CONVENTIONS.md](contrib/DIRECTORY_CONVENTIONS.md) 列出的那几个标准脚本。
- **优先用框架原生的机制，只在没有原生机制的时候才统一。** 不要在各框架已经自带的能力上再套一层 Go-Spring 抽象，RPC provider 注册就是一个例子。理由，以及当前「有原生 vs 候选」的划分，见 [starter/DESIGN_CN.md §3](starter/DESIGN_CN.md)。

### 4.1 已关闭的提案（别再提议）

本节记录**已经关闭的提案**。列在这里意味着：不为它加代码、不恢复已删组件、不再当成缺口感；若未来环境或需求真的变了，先更新本节再动工。

#### 明确不做（产品/能力）
- 进程内事件总线：不做；Bean 顺序靠 `DependsOn`。
- 分布式 ID：不做；业务自选 snowflake/leaf。
- WebSocket 不设 go-spring 能力层（2026-12-08）。原因有两个。一是中立的 `Conn` 是漏的，没有 ping/pong、close code 和读上限。二是它上面也没有长出任何东西，没有治理，也没有 server。应用要用的时候，从配置建一个 upgrader，用几行 `gs.Provide` 就可以了，直接用库本身。框架自带的传输，也就是 `starter-goframe/ws` 和 `starter-kratos/ws`，保留。
- 参数校验能力层（`cloud/validation`/validator）：不做；归 http-gen 生成期。
- 延迟消息 / 事务消息统一抽象：不做；指向各 MQ starter 原生能力。
- 限流不按 metadata 选规则；metadata 只能是桶 key 维度。
- 入向 server `Config` 不加 `shutdown-timeout`；排空靠请求级超时 + 部署侧 grace period。
- 出站放火并发上限、探针全量探测：见 `STATUS_CN.md` 的 F-6 / F-8（已暂缓，别再当缺口）。
- gs-schema `-docs` 校验、Redis 脚本 EVALSHA 去重、gorm 未认领 backend 校验：暂缓。
- 服务治理不接 `gs_dync`/`RefreshProperties`，动态化只走 capability/source。
- `@Cacheable` 注解缓存加多级缓存 L1/L2，以及 region/zone 多级亲和（2026-08-27）。
- 按生态理由不做的还有：分库分表、Cloud Bus 通用化、batch skip/flow、集群流控与热点参数、actuator 的 `/shutdown` 和 `/mappings`、灰度发布平台、持久化调度与 misfire、http 拉取配置源。筛选的标准是，生态过时的不做，重复其他生态的不做，只做与 Go 生态相关的。
- cloud 审计判定**「不动」**的项：`health.Indicator` 的四个字段 `Name`、`Probe`、`Groups`、`Optional`；podinfo 的目录归属；`traffic.Propagator` 可定制的 key；resilience 双 registry 不做类型合并；contract 的 HTTP 纯形状（2026-08-26）。

#### 已删除组件（勿复活）
- `starter-go-redis` 及所有 go-redis 依赖：已删，只保留 redigo。
- Kafka sarama 版：已删，只保留 franz-go，并拆成 producer/consumer 两个 starter。
- `starter-memcached`：已删；复活需先有 Dapr 式 state-store 抽象。
- `cloud/websocket` 与 gorilla/coder starter：已删。
- 旧版出站 `PoolObserver` 与 connpool 事件缝（与现行的 `outbound.Runtime.PoolObserver` / `connpool.Observer` 指标缝无关）：已删，不复活。
- `resilience` server 侧 Driver：已删，不复活。
- `actuator/endpoint` 的 `serving` 全局信号，也就是 `MarkServing()` 和 `IsServing()`，已经整体删除（2026-10-03）。没有人收集的 `*endpoint.Endpoint` bean 就是不被装配、保持静默，不要再以「启动检测」的名义加回来。
- dubbo 原有的出站 timeout、retries 桥接、`fault` 过滤器和 consumer 封装，已经在 2026-12-08 随 client 侧一起删除了，不要恢复。

#### 保留不动（已拍板，别再提议删，2026-09-08）
- `starter-gateway` 的 `RegisterFilter(name, FilterFactory)`，以及 `starter-otel` 的 `RegisterSpanExporter`、`RegisterMeterExporter`、`RegisterPropagator`。
- `cache.Codec`，它是有意的用户扩展点；各 client starter 的 Driver 接口，它们是多实现的约定。

#### 家族边界（别再提议合并/恢复）
- RPC server：kitex/go-zero 单实例，dubbo 一 Instance 多 Server，goframe/grpc/thrift 多实例，trpc 进程级特例；没有 server 纯库，`ServiceRegister` 已删。
- discovery/lock/gorm/session 用能力表 `spring.<capability>.<name>.backend=...`；其余 `BindEach` 家族不跟进。
- lock 无 `instances`/`default` 层；gorm 的 `backend` 不进 Config。

## 5. 扩展点是框架的契约

Go-Spring 的存在意义是服务所有团队的全场景，它没办法交付一套固定功能，然后指望这套功能正好合用。所以在框架的各层，也就是 `stdlib/`、`spring/`、`cloud/` 和 `starter/`，**扩展点不是可选项**：

- **每个能力都留一处缝。** 能力抽象定义接口和 driver 注册表，具体的行为插在它们后面。框架没有预料到的场景也必须有一条路进来，否则架构就会以「缺失」的方式失效，而不是以一个看得见的 bug 失效。
- **内置功能走它对外暴露的同一处缝。** Go-Spring 自己的内置实现必须经由提供给用户的那些扩展点，绝不走特权私有路径。`cloud/cache` 的 Memory 后端、`cloud/governance/dataplane/outbound/resilience` 的内置策略以及 starter 各形态，都在消费自己的注册表和接口。如果某个内置功能没办法经由公开的缝表达出来，那么是缝错了，不是内置错了。
- **能力包为自己那处缝自带 fake。** 接口的作者有义务给消费者一个包内替身，比如 `cache.Memory`、`lock.MemoryLocker`、`discovery.NewStaticDiscovery`、`messaging.Recorder`。如果不给，那么每个消费者都要在自己的测试文件里搓一个。`testing/fstest` 和 client-go 的 `fake` 背后也是同一条规则。替身只有满足三个条件才成立。第一，它实现的是应用代码依赖的**公开**缝，而不是 `connpool.Pool` 这类内部工具，也不是 `redis.Terminal` 这类 starter 作者的缝。第二，它只声明自己能兑现的语义：recorder 只记录、不投递，map 也不是 Redis 服务器，所以 TTL、原子性、重投递、连接退化这类真实后端的语义不进 fake，归 example 冒烟去验。第三，框架自己的测试在消费它，这样 fake 才是被验证过的代码，而不是死重量。
- **扩展是一层封装，不是表里一行。** 尽量用洋葱模型，包住你要扩展的东西，比如 `Manager.WrapClientExecutor(inner)`、`Observe(inner Driver, ...)`，或者一条中间件链。不要往全局 map 里注册一个名字，也不要让所有调用点都去写同一个包级状态对象。层是靠**嵌套**来组合的，retry → 熔断 → 隔离 → 观测，每一层只认识它包住的那个接口，状态跟着被包对象走（§6.12）。注册表仍然有它的位置，它是**选择**机制，由配置值挑一个实现。但它交出来的必须是一层携带行为与状态的封装，而不是一个让行为往里写的全局物。这条规则在客户端侧的落地，就是掏空的客户端链条：库交付的是无 hook 的具体类型时，客户端嵌入一个 `Inner*` 接口，身份层套治理层，治理层再套原生适配层，而不是把原始实例私藏起来。可以看 [starter/DESIGN_CN.md §2.2](starter/DESIGN_CN.md)。
- **一层只能看见穿过它所包之缝的东西，所以要包住所有路径都经过的最低那层。** 如果某条路径绕过了接口，比如库内部的自动重试，或者一次不再进入 `Register` 的自愈重注册，那么在接口外面包的这一层会静默漏掉它，而「静默漏掉覆盖」比没有这一层更糟。遇到这种情况，要么包住两条路径共同的漏斗，要么把这次绕过当作「缝的位置不对」的证据。判据和上面那句「若某个内置功能无法经由公开缝表达，那是缝错了，不是内置错了」是同一个。
- **这是框架层的职责，不是普适要求。** 下游的业务代码，也就是 `layout/` stamp 出来的应用以及 `contrib/`，反而遵循 YAGNI：只有当真实的第二个场景越过了判断线，才留缝。可以看 [CODING_GUIDELINES_CN.md §1.1](CODING_GUIDELINES_CN.md)。框架的判断线几乎天生就被跨过了，业务应用的判断线则很少被跨过。
- **聚合 starter 是让这条保持诚实的消费者。** 公司基线 starter，也就是 `starter-luohua`（DESIGN §2.5），通过*同样的这些缝*去组合其它 starter，把整支舰队再基线到一家组织的约定。它是每条缝的第一个外部消费者，所以「只有内置能用、外部接不进」的缝，在聚合 starter 需要它的那一刻就会被发现。

具体的扩展点形态，也就是 driver 注册表、seam 接口、Provider/Contributor 和函数式钩子，以及「抽象放 `cloud`、后端放 `starter`」这条规则，已经在上文 §2–§3 和 [starter/DESIGN_CN.md §2](starter/DESIGN_CN.md) 里登记过了。

## 6. 设计原则

下面这些规则决定的是*框架被允许做什么*，它们独立于任何单个模块。各模块的机制细节在各自的文档里，本节只收拢横切的拍板与判据。

### 6.1 容器只做装配

IoC 容器只做装配，不做裁决。评估一个扩展点的时候可以问一句，它解决的是**使用者**的真问题，还是前面某个设计决定制造出来的问题？拿三级缓存解循环依赖来说，它解决的是按类型注入自己造出来的问题，所以不正当。家族收集点解决的是真问题，所以正当。

- **不支持 `@Primary` 和优先级标记。** 多候选的情况用「注入按名优先」加条件来表达，条件就是 `OnMissingBean`、`OnSingleBean`、`OnProperty` 这些。它们决定的是「bean 存不存在」，而不是「已有的几个里面谁赢」。不要再提议容器级的 `@Primary`，也不要提议「按类型注入多个 bean 的时候自动选一个」，答案就是注入的时候点名，或者加条件。
- **条件在绑定之前求值，比较的是文本。** 模块和 bean 还在解析阶段时条件就已经求值了，所以 `Condition` 能问某个属性或某个 bean 存不存在，也能读某个属性的文本，但读不到绑定好的 `Config` 结构体。需要看结构体的检查写进字段的 `expr` 或 `Validate()`，它们在结构体绑定的时候运行。`HavingValue` 拿属性的文本和给定的字符串做精确比较，只有以 `expr:` 开头的值才会当表达式求值，所以 `HavingValue("true")` 匹配不上 `True`。
- **构造函数没填的形参按类型注入。** 注册构造函数时给的实参少于形参，容器就按类型把剩下的形参填上，效果和 `TagArg("")` 一样。hertz 的 server starter 靠的就是这一点：`newServer` 注册时给四个实参，第五个形参 `*inbound.Runtime` 由容器注入。
- **同一立场直接否决了下面这些：运行时扫描、编译期 DI、隐式接口索引。** 它们都是「容器只做装配、不做裁决」的反例。
- **不使用 `autoconfig.exclude`。** starter 一律按配置键条件注册，默认不启用，不配置就等于不装配。没有 exclude、黑名单或者禁用清单这样的机制。新 starter 的注册必须挂上配置键条件，禁止在 `init()` 里无条件 `Provide`。`starter.Component` 只声明元数据，不注册 bean，不算在这里。要默认启用的组件，需要用户明确认可，并且带一个显式的 `enabled` 开关，pprof 就是先例。starter 唯一可以无条件注册的东西，是由配置键选用的默认实现，也就是下一条的 Driver 规则，因为在条目的键选中它之前，它不产生任何东西。
- **默认 bean 要么挂条件，要么由配置键选用。** 配置里没有键来选用某个实现的时候，比如观测器和存储，默认 bean 就挂 `OnMissingBean` 让步，再加上 `OnProperty` 门控。已经有键指名该实现的时候，模块就无条件注册自己的默认实现，用哪个由键决定，这就是 Driver 规则。Driver 规则从 2026-12-10 起在出向 client 上生效：每个 client starter 都注册内置的 `DefaultDriver`；`${driver}` 键留空，表示容器中唯一的那个 Driver bean；应用自己注册了 Driver 之后再留空，就是歧义，这时候报错并列出候选。入向 server 根本不注册默认实现：每个条目由与自己同名的 `Server` bean 构建，没有这个 bean 就构造失败（`starter/DESIGN.md` §2.1）。没有任何东西会被隐式顶替，用哪个由应用写明。
- **选择键只看属性解析，族级缺省是一个属性。** 条目的选择键，比如 `${driver}`，是「条目属性加编译期默认值」的纯函数，不看容器里碰巧有什么：只有一个候选就是缺省，出现第二个候选就报错。只有当省略本身很可能就是配错了的时候，也就是没有内置实现可以当缺省的时候，才把键设成必填，这时候零个候选也要报错。不要把这条改成「每个条目都必须填键」，因为从模板里粘过来的值不算一个决定，真正逼人当场重新决定的恰恰是冲突报错。如果所有条目都要填同一个值，那么就加一个族级的选择键，也就是 `spring.<family>.default-driver`，既不要把键改成必填，也不要让某个 bean 在不在来改变缺省，也就是 `OnMissingBean` 那种做法。这个键只留给选择键，永远不要拿它当共享值的筐。机制见 `starter/DESIGN_CN.md` §2.2（2026-12-16）。
- **依赖注入是生态层的决议，不是组件的决议（2026-12-31）。** 单个组件或库，不管是 `cloud` 的能力包、`stdlib` 的辅助工具还是任何可复用的东西，设计时不考虑依赖注入：协作者通过显式的构造参数、字段或 setter 传入，脱离容器也能构造、运行和测试。由哪个 bean 提供协作者、哪个默认 bean 让步、组件参与哪段生命周期契约，是生态层的决议，放在 starter 和自带默认 bean 的包的 `starter.go` 里。两层可以同处一个包，但组件文件不写 bean 注册，也不假设协作者来自注入。由此得出：既能独立使用又能进容器的组件，在独立构造器或兜底分支里给 go-spring 的默认实现，并暴露字段或 setter 让容器传入进程 bean；依赖会不会为空由生产装配决定，装配一定会给的值，组件不加判空（判定顺序见 `CODING_GUIDELINES_CN.md` 第 4 节）。这样定的原因：假设了 DI 的库只能在容器里用，而自建默认实现、不走进程 bean 的组件会悄悄偏离应用自己的约定。

### 6.2 洋葱模型的应用

§5 已经把洋葱写成了框架的扩展性契约。落地它的家族有 `cloud/lock.ObservedLocker`，有治理运行时入站和出站两侧的 `observe.WrapClientExecutor`，还有 `starter-http/client` 里 `TransportConfig` 的 `WrapExec` / `WrapTransport`。

- 没有人收集的 `*endpoint.Endpoint` bean 就是不被装配、保持静默。为它加全局的 serving 信号这件事已经关闭，登记在 §4.1。

### 6.3 方法级横切

方法级横切，也就是事务、安全这类「包住业务方法」的 concern，不建共享的拦截器协议包。各家族自带一个最小的装饰器形状，组合靠普通函数嵌套，也就是中间件模式。`cloud/experimental/aspect` 就是为这条删除的。

- **治理运行时的目录按平面分。** `cloud/governance/` 下，`controlplane/` 放控制面，`dataplane/` 放出站、入站两棵方向树，`capability/` 放两个平面都消费、都不拥有的中立机制；归属判据见 §6.12。依赖只能向下：控制面可以 import 数据面与能力层，数据面可以 import 能力层，反向绝不行——数据面 import 控制面根包是该分层唯一可能造环的方式。平面之外的消费者需要的包（`discovery`、`traffic`、`observability/attrs`、`observability/conf`）上浮到 `cloud/` 顶层。两处耦合刻意保留：控制面文档嵌入它负责的数据面策略类型；`registration.Instance` 与 `discovery.Endpoint` 两套词汇由后端 starter 同步。细节见 [cloud/governance/README_CN.md](cloud/governance/README_CN.md)。
- **client 与 server 是两个独立职权，不再共用形状。** 出站走 `chain.Executor`，它是单一环绕函数、N 次重试、`Operation` 声明加 `Recorder` 写回。入站走 `cloud/governance/dataplane/inbound/admission`，它是一个绑定 server 实例的 `Guard`，一次判断（`Admit`）加一次完成（`Done`），没有重试，也不碰 `chain` 类型；adapter 用 `admission.Manager.GuardFor` 为每个 server 实例取一个 Guard。`outbound.Runtime` 与 `inbound.Runtime` 各持一个方向的数据面对象，刻意不合并。`starter-luohua` 只贡献出站行为；`starter-governance-sentinel` 贡献的是限流算法 `ratelimit.Provider`，不分方向。在别处新增合并入站与出站的 manager 视为回归。
- **服务 label 是治理约定，不是各 starter 的私有 helper。** 两个方向和所有协议适配器都必须用 `cloud/governance/capability/label.ServiceLabel` 拼接。starter 不得自己实现拼接逻辑，因为 client 规则与入站 admission 匹配的是同一个字符串。
- 别再提议任何「统一拦截器链 / AOP 协议」包，包括未来出现的方法级治理、幂等、方法级锁这类场景。出现了就让那个家族自带装饰器。
- 新写方法级横切的时候，照抄 `GlobalTransactional` 的形状与文档措辞。它的 doc 里明确写着 "deliberately no shared interceptor-chain protocol"。

### 6.4 生态主线：开箱即用 + 可特化

go-spring 是一个完整的、开箱即用的生态，不接任何公司扩展也能独立自用。同时它被设计成可以通过扩展，整体特化成某一家公司自己的生态，不 fork，也不写死成某一家的默认。所有内容都围绕这一原则来设计与实现（2026-09-06）。

- 每层恒成立的不变式，递归贯穿框架、公司伞包、app 这三层：谁都有默认，谁的默认都从公开缝进来，谁的默认都能被更上层显式覆盖。覆盖机制只有 §6.1 的两种：配置键选用，或 `OnMissingBean` 让步加 `OnProperty` 门控。契约在中性层，默认在可替换层。
- 一句话，层可以多，但是每一层只做同一件事，就是给默认、留缝。
- 每实现一个默认、每落一个缝，都要标注「标准组件是哪个，公司自定义位留哪」。标注是三态之一：框架自有、公司必填、配置声明。
- 关于共存过渡，凡是跨进程边界的能力，如果公司有旧约定，那么必须能做到「入站认旧，出站写旧」，业务只读中性的进程内契约，零改动。
- 抽象的判据是三缺一不抽象：看这项能力是不是 (a) 公司有旧约定，并且 (b) 会新旧共存，并且 (c) 有真实的中性契约。三条缺一条，就是预构的抽象。本仓否掉 `aspect` 和共享 interceptor，就是因为这个。
- gold standard 的形状是，一个中性契约，也就是业务读什么，加上一个可以整体替换的实现。替换可以通过注册、`OnMissingBean` 或者 config 选来实现。边界上只做旧与新的翻译。
- 每个默认、每个扩展都必须带着实际的、可观察的、可验证的行为。纯别名或者空壳等于惰性，惰性会让问题发现不了。

### 6.5 封装成熟组件

尽量封装成熟的组件，不要自己搞。只有某个领域里存在多个可互换的组件时，才维护一层抽象（2026-09-01）。

- 抽象层的立项条件是至少有两个可互换的实现，或者有一条明确的多后端路线图。只有单后端的时候，直接封装那个组件就好。
- 要说「go-spring 自研 X」，需要先论证该领域没有可用的成熟件，因为成熟组件久经验证的那些边界，比如方言、并发、锁，自研的话都要重新付一遍学费。
- 云原生上的取舍是这样：gRPC 和 thrift 的协议建设不追求完善，倾向于依赖成熟框架，比如 dubbo-go、kitex，它们自带完整的 RPC 生态（2026-08-11）。注册中心后端则有五个 `starter-discovery-*`（consul、etcd、k8s、nacos、zookeeper）；出向寻址 addr 与 service-name 同配时 name 优先，不再新增 static discovery 后端。规则在 `cloud/discovery` 与 starter/DESIGN.md §3。
- **框架自带治理生态的组件，不接 go-spring 治理**（2026-09-12）。判据是，该组件是不是自带一套治理或观测生态。如果自带，那么接进来会重复或者打架。可以看对应的 starter 有没有暴露框架自己的 observer、registry、middleware、filter 配置块。
  - **从 2026-12-19 起所有 web / RPC 框架的 server 都走 `Server` bean 接缝**，gin、echo、hertz、dubbo、kitex、go-zero、trpc、goframe、kratos、grpc、thrift 都包括在内。每个 `spring.<框架>.<name>` 条目（多协议框架是 `spring.<框架>-<协议>.<name>`）由一个与自己同名的 `Server` bean 构建：starter 导出 `Server` 接口（`Build(ctx, name, config, runtime) (*Instance, error)`），应用提供该 bean 并拥有完整装配；没有选择键，也没有注册的默认实现，缺 bean 就构造失败。starter 只负责把这个 `Instance` 包成生命周期看的 `gs.Server`。任何 starter 都不长中间件，不长 tracing、metrics、access-log 的桥接，不长日志桥、health 路由、治理、注册中心接线，也不长 `enabled` 开关。`Driver` 接口专门留给出向的 client。只有 `http-server` 仍然带着中间件套件。细节见 [starter/DESIGN_CN.md §2.1](starter/DESIGN_CN.md)。
  - 别再提议往这些库里加治理、注册 seam 或者中间件。dubbo 原有桥接的删除登记在 §4.1。

### 6.6 稳定性五件套

稳定性五件套是生态体系里每个组件都必须具备的稳定性基线。五件是 ①可观测、②服务发现、③负载均衡、④放火、⑤服务治理（2026-10-01）。

- 它的形状是两元加三服务。①和④都不改变正常路径的行为，①是眼睛，④是手，而且没有①的话④就无法验证。②、③、⑤是每一跳的寻址与保护。
- 评审一个组件的时候只问三句：能被看见吗？能被放火吗？能被治理吗？①要求组件暴露观测点，④要求暴露注入点，合起来就是必须可被验证。②、③、⑤要求必须可被治理。
- 命名上有一个提醒。「服务治理」这个词被用在两层，一层是整个 bundle 的俗称，另一层是第⑤块。所以写文档的时候，把第⑤块叫「容错」，代码里它就是 `resilience`，这样免得歧义。
- ③和⑤的分界看「输出」，不看「输入」。两者都吃运行时的反馈，但是③的输出是一个目标地址，也就是去哪；⑤的输出是这次调用做不做、怎么做。接线不等于概念分类，`Governance` 参数里装着③④⑤，这是容器交付的权威接线事实，不代表它们在概念上是同一块。
- 安全不在五件套里，前提是「内部可信」。判据是它有没有 per-hop 的决策。如果是跨租户、跨 BU、对外暴露，或者合规要求每一跳都带身份，那么要么回到「配置」，要么升级成第六块。
- 配置也不在五件套里，因为输送机制不是能力。但是五块的阈值、策略和兜底全部由配置驱动，来源是治理中心的策略源，并且支持热更。写文档的时候必须把这一句带上。
- 一句话，五件套是能力，全部由治理中心的配置驱动。

### 6.7 依赖方向与抽象裁剪

- **用户代码应当避免使用 starter 里的类型。** 如果 gs 封装的三方包在 cloud 层有对应的抽象，那么用户一律用 cloud 类型，比如触发器、选项、工作函数这些。只有三方包没有 cloud 对应物的时候，才允许碰 starter 类型（2026-09-23）。
- starter 的本职是提供 Server 和 bean 的接线、按名桥接 bean，以及生命周期管理。
- 审查 starter 的用户面 API 时，逐一问一句「这个类型 cloud 里有没有」。有的话，参数就直接用 cloud 类型，starter 不改名重导出。
- API 不应该让用户多记一个中间类型，所以参数直接收依赖包的本类型，比如 `scheduling.WithLock(l lock.Locker, key string, ttl time.Duration)`。不要为了「保持本包零依赖」去造适配器或者最小接口，让用户绕行。
- **不新增零消费方的公共抽象**：单实现接口、逐字节同形的 pass-through 适配层、没有消费者的输入，都不新加。但**已有的单实现接口和跨家族重复是有意冗余**，留给第二个实现，简化时不动（2026-12-21）。「无消费者」要数到 bean 唯一性这一层，不只是数业务读取：多实例 starter 注册 `health.Indicator` 时用的 `.Name(...)`，有容器去重这个真实的消费者（2026-09-23）。

### 6.8 全局注册表与 bean 逃逸

- 判据（2026-09-13，取代旧的「包 init 里注册 type-level 构造器就是合法」）：同一份契约如果在容器里另有先例，比如 `map[string]discovery.Discovery`、named Driver bean、同一个 wiring bean 内的 `source.Source` 注入，那么全局注册表就是遗留，不是法定形态。
- 真正的反模式，是容器创建的实例逃逸进了包级全局，也就是 bean 构造函数自己注册、再用全局的 `Get` 做服务定位。据此删除了 `cloud/messaging` 的 `RegisterDriver` 和 `GetDriver`，以及 `cloud/security` 的 `RegisterValidator` 和 `GetValidator`，改走 bean。`starter-casbin` 的 `RegisterAdapter` 和 `Watcher` 改成用 config 里的 `adapter`、`watcher` 指定 bean 名（2026-09-08）。
- 有三处全局注册表是审过之后决定保留的，登记在 §4.1 的「保留不动」里。
- 删公开 API 之前先看 [STATUS_CN.md](STATUS_CN.md)。整个体系还没有发布，所以现在删掉的公开 API 不需要配版本。
- 配置源这一族，也就是在 init 里调 `conf.RegisterProvider` 的那些，不是待治理的逃逸，而是结构性的 seam。原因是 `spring.config.import` 要在容器建立之前解析，而容器又是由这份配置构建的，是个鸡生蛋的问题，所以跨阶段的缝合点只能是进程级的。别再提议 per-container 化。包级可变的 `xxxController` 变量**已经全部删除**，改成了 init 闭包内的 `(&xxxCtrl{}).Load`，由方法值闭包来持有状态。
- `dubbo` mapconfig 的 `singleton` 保留，因为它是 dubbo-go 进程级全局世界的适配器，gs 的写入和 dubbo extension factory 的读取必须是同一个实例。
- 按名注入可选 bean 的手法是这样：`TagArg(name)` 是按名注入。配置键为空、要传 nil 的时候，用 `ValueArg((persist.Adapter)(nil))`，它是一个类型化的 nil 接口。这里**不要**退回 `TagArg("?")`，因为按类型的 nullable 会误抓同类型的无关 bean。反过来，扩展点本身可选、不靠配置键指名的时候（比如 `scheduling.Server` 收集 `Jobs` 用的 `autowire:"?"`），就用 `TagArg("?")` 可空注入并判空，不要为此注册一个 no-op 默认 bean 加 `OnMissingBean`；`OnMissingBean` 只留给有真实默认实现的能力。
- `ModuleFunc` 的参数固定是 `(ctx, r, p)`，`BeanProvider` 只有 `Provide`，而 `Provide` 不收 context（bean 的构造上下文用 `gs.ContextArg()` 显式绑定），也没有命令式的按名查 bean，所以一切按名注入只能走构造函数里的 `TagArg`。

### 6.9 `experimental/` 目录

- `experimental/` 目录的语义是「维护者尚未审核」，不是「不成熟」或者「次品」。补齐能力的时候，不以「移出 experimental」为目标。
- 提升一个 experimental 模块的时候，补测试、跑 example 冒烟、完善文档就可以了，不改目录，也不做「GA 搬家」式的重构。要不要移出，由用户审核决定。
- 搬迁是双向的。实验区既不是只出不进的地方，也不是晋升队列。搬不搬由用户按家族逐个拍板，不要自行推断。
- 别用「核心在 `cloud/` 非实验区，所以 starter 就该在 `starter/`」这条规则去推断，它不成立。
- 实验区同时容纳「未审核」和「非生产工具」两类。这个歧义用户暂时不裁定，所以别自行写契约，也别再搬。
- 搬运的时候有配套动作要做：go.work 的路径、`replace` 的相对深度、各模块 USAGE 和 README 里的自引用路径，以及全仓的 import，都要同步。

### 6.10 维护者工具与用户面隔离

- go-spring 自身维护的工具，和面向用户项目的工具，必须分开。不要在 `gs` 的 builtins map 里注册维护者或者仓内的命令。这个 map 在 `gs/gs/main.go`，注册进去的东西会进 `gs --help`。
- 维护者工具放 `scripts/`。需要真正的 Go 逻辑时，在 `scripts/<tool>/` 下写一个 `package main`，用 `go run` 调，`scripts/bomtool` 就是这样。注意 `gs/gs/cmd/` 下是 `package cmd`，那是 gs 的用户子命令库，不是维护者工具的位置。工具要在 cobra 的 Short 或 Long 里标上 "maintainer-only; not part of the gs user toolkit"。
- BOM 版本治理是维护者专属的。它包括 `versions.yaml` 基线，以及 `scripts/versions.sh {check|diff|apply <module>}` 包着的 `scripts/bomtool`。它不进用户可见的 `gs` 二进制。
- 如果维护者工具日后要发给外部的采用者，那么走 `gs-<name>` 的外部工具模型，也就是 `main.go` 里的 `tool.Call`，它会发现 PATH 上的 `gs-*`。不作为内建的子命令。
- 加任何命令进 builtins 之前，先问一句「这是 go-spring 自身维护用的，还是用户项目用的」。

### 6.11 已拍板的设计总则

跨模块的既有拍板登记在这里，免得重议。机制细节在各自的模块文档里。

- **MQ binder 的路径必须走和直连 API 相同的 admission / executor 缝**，也就是 `resilience.Manager.Wrap`。治理按目标资源生效，与调用路径无关。per-instance 的开关默认开着，可以关掉（2026-08-28）。
- **注册自愈。** etcd 的 lease keepalive 死亡、或者 zk 的 session 过期之后，自动重注册，固定 1s 重试（2026-12-31 起，原为 1s 倍增到 1min 的退避），只有 Close 能让它退出。consul 因为 `UpdateTTL` 能自恢复，不需要改（2026-08-28）。骨架上的偏好是，倾向于家族共享骨架。如果各 starter 要独立实现，那么宁可各写一个本地的小 helper，也不新建跨模块的依赖。
- **casbin。** `policy` 与 `adapter` 互斥，并且 fail fast。只有当文档明确支持「文件装载加库持久化」的模式时，才做成三态（2026-08-28）。
- **总则。** 死配置删除，语义冲突要做响亮的校验，静默失败改成 WARN 或 ERROR（2026-08-28）。
- **可观测管线只有 `starter-otel` 的全局这一套，谁都不自建。** 协议 starter 自己不长 tracing、metrics、access-log 的桥接，见 §6.5。应用在自己的 `Server` bean 里接可观测的时候，接的也是这一套，代码里不得出现自己创建的 `otel.Tracer` 这类发射点。`scripts/check-observability.sh` 负责检查（2026-12-19 修订）。
- **管理面鉴权用共享的 guard**，也就是 `cloud/security.Guard`，不引 JWT。admin-ui 的激活语义是，配置了 addr 就激活。
- 「治理与调用路径无关」还有一条延伸：admission 覆盖统一采用「按请求透明保护」的姿态。
- **部署环境属性读环境变量，不走属性层。** 描述部署环境的开关，比如 mesh 模式（`cloud/mesh` 的 `GS_MESH_MODE`）、sidecar 探测，不属于应用配置：同一个构建产物会部署在 mesh 内或 mesh 外，由运维按部署设置，所以它不是配置键。应用配置，也就是作者会在配置文件里调的值，才走 `value` / `conf` 绑定。部署环境属性在唯一的消费点直接读进程环境（`os.Getenv` / `os.Environ`），并用注释说明为什么它不是属性（2026-12-31）。

### 6.12 设计格言

这里是代码库反复收敛到的、不显然的规则。每一条都是已经拍板的立场，不是教程。「为什么」就是那条让它便宜的先例。

- **层累积的状态跟被包裹对象同寿命，仪器跟进程同寿命。** 状态归被包裹对象。OTel 按 name、description、unit、kind 在进程范围内给仪器建索引，所以每实例一份副本最好是不可见的，而对 observable gauge 来说，它就是实打实的错。配套的规则，比如 gauge 怎么注册、谁来反注册，在 [starter/DESIGN_CN.md §3](starter/DESIGN_CN.md)。
- **调用者声明期望，执行器写回观测。** 声明按值传递，结果经 `*Recorder` 写回去。这和 K8s 里 spec 与 status 的分离是同一个分离，两者不要混在一个对象里。
- **并列根不互相 import，靠共享传输（source）解耦。** 这对应 Envoy xDS 里每类资源独立监听。互相引用是这里唯一能造出 import 环的路。
- **构造期校验格式，运行期决定语义。** `Validate()` 只判断参数和格式是否合法。匹配结果、歧义、遮蔽这类叠加出来的语义归运行期，不要塞进校验。
- **能从调用结果派生的状态不单独存。** 这是 Prometheus 的 "derive, don't report"：调用结果是唯一的事实源，额外的状态面只会在并发下变脏。
- **重要就常开，不重要就不做，两种情况下都不留开关。** K8s 没有关闭 metrics server 的开关。一个配置开关就是第二个需要测试和文档化的行为面。
- **按「知道方向 / 知道文档来源 / 都不知道」归层。** 知道方向的归 dataplane，知道文档来源的归 controlplane，两者都不知道的归 capability。不按对象角色分层。
- **每个治理阶段自己说明优先级。** 一个阶段对接口级与服务级规则的排序可以与其他阶段不同，但顺序必须写在该阶段的注释里。当前规则是最具体者优先，并以服务级规则兜底。改匹配逻辑之前，可以先读一下该阶段的注释，不要套用别的阶段的规则。
- **重试只归治理层。** 适配器不自己写瞬时错误的判定，只能扩大默认集合，也就是 `RetryOn`。调用方只能收窄，例如用 `resilience.NoRetry(ctx)`。谁都不加「以防万一」的兜底重试。
- **健康探测绕过治理链。** 探测挑选一个可服务的端点，直连并完成这一轮，不走熔断、重试或故障注入。它是一次由 ctx 自管超时的浅层就绪读取，结果作为对该对端的普通证据落账。

## 7. 相关文档

- [AGENTS_CN.md](AGENTS_CN.md) —— 输出格式、规则导览与约定维护。
- [AI_COLLABORATION_CN.md](AI_COLLABORATION_CN.md)、[CODING_GUIDELINES_CN.md](CODING_GUIDELINES_CN.md) —— AI 协作规则与编码规范。
- [starter/DESIGN_CN.md](starter/DESIGN_CN.md) —— 五种 starter 形态及全部横切约束，仓库中最深的规则集。
- [cloud/governance/README_CN.md](cloud/governance/README_CN.md) —— 治理运行时的平面布局与依赖方向。
- [contrib/DIRECTORY_CONVENTIONS.md](contrib/DIRECTORY_CONVENTIONS.md) —— contrib 示例的布局与命名。
- [spring/README_CN.md](spring/README_CN.md)、[log/README_CN.md](log/README_CN.md)、[layout/DESIGN.zh.md](layout/DESIGN.zh.md) —— 各模块内部设计。
- [layout/docs/agent-rules/common-rules.zh.md](layout/docs/agent-rules/common-rules.zh.md) —— 模板项目的设计原则与代码卫生，编码风格指向本仓的编码规范。
- [PRINCIPLES_CN.md](PRINCIPLES_CN.md) —— 设计原理，回答每条规则为什么是这样。
- [STATUS_CN.md](STATUS_CN.md)、[KNOWN_ISSUES_CN.md](KNOWN_ISSUES_CN.md) —— 项目与各家族的状态，已知问题。
- [MANIFESTO.md](MANIFESTO.md) —— 长期的 "Process as Code" 方向。

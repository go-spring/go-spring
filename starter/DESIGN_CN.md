# Go-Spring Starter 设计约定

[English](DESIGN.md) | [中文](DESIGN_CN.md)

本文沉淀所有官方 Go-Spring starter 共同遵循的设计约束,用于保持整个 starter 家族
的一致性,并指导新增 starter。当前已有 starter 的按领域分类目录见
[README_CN.md](README_CN.md)。

starter 是**集成模块**:只负责把某一个第三方服务或框架接入 Go-Spring 的 IoC 容器
和服务生命周期,仅此而已。业务逻辑、部署脚手架、跨 starter 的公共抽象都不属于这里。

## 1. 模块布局

- **一个 starter 一个 Go module。** 每个 starter 独立管理自己的 module 与依赖图,
  避免用 Redis 的应用被迫拉进 Kafka 的传递依赖。
- **包名用大驼峰。** starter 名由多个单词合并(`starter-discovery-nacos`),小写连写
  没有单词分界,因此包名统一写成 `StarterDiscoveryNacos` 形式——这是有意偏离 Go 的
  小写包名惯例。缩写按 Go 惯例全大写(`StarterHTTPServer`、`StarterMQTT`);import
  路径仍用目录名,不受影响。
- **Component starter 是唯一可被依赖的一类。** `starter/` 下拥有某个第三方**连接
  适配层**、被多个能力 starter 共用的 module(如 `starter-etcd`、`starter-nacos`、`starter-consul`、`starter-k8s`
  服务于各自的 config / discovery / governance / lock 消费方)不声明 `init()`、不注册
  bean,是叶子 starter 除 aggregator(§2.5)之外唯一允许 import 的形态。它只携带
  连接配置块(`Settings`)与客户端构造/启动探活;能力策略——lease TTL、文档 key、
  探活开关——留在能力 starter 内,客户端也仍由各能力 starter 持有并关闭。
- **固定文件骨架。** 一个 starter 目录包含 `starter.go`(bean 注册 + 生命周期)、
  `config.go`(绑定用的 `Config` 结构体及 driver 注册表)、`README.md` /
  `README_CN.md`,以及仅用于冒烟和集成的 `examples/` 目录(每个特性一个 module,单示例的 starter 放 `examples/basic`;有多个示例时为
  `examples/<主题>/`)—— 不放
  `build.sh` / `bootstrap.sh` 等部署脚手架,只留 `check.sh` / `gen.sh` 与源码。
  配置 Provider 类(§2.4)在此之上有变体:没有绑定 `Config` 的 `config.go` —— 连接参数
  从导入 source 串解析,主体是 `starter.go` 加 `watch.go`(config-file 另有 `file.go` /
  `configtree.go`),冒烟 module 为 `examples/basic/`。
- **所有 `init()` 都放在 `starter.go` 里。** 注册是 starter 的入口,必须能在一处
  读完:包内其他文件一律不声明 `init()`。各能力文件(`config.go`、`client.go`、
  `observe.go`……)只放类型、构造函数与辅助函数——即实现,永远不放注册。无可注册
  内容的 module(纯库如 `starter-http/server`,或 `starter-gorm` —— 它的注册由各
  方言自己的 `starter.go` 完成)干脆没有 `init()`。
- **子包同样适用。** starter 靠副效应导入的辅助包——`starter-otel/metric` 下的
  exporter 工厂、`internal/logger` 下的框架日志桥——对外只暴露一个普通的
  `Register` / `Install`,由 `starter.go` 的 `init()` 调用,自己不再声明 `init()`。
  这样单独导入该子包什么也不做,这正是要点:starter 注册什么,一处读完。公共子包自己
  拥有的默认值同理:`starter-otel/trace` 把 W3C propagator 放在 `RegisterDefaults`
  里,由 starter 调用——只链接该包、不链接 starter 根包的调用方(该包自己的测试)显式
  调它,而不是从一个隐藏的 `init()` 里拿到注册。
- **每个源文件都要有 Apache License 头**(见 [../LICENSE_HEADER](../LICENSE_HEADER))。
- **仓库级 module 规则同样适用**(根无 `go.mod`;一子项目一 module;内部依赖靠
  `go.work` 解析、不写 `require`)。这些规则由 [../ARCHITECTURE_CN.md §1](../ARCHITECTURE_CN.md)
  单一持有;给工作区内模块加 `require` 会让 `go mod tidy` 去 proxy 拉包并 404。

## 2. 五种形态

每个 starter 都恰好属于以下五种形态之一。形态决定了它的生命周期、端口行为,以及
应用如何消费它。

### 2.1 Server 类(自持监听端口)

RPC(`grpc`、`kitex`、`thrift`、`dubbo`……)类 starter 自持一个网络监听器,
通过导出 `gs.Server` bean 接入 Go-Spring 服务生命周期。

所有 server starter 都走 `Server` bean 接缝(2026-12-19;标准库 `net/http` server 也在内)。
规则对所有 family 都一样,下表是唯一的逐族差异:

- **唯一接缝。** starter 导出 `Server` 接口——`Build(ctx, name string, config Config, runtime *inbound.Runtime) (*Instance, error)`——
  应用为每个 server 提供一个 `Server` bean,名字就是它的名字:逐条目族用条目键(`spring.gin.api` → bean `api`),
  单实例族用族名(`spring.kitex` → bean `kitex`)。没有选择键,也没有注册的默认实现:条目没有与自己同名的 `Server` bean
  就构造失败。bean 拥有**完整**装配,返回可直接服务的 `Instance`;starter 把它包成条目的 `ServerStarter`,
  生命周期看到的就是这个 `gs.Server` bean。runtime 是入向组合根,与 client driver 收 `*outbound.Runtime` 同一种穿法:
  注入、必填,`Server` bean 需要准入或服务端故障注入时才用。`Server` 是 bean 类型,路由或服务需要什么它就能注入什么。
- **两种形态。** ADD:调 `NewInstance(config)`——标准装配,不注册任何应用的东西——再在 `Instance` 字段上挂路由、服务、中间件。
  REPLACE:表里列了原生选项的族就带选项调 `NewInstance`,或者自己构建 `Instance`;接管标准装配会做的一切,
  生命周期契约仍归 starter(Run 在就绪信号前绑定,Stop 排空)。
- **`name` 不透明**,对 `Server` bean 与对 client driver 一样(§2.2):路由不同的 server 是另一个以自己条目命名的
  `Server` bean,绝不是按 name 分支——`scripts/check-driver-name.sh` 同样覆盖 server starter 及其 example 的 `server.go`。
- **没有内置默认 server。** `spring/gs` 不注册任何 server:没有 server 条目的进程不开端口。
  显式开启走代码而不是条目:`gs.ListenAndServe(addr, h)`(或 `gs.Configure(...).ListenAndServe`)
  等于 `gs.Run` 加一个 stdlib `net/http` server——没有 `Server` bean、不读属性、没有 TLS 和中间件,那些归 `starter-http/server`。
  多协议框架的子包只共用一个模块,其余各自独立——每个协议一个扁平键族,各自声明组件、Config、`Server` 接口。

| Family | 键 | 实例 | gs.Server bean | 标准装配(ADD) | REPLACE |
| --- | --- | --- | --- | --- | --- |
| `echo` | `spring.echo.<name>` | 逐条目 | `echo.<name>` | `NewInstance(c)` → `Instance.Echo` | 自己构建 `&Instance{Echo, HTTPServer, TLSConfig}` |
| `gin` | `spring.gin.<name>` | 逐条目 | `gin.<name>` | `NewInstance(c)` → `Instance.Engine` | 自己构建 `&Instance{Engine, HTTPServer, TLSConfig}` |
| `hertz` | `spring.hertz.<name>` | 逐条目 | `hertz.<name>` | `NewInstance(c)` → `Instance.Hertz` | 自己构建 `&Instance{Hertz}` |
| `http-server` | `spring.http.<name>` | 逐条目 | `http.<name>` | `NewInstance(c)` → `Instance.ServeMux`;中间件走 `Instance.HTTPServer.Handler` | 自己构建 `&Instance{ServeMux, HTTPServer, TLSConfig}` |
| `thrift` | `spring.thrift.<name>` | 逐条目 | `thrift.<name>` | `NewInstance(c)` 校验线协议设置 → 设置 `Instance.Processor` | 无:`NewServerStarter` 按 `Instance.Config` 构建 `TSimpleServer` |
| `grpc-server` | `spring.grpc.<name>` | 逐条目 | `grpc.<name>` | `NewInstance(c)` → `Instance.GRPC`;选项来自 `Config.ServerOptions()` | 自己构建 `&Instance{Addr, GRPC}`,即 `grpc.NewServer(opts...)` |
| `dubbo` | `spring.dubbo.server.<name>`(instance:`spring.dubbo.global`) | 逐条目,一个进程级 instance | `dubbo.<name>` | 注入 `*Assembly` bean → `Assembly.NewServer(name, c)` → `Instance.Native` | 同一个 `Assembly.NewServer(name, c, opts...)` |
| `goframe-{http,tcp,ws}` | `spring.goframe-<proto>.<name>` | 逐条目 | `<family>.<name>` | `NewInstance(c)` → `Instance.HTTP` / `.TCP` / `.WS` | 自己构建 `&Instance{...}`（字段全导出，手工设好 `Addr` 等）；grpc 例外，`Instance` 跑的是 `NewInstance` 构建的 grpcx 服务端 |
| `goframe-grpc` | `spring.goframe-grpc.<name>` | 逐条目 | `goframe-grpc.<name>` | `NewInstance(c)` → `Instance.GRPC` | `NewInstance(c, grpc.ServerOption...)`;基础选项来自 `Config.GrpcServerConfig()` |
| `kratos-{http,grpc,ws}` | `spring.kratos-<proto>.<name>` | 逐条目 | `kratos-<proto>.<name>` | `NewInstance(c)` → `Instance.HTTP` / `.GRPC` / `.WS` | `NewInstance(c, kratos.Option...)`——registrar、metadata、启停 hook |
| `kitex` | `spring.kitex` | 每进程一个 | `kitex` | `NewInstance(c)` → `Instance.Server` | `NewInstance(c, server.Option...)`;基础选项来自 `Config.ServerOptions()` |
| `go-zero/rest` | `spring.go-zero-rest` | 每进程一个 | `go-zero-rest` | `NewInstance(c, shared)` → `Instance.REST`、`Instance.Name`;bean 需要 shared 时用 `gs.TagArg("?")` 注入 `*service.ServiceConf` | `NewInstance(c, shared, rest.RunOption...)` |
| `go-zero/zrpc` | `spring.go-zero-zrpc` | 每进程一个 | `go-zero-zrpc` | `NewInstance(c, shared, nil)`——什么都不注册 | `NewInstance(c, shared, register ServiceRegistrar, grpc.ServerOption...)`:`*grpc.Server` 在 Start 才存在,服务经回调注册 |
| `trpc` | `spring.trpc` | 每进程一个 | `trpc` | `NewInstance()` → 内嵌的 `*server.Server` | `NewInstance(server.Option...)`,基于原生 `trpc_go.yaml` |

单实例族(`kitex`、`trpc`、`go-zero/{rest,zrpc}`)保留扁平前缀:`gs.Module(gs.OnProperty("spring.<框架>"))`
绑定扁平 `Config`,再以 `gs.TagArg("<family>")` 提供 server;逐族条件为 `OnProperty("spring.kitex")`、
`OnProperty("spring.trpc")`、`OnProperty("spring.go-zero-rest")` / `OnProperty("spring.go-zero-zrpc")`。
逐条目的 `kratos-{http,grpc,ws}` 各自以 `OnProperty("spring.kratos-<proto>")` 激活。`trpc` 额外以 `gs.OnBean[Server]()` 作 server 的门槛——
有 `Server` bean 就是"这个进程要服务";只调不服务的进程什么都不用交付,模块在
`OnProperty("spring.trpc")` 时已经加载框架。

**职责分工与后端共用边界(2026-12-14)。** Go-Spring 负责进程生命周期(启动/就绪/优雅停机)、
DI 装配与业务配置树(`${spring.*}`);各封装的 RPC 框架用自己的原生配置文件(`dubbogo.yaml`、
`trpc_go.yaml`、go-zero `etc/*.yaml`)驱动原生内核。两边可共用同一套存储后端
(Nacos / Apollo / Consul / Etcd / ZooKeeper / K8s),数据按各自 namespace / group / key 前缀隔离、
进程内各自解析——starter 里不做大规模配置字段映射,也不造跨框架的注册表翻译层。配置平台按文件粒度
下发即可(`${spring.*}` 可消费各 starter 的 `schema.json` 做校验)。跨体系 HTTP 互调
(如 GS HTTP client 调其他框架 HTTP server)若遇 Etcd / ZK 格式不兼容,由平台层(网关、K8s Service
或注册中心同步)解决,业务进程无感知。服务治理同理:`starter-governance-*` 在同一存储后端的独立
key/group 下管理 Go-Spring 自家出向客户端与业务侧治理,封装的 RPC 框架默认走各自原生治理,
绝不在 starter 里把 Go-Spring 治理规则翻译成各框架原生规则(跨体系统一管控优先交平台层适配,
或在应用/公司基线侧挂薄拦截器接入 `inbound.Runtime`,对 GS 侵入最低)。

- **端口必须由用户显式配置，不设默认值。** addr 字段 tag 写作 `value:"${addr}"` 并使用 `expr:"$ != ''"`，条目不写 addr 就在配置绑定期报错。module 按族存在性激活（`gs.OnProperty("spring.<框架>")`），server bean 唯一的门槛就是条目存在。pprof server 除外，使用统一默认端口 `:9981`。
  同一进程内的两个 server starter 不得共用端口，由应用分配互不冲突的地址。
- **提前监听,就绪信号后再 serve。** `Run(ctx, sig)` 先立即绑定监听器,让端口冲突在
  启动期就暴露,再阻塞在 `<-sig.TriggerAndWait()` 之后才 `Serve`。这样保证端口在
  Go-Spring 报告就绪前已绑定,但所有 bean 装配完成前不对外提供流量。例外(上游在运行期
  才绑端口,或只有构造期 listener 注入口):hertz、goframe 的 grpc 和 tcp、kratos、kitex
  非 TLS、go-zero 的 rest 和 zrpc、trpc、dubbo;它们的端口冲突在就绪信号之后才暴露,
  呈现方式各模块 README 写明。
- **`Stop()` 优雅关闭。** HTTP server 调 `Shutdown`;RPC server 调 `GracefulStop`。
- **应用持有路由,starter 持有标准装配。** 应用提供一个 `Server` bean,在 starter 的
  `NewInstance` 之上构建并挂自己的路由、服务与中间件;starter 贡献监听、超时、TLS 与生命周期。
  `Server` bean 就是接缝,而且是唯一的——构造期选项是它里的工作。
- **配置了条目就要有它的 `Server` bean。** module 按族存在性激活
  (`gs.OnProperty("spring.<框架>")`),每个绑定到的条目都产出一个 `gs.Server` bean,由与条目同名的 `Server` bean 构建;
  没有就构造失败。条目的 addr 仍用 `expr:"$ != ''"` 在绑定期报错。
- **非监听型的长驻单元仍然是 `gs.Server`。** 消息消费者、回调 server、轮询器只要与进程同寿，就注册为
  `gs.Server`，让它的 `Stop` 在关闭时执行——绝不用 `gs.Runner`（其 `Run` 必须快速返回）。当被封装的
  库自身的 `Run` 会安装信号处理器时，改用它的 `Start` 并在 ctx 上等待，这样它就不会和 Go-Spring
  自己的关闭流程抢信号。例外:上游没有关闭入口、关不掉的(kratos 的 `App.Run`、go-zero 的
  `core/proc` init、trpc 的 `Server.Serve`)登记在
  例外清单里,各模块 README 写明时序与代价;kitex 用 `server.WithExitSignal` 关掉,dubbo-go 用
  `ShutdownConfig.InternalSignal=false` 关掉。
- **`Run` 只负责启动和阻塞,`Stop` 负责清理。** `Run` 不在 defer 里关闭 server 的资源:返回时取消
  自己的循环 ctx 可以,但 channel、连接、client 一律只在 `Stop` 里释放。正常关闭与 ctx
  取消都汇合到 `Stop`;就绪前失败路径不在 `Run` 里另加兜底——统一的 lifecycle 模型胜过每条路径
  各写一份清理。内核只在启动成功之后才调 `Stop`,每个 server 恰好调一次,所以 `Stop` 不必防重入;
  就绪前失败的路径退出时不调它,所以 `Run` 在
  就绪信号之前赋好的字段(`http.Server` 等)进 `Stop` 时一定非空,不要在 `Stop` 里判空。
- **`Run` 没调 `sig.TriggerAndWait()` 就返回 nil,启动失败。** server 用 `<-sig.TriggerAndWait()` 报告就绪,应用要等所有 server 都报告了才报告自己就绪。
  `Run` 返回 nil 而这个 server 没调过,内核就带着一条写明 server 类型的错误让启动失败,因为已经返回的 server 不会再提供服务。
  所以没有东西可服务的 `Run` 返回一条写明原因的非 nil 错误。
- **面向运维的 server 同样等就绪屏障。** 运维 / 诊断 server（actuator、pprof、admin-ui）也是 `gs.Server`，
  和所有 server 一样在就绪信号之后才开始 `Serve`；启动窗口内端口不应答，K8s 的 `startupProbe`
  用重试预算覆盖它。它们属于全局 / 基础设施形态(§2.3)。
- **配置键是否存在就是启用判断；默认关闭的组件不设 `enabled` 开关。** 写了配置键就是启用，
  删掉就是关闭。server starter 的条目仍必须显式配置 `addr`（`value:"${addr}" expr:"$ != ''"`），
  模块按族前缀存在激活（`gs.OnProperty("spring.<框架>")`）——两者都是键存在性判断。
  - **默认开启的组件才带显式开关。** 导入即生效、没有可判断的键（pprof、otel、cloud 的 scheduling）
    才在 `Config` 声明开关键（`enabled`/`enable`，默认 `true`），显式设 `false` 退出。pprof 的注册
    条件用 `gs.OnProperty("spring.pprof.enabled").HavingValue("true").MatchIfMissing()`，`Config`
    里的 `Enabled` 字段让这个键出现在生成的 schema 里。
  - **不适用**(勿强加):`websocket` / `websocket-coder`(基础设施工件,不拥有 server)、`xxljob`
    (命名实例族,`instances` 键即 opt-in)、`oauth2-authorization-server`(enabled 默认关的另一种激活模型)。
  - **命名实例族**(discovery 的 zookeeper/consul/etcd/nacos/k8s 等)**保留条目级退出开关**:`Config`
    首字段 `Enabled`(`${enabled:=true}`)+ `BindEach` 回调开头 `if !c.Enabled { return nil }`;
    `servers`/`address` 必填仍是进入条件。这是「保留条目配置临时关掉」的条目级开关,不是模块开关。
- **两类探测、两个每实例开关。** 字段 `Ping`(`value:"${ping:=false}"`,构造期启动连通性探测,默认关,
  免得未就绪的后端拖住启动)、字段 `Health`(`value:"${health:=true}"`,`health.Indicator` 就绪探测,
  默认开)。默认禁 `ping` 是强弱依赖规范的落点:强依赖由使用者在实例上显式开 `ping=true`,让配置错误在
  启动期暴露;弱依赖保持默认关,不让未就绪的后端阻塞启动,运行期健康交给默认开启的 `Health` 探针。
  两者均为破坏性键改名(无 relaxed binding,旧键静默失效)。排除项:`asynq`/`xxljob` 只加 health,
  没有启动期 `ping`;`spring.<x>.server.health.enabled` 是 server 自服务的 liveness 路由,不动。形状例外:`starter-gorm`
  把 `Ping`/`Health` 放进 `PoolSettings`、各方言 `Config` 匿名嵌入;`starter-gateway` 用属性条件。
  `starter-gorm` 用关闭 gorm 自动 ping、跳过 mysql/clickhouse 构造期版本探测的方式兑现这个开关:
  `ping=false` 不连库,`ping=true` 跑一次受 `ping-timeout` 约束的探测。

### 2.2 Client 类(driver 模式 + 多实例)

数据库、缓存、消息队列客户端(`redigo`、`gorm-*`、`mongodb`、`kafka`、`nats`……)
向外连接一个外部服务。

- **只做多实例,走 `gs.Module`。** client 类 starter **不**注册默认单例
  bean。它把前缀下的配置绑成 `map[string]Config`,每个条目注册一个具名 bean。原因:
  默认单例 + 多实例双注册易误用,且条件单例语义隐晦。应用按名选实例
  (`autowire:"a"`),新增一个实例是纯配置改动。
- **连接池归各个客户端自己（2026-12-30）。** 一个客户端 bean 自己建连接池，不把进程级的 `http.DefaultTransport`、或任何共享的池交给驱动：这样每个实例的配置只作用于自己，一个实例的流量、上限和关闭不影响别的实例。底层库自带连接池的，通过公共的 `connpool.Settings` 配置块（`pool.max-active`、`pool.max-idle`、`pool.max-lifetime`）暴露出来，`s3`、`tdengine`、`iotdb`、`redigo`、`cloud/redis` 都是这样做的；每个字段映射到库自己的参数上，在字段注释里写明映射到了什么。上游库自己也是这么做的：`database/sql` 把连接池放在每个 `*sql.DB` 上，Kubernetes 客户端按每份配置建一个传输层，`elastic-transport-go` 给每个客户端克隆一份 `http.DefaultTransport`。starter 如果把全局对象传进去，就丢掉了库默认就有的隔离。检查方法：在 client starter 里搜 `http.DefaultTransport`，它只能出现在被克隆的地方，不能作为交给驱动的传输层。例外：`starter-mongodb` 用驱动原生池键（`max-pool-size` / `min-pool-size` / `max-conn-idle-time`），因为 mongo v2 没有 idle 上限，`MaxLifetime` 也不等于 idle-time，硬映射会造出假承诺。
- **配置命名:每个实例一个条目;只有用户契约是能力时才加 `backend`。** 家族前缀下只有
  `<family>.<name>` 条目,别无其它。形状由**应用代码注入什么**决定,不由现在有几个实现决定:

  - 注入的是**具体组件类型**(`*gredis.Client`、`*kgo.Client`、`*mongo.Client`)→ 实现是
    用户契约的一部分,前缀写具体组件,不加 `backend`;前缀就是在声明"你拿到的是它"。
  - 注入的是**go-spring 抽象出来的能力类型**(`lock.Locker`、`batch.JobRepository`、
    方言无关的 `*gormcore.DB`)→ 实现是运行期细节,前缀写能力,条目用 `backend` 指名
    实现。这就是 lock 的形状,也是 Spring Boot `spring.cache.type` /
    `spring.datasource.type` 的同一思路。
  - 抽象存在但**没有自己的配置面**(`cache.Cache`,只是 client 的 1:1 派生 bean)→ 不为它
    新开配置家族;配置跟着 client 走。等它有了独立设置,再升级成能力型。

  数量永远不是判据:具体组件前缀出现第二个实现时加第二个前缀(`spring.redis-<impl>`);
  能力型家族今天只有一个实现也照样带 `backend`(lock 的 `memory` 就是这样的成员)。反过来
  把具体前缀变成能力命名空间是一次**破坏性配置变更**
  (`spring.redis` → `spring.redis.<name>.client=redigo`),所以抽象要在用户大规模依赖
  具体前缀之前引入。

  **具体组件前缀**(`spring.kafka`、`spring.nats`……):
  前缀已经表达实现,`backend` 只是重复。

  ```
  spring.<family>.<name>.*   一个实例;没有 backend 字段
  ```

  gate 用 `gs.OnProperty("spring.<family>")`,所有条目用
  `conf.BindEach(p, "${spring.<family>}", ...)` 绑定。要加第二个实现是加第二个前缀
  (`spring.redis-<impl>`),不是把这张表撑大。

  **能力型前缀**(`spring.lock`、`spring.redis`、`spring.gorm`、
  `spring.batch-repository`):前缀表达能力,实现是条目的值,一张表
  由多个 starter 共享。`spring.redis` 是客户端侧的例子:调用方注入中性的
  `cloud/redis.Client`,所以 redigo 是一个后端
  (`spring.redis.<name>.backend=redigo`),与消费同一 client 的 lock 并列。
  `spring.gorm` 是同一形状:调用方注入方言无关的 `*gormcore.DB`,
  `spring.gorm.<name>.backend=mysql|postgres|...` 一张表由五个方言 starter 共享。

  ```
  spring.<family>.<name>.backend=<impl>   必填;声明认领该条目的实现
  spring.<family>.<name>.*                该实例的完整配置
  ```

  gate 用 `gs.OnProperty("spring.<family>")`,并用
  `conf.BindByBackend[Config](p, "${spring.<family>}", "<impl>")` 绑定。只有 `backend`
  等于本 starter 自身值的条目才按本 starter 的 schema 校验;另一个实现的条目永远不会被它
  校验。缺 `backend` 是点名条目的接线错误。与前缀重复的 `backend`
  (`spring.redis.<name>.backend=redigo`)是要避免的反模式。

  - **同族成员共享的是命名空间和 bean 契约,不是配置键集合。** starter 级键只在那个后端
    自己的设置确实需要时才存在;可移植参数留在能力的 per-call `Option` 上(如
    `lock.WithTTL`),所以某个键一家有一家没有是后端差异,不是要补齐的缺失。本地/开发替身
    (如 `lock-memory`)可以为了接线一致刻意镜像生产 starter 的键集合;那是例外,不是族基线。
  - **两种形状都要求每个条目完整配置。** 没有家族级 `default` 桶,也没有 `instances`
    层:跨实例共享的值是配置中心的职责(同一份文档到处 import),不是绑定规则。它也以
    另一种方式消除了保留词问题:家族这一层只有用户自选的实例名,任何名字都合法。
    唯一的窄例外,从 `starter-cassandra` 开始,现已覆盖除 gorm 方言族外所有带 Driver 的 client 家族(2026-12-16):家族可以在条目旁声明
    **族级选择键** —— 目前只有 `default-driver`。starter 把 `flatten.WithoutMapKeys(p, prefix, keys)`
    视图交给 `BindEach`,binder 枚举时看不到它;该键通过 `driver` tag 的默认值引用到达条目,
    starter 里没有一行代码为它服务;`BindEach` 把没有条目的表当作零条目,所以给所有 app 都带上该键的基线不会
    让没有条目的 app 启动失败。多 backend 共享的能力前缀家族(`spring.messaging.publisher`、`spring.redis`)
    **不**把键放进共享表 —— 一个 backend 的 starter 不可能知道别的 backend 的键并把它藏掉 ——
    而是放在实现自己的前缀下、彼此隔离:`${spring.kafka.producer.default-driver}`、
    `${spring.kafka.consumer.default-driver}`、`${spring.redigo.default-driver}`。那里不占任何名字,
    也不需要视图:仅靠 tag 引用即成。gorm 方言族是例外:它共享能力表 `spring.gorm`(按 `backend` 分区),五个方言的 `Driver`
    接口各带自己的 `Config` 类型、互不兼容,所以只支持条目级 `driver`,没有 `default-driver`;
    在 `spring.gorm` 下写顶层 `default-driver` 会被 `BindByBackend` 当成缺 `backend` 的条目报错。
    选择键不是共享的*值*(那仍然是配置中心的事);它回答
    的是"没写 `driver` 的条目用哪个实现",共享文档回答不了这个问题,因为它不知道某个 app
    有哪些条目。代价是每个键占一个保留名;换来的是公司能在基线配置里一行写完"我们的
    client 全走我们的 driver",不用逐条目写。不要把它长成一个桶:再加一个族级键需要同样
    分量的理由。
  - **`driver` key 是 bean 名,不是实现选择器。** 它按名选中一个 `Driver` bean,作为普通
    Config 字段绑定(`${driver:=}`——必填、默认空串,已没有 `?` 形式)。starter 无条件注册内置的
    `DefaultDriver` bean。留空 = 容器中唯一的 `Driver` bean,这只在内置默认是唯一一个时成立;
    有多个时留空是歧义报错并列出候选 —— starter 不替用户挑。留空规则之前,留空先回退到
    族级 `default-driver`(上一条),优先级为条目 `driver` > `default-driver` > 唯一 bean 规则;
    这个优先级就写在 entry tag 自己的默认值里(`${driver:=${spring.<family>.default-driver:=}}`,
    内层 `:=` 让族级键保持可选),由绑定器解析,starter 里没有任何选择代码。所以应用自己贡献 `Driver` 时,
    给 bean 起名,并在条目上写 `driver`(或写一次 `default-driver`)。它不决定哪个 starter 认领该条目。
  - **bean 名带实现限定词 —— 当返回类型是可替换接缝时。** 判据是「**这个类型将来会
    不会有多种实现**」，与现在有几种实现无关。

    是接缝（类型在 `cloud/` 下，是中性、可整体替换的契约：`session.SessionStore`、
    `batch.JobRepository`、`discovery.Discovery`、`ratelimit.Provider`、
    `loadbalance.Provider`……；或框架级接口 `gs.Server`）→ **每个实现的 bean 名必须自带
    实现名**，家族有实例概念时写成 `<实现名>.<实例名>`。bean 以（名字，类型）为键，第二个
    实现带一个同名实例就会注册出同一个键，容器直接拒绝启动。gorm 属能力表
    （`spring.gorm.<name>.backend` 分区），同名条目只会被一个方言认领，所以五个方言模块
    （`starter-gorm-mysql`、`-postgres`、`-sqlite`、`-sqlserver`、`-clickhouse`）的 bean 名
    就是裸 `<name>`；带限定词的只有 health 指示器 `gorm:<dialect>:<name>`。discovery 与
    session 自 2026-12-09 起同样不再带限定词：它们是能力表
    （`spring.discovery.<name>.backend`、`spring.session.<name>.backend`），bean 名就是裸实例名。

    不是接缝（该 starter 私有的类型，不会有第二个实现来抢，如 `*gredis.Client`）→ 裸的
    实例名即可。另外「一个构造函数一个 bean」的实现可以不写 `Name`：gs 的默认 bean 名
    取自构造函数名（`gs_bean/bean.go`），本身就是天然的区分度（默认的 traffic propagator
    bean 就是这么活的）。server bean 是逐条目的，一律显式命名 `<family>.<name>`。

    限定词跟随「**这个实现是什么**」，不跟随「现在有几个实现」。拿个数当判据，家族长第二个
    成员时就必须回头给第一个改名，而那次改名由「别人加了个 starter」触发，最难预料。
  - **适用边界。** 这个形状针对的是"直接子键就是**用户自选**实例名"的家族。自己拥有
    子命名空间的家族保持自己的形状:discovery 中心曾是 `spring.discovery.<backend>.<name>`、
    注册身份与它平级。2026-12-09 起 discovery 也是这个形状
    (`spring.discovery.<name>.backend=<impl>`),身份挪到自己的表 `spring.registration.*`
    ——`spring.discovery` 的直接子键永远是一个中心条目。
  - 两条路的不变量一致:**永远不要让用户自选的名字和框架 key 同层。** 条目模型由构造保证
    这一点 —— 家族这一层只有实例条目。需要把框架级设置和实例并列的家族不得采用本形状。
    单实例组件(`spring.actuator`)的 key 直接挂在属性前缀下,因为它根本没有实例名。
- **地址必填 —— fail-fast。** client 绝不能静默回退到 `localhost`。字段默认空
  (`${addr:=}`)。单字段必填校验通过 `expr` tag 在配置绑定阶段完成（字符串用
  `expr:"$ != ''"`,切片用 `expr:"len($) > 0"`）。跨字段规则（"addr 或 service-name
  至少一个"）写在导出的 `Validate()` 方法里（`conf.Validator` 绑定钩子），因为 `expr`
  不支持跨字段约束。
- **driver 模式支持可插拔后端。** client 暴露一个 `Driver` 接口;`DefaultDriver`
  无条件注册,容器即 driver 目录 —— 公司用
  `gs.Provide(...).Name("corp").As[Driver]()` 贡献自己的 driver,再在条目上用
  `driver=corp` 选中,无需 fork starter。没有任何东西被覆盖:此后 `driver` 留空的条目是歧义报错,而不是内置默认。没有包级注册表:点名一个不存在的 bean
  在启动期失败。这也是注入服务发现的接缝(由 driver 构建 dialer)。可选能力放到
  **独立**接口上(如集群 driver 的 `ClusterDriver`),让已有的自定义 driver 保持可编译。
- **Driver 收到的 name 是不透明的。** 每个 `Driver` 构造函数都以参数形式收 `name string` ——
  配置条目的 map key(`spring.redis.<name>`)—— 绝不做成 `Config.Name` 字段(Config 只做条目
  属性的纯投影)。driver 可以拿它写日志、拼错误、做 label,可以原样传给自己构建的组件
  (`gopool.NewPool(name, …)`、`NewCache(client, name, …)`);但**不得按它分叉** ——
  不写 `name == …`、不 `switch name`、不拿它去索引另一棵配置树。实例之间的差异只有两个出口:
  同一实现内的差异走 `Config`,换实现走条目的 `${driver}` key。按 name 分叉是第三个出口,
  等于把配置硬编码进 driver,条目一改名就静默失配;拿 name 回读 `spring.x.<name>.*` 则让
  driver 成了 `conf.BindEach` 已绑定内容的第二 owner。这条契约写在每个 `Driver` 接口上,
  由 `scripts/check-driver-name.sh` 守住(2026-12-16)。
- **Driver 只返回具体类型,不返回接口。** 签名固定,自定义 driver 返回的也是同一个具体类型 ——
  在 `DefaultDriver` 的结果上改自己需要的再返回。用户可能改的东西一律是**公开字段**;只有公开
  字段有实际隐患(字段之间有需要联动的不变量、或存在并发读写)时才加 setter,不为"将来可能要校验"
  而加。框架自己的那一层(指标、链路)放在具体类型 / `DefaultDriver` 内部,不在装配处往外包:装配处
  只填实例信息。家族接口只在 bean 注册的 `.As[...]()` 出现这一次。在 Driver 缝上返回接口,既藏住
  了具体能力,又把最外层从用户手里拿走。
  族自己有结构体时(`redis.Client`、`gopool.Pool`),Driver 改为返回这个结构体,框架的那一层
  放在它里面、架在 driver 提供的后端缝(`Terminal`)之上:driver 决定后端,跳不掉族保证的东西。
  `gopool.Pool` 是结构体而不是接口,因为接口方法不能带类型参数,具体类型的方法可以
  (`Pool.SubmitValue[T]`)。例外:没有具体类型可返回的第三方 / 标准库接口(`pulsar.Client`、
  `http.RoundTripper`),此时 driver 自己拥有全部装配。
- **要对外访问的 client starter 靠自己的 import 拿到治理能力。** 不需要任何治理 import:每个 authority
  由**管它的那个包**注册 —— `cloud/governance/dataplane/outbound/resilience` 注册 `*resilience.Manager`、
  `cloud/governance/dataplane/outbound/loadbalance` 注册 `*loadbalance.Manager`、`cloud/governance/dataplane/{outbound,inbound}/fault` 注册
  `*clientfault.Manager` / `*serverfault.Manager`、`cloud/discovery` 注册
  `*discovery.Manager` —— 而注入其中一个的 client 必然已经为了类型 import 了那个包。
  两个组合根各自只装本方向的职权:`cloud/governance/dataplane/outbound` 注册 `*outbound.Runtime`,
  `cloud/governance/dataplane/inbound` 注册 `*inbound.Runtime` —— client starter 只 import 出向那个,
  不会拖带入向职权(反之亦然)。于是 `*resilience.Manager` /
  `*loadbalance.Manager` / `*clientfault.Manager`（或 `*serverfault.Manager`）必然在容器里;注入写成**必填**
  (`gs.IndexArg(N, gs.TagArg(""))`),不写可空(`"?"`)。这些 direction authority 本就是 client
  契约的一部分(它天生可治理、可观测、可路由),而在规则文档什么都不配时它们行为如常,所以
  集成它不改变任何默认行为。关掉治理是发布一份什么都不配的文档
  (空的 `client`/`server`、零值 `Default`、无规则),**不是"bean 不存在"**。
  中心的 Source 是**可空注入**("?"):一个源都不贡献的进程以空文档运行(治理关闭),
  所以容器可以在没有治理文档时正常使用;而**配了**源却加载失败时,仍在源自己的适配器里
  响亮地失败(规则文件读不了、控制台连不上)。
  (只在非测试代码里 blank-import;`gs.RunTest` 会经
  `spring.force-autowire-is-nullable` 把一切注入强制 nullable —— 那是 gs 的行为,
  不是本规则的例外。)
  构造函数在**构造期**把它们接上,那是 client **是什么**的一部分,而不是"造完要记得补的一步"
  —— 它接住注入的 `*outbound.Runtime`,并在返回前
  `exec = rt.ExecutorFor(system, label, picker, def)`(`picker` 取发现链或静态池,
  `def` 是该标签的默认 `resilience.TimeoutRetry`)。`ExecutorFor` 读取 `rt.Resilience`,
  为空即 panic —— 容器之外不带 resilience manager 自己调构造函数是装配错误,而不是静默
  降级:容器始终提供 runtime,不存在 unmanaged/仅观测的兜底路径。
- **非幂等的写或发布默认绝不重试，除非实例显式放开。** 对拥有写入/发布操作的出向客户端——DB 客户端（mongodb、iotdb、gorm-*、neo4j、cassandra、redigo/redis）与消息 producer（kafka、nats、mqtt、rabbitmq、pulsar、rocketmq）——治理规则 `retry.*` 只决定重试节奏，从不授权重跑非幂等操作。写与发布默认只跑一次（`chain.Operation.NoRetry`），唯一的放开口是实例级布尔配置键 `retry-writes`（默认 false）——它表示调用方保证该操作幂等，并承担重复副作用的后果。本身就不能安全重放的调用（事务内语句、CAS、Cassandra batch）无论 `retry-writes` 如何都不重试。每个写入方在文档里写清该键覆盖哪些操作。
- **没有东西可保护的组件,自己发信号。** 上一条针对的是访问外部服务的 client;依赖就在本进程内的
  组件是例外,目前有 `starter-bigcache`(自己发射)与 `starter-ants`(委托族包 `cloud/gopool` 的
  Observer 缝发射 `ants.*` 指标)两个成员。那里限流、熔断、重试都无从作用——而且一次
  瞬时的本地失败(条目超限)把熔断打开后,反而会拒掉本来能命中的调用,因为"共享下游挂了"这个前提
  不成立。所以 bigcache 不注入任何治理 bean,`Driver.CreateClient` 不收 `*outbound.Runtime`,**也不走
  执行器链**:三类信号都由它自己发——每次调用一条 span、`bigcache.operation.total` 计数器加每实例
  统计 gauge、每次调用一行访问日志。它的 span 仍然骑着 span 属性载体,所以上层贡献
  的属性两边都不用配合就能落上去。这是下一条"唯一发射端"规则的例外(bigcache 自己发射,ants 委托族
  Observer);`scripts/check-observability.sh` 为它们单列一节/委托段,既不会在每一族的检查里失败,
  也不会悄悄飘回链上。
- **启动期连接校验可选(`ping`)。** 客户端库允许时,单次探测有超时上界(如 Redis
  `PING` 用 `DialTimeout`);是否在构造期执行由每实例 `ping=true` 显式开启,默认关,
  未就绪的后端不阻塞启动。在 `starter-gorm` 里 gorm 自动 ping 已关闭、mysql/clickhouse
  跳过版本探测,所以这次可选探测是构造期唯一的连接;需要这两个驱动按版本设置的 migrator
  flag 时,应用要自己提供 Driver bean。客户端库本身在构造期就必连的驱动(如 cassandra 的
  `gocql.NewSession`)按各自文档如实登记:`ping=false` 不会让构造期不连,`ping=true` 只是在其上
  再加一次有界探活。库提供「首次连不上转后台重连」开关的(如 nats 的
  `nats.RetryOnFailedConnect`),starter 在基础选项里打开:构造期仍做一次受 `connect-timeout`
  约束的同步拨号,失败不中止启动,连接进入重连状态,由健康探针和首次使用暴露;`ping=true` 时
  连接未建立会让启动探针失败。
- **每个实例都有 `Destroy`。** 每个 bean 注册析构函数,`Close()` 连接并停掉其背后的
  后台 goroutine 或服务发现 watch。缺失 destroy 曾是已知缺口,现在是硬性要求。
- **一个关注点一个文件 —— 标准的 client starter 骨架。** client starter 把横切关注点
  拆到独立文件,而不是全堆进 `config.go` / `starter.go`,让每个能力的接线落在维护者
  预期的地方:
  - `config.go` —— `Config` 结构、`Driver` 接口。只负责建连接。
  - `starter.go` —— `init()` 期的 `gs.Module` 注册,以及组装 bean 的
    构造函数(`newClient`)。
  - `discovery.go` —— 客户端服务发现接缝:条目用 `${discovery}` 的标签名经
    `Runtime.Directory.Get` 解析到后端 bean(见 `cloud/discovery/addressing.go`),
    driver 入口问一次 `Runtime.UsesDiscovery(serviceName)`;为真后,需要与治理共享
    负载均衡链的客户端调
    `Runtime.DiscoveryChain(ctx, system, c.Discovery, c.ServiceName, c.Scheme)`
    (只取种子地址、自己路由的客户端用前半的 `Runtime.DiscoveryResolver`),http-client 的
    transport 自己组装链,用 `discovery.NewResolver(ctx, backend, service, scheme)` 建
    resolver;没有 service-name 或 mesh 模式则走直连分支。`Resolver` 是纯快照函数——无资源、无 `Stop`,新鲜度全在 discovery 后端
    bean 内部——所以不按 client 缓存、`Destroy` 时也无需回收。driver 各自的 dialer(把
    resolver 之上建 round-robin `Chain`,每次建连 `Pick`)留在 `config.go` /
    `starter.go`;这里只放 resolver 的构建。所有发现模式的链都按同一套建:挂
    suspension `Tracker`、在建连处把 `Pick` 与 `Complete` 配对、再用
    `lbMgr.Chain(resolver, entry label)`(带注入的 `*loadbalance.Manager`)——于是该 entry 的
    治理规则会为 `balancer` / `dial-failures` / `request-failures` / `suspend-for` 整条重建链路,走的是
    `loadbalance` manager,不需要 import 各策略根。
  - `client.go` —— 组装好的 client 及其 resilience 那一侧:构造函数钉在它上面的 executor、
    把每次调用路由进该 executor、`Close` Destroy 钩子,以及任何 per-client 保护缝
    (如 mongodb starter 的 dial 层 seam 在 `starter.go` / `driver.go`——它留在该 starter 而不进基础包,
    因为那套语义不吻合其他任何 client)。
  - `observe.go` —— 交给框架唯一发射点的 operation 声明(本 starter 的 `Metric`
    前缀、有界属性、无界 detail、access `LogTag`);发射点本身在
    `cloud/governance/dataplane/outbound/resilience`(见 §3)。
  - `health.go` —— 探针有自己逻辑时(如直调 raw client)的 health indicator 构造函数,放在
    starter 根包里(单函数子包不值那个 import 代价);探针只是 `Ping` 这类公开方法时,直接在
    `starter.go` 内构造 indicator。组件没有可探测项时不建此文件(bigcache,见 §3)。
  这一划分与生态内既有 client starter(redigo、gorm-*、mongodb、elasticsearch、
  neo4j……)现遵循的关注点边界一致,新增 starter 应照抄。§4 清单第 4 条引用此骨架。
- **构造期钉死的传输层要加一层可变的间接，且只保护对过载敏感的那条路径。** 当被封装的 SDK 在构造期
  就固定了传输层 / 连接器时，starter 装一个可替换的持有者，在构造**之后**把它的声明层 + resilience
  传输层指进去——声明层包住 resilience 层，绝不包它的基座。SDK 已在后台 goroutine 上重试的路径
  保持不保护，免得保护被重复计入。
- **把库的错误 channel 排空进日志。** 被封装的库若暴露一个错误 channel，starter 把它排空进框架日志，
  而不通过封装层再暴露出去：没人排空的 channel 最终会阻塞写入方。
- **把保护放在库给的那条缝上。** 基于 `database/sql` 的 client 在 driver 连接层保护，于是每个调用方
  ——包括坐在同一个池上的 ORM——都被覆盖，无需在每个调用点加 `Guarded*` helper。当库既没有拦截器、
  其 send 又不带 ctx 时，starter 改从调用点接缝插桩：包住 producer、让每条消费记录都过一遍 helper、
  trace 上下文随记录头传递。
- **库交付具体类型的客户端，掏空成链条。** 当被包装的库既没有
  hook/plugin 点、又交回具体 struct（bigcache、gocql、nats.go、
  go-mail、amqp091、franz-go、rocketmq-client-go）时，单纯包装改不了行为——
  所以 starter 的客户端嵌入一个 `Inner*` 接口（带 ctx 的命令面；客户端级链另加
  `Release() error`），并把原始实例作为只读把手导出。默认链
  三层、每层一职：身份/观测层（`Obs*`——只有自己发射 per-call 信号的客户端才
  有，如 bigcache；受治理的客户端在治理层声明 `chain.Operation`）、治理层
  （`Guard*`：在 resilience executor 下执行调用，executor 的构造/使用/关闭全在
  层内——只有被治理的 RPC 类客户端有；bigcache 的进程内缓存没有）、适配层
  （`Raw*`：丢掉库不收的 ctx，做线上调用）。三条规矩：(1) 对客户端级链，`Release` 逐层拆链：
  每层先释放自己的资源再拆下一层，只有适配层关闭实例；外壳的 `Close`（即 gs
  destroy 回调）就是链头的 `Release()`。per-call 链（cassandra 的 query/batch
  链）没有 `Release()` 也没有链头：各层不持有调用之外的资源，共享的 executor 和
  session 由外壳的 `Close` 直接关闭；(2) 链条重组走包裹链头——`c.Inner = myLayer{c.Inner}`，
  层改写的 key 正是身份层声明的，治理照常保护下层；(3) per-delivery 的消费
  路径不上链：其流水线（提取 trace → 声明 → 进 executor 执行）与链条由外向
  内的组合方向相反，保留在外壳上的融合 wrapper。三种已验证形状：平铺命令面
  （nats、mail）、链条挂在每条查询上的 builder（cassandra，per-call 链，无 `Release`）、
  工厂/注册表实体 + per-producer 链（rocketmq）；bean 原先是裸客户端 + 包级
  `sync.Map` 守卫注册表的（kafka、rabbitmq），包装实体把两者一并取代。若库
  交付的是接口或 hook（gorm、mongodb、redigo、neo4j、pulsar、
  mqtt），则不掏——包装交付的接口本身就是本模式的缝。
- **消息驱动的约定。** 每个 publisher 一个 producer，每个 subscriber 一个 push consumer。
  handler 出错后的投递语义由各协议能力决定：rabbitmq、pulsar、rocketmq 由 broker nack 重投；
  kafka 走 consumer group 位点（只提交连续成功前缀，失败 record 及其后同分区已处理的 record
  在下次 rebalance/重启时重投）；核心 NATS 与 MQTT
  没有应用层 nack（MQTT 5 自动 ack），拒绝或 handler 出错只记日志、消息即丢，需要重试时由 handler 自理。
- **进程级 driver bean 服务每一个实例。** 因为 `Driver` bean 是进程级的，自定义 driver 委托给内置
  默认 driver 才能保住每实例行为。封装本身即进程级的库（一个进程一个 client）会让该 starter 变成
  单实例，覆盖多实例的默认。
- **声明式 client 靠代码生成，不靠运行时反射。**
- **resilience 包在负载均衡之外。** 包在里面会让重试复用负载均衡器已经选中的端点，所以 round-tripper
  坐在 `Pool` 之外，每次重试重新挑选。
- **client 的归属按后端划分。** store 不暴露共享 client 的后端，自己持有并在 destroy 时关闭自己的
  client；复用应用 client 的后端不关任何东西。
- **每个后端把共享的 TTL 旋钮适配成自己 store 接受的形式。**
- **无状态 client 既不注册 health indicator 也不注册 destroy 钩子。** 不持有连接的 client 没有可
  探测项，也没有可关闭的东西。
- **driver 的契约是一个签名。** `CreateClient(ctx context.Context, name string, config Config,
  center *outbound.Runtime) (T, error)`,`T` 是**模块导出的客户端类型**——有包装体返回包装体,没有则返回裸类型。
  通常它是客户端;某模块的配置项产出物不是客户端对象时,返回自己的导出资源类型并带 `Close()`,starter 把这个 `Close`
  注册为 bean 的 destroy 钩子,而不是在 `T` 旁边再单独返回一个关闭函数(http-client 返回 `*Transport`,
  即装配好的 `http.RoundTripper`,`Close` 释放它的发现 watch 与 resilience executor)。
  实例名总是跟在 ctx 之后、Config 之前;driver 自己决定要不要用它,它永远不属于 `Config`。
  driver 只做构建:不做注册,不做探针(ping/health 归 starter 构造函数),返回**身份完整**的类型,绝不返回残缺体。
- **`Config` 是用户在 properties 里写的,`Center` 是容器提供的。** 一个声明、一个注入——别把容器
  bean 塞进 `Config` 字段。`*outbound.Runtime` 是容器交给 client 的那一个对象:它暴露 `Resilience *resilience.Manager` /
  `LoadBalance *loadbalance.Manager` / `ClientFault *clientfault.Manager` / `Directory *discovery.Manager`
  (driver 用 `Get` 按 label 解析后端的目录),外加 `ExecutorFor(system, label, picker, def) chain.Executor`。
  服务端 driver 改收 `*inbound.Runtime`:`Admission`、`ServerFault`、`InboundFor(system, label)`。
  **`Resilience` 必填**:`ExecutorFor` 对 nil manager 直接 panic,所以手搓的 client(example、测试)也必须提供一个——
  容器始终提供,不存在 unmanaged/仅观测的兜底路径。
- **构造是一期、在构造函数里完成——没有 `Init` 钩子。** `NewClient(raw, instanceName, serviceName,
  center)` 定身份、装 observe 层(observe 属「客户端是什么」,不需要外部输入)、经 `center` 装治理,
  全部在返回前完成。初始化 = 对象存在后立刻要做的事,与创建是同一件事。探测(直接 `c.client.Ping()`
  走裸 client,不为它包一个方法)在装配之后;探测失败时构造函数必须释放刚装上的治理。
- **类型硬化:默认不提供回到裸实例的访问器。** 裸 client 作未导出字段时,`NewClient` 是唯一构造入口,再给一个导出的
  `Raw()` 等于开一个静默绕过 observe + 治理的洞。唯一的例外是 wrapper 驱动、手写 API 的 starter(`starter-mongodb`、
  `starter-neo4j`):手写面盖不住整个驱动,所以提供 `Raw()` 逃生口,README 写明走它的调用既不治理也不观测。
  逃生口要调用方显式写出来才算数:`rows.Raw().Next()` 是逃生,`rows.Next(ctx)` 不是。`starter-iotdb` 的 `Rows` 是同一口径的
  另一种写法:它内嵌 `*client.SessionDataSet`,只为提升不发 RPC 的取值方法,自己治理过的 `Next`/`Close` 遮住内嵌的同名方法,
  逃生口就是那个内嵌字段(`rows.SessionDataSet.Next()`)。
- **内嵌还是未导出字段——按插桩装在哪决定。** *插桩在包装体自己的方法里* → 把被包装物作**未导出字段**
  并把被包装 API 写全;*插桩在被包装对象内部*(库的 hook / transport / monitor / interceptor /
  connector)→ 包装体只是持有者,那就**内嵌**,零转发。两个方向的代价都真实,按实现分、不追求统一:
  内嵌 = 上游库加方法时静默不可达(具体类型无法像接口那样写编译期断言兜住);未导出字段 = 样板与被包装
  类型的方法数成正比。已知坑:冗余内嵌会遮蔽(同时内嵌 `*T` 与 `T` 自己也内嵌的 `*S`,`*S` 在更浅深度胜出;
  字段已导出时手写 `&Wrapper{T: raw}` 会让更浅那条为 nil → 访问即 panic)。
- **driver bean 靠 Config 字段按实例选择。** 条目里的 `driver` key 绑定到
  `Config.Driver`(一律 `${driver:=}`:必填、默认空串),构造函数的 driver 参数是
  `gs.TagArg(c.Driver)`。starter 无条件注册内置的 `DefaultDriver` bean,所以空值表示容器中
  唯一的 `Driver` bean —— 仅当只有内置默认时成立。应用再贡献一个 `Driver` bean 后,留空即
  歧义报错并列出候选:容器绝不替用户挑,所以该应用要给自己的 bean 起名
  (`gs.Provide(...).Name("corp")`),再用配置选用它 —— 写一次 `spring.<组件>.default-driver=corp`
  (§2.2),或只在经它装配的实例上写 `driver=corp`。配了 bean 名但找不到则启动失败。
  一句话:模块注册自己的实现,配置选用哪一个。
- **需要治理的 client 注入**必填**的 `*outbound.Runtime`。** import `go-spring.org/cloud/governance/dataplane/outbound`
  (任一 client starter 的 import 已经带进来),按类型注入**必填**的 `*outbound.Runtime`(不写 `"?"` /
  `IndexArg`),再读 `rt.Resilience` / `rt.ClientFault` / `rt.LoadBalance` / `rt.Directory`。server starter 对
  `*inbound.Runtime` 同理。关治理是
  发布一份什么都不配的文档(仍带一个 `spring.governance.*` 键),不是 bean 不存在;写可空会把「忘 import」变成静默降级。`?` 只保留给
  两类:**0..N 集合**(`[]*health.Indicator`、`Registries`、`Jobs`、`map[string]discovery.Discovery` 等,
  `?` = 空集合合法,否则报 `no beans collected`)与 **0..1 有默认值**(`traffic.Propagator`、
  `ratelimit.Limiter`、gorm `disc`,nil 是有意义状态)。`gs.IndexArg` 必须两参:去可空写
  `gs.IndexArg(N, gs.TagArg(""))`(`gs.IndexArg(N)` 编译不过)。
- **多实例 health indicator 的 `.Name` 跨 starter 全局唯一。** 提供成 `.Name(模块前缀 + ":" + name)`
  (如 `"mongodb:" + name`)。通用规则:凡 `.As[共享接口]()` 的 bean,其 Name 必须跨 starter 唯一,
  最轻做法是模块前缀。
- **dubbo 不再有配置模型(2026-12-08)。** `starter-dubbo` 是纯 server 库:`Config{addr, name, protocol}`;注册中心、consumer 引用等全部是应用传给 `NewServer` 或自己 client 的 dubbo-go 原生 option。原先的 `*Instance` 配置树、`RegisterService` / `RegisterReference` helper 与 consumer 封装均已删除。
- **dubbo 恢复配置模型(2026-12-13),取代上一条。** `starter-dubbo` 重新持有一个进程级 instance:`spring.dubbo.global.config-file` 指向原生 `dubbogo.yaml`,其 `dubbo:` 块直接反序列化进 dubbo-go 的 `InstanceOptions`——文件是应用身份与 RPC 级配置的唯一持有者;每个 `spring.dubbo.server.<name>` 条目(`addr`、`protocol` 必填)贡献一个以条目命名的 `gs.Server` bean。以条目命名的 `Server` bean(见 §2.1)注入导出的 `*Assembly`(私有 instance bundle 之后的单方法类型),通过 `Assembly.NewServer(name, c)` 构建 server,并在 `Instance.Native` 上注册服务;starter 同时提供进程级 `*client.Client` 供 typed reference 使用。标准之外的原生 `server.Option` 走同一个 `Assembly.NewServer(name, c, opts...)`。
- **不开监听器。** WebSocket starter 贡献一个 `*websocket.Upgrader` /
  `*websocket.AcceptOptions`;应用在已有的 HTTP server 上升级连接。这正是 WebSocket
  独立于 server 形态的原因。
- **bean 类型就是接缝。** 在同一能力的两种实现间切换只需改一行 blank import,详见
  §3 的共用前缀规则。
- **filter 或中间件提供的是一个包好的 mux。** 框架在 `OnMissingBean` 下安装默认的
  `*gs.HttpServeMux`，所以 filter 或中间件通过提供一个把它包住的 mux 来贡献自己。
- **JWT 校验器绝不接受用 HMAC 校验非对称密钥来源。**
- **session cookie 永远带 HttpOnly**，没有开关。
- **编译型 Go 没有可刷新的脚本 bean 文化。** 进程内的动态逻辑归中间件、CEL 或 WASM，所以 Lua
  filter starter 是网关边缘的工具，而非通用组件。

### 2.3 全局 / 基础设施类

`otel`(可观测核心)、`pprof`(诊断)、`actuator`(运维探针与内省)与 `admin-ui`(管理看板)安装进程级设施或独立的运维端口。

- **`starter-otel`** 构建共享的 Tracer/Meter provider 并注册为 OTel 全局;client 类
  starter 针对这些全局埋点,otel 缺席时这些 hook 是 no-op(零配置、可选启用)。
- **`starter-pprof`** 在**独立**端口跑一个专用 HTTP server 暴露运行时 profile,刻意
  与应用主端口隔开。
- **`starter-actuator`** 在独立运维端口暴露 K8s 探针(`/healthz`、`/readyz`、`/startupz`)与 `/info` 等内省端点,并挂载其它组件贡献的 `endpoint.Endpoint`(如 otel 的 `/metrics`);它是 `gs.Server`,同样等就绪屏障后再服务。
- **`starter-admin-ui`** 自持独立的管理看板端口,定时轮询一组 actuator 实例并渲染聚合状态;它是 `gs.Server`,同样等就绪屏障后再服务。
- **`starter-governance-sentinel`** 只贡献一个 `ratelimit.Provider` bean，导出限流算法
  `sentinel:flow`，在规则里用 `limiter: sentinel:flow` 选中；它是算法，不分入站出站。
  无端口、无自有 key;文件规则源由 `cloud/governance/controlplane/source` 的
  `FileSource` 提供,nacos/etcd 两个远端源各自成 starter(`starter-governance-nacos` / `starter-governance-etcd`)。
- **全局 starter 在 `gs.Module` 装配期安装自己的全局设施，并通过 `gs.RegisterStopper` 拆除。**
  装配在任何 bean 构造函数之前运行；stopper 在所有 server 停止、容器关闭之后运行。
- **读优化的快照模式：单写者加一把 RWMutex。** 处理函数拷贝快照，绝不在处理过程中阻塞等待实时工作。
- **每次后台扫描的 ctx 上限为自己那一轮的间隔**，这样卡住的目标不会让连续两轮扫描重叠。

### 2.4 配置 Provider 类(远程配置中心)

`starter-config-nacos`、`starter-config-etcd`、`starter-config-consul` 把远程配置
中心(Nacos / etcd / Consul KV)接入应用,使其能在启动时从中加载配置、运行时热更新。

- **按角色拆,不按后端拆。** Nacos、Consul、etcd 都是**双能力**后端 —— 既做配置也做
  服务发现。这两者在 Go-Spring 里是不同的接入点,因此落在不同 starter:**config**
  角色是配置 Provider 类 starter(本形态);**discovery** 角色走 client 侧
  (`cloud/discovery`,§3)或框架原生。配置 Provider 类
  starter 只做 config 角色,别的都不做。命名对标 Spring Cloud Alibaba
  (`nacos-config` vs `nacos-discovery`)。
- **它注册的是 provider;另外贡献一个 `refresh.Reporter` bean 给 `/refresh`,
  这是它唯一的 bean。** 接缝是 `init()` 里的 `conf.RegisterProvider(name, p)`,不是
  `gs.Provide`。除这个 reporter 外配置 Provider 类 starter 不产生可注入的 bean;应用
  只需 blank import。这也是它没有 `config.go`(主体是 `starter.go` 加 `watch.go`)的原因。要注册控制器
  对象本身,不能注册 `ctrl.Load` 这个方法值:运行时持有注册进去的 provider,并在退出时
  调用它的 `Close` —— 这是它握住 watcher 和 listener 的唯一把手。
- **Close 停掉 Load 起的东西,下一次 Load 重新武装。** `Load` 在启动时和每次 refresh
  都会跑,`Close` 每个应用实例只跑一次;而一个进程可以先后跑多个实例(`gs.RunTest`)。
  因此 `Close` 取消控制器的 watch 代次、丢弃缓存的 client 和去重集合,下一次 `Load`
  从头重建。别让 `Close` 留下下一次 `Load` 会信以为真的状态。
- **provider 在容器存在之前运行。** `spring.config.import=`
  `[optional:]<name>:<host>:<port>/<key>?<query>` 会在 `AppConfig.Refresh` 阶段
  调用 provider,此时任何 bean 都还没装配。因此它拿不到 client bean —— 只能从 source
  串自建 client,并按连接维度缓存该 client,避免每次 refresh 泄漏 goroutine。连接参数
  (鉴权、namespace、format……)来自 source 的 query 串,而非绑定的 `Config`。
- **变更监听必须无条件注册,不被 `optional` 的提前 return 跳过。** 否则应用在 key
  尚不存在时启动就永远不注册 watch,后续 publish 也永不触发刷新。能以读到的版本号做
  种子的后端(consul、etcd)先读后注册,用版本号封住读与注册之间的变更;其余后端先注册
  后读。监听器按 `(client, key)` 去重。
- **启动期区分「拉取失败」和「不存在或为空」,`optional` 只豁免后者。** 连不上后端、
  鉴权失败、超时、服务端报错都是拉取失败,无论 import 是否 `optional:` 一律启动失败;
  只有后端明确回答对象不存在,或读到的内容为空,`optional:` 才跳过并继续启动。理由:
  配置本来存在、只是当前拉不到时,当成空启动会让应用带着默认值跑,故障被推迟到启动之后
  才暴露。后端 SDK 把两类原因折叠成同一个错误或同一个空结果时(例如 agollo 的
  `MustStart`),adapter 要再问后端一次把它们分开。
- **热更新复用框架刷新,经进程级门面 `gs.RefreshProperties(ctx)`。** 控制器不再是
  bean:远端变更时监听器直接调用 `gs.RefreshProperties(ctx)`(由最近一次 `Start` 的
  app 挂载的包级门面,供容器外的 watch goroutine 使用,无需依赖注入)。该调用
  重新加载所有配置源(重跑 provider),并通过 `gs_dync` 的两阶段原子提交重新绑定
  所有 `gs.Dync[T]` 字段;app 启动前门面返回错误,提前触发是安全的 no-op。
  把需要热更新的 key 绑到 `gs.Dync[T]`。
- **内容解析复用核心 reader。** 用 `spring/conf/reader/{prop,yaml,toml,json}` 的
  `Read` 函数(按 `format` query 参数选择)解析远端字节,`flatten.Flatten` 后返回
  `map[string]string`。

### 2.5 聚合 / profile 类 starter(公司基线)

聚合 starter 把 go-spring 再基线到一家组织的约定上 —— **组合**既有 starter 并给默认,
**绝不重新实现**。`starter-luohua` 是参考。它区别于其它原型:导入并接线多个既有 starter,
而非一个第三方 —— single-concern 依然成立:它接的"第三方"是**公司基线**(身份、wire 词表、
错误词表、标准 driver)。

- **只走公开缝,绝无私有路径。** 它提供的每个默认 —— 一个 `security.TokenValidator` bean、
  一个 `i18n.MessageSource` 词表、一个注册的 driver、一个 log ctx 钩子 —— 都经该能力既有的
  公开缝 (ARCHITECTURE §5:内置实现走同样的缝)。若某聚合默认必须走私有路径才生效,错的是缝,不是默认。
- **默认一律让步。** 公司默认用 `gs.Provide` + `gs.OnMissingBean` / 配置门控提供,app 自带身份 /
  词表 / driver 时优先;聚合 starter 不裁决(driver 属于配置选用那一类:公司 bean 要具名,由配置决定 —— 公司基线里一句 `spring.<family>.default-driver=corp` 一次性作用于全部条目,条目自己的 `driver` 可覆盖;没有 `default-driver` 的家族逐条目写)。
- **独有前缀、按配置装配。** 绑在自己的 `${spring.<name>}` 前缀下(如 `spring.luohua`);
  用 `gs.OnProperty` 前缀武装,能力开关在内。导入即 inert,配置才生效。
- **主体是一组 `gs.Module` + `Register*`。** 每个能力一个 `gs.Module`(绑配置 → 给默认 / 覆盖)
  或一个 `init()` 里的 driver-registry 注册。
- **一关切一文件。** 身份 / 传播 / 可观测 / driver / i18n 各居一文件,按关切命名(同 §2.2 client 骨架)。

## 3. 横切约束

- **配置前缀按能力家族划分。** 独立的客户端 starter 用自己的 `${spring.<name>}` 前缀
  （`spring.redis` 对应 Redis 客户端）。同一能力家族有多个可互换实现时，共用一个前缀、由
  条目里的 `backend` 字段判别：`spring.lock.<name>.backend=redis`、
  `spring.messaging.consumer.<name>.backend=kafka|nats|rabbitmq|rocketmq|pulsar|mqtt`（生产者侧同形，前缀为
  `spring.messaging.publisher.<name>`）。
  starter 用 `conf.BindByBackend` 只认领自己的条目，因此多个实现同时导入也是安全的，
  配置 key 本身就是技术选型的显式声明。
- **能力各自选型，不存在平台 profile。** 一个平台（Nacos、Polaris、Consul、etcd、
  Kubernetes……）不是一个配置单位。配置 provider、注册/发现后端、治理规则源是三张
  独立的能力表，同一个应用可以分别指向不同平台（`spring.config.import=nacos:...`、
  `spring.discovery.<name>.backend=consul`、
  `spring.governance.source.backend=etcd`）。不要新增 `platform=<name>` 开关
  （或等价的 profile）把选择变成原子的：各平台能力并不对称（Apollo 只有配置、
  Kubernetes 没有注册写侧、Istio 没有配置中心），这种 profile 要么在说谎，要么
  不断堆积平台特例。公司基线聚合 starter（§2.5）可以跨能力提供默认，但每个能力
  仍走自己的表/前缀、且可被逐能力覆盖——不能退化成原子平台选择。
- **平台只是 config / registry / 规则文档存储，不是 L7 治理翻译器。** 平台只做它
  拥有的部分：配置、服务注册/发现、以及存放框架自己的治理规则文档。不要把平台的
  L7 策略模型（Polaris 的路由/限流/熔断规则、Sentinel 流控规则、Istio/mesh 路由
  策略）翻译成 Go-Spring 规则：前者治理的是平台或代理层的服务间流量，后者治理的是
  进程内客户端发出的调用（Redis、MySQL、HTTP/gRPC client、消息）。互相翻译会产生
  双重治理，并丢掉无法映射的语义。有 sidecar/mesh 时，下文的 mesh 规则已把发现/
  负载均衡交给它——L7 也留在那里。框架原生的集成（RPC 框架里的 Polaris SDK、
  Sentinel 自己的 starter）留在该框架或应用侧，不在 `cloud/governance` 里变成
  翻译层。
- **框架读的键一律在 `spring.` 下 —— 只有一个登记豁免。** 由 starter、`cloud/` 包或
  gs 核心绑定的键都带 `spring.` 根（`spring.messaging.*`、
  `spring.actuator.podinfo.labels-path`、`spring.profiles.active`）。**应用自己加的
  字段不带**：它用应用自己选的前缀，绝不用 `spring.` —— `spring.` 的含义是"这个键由
  框架定义",所以 starter 写进来才算名正言顺,应用写进来则是在冒用它没有的权限。
  唯一豁免是 `logging.*`：它由 `gs_app` 在容器 refresh **之前**读取,而一个要等装配
  完成后才生效的日志系统没法报告装配失败,所以它保留自己的顶层根。它是
  `scripts/check-config-namespace.sh` 的 `ALLOW_ROOTS` 里唯一一项;新增一项必须是有意
  为之,并同时登记在该脚本与本文件。从环境变量导出的键（`GS_POD_NAME` -> `pod.name`）
  根本不是配置键,不在本规则范围内。
- **fail-fast 优先于静默默认。** 必填输入(地址、凭证、模式相关字段)在启动时以明确的
  `errutil.Explain` 消息校验失败，而不是静默回退到只能半工作的默认值。
- **starter 暴露的键必须由 starter 自己兑现。** 底层驱动忽略请求 context 或没有映射某个超时配置时，
  由 starter 补齐保证，而不是把键写成无效果：驱动自己有对应旋钮时就静态映射过去
  （`connect-timeout` → gocql `ClusterConfig.ConnectTimeout`）；驱动调用无法取消时，用 starter 自己的
  墙钟限定（调用放后台，到期即返回；文档写明底层调用会继续跑到它自己的超时）。超时或探活迟返、
  配置键不生效，都是 bug。
- **默认配置由我们保证有效；用户显式写冲突由用户负责。** 不写任何配置时，starter 的默认值对每个
  条目都必须有效。底层库把对象登记在进程级命名空间时（goframe http/ws 的 `g.Server(name)`），默认名
  从族和条目派生（`goframe-http.<entry>`），两个不写名字的条目不会塌成同一个对象；用户显式配置的
  同名/冲突不做额外校验。
- **写默认不重试，除非显式声明幂等。** 适配器默认给写和 batch 标 `resilience.NoRetry`；只有只读调用
  和调用方显式标记幂等的调用保留配置的重试策略。CAS 永不重试——重复 CAS 可能把已经生效的写报成
  `applied=false`。适配器暴露的幂等开关必须真正控制治理层重试决策，不能只设一个驱动从不读取的字段。
- **生产能力是封装的一部分。** 健康/就绪检查、启动期连接校验、TLS、destroy 回调都被视为
  starter 必须提供的能力,而非可选附加项。其中两项各带一个每实例开关:启动期连通性
  探测(`ping`,默认关,未就绪的后端不该阻塞启动)与 health indicator(`health`,默认开)。
  health indicator 是给"有外部依赖可探测"的组件用的;纯进程内、无可探测项的组件
  (bigcache)不贡献 indicator——一个不可能失败的探针,在 AND 聚合的 readiness 里是个
  恒真项,不携带任何信号。TLS 是一个嵌套的 `TLSConfig`
  (`enabled` + cert/key/CA),默认关闭。
  - **自己持有到远端连接、或自己监听端口的 starter，要提供共享的 `tls` 块（2026-12-31；监听侧 2027-01-01 起）。** 私有 CA、
    客户端证书、审计要求在生产里都是很常见的。如果没有这个块，那么唯一的出路就是
    不用 starter 的 client、自己再拼一个，跟着这个 client 走的 resilience、指标和
    token 附加也就一起丢了。如果 SDK 只认它自己的 TLS 选项，那么就在一个地方把 `tls`
    块映射进去，这样即使 SDK 的叫法变了，我们的配置键也不用变。如果 TLS 不归我们
    配置，那么这条规则管不到那里。这样的情况有四种：连接用的是别的 starter 的
    client、连接走的是 kubeconfig、整条连接通过一个键交给了框架自己的配置文件
    （trpc、dubbo、go-zero rest）、SDK 本身就没有 TLS。遇到这四种情况，就在 USAGE
    里写明，而不是让读的人自己去发现。已经用自己的一套键来暴露 TLS 的 starter，这条
    规则不去迁它们。检查的时候，可以先列出自己的代码里没有出现过
    `security.TLSConfig` 的 starter，再逐个确认每一个要么属于上面四种情况，要么属于
    已有自己一套键的那一类。监听侧唯一的例外是 pprof（2027-01-01 定）：它不提供 `tls`
    块，同样在它的 USAGE 里写明。
- **现阶段容忍重复优先于过早抽象。** 公共能力(health、TLS、fail-fast)刻意在每个模块
  各写一份,而不抽到公共包。后续可能有统一收敛的一轮重构;在那之前不要建跨 starter 的
  helper 包。判据是 helper 的**性质**,不是谁在用它:`cloud/governance/controlplane/source.Parse`(规则文档
  解析器)被 file/etcd/nacos 三个源共享,放进了它产出模型所在的 `cloud/governance/controlplane/source`
  —— 这是 `cloud/` 唯一一处 `spring` 依赖,可以接受,因为文档格式本就是框架自己的。
- **优先用框架自带的注册与发现;没有的才考虑统一。** 默认使用每个框架**自己**的
  注册与发现机制,而不是在其之上硬套一层 Go-Spring 抽象。只有对**本身没有原生机制**
  的传输层,才**考虑**由 Go-Spring 提供统一能力。原因:各 RPC 框架各自带一套互不
  兼容的注册抽象(kitex 的 `registry.Registry`、kratos 的 `registry.Registrar`、
  dubbo-go 的 config-only registries、go-zero 的 `discov.EtcdConf`……),再加一层
  Go-Spring `Registry` 只会变成把我们的抽象翻译进各框架抽象的**第二层胶水**——正是
  这层耦合让"统一"变成净亏损。截至 2026-07-18 的评估:
  - *有原生注册+发现,用它们的(opt-in):* `kitex`(`kitex-contrib/registry-etcd`)、
    `kratos`(`kratos.Registrar`)、`go-zero`(`discov.EtcdConf`)、`goframe`(`gsvc`)、
    `dubbo`(config registries)、`trpc`(naming 插件)。2026-12-08 起这些 starter 都不再
    代为接线——应用把各框架自己的注册 option 传给 `NewServer`。
  - *无原生 provider 注册,有真实需求时才是候选:* 裸 gRPC(`starter-grpc`)、
    Apache Thrift(`starter-thrift`)、纯 HTTP web(gin/echo/hertz)。只有这些才值得
    做 Go-Spring 注册 seam,且要等具体需求落地。
- **client 侧发现已统一,provider 注册不统一。** client 类 starter 可通过
  `cloud/discovery`(由 driver 的 dialer 钩子构建 `Loader`)把 `ServiceName`
  解析成实时端点,这对各基础设施客户端是通用的。RPC 的 **provider** 注册按上述原则
  保持框架原生。`ServiceName` 为空时 client 按地址直连,行为不变。各框架原生注册进
  consul/etcd/nacos/zookeeper/polaris 的示例见 `starter/*/examples/` 下的
  `naming-*` 与 `discovery-*`。
- **服务网格模式是一个寻址决策,由组合根解析一次。** 注入 sidecar
  (Istio/Envoy、Linkerd)后它已负责发现与负载均衡,应用自带的再叠加就会双重负载
  均衡,并让拓扑/离群逻辑错乱。进程级开关(`mesh.Enabled`,默认按 sidecar 环境变量
  自动探测;`GS_MESH_MODE` on/off/auto 可覆盖)只在 `Runtime.UsesDiscovery` 里查询;每个
  client entry 在构造期只问一个问题 `Runtime.UsesDiscovery(serviceName)`,然后走
  发现分支或直连分支。mesh 优先:配置了 `service-name` 会被忽略而不是报错,entry
  直接拨自己的稳定地址(ClusterDNS 名、固定 endpoint 或托管库地址)。discovery 与
  loadbalance 栈本身(`discovery.NewResolver`、各 discovery 后端、`loadbalance`)
  零 mesh 引用;内层 resolver/pool helper 只会在发现分支上运行。关掉开关即恢复完整
  的客户端行为。
- **实例级注册按 starter 各自提供;RPC 框架 provider 注册仍不统一。** 别把两种
  "注册"混为一谈。(1)把**本进程**注册进外部注册中心
  (Nacos/Consul/Eureka/ZooKeeper)-- 即 Spring Cloud `@EnableDiscoveryClient` 的方向
  -- 是与传输无关的通用能力。它的发布生命周期住在 `cloud/discovery`:`Server` 是
  唯一那个导出 `gs.Server`、统摄所有已配置中心的东西;每个
  `starter-discovery-<backend>`(etcd/nacos/consul/zookeeper)贡献一个 `Registry`
  -- 与它自己那个中心对话的协议适配器。换后端就是换 starter。
  所有 discovery starter 共守一条规则:**Register 必须自续约**
  (TTL、心跳或临时节点),correctness 绝不依赖 `Deregister` 被调用 -- 进程若崩溃
  (SIGKILL、OOM)未及注销,注册中心也须在保活静默后自行摘除;`Deregister` 只是干净
  停机时的快捷路径。(2)注册某 RPC 框架的**服务**仍按上一条保持框架原生。纯 Kubernetes
  下两者都不需要 -- 平台已把每个 Pod 注册在 Service 之后(用 `starter-discovery-k8s`
  去发现);实例级注册是给虚机 / 裸机 / 混合部署用的。注册核心属全局 /
  基础设施形态(§2.3):导出一个 `gs.Server`,应用就绪后注册、`PreStop` 时注销,使滚动
  重启无损。
- **可观测遵循"中心定义、边缘桥接"。** client 侧 starter 根本不上报:它把每个操作**声明**给
  框架唯一的发射点(下一条)。真正上报的组件走 OTel 全局;把库的内部日志桥接进 go-spring
  `log` 的组件走 `SetLogger` 钩子,且必须同时补一个 go-spring `FileLogger` sink,
  否则会丢掉 console 输出。
- **仪器集是共享的,观测不是。** 组件解析仪器**每进程一次**,不是每实例一次:OTel SDK 按
  name/description/unit/kind 给仪器建索引,之后每次创建都拿回第一份,所以重复创建是个空操作,
  且会静默保留第一份的描述。因此风险不在**重复创建**,而在**注册**。
  - *注册归属持有该值的那个人。* 实例为共享的 observable gauge 注册自己那一份观测,由 observer
    在 `PreStop` 统一反注册(早于实例销毁);进程级的值由组件自己注册一次。注册若被别处持有,它就会
    活得比值更久 —— 上报一个已死的实例,并把它钉住不放。
  - *gauge 要注册,不要用创建期回调创建。* `metric.WithInt64Callback` 只对某个 descriptor 的
    **第一次**创建生效,之后每一次都被丢弃且不报错。它只在「每进程恰好创建一次」时才正确,而
    这个条件在调用点看不出来,违反它的表现是**少一条 series**,不是启动失败。`RegisterCallback`
    既可叠加又可撤销。
  - *同名即同一 descriptor。* name、description、unit 每次创建都必须一致,否则后一次连同它的
    描述一起被忽略。尚存的不一致是**登记,不是许可** —— 见 `scripts/check-observability.sh`
    的 `KNOWN_MULTI_DESC`:RPC 服务端族(未迁移)与 HTTP 服务端族(见 §3),以及
    `messaging.client.connection.state_changes`(三个后端把 system 名写进了描述)。
  - *tracer 永不缓存*在结构体字段或包级变量里:被捕获的 `otel.Tracer` 在全局 provider 被重新
    设置之后就停止转发。到使用点现取。
  - *仪器集里的状态最多是成员关系* —— 哪些实例还活着 —— 绝不是测量数据。一个缓冲数据的共享
    observer 就是一个无人能界定边界的全局数据存储。
- **观测是两层 —— 那是数据粒度,不是第二个发射点。** 一次逻辑调用产出**调用级**记录
  （总耗时 = 尝试 + 退避、最终状态、尝试次数）与每次下游尝试的**尝试级**记录（下游自己那次
  花了多久）。两者量的不是一回事:下游耗时是**下游的属性**,退避是**我们策略的属性**,混起来
  会得出"调大退避 → 下游变慢"的荒谬结论。首次就成功的调用两层数值相等 —— 那是**两个语义**,
  不是重复。**被重试抹掉的错误绝不记为 error**（OTel 明文规则）:调用报的是最终状态。
- **组件可观测遵循同一条规则:同类型 → 同名、同型、同齐整,且名字取能力不取实现**
  （`db.client.operation.duration`,绝不是 `redis.command.duration`）。框架现在有**唯一
  一个发射点**,落在 resilience 链上;client 侧 starter 靠**声明**每个操作是什么来喂它
  （唯一的例外是上面那个进程内组件,它自己发射）。
  client starter 声明一个 `chain.Operation`（用 `chain.DBOp` / `chain.MessagingOp` /
  `chain.HTTPOp` 构造，或直接写字面量），带上操作的 `Name`、`Metric` 前缀
  （`db.client`、`messaging.client`）、有界的 `Attrs`、无界的 `Detail` 与 `LogTag`，
  再把调用路由进 resilience executor。观测层
  （`cloud/observability/attrs/client.go` 的 `wrappedClientExecutor.Execute`,
  由治理中心组装在 executor 外面）就按这份
  声明发射:调用 span、`<prefix>.operation.duration`（调用级,含重试与退避）、
  `<prefix>.attempt.duration`（尝试级,下游自己那次花了多久）、
  `<prefix>.active_requests`（在途调用）、永远开启的 `resilience.client.calls{status}`,
  以及每调用一行访问日志。
  - **发射点在重试循环之外**,所以尝试层只有指标、没有 span —— 在那个位置开不出 per-attempt
    的 span。这是刻意的取舍,不是缺口。
  - **关掉治理不等于关掉观测。** center 对**透传 handle 也套**观测层,所以
    一份惰性文档(什么都不配)保留全部 span、指标与访问日志,只丢掉保护。
  - **两个互不依赖的观测面。** 请求面（各 observe 包）只记录单次调用的结果，从不读取治理状态；
    每个治理器官在自己的包里通过 observable 仪器发布自己的状态（breaker、限流预算、bulkhead）。
    两者只在**一处**组装:运行时组合根（`Runtime.ExecutorFor` / `Runtime.InboundFor`），
    它叠出 `fault(observe(resilience))`，不存在跨层状态契约。
  - **`Attrs` 必须有界**:这里的每个属性都会同时变成 metric label、span 属性和日志字段,
    无界的值（缓存键、主题名）会把序列撑爆。**`Detail` 可以无界** —— 键、语句、URL 路径、
    主题 —— 它进 span 和日志,但**永不**进 metric label。
  - **发射点在 `Execute` 入口就读 operation**,所以在 executor **内部**做的声明没有任何人
    会读到:钩子挂在 resilience round-tripper **下方**的传输层（见 `starter-s3`）要在它外面
    声明。
  - **日志分级归发射点**:失败 Warn、带 `Detail` 的成功 Debug（惰性）、不带 `Detail` 的成功 Info。
  - **重试只由治理配置**:客户端代码不能自己要求重试。重复一次会变成**第二个副作用**（而非
    第二次尝试）的调用 —— 发信、向 broker 发布、处理一条消费记录 —— 靠治理文档不给它的
    label 声明调度来保护。谁配这份文档,谁负责它声明的效果。客户端库自带内部重试且没有
    per-client 开关时,starter 在装配里把它关成一次尝试(如 `starter-s3` 把 minio-go 的包级
    `minio.MaxRetry` 设为 1),并在模块文档写明这是进程级设置及其影响。
  三条原则支撑这条规则,少一条就会走偏:
  - *完整性是发射点的义务,一次付清。* 这些信号 —— span、时长指标、在途 gauge,以及每调用
    一行访问日志 —— 以前是逐组件的清单,现在只在唯一的发射点上查一次,并对每个做了声明的
    client 成立。于是 client 侧 starter 的完整性就是它的**声明**:没声明、或把发射点已经
    拥有的信号又自建一遍（自己的 `otel.Tracer`、自己的时长/在途仪器）,才是缺陷。缺一个能
    分辨成败的结果维度仍是缺陷;发射点的那个维度就是 `status`。
  - *共同性随完整性一起挪了。* 同类型同名依然成立,但名字现在由发射点按声明的前缀产出,
    所以同族成员（同一能力背后的可互换后端）靠**声明同一个 `Metric` 前缀和同一批有界属性键**
    来取得一致。这正是「换一个后端不必重写看板、告警与查询」的由来。
  - *灵活性* —— 组件特有的键是允许的。没有任何东西仅因为「和别人不一样」而违规。
  - *分两档,因为同名只在同义时才成立。* `status`（`ok`/`error`）、`rpc.method`、
    `duration_ms` 在每个 RPC 后端里含义完全相同,所以必须同名 —— 它们是跨框架查询
    唯一能 join 的东西。而 transport 专属的状态码（`rpc.grpc.status_code`、
    `rpc.thrift.status_code`）各家取值词表不同,强行同名等于把两个含义塞进一个键,
    比不同名更糟。HTTP 同此一刀:共用的轴是 `status`,细节是
    `http.response.status_code`。
    客户端发射点同此一刀:`status` 与别处一样是 `ok`/`error`,而
    **`resilience.error_type`** 承载这次调用唯一的结果词——链路给出的判定
    （`rate_limited`、`circuit_open`、`bulkhead_full`、`retry_exceeded`、`no_endpoints`、
    `call_timeout`），或 `connect_failed` / `resource_exhausted` / `context_canceled` / `unknown`。只有成功时**不出现**,因此失败的调用
    永远可归因。把这些词放进 `status`,就是让一个键有两套词表,正是这一档要防的失败。
  - *日志必须能 join 指标。* 日志行里的身份键必须在某个属性（span 属性或 metric label）
    上同名存在,否则失败的指标落不到解释它的那行日志上。时长键（以 `_ms` 结尾）与
    `error` 是日志行自身的载荷,不是身份。这条规则针对的是**解释组件自己信号**的那行日志;
    组件的普通应用日志（写在 `log.TagAppDef` 下）不算。
  各族的键清单是机械的,落在 `scripts/check-observability.sh` 里,它就是执行面 ——
  族规列出每个成员必须有的东西,清单之外一律不管。它的各节,以及**登记而非关闭**的缺口:
  - *族* —— DB 与消息。成员**声明**（本族的 `Metric` 前缀与本族的有界属性键,经它的
    `chain.Operation`）并把调用路由进 executor（消息的 consumer 侧经 `InboundFor` +
    `MessagingServerOp`,固定 Consumer span kind）;族规查这份声明,并查它**没有**
    退回自建 span（`otel.Tracer`）或自建时长/在途仪器。消息族的 producer 侧经
    `chain.MessagingOp` 构造声明,须按方向带上 Producer span kind。RPC 族本轮**未迁移**
    —— 它的成员仍自建 span 与仪器,规则照旧。
  - *仅可观测* —— **对 executor 缝不友好**、不应被强行接入的组件,允许它们只实现可观测:
    HTTP server 族、webhook（自己发射、不走 executor）、以及完全没有 per-call 钩子的进程内组件
    （`starter-bigcache` 没有可保护的对象）。`starter-mongodb` 的驱动没有 per-command 钩子,但
    starter 用 wrapper 把每个命令送进 `chain.DBOp` 与 `ExecutorFor`,因此属于声明式 DB 族,
    不在这一批。它们不向发射点声明 operation、不把调用路由进 executor:各自持一个 observer ——
    出站 `observability.NewOperationObserver`、入站 `observability.NewServerObserver` ——
    发出与 executor 路径**完全相同**的 span、指标名、label 与访问日志,且**不接治理**
    （无限流/熔断/重试/超时/隔离）。其余一律只做可观测。checker 只归类这批成员,本轮不为其写判定规则 ——
    它们该发的信号就是发射点的词汇,在发射点那里断言。指标或 span 由第三方库发出的成员需附接入点
    证据正则登记（证据在**去注释源码**上匹配,所以删掉接线、留着注释照样失败）;
    elasticsearch（`ElasticsearchOpenTelemetry`）原先开的第三方**每调用** span 已撤 —— 它和发射点现在
    开的调用级 span 重复。第三方**非**每调用的遥测（kotel 的客户端/连接指标、第三方连接池指标）
    仍照旧保留。
  - *发射点* —— 唯一的发射点对上述齐整一次性负责,故只在那里查一次:调用 span、
    `<prefix>.operation.duration`、`<prefix>.attempt.duration`、`<prefix>.active_requests`、
    永远开启的 `resilience.client.calls{status}`、分级正确的每调用一行访问日志,以及
    `Detail` 不得进 metric label。
  - *底线段* —— 自建插桩、但没有可互换同类的组件（`gateway`）:只查完整性与
    可 join,因为共同性没有对象可绑。
  - *委托段* —— 信号完全来自共享层（`http-client`、`oauth2-client`、四个 `lock`
    后端、三个 `transaction` 后端、`scheduler` —— 它的信号在 `cloud/scheduling`、各配置源、
    discovery 后端）:查的是接线还在不在。
  - *正向清单* —— 必须被插桩的组件。这套模型靠「已经带了什么信号」反向识别成员,所以一个
    从未插桩的组件对它完全隐形;这张清单让「该做而没做」变得可见。
  - *wrapper 驱动的声明式 DB* —— `starter-mongodb` 的驱动没有 per-command 的 execute 钩子
    （只有 `CommandMonitor` 这种「只看不能拦」的观察者）,所以 starter 在命令外包一层 `GuardCall`:
    每命令声明 `chain.DBOp` 并走 `ExecutorFor`（`Raw()` 逃生口绕过治理是设计）,Cursor 的 getMore
    也入链,写命令与事务内用 `NoRetry`;dialer 只负责发现选点。
    `starter-oauth2-client` 的每次调用经 resilience 层打每调用日志（与
    `starter-http/client` 同源:走注入的 `*outbound.Runtime`,用
    `resilience.NewRoundTripper` 装两处——provider 的端点 client,以及每个 registration
    的业务 transport）。oauth2 库从 context（`oauth2.HTTPClient`）里拿到的是 provider
    的端点 client,所以 token 换取与其他调用一样受治理、有日志——2026-12-14 起;此前它
    绕过 RoundTripper、只有 span。
    kitex 与 kratos 的时长指标没有 `status` 维度,因为指标由库发出;
    `cloud/experimental/transaction` 只有 span
    （它的 `Observer` 是整条替换型缝,§1.5 已裁决保持现状,故框架不为它规定另外两种信号）;
    属性刷新漏斗（`conf.Refresh`）是唯一既出指标又记录刷新结果日志的地方 ——
    调用方只记自己的后端事件,「集群是否刷新成功」这条日志归漏斗
    （日志该由知道主题的那个模块来打）。
  - *连接状态* —— `messaging.client.connection.state_changes` 只在**客户端库提供连接状态回调**
    的成员上出现（mqtt、nats、rabbitmq）。它**不进**消息族的共同清单:对没有这种回调的库硬
    要求,只能逼出假数据。checker 持有这份登记,并在「已登记成员不再上报」或「未登记成员开始
    上报」时报错。
- **Discovery 后端在自己的缝上上报,经由自己的 observer。** 每个配置块在构造期建一个
  `discovery.Observer`(由后端名 + 块名构成),上报走它的方法（`RegisterAttempt`、
  `DeregisterAttempt`、`WeightChange`、`Synced`）,后台重注册传
  `discovery.ReasonSelfHeal`;块在 `PreStop` 里关闭 observer,连带收回它的 gauge。observer 是
  块自己持有的一层封装,所以那些 gauge 背后的状态与块同寿:同进程内两个块不会互相污染,
  测试之间也没有全局的东西要重置。要报在「首次发布」与「自愈路径」**共同经过**的漏斗上
  （etcd `publish`、zookeeper `Register` 与 `reRegisterAll` 两处、consul `upsert`）,而不是包在
  `registration.Registry` 接口外面:自愈路径根本不经过那个接口,而它恰恰是「实例还在服务、
  却已不再可被发现」的那条路径。nacos 的临时实例由 SDK 在连接恢复后自己重注册、不回调 starter,
  漏斗只在首次注册上报,`reason=self_heal` 在该后端不出现。指标与 span 的定义只在 `cloud/discovery/observe.go` 里
  有一份 —— 后端自己从不命名 instrument。本家族的**只做发现**后端
  （`starter-discovery-k8s`,集群内平台已替你把 Pod 注册好）没有这样的漏斗可报:它建同一个
  observer、在成功与失败两侧上报 `Synced`,三个注册操作一个都不产出;该例外登记在
  `scripts/check-observability.sh`(discovery 段)。
  这些操作周围的日志行归后端自己写,所以字段由各后端自己拼出来。**一行日志要能解释
  某条 discovery 指标或 span,就必须按下面这些名字、一个不少地带齐,否则 join 不上:**

  | 字段 | 取值 |
  |---|---|
  | `system` | 后端名（`etcd`、`nacos`……）—— 取自 `Observer.System()`,与该指标自身的 `system` 属性同值 |
  | `center` | 配置块名（`${spring.discovery.<name>}`）—— 取自 `Observer.Center()`。一个进程会把同一个服务注册进每一个配好的中心,没有这一维,两个集群的读数就是一条分不开的序列 |
  | `service` | 正在注册或同步的服务名 |
  | `operation` | `register` / `deregister` / `update_weight` / `sync` |
  | `reason` | `initial` / `self_heal`,仅注册时有 |
  | `status` | `ok` / `failed`,取自 `discovery.StatusOf(err)` —— 词表不是别族用的 `error`,所以这个值必须来自函数而不是手写 |
  | `error` | 错误本身,用 `log.Err` |

  消息与自有的细节(键名、采取的动作)由调用方自己补;上表只覆盖"标识这次操作"的部分,
  也就是 join 所需要的那部分。
- **活实现不进包级注册表。** `cloud/lock` 刻意不设字符串 driver 注册表（与 discovery、
  resilience 不同）：锁需要一个活的 backend 句柄，所以后端由 blank import 哪个 starter 来决定。
  更一般地，活的、由配置派生的实现绝不注册进包级 map——全局 map 在测试之间和重启之后都是错的。
- **各 starter 独立版本化，绝不互相依赖**——只有两个点名的例外：aggregator（§2.5）设计上就组合
  starter；能力 starter 可以为自己的连接适配层 import 一个 **component starter**（§1）。同一能力的
  第二个 starter 仍重写那份已验证的模式，而不是 import 它的兄弟；分布式事务的各种模式各自作为独立
  starter 发布，绝不合并成一个抽象。
- **超过两种 wire 行为就是 TLS 模式枚举。** 当一个协议多于两种 wire 行为（SMTP：STARTTLS /
  隐式 TLS / 明文）时，TLS 配置是一个模式枚举，而不是生态惯用的 `enabled` 加证书对。
- **唯一可用的探针带副作用时就不发启动探针。** 当只有一个真实 POST 可作探针时，干脆不发探针——
  启动期打一次垃圾调用比首次发送报错更糟。
- **聚合结构体用字段级 `value:"..."` tag 绑定**，绝不用 `gs.TagArg("${prefix}")`。
- **`gs.Server` bean 必须显式 `.Name(...)`**——容器不注册默认 server;多个 server bean 以(名字,类型)为键,不命名会撞键。
- **`gs.Dync[map]` 的默认值必须为空**，绝不能是非空 map 字面量。
- **能用标准库自己拿下的小协议，就不用依赖一个休眠的 SDK**；当官方对端服务需要繁重编排时，提供一个
  自包含的 mock-server example。
- **零依赖的能力包只暴露朴素的 Observer / 回调接缝。** `cloud/` 能力包不得依赖具体后端；OTel span
  辅助函数留在 starter 层，而不是中立底座。
- **能力的默认内存 store 走 `gs.OnMissingBean`**，于是持久化 store 的 starter 可为所有消费方替换它，
  业务代码无需改动。
- **结构体字段名不允许是光杆通用词**(`name`、`service`、`key` 这类),尤其当同一 struct 里存在近义兄弟
  字段时——必须自带语义方向。全仓 starter 统一词汇:实例名(instances map 的 key)→ `instanceName`;
  派生出的治理标签(`label.ServiceLabel(...)` 的结果)→ `serviceLabel`。`serviceName` 保持不动——
  它镜像配置键 `service-name`,属配置字段命名,不进这套词汇。单复数对撞要拆:`Manager.driver`(被选中的
  后端)→ `driverName`,与 `drivers`(后端目录 map)分开。名字与实际用途不符要改(如一个存地址快照签名的
  字段字面叫 `key` → `snapshotKey`)。明确不改:`cloud/governance/dataplane/outbound/resilience|fault` 内部的 `service`、
  `starter-governance-sentinel`、`starter-luohua`——那里 `service` 是 `NewExecutor(service string, ...)`
  契约本身的形参名。不要靠注释解释光杆名。
- **`func init()` 必须紧跟 import 块、排在 starter 文件顶部**,前面不允许有 type/var/const/func 声明。
  适用 `starter/**/starter.go`(及一切注册 bean 的文件)与 cloud 侧 starter.go;不适用 example `main.go`、
  生成 `pb.go`、log/conf 等非 starter 内部包。
- **一个 starter 的注册写在 starter 文件里,只有构造过程可共享。** 整个注册过程(`gs.Module` + `conf.BindByBackend`
  + `r.Provide` + `IndexArg` + bean 命名 + `health.Indicator`)必须写在 starter 里,不许藏在泛型 helper 背后;
  只有**构造过程**(open、observe、治理、closers 回滚、ping)允许抽进非泛型共享函数。分界线 = 注册/DI 段下沉到
  starter,构造段才留共享包;允许为此复制 ~25 行样板。
- **`conf.BindByBackend` / `gs.ValueArg` 绑定的配置 struct 只装配置值。** 每字段有 `value:` tag;运行时解析出的 bean
  (Discovery 后端、Registry、Client、Executor)绝不许塞进它的未导出字段当传送带,必须作为扩展点函数
  (`Driver.CreateClient` / `Dialect.Build` / `NewPool`)的显式参数传入。扫描信号 = 配置 struct 里无 tag 的字段
  (从配置推导出的**纯标量**,如 gorm-mysql 的 `tlsParam`,不算依赖,可留)。
- **配置 key 一律精确匹配,不做 relaxed binding。** 别在绑定或 `OnProperty` 里做大小写/分隔符归一。
- **starter wrapper bean 的字段注入 tag 是顶层绝对属性引用**:`value:"${resilience:=}"` 解析到顶层
  `resilience.*`、`value:"${fault:=}"` 到顶层 `fault.*`,**不**拼实例前缀,跨所有实例共享;只有 ctor 的
  base `Config` 走 `conf.BindByBackend` 才带实例前缀。几种绑定路径(字段注入 = 绝对引用、`BindByBackend` ctor `Config`
  = 拼实例前缀)对同名 key 语义不同——判据是**绑定路径**,不是 key 名。
- **`gs.OnProperty("spring.X")` 是前缀/分支检查**:任一 `spring.X.*` 存在即匹配。模块把 `spring.X` 下的条目绑成 map 时,
  别留孤儿顶层 `spring.X.<leaf>` 键,否则 leaf 被当 bean 名。
- **no-op 可选扩展点用可空注入(`gs.TagArg("?")`)**,不要注册 no-op 默认 bean + `gs.OnMissingBean`。
  `gs.OnMissingBean` 只留给**有真实默认实现**且允许替换的能力(`NewOTelObserver`、`MemoryStore`、默认 `Locker`/`MessageSource`)。
- **禁止冗余 `.Caller(1)`**:在 `init()`、`main()` 或 `gs.Module` 回调里直接调 `gs.Provide` / `r.Provide`
  时不加 `.Caller(1)`;`.Caller(1)` 仅用于对 `Provide` 做了一层封装的注册 helper 内部。
- **框架 / starter 层 bean 统一显式 `.Name(...)`**:用稳定的语义名(`<component>` 或 `<component>.<role>`)
  做好预期管理,避免默认落成内部未导出函数名或 `init.func1`;应用业务层的普通单例可省略名称。
- **签名全为导出类型的构造函数应导出**:参数和返回值都是导出类型的构造函数(如 `NewServer`)统一大写导出;
  仅当签名含私有类型(如 `starter-dubbo` 的 `*instanceBundle`)时保持私有。
- **`starter.Kind(...)` 保持必填,不做缺省**:多后端能力族填族名(`discovery`、`lock`、`messaging`、`gorm`),
  独立组件填 `Kind == Name`,防止新增多后端组件时静默脱离能力族。
- **`ctx` 里的日志字段可以注入,但不能重复**:允许用 `log.WithFields(ctx, ...)` 挂字段;同一条日志里字段名不得重复,没有调用方能提供 ctx 的孤儿根走 `log.RootFields()`。

## 4. 新增 starter —— 检查清单

1. 定形态(§2);它决定你的生命周期与端口行为。
2. 独立 module、标准文件骨架、license 头。
3. 选配置前缀 —— 使用唯一的 `${spring.<name>}` 前缀来标识**本**实现。如果是已有能力的
   第二种实现,用 `<能力>-<实现>` 格式（如 `spring.redis-<impl>`）,不要复用已有前缀。
   `spring.` 根不是可选的（§3）,`scripts/check-config-namespace.sh` 在每个绑定点强制。
4. Client? → `gs.Module` 多实例、driver 注册表、地址必填 + fail-fast、启动期探测
   (`ping`,默认关)、每实例 `Destroy`,以及"一个关注点一个文件"的骨架(§2.2):`config.go` /
   `starter.go` / `discovery.go` / `client.go` / `observe.go` / `health.go`。
   配置每个实例一个条目:模块 gate 用 `gs.OnProperty("spring.<family>")`,前缀表达实现时
   用 `conf.BindEach(p, "${spring.<family>}", ...)` 绑定;只有多个实现共享的能力型家族
   才在每个条目里声明 `backend=<impl>`,并用
   `conf.BindByBackend[Config](p, "${spring.<family>}", "<impl>")` 绑定。没有家族级
   default 桶——条目需要的值自己写。`scripts/check-config-namespace.sh` 会检查
   `spring.` 根。
   **返回类型是可替换接缝?** → bean 名带实现限定词(`<实现名>.<实例名>`,见 §2.2),
   否则第二个实现的同名实例会撞出同一个(名字,类型)键。
   **走发现拨号?** → 建链一律这三件套:挂 `loadbalance.Tracker`、在建连处把 `Pool.Pick`
   与 `Pool.Complete` 配对(把拨号结果喂回去,不喂 tracker 就是瞎的)、再用**与 executor
   同一个** `label.ServiceLabel`,带注入的 `*loadbalance.Manager` 调
   `lbMgr.Chain(resolver, <entry label>)`。这才是 `balancer` / `dial-failures` / `request-failures` /
   `suspend-for` 可经治理规则配置而不是写死的原因——自己不加 `balancer` 配置键,
   也不 import 各策略根。不能重挑的 client
   (一次性解析、或库自持选择器)刻意不接,要在它的 USAGE 里写明。
5. Server? → 自持端口、提前监听/就绪后 serve、优雅 `Stop`、应用提供注册 bean、
   默认开启开关。
6. 配置 Provider? → `starter.go` 的 `init()` 里 `conf.RegisterProvider`(无 `config.go`、
   只贡献一个 `refresh.Reporter` bean),从 source 串解析参数、缓存 client、无条件注册
   监听(不被 `optional` 的提前 return 跳过)、变更回调直接调 `gs.RefreshProperties(ctx)`
   门面,配 `examples/basic/`。
7. Discovery starter？→ 定义 `obsSystem`,并在「首次发布」与「自愈路径」共享的缝上上报
   （`discovery.RegisterAttempt` 带 `ReasonInitial`/`ReasonSelfHeal`、`DeregisterAttempt`、
   `WeightChange`,以及成功与失败两侧的 `discovery.Synced`);绝不要改成包 `Registry`
   接口 —— 自愈路径不经过它。本家族的只做发现后端（`starter-discovery-k8s`）没有
   registrar:只定义 `obsSystem` 并上报 `discovery.Synced`,登记为本检查的例外。
   `scripts/check-observability.sh`(discovery 段) 强制以上各项。
8. 组件有外部依赖可探测时补 health(`health` 开关,默认开);再在底层库支持的前提下补
   TLS、destroy。
9. 提供双语 README,以及只含 `check.sh` 的 `examples/basic/`(不放部署脚手架)。
10. 内部依赖走 `go.work`,不写 `require`。

## 5. 测试

- **单测只负责我们的逻辑。** 配置绑定、装配、命令/参数编码、重试/恢复分支——用 `go test` +
  替身（`httptest`、家族自己的 seam）。禁用 miniredis:没有进程内 Redis 替身。
- **真实后端行为归 example。** 原子性、过期、并发、共享状态、连接退化只有真服务能回答。
  在该层专用的行为/压测体系建成之前,每个依赖外部服务的 starter 都用自断言的 `examples/basic/`
  证明这一层(docker compose 或真实 `REDIS_ADDR`;失败非零退出 + 成功 marker)。
  不新增 `//go:build integration` 测试;已有的一律迁走——不需要真服务的部分变成普通单测。
- **两者缺一,starter 不算完成。** 单测证明我们发出去的东西,example 冒烟证明后端的行为。
- **长期目标。** 真实后端的行为/压测体系接管这一层,example 回归为可运行示例。

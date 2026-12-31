# Go-Spring：让 Go 服务研发像 Spring Boot 一样简单，甚至更强大

> **项目状态：未发布。** 整个体系还在打磨的过程中，API 和边界都有可能会变，比较大的破坏性变更也是允许的，因为我们把原则放在了兼容性前面。可以看 [STATUS_CN.md](STATUS_CN.md)。

<div align="center">
 <img src="https://raw.githubusercontent.com/go-spring/go-spring/master/logo@h.png" width="140" alt="logo"/>
</div>

## Go-Spring 是什么

Go-Spring 是 Go 语言里面的一个应用装配层。它自己不拥有任何协议，也不拥有任何传输，只是负责把一个服务的各个零件装到一起，然后再把它们配置好、管起来。它借了 Java Spring 二十年的依赖注入和 Starter 的思路，不过是用 Go 的方式重做了一遍。你不需要懂 Spring 也能用，因为下面出现的 Bean 就是普通的 Go struct，Starter 就是一个 import。

它和 Java Spring 最大的不同，就是代码装配，配置只绑定参数。Bean 和 Bean 之间的关系是在 Go 代码里显式写出来的，没有注解扫描，也没有 XML。配置文件决定的是运行时的参数，不是程序的结构。dubbo-go、Kitex、Kratos、go-zero、Gin、gRPC 在这里都是普通的 server 库，和 Redis、MySQL 一样，用同一套生命周期接进来，各自走各自的原生配置。Go-Spring 不选边，也不做翻译。

## 一个服务长什么样

如果一个服务同时用到了 Redis、MySQL 和 Gin，那么用 Go-Spring 来写的话，`main.go` 里面就只有业务逻辑，像下面这样：

```go
package main

import (
	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-mysql" // import 即接入：连接池、生命周期、治理、指标都来了
)

type UserService struct {
	DB *gormcore.DB // 按类型注入；地址、连接池、超时重试都来自配置
}

func (s *UserService) Get(c *gin.Context) { /* 只有业务逻辑 */ }

func init() {
	gs.Provide(&UserService{}).As[gs.Rooter]()
	gs.Provide(func(svc *UserService) StarterGin.RegisterFunc {
		return func(_ string, srv *StarterGin.Instance) error {
			srv.Engine().GET("/users/:id", svc.Get)
			return nil
		}
	})
}

func main() {
	gs.Run() // 配置、装配、就绪、优雅关闭，都在这一行里
}
```

```properties
# conf/app.properties —— 只管参数
spring.gin.api.addr=127.0.0.1:8080
spring.gorm.primary.addr=127.0.0.1:3306
spring.gorm.primary.db=app
```

如果不用 Go-Spring，那么这个 `main.go` 里面还要自己手写配置解析、优雅关闭这些东西。上面的每一行为什么可以去掉，在 [PRINCIPLES_CN.md](PRINCIPLES_CN.md) 里是从动机开始讲的。

## 亮点

### 代码装配，配置只绑定参数

依赖关系就是构造函数的参数，容器是按类型来装配的。如果一个类型有多个候选，那么容器不会去猜，而是直接报错，并且把每个候选的 name 和位置都列出来。Go-Spring 是刻意不提供 `@Primary` 的。关停的顺序是由框架来定的，先把就绪探针摘掉，再排水，最后才停止监听。启动失败走的也是同一条路径，退出码是非零的。Gin、Echo、Hertz、go-zero、GoFrame、Kratos、gRPC、Kitex、Thrift、tRPC、Dubbo，这 12 个框架用的都是同一套生命周期。

### 配置来源可追溯，热更新原子生效

配置的来源有命令行、环境变量、profile 文件、应用文件和默认值这五种，优先级是固定的，每一个来源的原始快照都可以拿出来查。热更新是先整次校验再整体生效的，如果推上来一个非法的值，那么这次刷新就会整个作废，进程里面还是旧值。

### 一份治理规则管所有出站客户端

16 个正式的 client starter 走的是同一个治理入口：

```mermaid
flowchart LR
    D[一份治理规则文档<br/>超时重试 · 限流 · 熔断<br/>负载均衡 · 准入 · 故障注入] --> R[Runtime.ExecutorFor]
    R --> Redis
    R --> GORM
    R --> Kafka
    R --> MQ[RocketMQ · Pulsar<br/>RabbitMQ · NATS · MQTT]
    R --> DB[MongoDB · ES · Cassandra · IoTDB<br/>Neo4j · TDengine · S3]
    R --> HTTP[HTTP client]
```

规则是按服务标签来组织的，分成六类，每一类都可以单独热更新。控制面在启动的时候如果连不上，那么进程就直接起不来。`GET /actuator/governance` 对每一类规则都会报告 `applied == seen`，也就是说推上去的版本就是跑着的版本。设计和代码在 [cloud/governance](cloud/governance/README_CN.md)。

### 指标和日志走同一个出口

client 只是声明一下这次操作是什么，指标和日志不是它自己建的，是由一个统一的出口发出来的。同类的组件用的是同一套名字，跟着 OpenTelemetry 的约定走，所以把 Kafka 换成 Pulsar，看板是不用动的。有界的属性进指标，无穷的属性只进 span 和日志，这样指标基数就不会爆。业务代码只持有一个 `*Tag`，线上改日志级别不用重启。zap、zerolog、logrus、logr、gRPC、hclog 这六个 adapter 是把三方库的日志桥进同一条管道的，所以 trace_id 是对得上的。规约可以看 [starter/DESIGN_CN.md](starter/DESIGN_CN.md) 第 3 节和 [log/README_CN.md](log/README_CN.md)。

### 三层机器跑的证据

证据有两层，每一层都是机器跑的。第一层是自断言冒烟，182 个 example 各带一个 `check.sh`，退出码非零就算失败：断言不过、启动失败、就绪之后 server 出错，都会让进程以非零退出；入口只有 `scripts/check-examples.sh` 一个，每天晚上 CI 按示例一个 job 跑，需要容器而没有 docker 的环境里是失败不是跳过。第二层是真后端探针，每天晚上 8 个 CI job 会打真的 Nacos、Polaris、Consul 和 etcd，验证的是跨平台互操作，还有 SIGTERM 和 kill -9 之后实例会不会摘除。这四个平台是 Tier 1，坏了会阻塞发布，完整的分级表可以看 [starter/SUPPORT_CN.md](starter/SUPPORT_CN.md)，探针的清单可以看 [contrib/conformance](contrib/conformance/README_CN.md)。

### 约定写在代码旁边

每一个 starter 都有一份 USAGE 和一份 DESIGN，USAGE 里面是完整的配置表和一个能跑的 example，DESIGN 讲的是为什么这样设计，都是中英双语的。94 份 schema.json 是由 gs-schema 从 Go 代码推导出来的，CI 会比对，所以改了代码没有重新生成的话构建就红。`/gs` 这个 Skill 会让 agent 动手之前先读 AGENTS.md 和 CODING_GUIDELINES。

这些做法背后的取舍，可以看 [PRINCIPLES_CN.md](PRINCIPLES_CN.md)。

## 生态与工具

这个项目是从 2019 年做到现在的：

> **68** 个正式 starter · **12** 个 Web/RPC 框架平权接入 · **16** 个客户端走同一份治理规则 · **3** 层机器跑的证据链 · **182** 份写在代码旁边的约定文档

68 个正式 starter 覆盖的域大致是这样，完整的导览可以看 [starter/README_CN.md](starter/README_CN.md)：

- Web 和 RPC 框架 12 个：Gin、Echo、Hertz、go-zero、GoFrame、Kratos、gRPC、Kitex、Thrift、tRPC、Dubbo。
- 数据库 11 个：MySQL、PostgreSQL、SQL Server、ClickHouse、SQLite、MongoDB、Neo4j、Elasticsearch、Cassandra、TDengine、IoTDB。
- 消息队列 6 个：Kafka、Pulsar、RocketMQ、RabbitMQ、NATS、MQTT。
- 配置中心 7 个，注册中心 5 个，分布式锁 5 种，外加 Redis 和 BigCache 缓存、S3 对象存储、定时调度。
- 可观测和运维：OpenTelemetry、pprof、Actuator、Admin UI，还有一个由 gs-http-gen 生成的声明式 HTTP client。
- 公司基线 starter-luohua，它把一家公司的默认值组合成一个模块，blank-import 一下就可以切到公司的约定上，每一项都可以单独覆盖。

另外还有 24 个实验性的 starter，事务、安全、任务队列、网关这些都有，能跑，不过 API 还会动，列表可以看 [starter/experimental](starter/experimental/)。

工具链在 gs 目录下，说明可以看 [gs/README.md](gs/README.md)：

| 工具 | 做什么 |
|---|---|
| `gs` | 起项目、加组件，20 种 server 变体一次就带出来 |
| `gs-http-gen` | 从 IDL 生成服务端和声明式客户端，是构建期生成不是运行时代理 |
| `gs-mock` | 泛型 mock，并发测试互不串扰 |
| `gs-console` | 治理规则的本地 Web 工作台 |
| `gs-schema` | 从 Go 代码推导配置 schema，CI 防漂移 |

整个仓库是一个依赖单向的六层结构，starter 是负责接线的，cloud 是负责抽象的，spring 是负责运行的。分层和目录职责可以看 [ARCHITECTURE_CN.md](ARCHITECTURE_CN.md)。

## 一分钟上手

```bash
# 1. 安装 gs 工具（脚本会装 gs 和 gs-mock，需要 GOBIN 在 PATH 里）
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/go-spring/go-spring/HEAD/gs/gs/install.sh)"

# 2. 创建一个项目（按需加 --http --grpc --gin ...，gs init --list-features 看全部）
gs init --module github.com/yourname/yourproject

# 3. 启动
go run main.go
```

## 文档

| 文档 | 说明 |
|---|---|
| [设计原理](PRINCIPLES_CN.md) | 为什么这样做：装配、配置、治理、观测、证据链、约定，每一节的动机和取舍 |
| [架构](ARCHITECTURE_CN.md) | 仓库分层、目录职责、新代码该放哪 |
| [概览](website/cn/docs/0.overview/) | 总体介绍、AI 工程化理念、Claude Code 最佳实践 |
| [快速入门](website/cn/docs/1.getting-started/) | 项目创建、开发、运行 |
| [专题指南](website/cn/docs/2.guides/) | 配置、IoC、启停、日志、HTTP 服务、组件、测试、http-gen |
| [示例](website/cn/docs/3.examples/) | 完整示例索引 |
| [组件集成](website/cn/docs/4.integrations/) | 各 starter 的详细集成文档 |
| [FAQ](website/cn/docs/5.faq.md) | 常见问题 |
| [贡献指南](website/cn/docs/6.contributing.md) | 如何参与贡献 |
| [更新日志](website/cn/docs/7.changelog.md) | 版本变更记录 |

每一个 starter 目录下都有自己的 README 和 USAGE 文档，还有一个可以运行的 example，最贴近真相的文档就在那里。想通过完整的示例循序渐进地学的话，可以看一下 [go-spring-first](https://github.com/lvan100/go-spring-first)，里面整理了 10 个入门示例。

## 边界

- 项目还没有发布，API 和边界都有可能会变，破坏性变更是允许的，因为我们把原则放在了兼容性前面。
- 每次推送的 CI 只是跑静态检查，不跑 `go test`，因为多数 starter 的测试是需要容器的。单测是各个模块自己跑的，真后端冒烟是 nightly 跑的，不是 PR 的门禁。
- 可观测的 RPC 族还在迁移的过程中，自建的 span 还没有全部收进统一的发射点。
- 接下来的方向是四件事：补齐长尾的集成，让每一个组件进同一套治理与观测模型，发布之后保持应用层 API 稳定，让约定机器可读。
- 明确不做的事可以看 [ARCHITECTURE_CN.md](ARCHITECTURE_CN.md) §4.1，里面也包括已经删除的组件和原因。

## 贡献

提交有意义的 PR 或者需求，并且被采纳，就是贡献者了，详情可以看 [CONTRIBUTING_CN.md](CONTRIBUTING_CN.md)。几个可以上手的地方，按投入从少到多排一下：

- 可以报一个粗糙点，比如某一个组件的配置、治理或者可观测性与它所在的族不一致。
- 可以同步文档。每一个模块都有中英一对，它们是会漂移的，翻译同样算是贡献。
- 可以给缺 README 的 starter 补一份，照着 [starter/USAGE_TEMPLATE.md](starter/USAGE_TEMPLATE.md) 和最接近的现有 starter 来写即可。
- 可以在对应的 starter 下写一个 example，把多个 starter 组合起来，并且做端到端的验证。
- 可以为你在用的某个后端加一个 Starter，照着 [starter/DESIGN_CN.md](starter/DESIGN_CN.md) 和最接近的现有 starter 来做即可。

## 交流

<table style="border: none;">
<tr style="border: none;">
<td style="text-align: center; border:none;"><img src="https://raw.githubusercontent.com/go-spring/go-spring-website/master/qq(1).jpeg" width="*" height="180" alt="QQ群二维码"/></td>
<td style="text-align: center; border:none;"><img src="https://raw.githubusercontent.com/go-spring/go-spring-website/master/go-spring-action.jpg" width="*" height="180" alt="公众号二维码"/></td>
</tr>
<tr style="border: none;">
<td style="text-align: center; border:none;">QQ群号：721077608</td>
<td style="text-align: center; border:none;">公众号：GoSpring实战</td>
</tr>
</table>

## 捐赠

<img src="https://raw.githubusercontent.com/go-spring/go-spring/master/sponsor.png" width="140" />

为了推动 Go-Spring 的持续发展，我们诚挚邀请您支持本项目。您的捐赠将帮助我们更快迭代功能、完善生态、壮大社区。

## Star History

<img src="https://api.star-history.com/svg?repos=go-spring/go-spring&type=Date" width="600" alt="Star History"/>

## 许可证

Go-Spring 基于 [Apache License 2.0](LICENSE) 发布。

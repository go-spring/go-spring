# starter-transaction-seata

把 Go-Spring 应用接到 Seata 事务协调器（TC）：Seata AT / TCC / XA 模式的客户端半边，与
`seata-server` 按 Seata 协议互通，和 Java 参与者一样。基于
[seata-go](https://github.com/seata/seata-go) v1.2.0。

```go
import _ "go-spring.org/starter-transaction-seata"
```

```properties
spring.transaction.seata.application-id=order-svc
spring.transaction.seata.tx-service-group=order_tx_group
spring.transaction.seata.tc-group=default
spring.transaction.seata.tc-address=127.0.0.1:8091
```

## 贡献的 bean

| Bean | 职责 |
|---|---|
| `*Client` | 进程级 seata-go 客户端。它的构造**就是**初始化——bean 存在即 TM、RM、AT/XA 驱动与 TC 远程连接全部就绪。业务代码不持有它；导出为 `gs.Rooter`，由容器在启动时构造。 |
| `gs.Runner` | 装配完成后，把所有导出为 `rm.TwoPhaseInterface` 的 bean 注册到 TC。资源被拒则启动失败。 |

其余全部直接用 seata-go——本 starter 不发明任何自己的词汇：

```go
err := tm.WithGlobalTx(ctx, &tm.GtxConfig{Name: "PlaceOrder", Timeout: time.Minute},
    func(ctx context.Context) error {
        proxy, _ := tcc.NewTCCServiceProxy(accountTCC)
        _, err := proxy.Prepare(ctx, "order-1")
        return err
    })
```

TCC 资源就是一个导出给 Runner 的普通 bean：

```go
type accountTCC struct{ /* ... */ }
func (a *accountTCC) Prepare(ctx context.Context, params interface{}) (bool, error) { /* ... */ }
func (a *accountTCC) Commit(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) { /* ... */ }
func (a *accountTCC) Rollback(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) { /* ... */ }
func (a *accountTCC) GetActionName() string { return "AccountService" }

gs.Provide(&accountTCC{}).As[rm.TwoPhaseInterface]()
```

## 配置

| Key | 默认值 | 含义 |
|---|---|---|
| `spring.transaction.seata.enabled` | `true` | 是否贡献 bean。 |
| `spring.transaction.seata.application-id` | — | **必填。** TC 如何标识本参与者。 |
| `spring.transaction.seata.tx-service-group` | — | **必填。** 本应用所属的事务组。 |
| `spring.transaction.seata.tc-group` | `default` | 事务组映射到的 TC 集群名（Seata 的 `service.vgroup-mapping`）。 |
| `spring.transaction.seata.tc-address` | — | **必填。** TC 集群地址列表，`host:port` 以逗号分隔（Seata 的 `service.grouplist`）。gs 要求显式写出：seata-go 内置的兜底地址对云上部署是错误的默认值。 |
| `spring.transaction.seata.tm.commit-retry-count` | `3` | TM 对未确认的全局提交的重试次数。 |
| `spring.transaction.seata.tm.rollback-retry-count` | `3` | 全局回滚的同上。 |
| `spring.transaction.seata.tm.default-global-transaction-timeout` | `60s` | 未显式指定时的全局事务超时。 |

seata-go 其余设置（RM 上报、undo 序列化、XA、getty 会话）一律保持 seata-go 自己的默认值。

没有 TLS key。`github.com/seata/seata-go` v1.2.0 在 `pkg/remoting/getty/rpc_client.go` 里用固定的选项列表
（server 地址、连接数、重连间隔、任务池）构建 getty TCP client，remoting `Config` 也没有 TLS 字段，所以到 TC 的
连接是裸 TCP，starter 无从暴露。唯一触及连接的 key 是 `tc-address`。

## AT 模式

AT 的拦截在 SQL 驱动层，所以数据源必须开在 Seata 的驱动上——那是
[starter-transaction-seata-gorm](../starter-transaction-seata-gorm)（MySQL）。只导入本 starter
且没有 TCC 资源时，TC 是惰性连接的：TC 不可达会在第一个全局事务时暴露，而不是启动时。
另有两条启动路径会同步联系 TC：AT 数据源在打开时就注册到 TC，每个
`rm.TwoPhaseInterface` bean 也由本 starter 的 `gs.Runner` 在启动期间注册——TC 不可达时两者
都会令启动失败（每次 RM 注册最长等待 seata-go 默认的 30s 请求超时）。

## 与进程内协调器的关系

`starter-transaction-at-gorm` / `-tcc` / `-saga` 在单个进程内跑事务，没有 TC。本 starter
对接 TC，让**其他进程**的参与者加入同一个全局事务。两者不混用：一个 context 里要么是
进程内协调器的 XID，要么是 Seata 的。

尚未做：XID 跨服务边界传播（HTTP header、messaging 属性）走 gs 自己的 propagator——在
此之前，远程参与者只有在调用方框架自己携带 XID 时才会加入全局事务。

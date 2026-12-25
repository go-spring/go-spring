# starter-transaction-seata-gorm

让 gorm 客户端的 MySQL 语句参与 Seata **AT** 全局事务。`spring.transaction.seata.datasource`
下的每个条目成为一个 `*gormcore.DB`——与 `starter-gorm-mysql` 产出的受治理 bean 相同
（observe 插件、resilience 回调、health、`Destroy`）——开在 seata-go 的 `seata-at-mysql`
驱动上：当语句的 context 携带 Seata XID 时，驱动记录前镜像、写 undo log，并在本地提交时
向 TC 注册分支。

```go
import _ "go-spring.org/starter-transaction-seata-gorm" // 同时注册 Seata 客户端
```

```properties
spring.transaction.seata.application-id=order-svc
spring.transaction.seata.tx-service-group=order_tx_group
spring.transaction.seata.tc-address=127.0.0.1:8091

spring.transaction.seata.datasource.order.user=root
spring.transaction.seata.datasource.order.password=secret
spring.transaction.seata.datasource.order.addr=127.0.0.1:3306
spring.transaction.seata.datasource.order.db=order
```

```go
type Service struct {
    DB *gormcore.DB `autowire:"seata.order"`
}

err := tm.WithGlobalTx(ctx, &tm.GtxConfig{Name: "PlaceOrder", Timeout: time.Minute},
    func(ctx context.Context) error {
        return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error { /* ... */ })
    })
```

## 必须知道的几件事

- **只支持 MySQL。** seata-go 的 AT 驱动只包了 `go-sql-driver/mysql`。
- **业务库需要 Seata 的 `undo_log` 表**（Seata 官方 `mysql.sql` 的客户端侧）。starter 不建
  这张表——和进程内的 `starter-transaction-at-gorm` 不同，那张表是它自己的。
- **数据源打开时 TC 必须在线。** seata-go 在打开时把每个 AT 数据源注册到 TC；注册被拒或
  TC 不可达会让 bean 构造失败、进而启动失败，而不是留下一个协调器不认识其分支的数据源。
- **全局事务内不重试。** context 携带 Seata XID 的语句只跑一次，不管 label 的重试策略怎么
  配：本地提交已经注册了分支，再跑一次就是给同一效果注册第二个分支。全局事务之外，策略
  与任何 gorm 客户端一样生效。
- **与 `backend=mysql` 的 `spring.gorm` 条目同一套 key，少两个。** 连接、连接池、`ping`、`health` 的 key
  完全相同，把数据源挪到 Seata AT 下只是换个前缀。`tls` 和 `service-name` **在绑定时被
  拒绝**：Seata 驱动只拿 DSN 包了裸的 go-sql-driver connector，注册的 TLS 配置或发现
  dialer 永远到不了连接。
- **bean 名**为 `seata.<entry>`；health 指标为 `gorm:seata:<entry>`。治理 label 是
  `gorm:mysql`——同一个数据库。

## 冒烟测试

`examples/basic/wiring_test.go/check.sh` 用 docker compose 拉起 MySQL 和 `seata-server`，运行 examples/basic/wiring_test.go：对真实
TC 跑 AT 提交 / 回滚与 TCC 确认 / 取消，断言行状态、undo log 清理和 TC 的分支回调，打印
`== SEATA SMOKE OK ==`，任何偏差都非零退出。

## 与进程内协调器的关系

`starter-transaction-at-gorm` / `-tcc` / `-saga` 是无 TC 的单进程等价物。本 starter 面向
其他进程的参与者加入同一全局事务；两者不混用——一个 context 里要么是进程内协调器的
XID，要么是 Seata 的。TCC 和 Saga 的参与者用它们普通的数据源，只需要
`starter-transaction-seata`。

# starter-transaction-gorm

[English](README.md) | [中文](README_CN.md)

`starter-transaction-gorm` 为分布式事务提供**基于 gorm 的持久化**
[`transaction.Store`](../../../cloud/experimental/transaction),Saga 与 TCC 共用同一个
Store、同一张表和同一套 `(mode, id)` 键。它让 Go-Spring 应用能在崩溃后恢复在途实例。

它是 [`starter-transaction-saga`](../starter-transaction-saga) 与
[`starter-transaction-tcc`](../starter-transaction-tcc) 的持久化伴随件:Coordinator 把
事务日志写到这里,启动时的恢复 `Runner` 从这里读回在途日志。

它属于 **Contributor** 形态(见 [DESIGN.md](../../DESIGN.md) §2.3):不开端口。
两个能力 starter 的默认内存 Store 都用 `gs.OnMissingBean` 注册,故贡献本 Store 会让
默认自动让位——**无需改动业务代码**就开启崩溃恢复。

## 安装

```bash
go get go-spring.org/starter-transaction-gorm
```

## 快速开始

### 1. 引入 `*gormcore.DB` 和本 Store

本 Store 通过 autowire 拿到已有的 `*gormcore.DB`,故需搭配任一 gorm-driver
starter 使用(mysql、postgres、sqlserver、clickhouse)。应用里有多个 gorm 条目时,
把 `spring.transaction.gorm.db-ref` 设成要用的 bean 名(即 `spring.gorm.<name>` 的 `<name>`);
只有一个库时可省略。

```go
import (
    _ "go-spring.org/starter-gorm-mysql"        // 提供 *gormcore.DB
    _ "go-spring.org/starter-transaction-saga"  // Saga 能力
    _ "go-spring.org/starter-transaction-gorm"  // 持久化 Store
)
```

用 TCC 时把 `starter-transaction-saga` 换成 `starter-transaction-tcc` 即可;两者可同时
引入,共享同一个 Store。

### 2. 选中本 Store

```properties
# Saga
spring.transaction.saga.store=gorm
# TCC（按需）
spring.transaction.tcc.store=gorm
```

任一键命中都会注册本 Store,一份实现同时服务三种模式。构造时会调用
`Migrate(db)`(即 `db.AutoMigrate(&transactionLogRow{})`),建表失败即快速失败。
表名固定为 `transaction_logs`,不受 gorm 复数化规则影响。

自行选择数据库的应用(例如 AT 按调用点选库)可以直接构造同一份 store:

```go
if err := tgorm.Migrate(db); err != nil { ... }
gs.Provide(func() transaction.Store { return tgorm.NewGormStore(db) })
```

## Schema

| 列名           | 类型   | 说明                                          |
| -------------- | ------ | --------------------------------------------- |
| `id`           | 主键   | 实例 id                                       |
| `mode`         | 主键   | `saga` / `tcc` / `at`,与 `id` 组成复合主键    |
| `method`       | string | 通过 `Registry.Lookup` 重建步骤/参与者         |
| `status`       | int    | 建索引;模型自己的状态枚举,Store 不解释        |
| `in_progress`  | string | 当前正在执行的步骤/参与者                      |
| `done`         | text   | JSON 编码的 `[]string`                        |
| `results`      | text   | JSON 编码的 `map[string]any`                  |
| `updated_at`   | time   | 最后写入时间                                  |

slice/map 字段以 **JSON 编码**存进 text 列,让 schema 与后端无关(不依赖各
方言的 array/JSON 类型)。

## JSON 往返注意

`Step.Action` / `Participant.Try` 的返回值以 JSON 存储,恢复时会以 JSON 形态回来——
数字变 `float64`、结构体变 `map[string]any`,而非原始 Go 类型。需要抗崩溃的事务应让
返回值保持"JSON 友好"(id、token 等标量),并避免在补偿/确认阶段依赖复杂 Go 类型。
正在执行的步骤恢复时结果固定为 nil,不受此限。

## 配置

绑定到 `${spring.transaction.gorm}`。

| 键 | 默认 | 说明 |
|---|---|---|
| `spring.transaction.saga.store` | (未设) | 为 `gorm` 时注册本 Store（Saga）。 |
| `spring.transaction.tcc.store` | (未设) | 为 `gorm` 时注册本 Store（TCC）。 |
| `spring.transaction.gorm.db-ref` | (唯一 bean) | 存放 `transaction_logs` 的 `*gormcore.DB` bean 名（即 `spring.gorm.<name>` 的 `<name>`）。只有一个 `*gormcore.DB` 时可省略；有多个时必填。 |

Store 注入 `spring.transaction.gorm.db-ref` 指名的 `*gormcore.DB`；该键为空时回落到按类型注入，
这要求应用里只有一个 gorm 库（注册了多个又没配 `db-ref` 时装配有歧义，启动失败并列出候选 bean 名）。

## 升级说明（2026-12）

旧版 `starter-transaction-saga-gorm` / `starter-transaction-tcc-gorm` 已合并到本模块,
旧表 `saga_snapshots` / `tcc_snapshots` **不再读写,也不迁移**。升级时仍在途的旧日志
不会恢复;确认无在途事务后可人工 drop 旧表。

## 许可

Apache 2.0。见 [LICENSE](../../../LICENSE)。

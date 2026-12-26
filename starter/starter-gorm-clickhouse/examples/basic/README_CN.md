# starter-gorm-clickhouse Example

starter-gorm-clickhouse 的基本用法：通过 GORM 连接 ClickHouse，对 `primary` 实例
执行 AutoMigrate（MergeTree）、CRUD 和批量写入。

> 需要 ClickHouse 服务运行。`check.sh` 通过 docker compose 启动 ClickHouse。

## 手动验证

需要先启动 ClickHouse：
```bash
docker compose up -d
cd starter/starter-gorm-clickhouse/examples/basic
go run .
```

不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 ClickHouse，并运行 CRUD 与批量写入冒烟。其他主题见同级
示例：`../discovery`、`../governance`、`../observability`、`../driver` 和 `../load`。

# starter-gorm-postgresql Example

starter-gorm-postgresql 的基本用法：通过 GORM 连接 PostgreSQL，对 `primary` 实例执行
AutoMigrate、CRUD 和事务。

> 需要 PostgreSQL 服务运行。`check.sh` 通过 docker compose 启动 PostgreSQL。

## 手动验证

需要先启动 PostgreSQL：
```bash
docker compose up -d
cd starter/starter-gorm-postgresql/examples/basic
go run .
```

不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 PostgreSQL，并运行 CRUD 与事务冒烟。其他主题见同级
示例：`../discovery`、`../governance`、`../observability`、`../driver` 和 `../load`。

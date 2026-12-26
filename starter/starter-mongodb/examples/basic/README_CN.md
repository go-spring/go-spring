# starter-mongodb Example

starter-mongodb 的基本用法：通过 `a` 实例连接 MongoDB，执行 HealthCheck 以及
InsertOne/FindOne/UpdateOne。

> 需要 MongoDB 服务运行。`check.sh` 通过 docker compose 启动 MongoDB。

## 手动验证

需要先启动 MongoDB：
```bash
docker compose up -d
cd starter/starter-mongodb/examples/basic
go run .
```

不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 MongoDB，并运行 CRUD 冒烟。其他主题见同级
示例：`../discovery`、`../governance`、`../observability` 和 `../load`。

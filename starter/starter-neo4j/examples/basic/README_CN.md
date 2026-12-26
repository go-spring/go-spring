# starter-neo4j Example

starter-neo4j 的基本用法：连接 Neo4j，对 `graph` 实例执行 HealthCheck 以及
Cypher CRUD。

> 需要 Neo4j 服务运行。`check.sh` 通过 docker compose 启动 Neo4j。

## 手动验证

需要先启动 Neo4j：
```bash
docker compose up -d
cd starter/starter-neo4j/examples/basic
go run .
```

不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Neo4j，并运行 Cypher CRUD 冒烟。其他主题见同级
示例：`../discovery`、`../driver`、`../governance`、`../observability` 和
`../load`。

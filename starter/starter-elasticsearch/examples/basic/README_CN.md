# starter-elasticsearch Example

starter-elasticsearch 的基本用法：连接 Elasticsearch，对 `docs` 实例执行
HealthCheck 以及 Index/Get/Search。

> 需要 Elasticsearch 服务运行。`check.sh` 通过 docker compose 启动 Elasticsearch。

## 手动验证

需要先启动 Elasticsearch：
```bash
docker compose up -d
cd starter/starter-elasticsearch/examples/basic
go run .
```

不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Elasticsearch，并运行 Index/Get/Search 冒烟。其他
主题见同级示例：`../discovery`、`../driver`、`../governance`、`../observability`
和 `../load`。

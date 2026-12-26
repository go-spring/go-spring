# starter-redigo Example

starter-redigo 的基本用法：通过 `cache` 实例连接 Redis，执行字符串（SET/GET）、
计数器（INCR）、过期（EXPIRE/TTL）以及分块 pipeline（`max-batch-size=2` →
2+2+1 次写入）。

> 需要 Redis 服务运行。`check.sh` 通过 docker compose 启动 Redis。

## 手动验证

需要先启动 Redis：
```bash
docker compose up -d
cd starter/starter-redigo/examples/basic
go run .
```

不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Redis，并运行 redigo 功能冒烟。其他主题见同级
示例：`../discovery`、`../driver`、`../governance`、`../observability` 和
`../load`。

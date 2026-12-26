# starter-iotdb basic 示例

[English](README.md) | [中文](README_CN.md)

这个示例是 `starter-iotdb` 的自断言冒烟应用（`smoke.Run`）。它启动一个 IoTDB 2.0.10
服务，并使用三个客户端：

- `admin` — 表模型、不配置数据库：负责创建表数据库。连接池限制为一个会话，应用
  用它验证注释形式的 `USE` 会被拒绝，且数据库状态不会泄漏到后面的无限定语句；
  这些拒绝之后的无限定 `CREATE TABLE` 必须仍然失败。
- `table` — 表模型、数据库 `iotdb_smoke_table`：建表，通过 `Client.Insert` 写入关系
  Tablet，再读回该行。
- `tree` — 树模型：创建树数据库和一条时间序列，通过 `Client.Insert` 写入时间序列
  Tablet，再读回该行。

表模型和树模型客户端还会执行 `HealthCheck`。应用成功时打印
`IoTDB round trip OK: table=21.5 tree=22.5` 和 `SMOKE OK`，然后自行退出
（SIGTERM）；任何失败都以非零退出码结束。

## 前置条件

- Go 1.27 或更新。
- Docker 和 Compose v2 插件。使用 `apache/iotdb:2.0.10-standalone` 镜像；compose 服务
  设置 `dn_rpc_address=0.0.0.0` 并限制堆大小，因为镜像默认只监听容器回环地址，并按
  宿主机内存决定堆大小。

## 运行

```bash
docker compose -p gs-iotdb-example up -d
# 等 docker compose ps 显示 healthy
go run .
```

成功时的输出行：

```
IoTDB round trip OK: table=21.5 tree=22.5
```

手动探索模式会保持应用运行，不执行冒烟后退出：

```bash
go run . -manual
```

清理：

```bash
docker compose -p gs-iotdb-example down -v
```

仓库冒烟脚本执行同一流程，并在结束时清理容器：

```bash
./check.sh
```

没有 Docker 时 `check.sh` 会以警告跳过；它需要 `PATH` 中有 `go` 来构建并运行 example。
手动重复运行前请先 `down -v`：示例的树模型初始化使用普通的 `CREATE DATABASE` 和
`CREATE TIMESERIES`，因为 2.0.10 的树模型解析器这两条语句不接受 `IF NOT EXISTS`。

## 配置

`conf/app.properties` 定义三个条目。`admin.ping=true` 演练可选的启动探针，
`admin.pool.max-active=1` 在注释 `USE` 回归检查中强制复用会话；table 和 tree 实例
按需连接，因为它们的数据库/时间序列要由应用创建。镜像默认凭据是 `root`/`root`，
示例使用的就是这一组。

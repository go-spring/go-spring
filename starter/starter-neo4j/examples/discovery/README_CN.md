# starter-neo4j discovery 示例

展示 Neo4j 客户端通过服务发现获取种子地址而不是配置的 URI host：`disc` 实例声明
服务名 `neo4j-cluster`，由 discovery 后端解析地址，Cypher 往返落到解析出的端点。

> 需要 Neo4j 服务运行。`check.sh` 通过 docker compose 启动 Neo4j。

## 运行

```bash
./check.sh   # 需要 docker 的冒烟
```

# starter-mongodb discovery 示例

展示 MongoDB 客户端通过服务发现获取地址而不是使用配置的 URI host：`disc` 实例声明
服务名 `mongo-cluster`，由 discovery 后端解析地址，写入/读取往返落到解析出的端点。

> 需要 MongoDB 服务运行。`check.sh` 通过 docker compose 启动 MongoDB。

## 运行

```bash
./check.sh   # 需要 docker 的冒烟
```

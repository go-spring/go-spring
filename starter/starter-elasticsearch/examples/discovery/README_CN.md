# starter-elasticsearch discovery 示例

展示 Elasticsearch 客户端通过服务发现获取节点地址而不是写死地址：`disc` 实例声明
服务名 `es-cluster`，由 discovery 后端解析地址；运行中重发布后端端点后，下一次调用
立即走到新端点，无需重启。

> 需要 Elasticsearch 服务运行。`check.sh` 通过 docker compose 启动 Elasticsearch。

## 运行

```bash
./check.sh   # 需要 docker 的冒烟：解析地址、重发布端点、切回原端点
```

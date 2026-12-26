# starter-iotdb discovery 示例

[English](README.md) | [中文](README_CN.md)

展示 IoTDB 客户端通过服务发现后端解析 RPC 端点，而不是使用配置的固定 host：
`disc` 实例指定 `iotdb-cluster`，服务发现后端把它解析为存活的 `host:port`，
starter 用该端点初始化原生连接池。启用 `service-name` 后，配置里的占位 `host`
会被忽略并打印警告。

> 需要 IoTDB 服务运行。`check.sh` 通过 docker compose 启动 IoTDB。

## 运行

```bash
./check.sh   # 冒烟测试
```

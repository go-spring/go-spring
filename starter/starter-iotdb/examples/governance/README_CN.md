# starter-iotdb governance 示例

[English](README.md) | [中文](README_CN.md)

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的 IoTDB 客户端：

- `conf/timeoutretry.properties` —— 超时/重试：IoTDB 客户端库不响应 context 取消，
  也没有读超时，因此本地代理卡住查询并在延迟后中断该次交换。Go 调用方拿到的则是
  传输错误的原样返回，治理层在访问日志里把过期预算分类为 `call_timeout`
  （`check.sh` 断言该日志）；预算放宽后，延迟的查询重新成功。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  调用直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发调用会部分返回
  `chain.ErrRateLimited`。

IoTDB SQL 没有 sleep 语句，因此示例在 DataNode 前放了一个本地 TCP 代理，冒烟在
超时/熔断检查时打开它的延迟。规则的服务标签是客户端配置推导出的
`iotdb:127.0.0.1:16667`。

> 需要 IoTDB 服务运行。`check.sh` 通过 docker compose 在独立的
> `gs-iotdb-governance` 项目下启动 IoTDB。

## 运行

```bash
./check.sh
```

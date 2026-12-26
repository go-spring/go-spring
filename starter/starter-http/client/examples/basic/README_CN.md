# starter-http/client basic 示例

声明式 HTTP 客户端的最小用法：在 `idl/greet.idl` 中声明接口，生成客户端到
`proto/`，再通过 `conf/app.properties` 中配置的 `direct` 实例调用固定后端。

其他主题见兄弟示例：`../discovery`（服务发现与负载均衡）、`../governance`
（超时/重试、熔断与限流的热更新）、`../observability`（链路传播与 actuator 指标）、
`../load`（压测）。

## 运行

```bash
./check.sh
```

`check.sh` 会在 `127.0.0.1:9471` 启动进程内后端，运行示例并断言直连调用往返成功。

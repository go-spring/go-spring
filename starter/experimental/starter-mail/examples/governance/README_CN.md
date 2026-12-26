# starter-mail governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的邮件器：

- `conf/timeoutretry.properties` —— 超时/重试：极小的超时会让发送上下文在拨号 SMTP
  前过期，发送以治理超时失败；恢复规则后发送重新成功。mail 标签不配置重试调度，
  因为重发会再发一封邮件。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  发送直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发发送会部分返回
  `chain.ErrRateLimited`。

冒烟在应用运行期间改写这些规则文件，证明规则无需重启即可生效。规则使用邮件器真实的
服务标签 `mail:notify`。这里是**治理规则**热更新；普通应用配置热更新使用
`gs.Dync[T]` + `gs.RefreshProperties`，由 `starter-config-*` 示例演示。

> 需要 SMTP 服务（MailHog）。`check.sh` 通过 docker compose 启动 MailHog。

## 运行

```bash
./check.sh
```

同级示例：`../basic`（最小发送 + 投递校验）和 `../observability`（健康、指标、链路、
访问日志）。

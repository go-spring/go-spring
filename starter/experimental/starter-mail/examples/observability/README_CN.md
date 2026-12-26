# starter-mail observability 示例

演示邮件发送在没有任何应用侧埋点时的可观测信号：导入 `starter-otel` 和
`starter-actuator` 就是全部接线。示例通过 MailHog 发送一封带附件的 HTML 邮件，
随后自断言：

- 邮件器健康与投递在 `:9370` 的 `/health` 和 `/readyz` 上可见；
- `:9370/metrics` 上的 OTel 指标端点提供 Go 运行时指标；
- stdout 导出邮件发送 span；
- 运行输出里有邮件访问日志行。

> 需要 SMTP 服务（MailHog）。`check.sh` 会通过 docker compose 启动 MailHog。

## 运行

```bash
./check.sh   # 冒烟测试
```

手动验证模式会让服务保持运行：

```bash
docker compose up -d mailhog
go run . -manual
```

同级示例：`../basic`（最小发送 + 投递校验）和 `../governance`（治理规则热更新）。

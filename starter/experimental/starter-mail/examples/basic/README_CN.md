# starter-mail basic 示例

`starter-mail` 的最小用法：装配一个 `notify` 邮件器，发送一封带纯文本兜底、HTML
正文和附件的邮件，并通过 MailHog 的 HTTP API 校验投递。高级主题在各自的同级示例中。

> 需要 SMTP 服务（MailHog）。`check.sh` 通过 docker compose 启动 MailHog。

## 手动验证

先启动 MailHog：
```bash
docker compose up -d
```

不带 `-manual` 运行自测，让它发送并验证邮件：
```bash
cd starter/experimental/starter-mail/examples/basic
go run .
```

随后打开 `http://127.0.0.1:8025` 查看捕获的邮件。自测通过后会打印 `SMOKE OK` 并退出。带 `-manual` 时 `smoke.Run` 会跳过自测，只保持应用运行；按 Ctrl+C 退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 MailHog，运行示例并验证邮件发送，退出码 0 表示通过。

同级示例覆盖其他主题：`../observability` 和 `../governance`。

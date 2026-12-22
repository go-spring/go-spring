# starter-mail Example

演示 starter-mail 的邮件发送。

## 功能验证

- **邮件发送**：通过 SMTP 发送邮件
- **连接验证**：验证 SMTP 服务器连通性

> 需要 SMTP 服务（Mailpit/MailHog）运行。`check.sh` 通过 docker compose 启动 Mailpit。

## 手动验证

需要先启动 Mailpit：
```bash
# 启动 Mailpit
docker compose up -d
```

不带 `-manual` 运行自测，让它发送并验证邮件：
```bash
cd starter/experimental/starter-mail/examples/basic
go run .
```

随后打开 `http://127.0.0.1:8025` 查看捕获的邮件。自测通过后会打印 `SMOKE OK` 并退出。带 `-manual` 时 `smoke.Main` 会跳过自测，只保持应用运行；按 Ctrl+C 退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Mailpit，运行示例并验证邮件发送，退出码 0 表示通过。

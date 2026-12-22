# starter-casbin Example

演示 starter-casbin 的 RBAC 权限控制。

## 功能验证

- **策略文件加载**：从 `model.conf` 和 `policy.csv` 加载 RBAC 策略
- **权限判断**：通过注入的 enforcer 判断 subject/object/action 是否允许
- **策略热更新**：通过 Watcher 监听策略文件变化

## 手动验证

```bash
cd starter/experimental/starter-casbin/examples/basic
go run . -manual
```

示例没有 HTTP 服务。`-manual` 会跳过自测并保持应用运行，按 Ctrl+C 退出；不带 `-manual` 时 `runTest()` 会自动执行 RBAC 与热更新断言后退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。

# cloud/experimental/batch Example

演示 cloud/experimental/batch 的批处理任务执行与断点续传。

## 功能验证

- **两阶段执行**：Phase 1 崩溃模拟断点，Phase 2 从断点恢复
- **断点续传**：崩溃后重启从上次 checkpoint 继续执行
- **Job 注册**：通过 `JobDefinition` 接口注册批处理任务

## 手动验证

```bash
cd starter/experimental/cloud/experimental/batch/examples/basic
go run . -manual
```

启动后示例会打印手动模式提示并保持运行。不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

服务保持运行，可以用对应 CLI 工具验证。`Ctrl+C` 退出服务。

需要 Docker 环境运行完整冒烟测试（依赖 Redis）。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Redis，运行示例并验证断点续传，退出码 0 表示通过。
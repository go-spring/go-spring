# starter-ants Example

演示 `starter-ants` 的 goroutine 池管理。

## 功能验证

- **并发任务提交**：向 `cpu` 池提交 100 个任务并验证全部执行
- **实例隔离**：`io` 池和 `cpu` 池独立配置，容量不同（2 vs 8）
- **非阻塞过载保护**：`io` 池容量 2，非阻塞模式下满池提交返回 `ants.ErrPoolOverload`
- **池指标**：`Running`/`Free`/`Cap`/`Waiting` 可直接在 `Pool` 上读取，并经 `Observer` 导出为 OTel gauge
- **Panic 处理**：任务 panic 桥接到共享 `goutil.ReportPanic` 链，不崩溃 worker
- **PoolObserver**：自定义 `PoolObserver` bean 由容器收集，自动包裹每次提交的任务

## 手动验证

```bash
cd starter/starter-ants/example
go run . -manual
```

程序保持运行，等待 Ctrl+C 退出。不带 `-manual` 时 `runTest()` 会自动执行并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并校验关键输出标记，退出码 0 表示通过。

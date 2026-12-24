# scheduling Example

演示 `cloud/scheduling` 包接进 IoC 容器：job 是 `*scheduling.Job` bean，导入包即注册驱动它们的 `gs.Server`。

## 功能验证

- **固定频率任务**：`tick` 以固定周期触发，锚点在每次计划的触发时刻
- **固定延迟任务**：`delay` 在上一次运行结束后间隔固定时长触发
- **Cron 任务**：`beat` 用 cron 触发器接线（冒烟窗口内太慢不会触发，只验证接线）
- **分布式锁**：`locked` 只有抢到 `lock.Locker` 才执行，多副本由此对触发去重
- **带依赖注入的 job**：`report` 是由结构体绑定方法构造的 `*scheduling.Job`——构造函数接收从
  `spring.example.*` 绑定的配置（通过 `gs.TagArg`），bean 的 `Condition` 读取 `report-enabled` 开关。
  job 需要 bean 或绑定配置时用这种形态。

## 手动验证

```bash
cd cloud/scheduling/examples/basic
go run . -manual
```

程序保持运行，等待 Ctrl+C 退出。不带 -manual 时 runTest() 会自动执行并退出。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。

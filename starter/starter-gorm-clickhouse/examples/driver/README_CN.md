# starter-gorm-clickhouse driver 示例

演示实例级 Driver 扩展点：由条目的 `${driver}` 键选中的自定义 Driver bean
包装内置 `DefaultDriver`，对返回的 `*gormcore.DB` 做定制（这里是安装一个额外的
gorm 插件），不会影响其它实例。示例自断言写入结果，成功后自退出（`SIGTERM`）。

> 需要运行中的 ClickHouse 服务。`check.sh` 会通过 docker compose 启动 ClickHouse。

## 运行

```bash
./check.sh   # 冒烟测试
```

手动验证模式会让服务保持运行：

```bash
docker compose up -d clickhouse
go run . -manual
```

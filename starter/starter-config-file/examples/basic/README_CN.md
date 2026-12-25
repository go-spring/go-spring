# starter-config-file 示例

演示 starter-config-file 的本地文件配置热更新，以连接池为例。

## 功能验证

- **配置加载**：从 `conf/app.properties` 读取初始值
- **文件监听**：通过 `Dync[T]` 监听文件变化，自动热更新
- **连接池**：整个 `pool.*` 配置绑定为一个 `gs.Dync[PoolConfig]`；连接按年龄过期，配置快照失效的连接被退役

## 连接池如何跟随动态配置

连接池（`pool.go`）自身没有任何刷新逻辑。它的 `Cfg` 字段是一个 `gs.Dync[PoolConfig]`，
一次 `Value()` 就拿到所有参数的一致快照。每条连接记住自己被创建时的 `PoolConfig`，
以下任一情况成立时关闭而不复用：

- 年龄超过 `pool.max-conn-age`（连接过期）；
- 连接上的快照 `!=` 当前配置（创建之后配置变了）。

没有 `OnChanged` 监听、没有后台 goroutine：配置刷新只是让下一次 `Get`/`Put` 的判断结果改变。
借出去的连接继续用出生时的配置，归还时被关闭，所以旧连接最迟在 `pool.max-conn-age` 内自然淘汰。

## 手动验证

```bash
cd starter-config-file/examples/basic/conf/app.properties
go run . -manual
```

服务保持运行，`Ctrl+C` 退出。另开一个终端改写挂载文件，即可看到变化打印：

```bash
echo 'pool.max-idle=2' > mount/application.properties
# 打印：pool config: {MaxIdle:4 MaxConnAge:2s} -> {MaxIdle:2 MaxConnAge:2s}
```

不带 `-manual` 时，示例自己改写挂载（kubelet 式的 `..data` 原子交换），并依次断言：超过
`pool.max-conn-age` 的连接被关闭并换新；刷新后用旧配置创建的连接被关闭、新连接携带新配置；
新连接可被复用。打印 `pool self-test passed` 后退出：

```bash
go run .
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。

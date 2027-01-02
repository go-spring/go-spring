# starter-config-k8s 示例

演示 starter-config-k8s 的 Kubernetes ConfigMap 配置加载。

## 功能验证

- **ConfigMap 加载**：从 K8s ConfigMap 读取配置
- **热更新**：监听 ConfigMap 变化并动态刷新
- **连接池**：整个 `pool.*` 绑定为一个 `gs.Dync[PoolConfig]`；配置快照失效的连接在下一次使用时被退役（见 `pool.go`）

> 注意：读取并监听真实 ConfigMap 需要 Kubernetes 集群。本地默认使用示例内置的 mock
> API（`conf/kubeconfig`，由 `k8smock.go` 提供 `app-config`），无需集群即可运行；
> 集群部署时把 `K8S_KUBECONFIG` 设为空，改用 ServiceAccount 认证。

## 连接池如何跟随动态配置

连接池自身没有任何刷新逻辑：每条连接记住创建时的 `PoolConfig`，`Get`/`Put` 时年龄超过 `pool.max-conn-age`、或快照与当前 `gs.Dync` 值不同的连接会被关闭。完整讲解见 [starter-config-file 示例](../../starter-config-file/examples/basic/conf/app.properties/README_CN.md)；本目录的 `pool.go` 是它的逐字节副本。

## 手动验证

```bash
cd starter/starter-config-k8s/examples/basic
go run . -manual
```

本地直接运行会连示例内置的 mock API；要看真实 ConfigMap 的热更新需在 K8s 集群中运行
（见 `deploy/`）。

服务保持运行，`Ctrl+C` 退出。

在集群中另开一个终端编辑 ConfigMap，即可看到连接池配置变化打印：

```bash
kubectl edit configmap app-config      # 或：kubectl patch configmap app-config ...
# 打印：pool config: {MaxIdle:8 MaxConnAge:30s} -> {MaxIdle:2 MaxConnAge:1h0m0s}
```

## 冒烟测试

```bash
./check.sh
```

`check.sh` 启动示例；示例连内置 mock API 读取 ConfigMap，连接池按解析出的配置创建并复用一条连接后自动退出，退出码 0 表示通过。
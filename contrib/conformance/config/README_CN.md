# config

[English](README.md) | [中文](README_CN.md)

共享的配置边界一致性探针：所有配置 starter 都要满足的配置契约，用同一个
`check.sh <backend>` 驱动，而不是每个 starter 各复制一份。

## 结构

| 路径 | 职责 |
|---|---|
| `probe/` | 一个二进制导入七个配置 starter（apollo、consul、etcd、file、k8s、nacos、vault）；后端只由 `conf/app.properties` 选择 |
| `publish/` | 通过各后端自己的 API 写入或删除探针文档（`publish <backend> [--namespace <id>] set <key> <content>` / `delete <key>`） |
| `mock-apollo/` | `apollo` 后端的替身 Apollo 服务；提供 agollo 驱动的端点，并暴露 `/publish` / `/delete` 供 `publish` 调用 |
| `mock-k8s/` | `k8s` 后端的替身 Kubernetes API 服务；提供 ConfigMap GET 和 informer 的 list + watch，并暴露 `/publish` / `/delete` 供 `publish` 调用 |
| `check.sh` | 针对一个后端跑断言：`bash check.sh <apollo\|consul\|etcd\|file\|k8s\|nacos\|vault>` |

## 验证内容

- 非法内容保留上一份好值：发布 `demo.message=oops` 使刷新失败，绑定的 int 保持 42
- 删掉 optional 导入退回默认值（`VALUE=0`）
- `-Ddemo.message=7` 覆盖远端值
- `GS_DEMO_MESSAGE=8` 覆盖远端值
- 必填导入的键缺失时启动失败（非零退出）
- 仅 Nacos：服务端重启后重连并恢复监听；namespace 隔离（无 v1 console namespace API 时跳过）

## 后端

| 后端 | 后端准备方式 | 额外断言 |
|---|---|---|
| `apollo` | `check.sh` 在 127.0.0.1:18080 启动 `mock-apollo` | 无 |
| `consul` | 调用方 `examples/basic` 的 compose，127.0.0.1:8500 | 无 |
| `etcd` | 调用方 `examples/basic` 的 compose，127.0.0.1:2379 | 无 |
| `file` | `publish` 写入临时目录，无服务端 | 无 |
| `k8s` | `check.sh` 在 127.0.0.1:18081 启动 `mock-k8s`，并写一份指向它的 kubeconfig | 无 |
| `nacos` | 调用方 `examples/basic` 的 compose，127.0.0.1:8848 | 重启重连、namespace 隔离 |
| `vault` | 调用方 `examples/basic` 的 compose，127.0.0.1:8200 | 需要 `VAULT_TOKEN`（默认 `root`） |

## 运行

每个配置 starter 的 `examples/basic/check.sh` 在后端已启动时就绪后调用本脚本
（`apollo`、`k8s` 和 `file` 不需要已启动的服务端）：

```bash
bash contrib/conformance/config/check.sh <backend>
```

脚本从本模块构建二进制，在临时目录里工作，退出时清理。

## 新增后端

新的配置 starter 接入共享探针，而不是自带一份：把它加进 `probe/`，给
`publish/` 加上 `set` / `delete` 分支，在 `check.sh` 里加上它的
`IMPORT` / `MISSING` / `K` 分支，并从它的 `examples/basic/check.sh` 调用
`check.sh <backend>`。

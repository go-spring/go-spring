# gs-console

[English](README.md)

`gs-console` 是 [`gs`](../gs) 的外部工具，提供一个本地 Web 工作台，用于编辑、校验并向用户自选的后端（`etcd`、`nacos` 或本地 `file`）发布 Go-Spring 的 6 份治理规则文档，同时可代理查询目标实例的 actuator `/governance` 端点以确认规则收敛。

## 定位

Go-Spring 的治理控制面由 6 个并列根组成（`loadbalance`、`timeoutretry`、`ratelimit`、`circuitbreaker`、`admission`、`fault`），每个根各自一份文档。纯手写或用 `etcdctl` / Nacos 控制台发布有两个不便：

1. etcd 没有官方 Web 控制台；Nacos 控制台也不了解 Go-Spring 的文档格式。
2. 拼写或字段约束错误要等到文档推送到业务进程被拒后才会暴露。

`gs-console` 是一个**无状态的薄规则发布器**：它在写入后端前直接调用与治理 source starter 相同的 `source.Parse[T]` 做校验，按 `app-name` 自动推导各根的默认 key / dataId；存储、鉴权、审计和历史回滚仍归配置中心本身。

## 安装与运行

将 `gs-console` 安装在与 `gs` 同一目录后，即可通过 `gs console` 启动：

```bash
go install ./gs/gs
go install ./gs/gs-console

gs console
```

也可以直接运行：

```bash
cd gs/gs-console
go run . --addr 127.0.0.1:8640
```

命令行参数：

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--addr` | `127.0.0.1:8640` | 监听地址（未显式指定且默认端口被占用时回退到本地随机端口） |
| `--no-open` | `false` | 不自动打开浏览器 |
| `-v` / `-vv` | `0` | 调试输出级别（`-v` 记录 argv 与请求，`-vv` 记录读取/发布细节） |
| `--version` | `false` | 输出两行描述与版本（遵循 `gs` 外部工具协议） |

## 支持的后端与默认地址

| 后端 | 必填项 | 默认文档地址 |
|---|---|---|
| `etcd` | `endpoints`、`app-name`（或显式覆盖地址） | `/<app-name>/governance/<root>.yaml` |
| `nacos` | `server`、`app-name`（或显式覆盖地址） | `<group>/<app-name>-governance-<root>.yaml`（`group` 默认 `DEFAULT_GROUP`） |
| `file` | `dir`（或显式覆盖地址） | `<dir>/<root>.yaml` |

页面中填写的账号/密码/Token 仅随请求在内存中传递，不落盘。

## 校验边界

- 本地校验复用 `source.Parse[T]`，能拦截语法错误、字段绑定错误、`expr` 约束以及各根类型的 `Validate()` 错误。
- 进程相关的校验（例如该进程是否注册了某个自定义 limiter 实现）只能在实例 Apply 阶段判定；发布后可通过页面底部的“实例收敛观察 (`/governance`)”确认 `applied == seen`、`state == ready`，勾选 `含生效文档 (?doc=1)` 还可直接展开查看实例当前生效的规则内容。
- 页面提供“跳过校验”复选框（默认关闭），用于在测试时故意推送非法文档，验证实例拒绝非法推送并保持旧规则生效的行为。

## 测试

单元测试覆盖全部 6 个根的默认模板、地址推导、本地文件原子写、HTTP API、发布前校验拦截与 `/governance` 代理：

```bash
cd gs/gs-console
go test -gcflags="all=-N -l" -count=1 ./...
```

真实后端冒烟测试（需要 Docker）：

```bash
bash gs/gs-console/example/check.sh        # etcd
bash gs/gs-console/example/check-nacos.sh  # nacos
```

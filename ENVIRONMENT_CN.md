# Go-Spring 运行环境

[English](ENVIRONMENT.md) | [中文](ENVIRONMENT_CN.md)

这份文档讲的是在本地把仓库跑起来、验证一次改动所需要知道的事，也就是工具链、工作区、常用脚本和示例冒烟。只和某一台机器或者内网有关的限制不写在这里。哪些项是坏的、哪一项不算回归，见 [KNOWN_ISSUES_CN.md](KNOWN_ISSUES_CN.md)。

## 1. 工具链

- `go.work` 声明的是 `go 1.27`，编译要用不早于它的工具链。
- `scripts/gofmt-all.sh` 依赖的 `goimports` 不随工具链一起发行，要单独安装，也就是 `go install golang.org/x/tools/cmd/goimports@latest`。它要用不早于 `go.work` 的工具链编译，旧的二进制解析不了新的语法，遇到那种文件时整个脚本会中止。

## 2. 工作区

- 仓库根目录没有 `go.mod`，365 个模块都在 `go.work` 的 `use` 列表里，内部依赖靠 `go.work` 解析。
- 从仓库根目录编译某个成员模块，写 `go build -C <模块的绝对路径> ./...`。
- 不在 `go.work` 里的模块，比如 `temp/` 下的那些，要加上 `GOWORK=off` 才能编译，它们通过自己的 `replace` 指回本仓库。
- **`go mod tidy` 在这个仓库里跑不通。** 它会去代理拉取仓内模块已经发布的版本，遇到没发布或者落后的版本就失败。不要把这个错误读成「改动坏了」，`go build ./...` 走的是 `go.work` 的本地树，用它来验证。确实需要整理的时候，用 `GOWORK=off go mod tidy -e`，跑完必须看 diff：只有 `require` 分组和 `// indirect` 标记的变化才留，别的变化一律还原（2026-12-25）。
- **编译 main 包会占住 git 的索引锁。** 工具链给 main 包盖版本戳的时候会跑一次 `git status`。`scripts/check-build-all.sh` 已经带了 `-buildvcs=false`；自己编译 main 包时可以加同样的参数，撞到 `index.lock` 的时候先看看有没有后台编译在跑。
- 默认在当前分支就地编辑，不建 worktree，除非用户显式要求。也不要主动提 worktree 这个选项（2026-07-22）。
- **工作过程里的文档不提交。** 根目录的 `TODO-*`、`temp/` 下的临时笔记和临时目录只留在工作区。`temp/` 里既有已提交的文章和示例，也有没被忽略的临时目录，所以暂存用 `git add -u` 或者逐文件确认，不要用 `git add -A`。

## 3. 常用脚本

| 脚本 | 做什么 | 什么时候跑 |
|---|---|---|
| `scripts/gofmt-all.sh` | 用 `goimports` 统一格式和两组导入；`--check` 只检查、不改文件 | 改了 Go 源码之后 |
| `scripts/check-config-namespace.sh` | 检查配置族的命名法，规则在 `starter/DESIGN_CN.md` §2.2 | 改了 starter 的配置前缀 |
| `scripts/check-schemas.sh` | 检查 `schema.json` 和 `Config` 声明一致；`-w` 重新生成漂移的 schema | 改了 `Config` |
| `scripts/check-driver-name.sh` | 检查 client 侧 `Driver` 的 `name` 参数保持不透明 | 改了 `driver.go`、`factory.go`、`server.go` |
| `scripts/check-ctx-root.sh` | 检查非测试代码里孤立的 ctx 根走 `log.RootFields()` | 改了非测试代码里的 context 用法 |
| `scripts/check-bare-go.sh` | 检查非测试代码的后台协程一律走 `goutil.Go`，不用裸 `go` | 新增或改动后台协程 |
| `scripts/check-examples.sh` | 跑示例冒烟，见下一节 | diff 触及了示例 |
| `scripts/check-control-plane.sh` | config 和 registry 适配器的真后端冒烟 | 动到了控制面的适配器 |
| `scripts/check-observability.sh` | 检查插桩规约，规约正文在 `starter/DESIGN_CN.md` §3 | 它不在 `check-all.sh` 里，动到可观测声明时手动跑 |
| `scripts/versions.sh` | BOM 版本基线，`check`、`diff`、`apply <module>` | 改的就是 `versions.yaml` 的时候 |
| `scripts/check-build-all.sh` | 编译 `go.work` 里的全部模块 | 见下一节的触发条件 |
| `scripts/check-all.sh` | 全量门禁，一次跑完上面大部分项和 `contrib/conformance` | 见下一节的触发条件，一遍大约 15 分钟 |
| `scripts/check-go-modules.sh` | 逐个模块跑 `go fix`、`modernize` 和 `go test` | 它会就地改写源码，不是只读的门禁，不要随手跑 |

`check-all.sh` 里的 `versions` 这一项现在是存量失败，见 [KNOWN_ISSUES_CN.md](KNOWN_ISSUES_CN.md)。

## 4. 构建和验证的范围

构建和测试的范围要限制在 diff 触及的模块里，也就是 `git diff --name-only` 列出来的文件所在的模块目录。如果改动了 Driver 或者注册的接缝，那么就再加上 `contrib/conformance`。diff 触及的示例要通过 `scripts/check-examples.sh <dir|glob>` 来验证。

只有用户要求时才跑全量的 `scripts/check-build-all.sh` 和 `check-all.sh`（2026-12-30；在此之前，改动跨共享内核、动 `go.mod` 或 `go.work` 的版本也会触发）。全量跑一遍接近半小时，其中 364 个模块的编译就占 9 分钟，而它找到的主要是 [KNOWN_ISSUES_CN.md](KNOWN_ISSUES_CN.md) 里的存量失败，那些单独找时间修。改到共享内核时这样覆盖：按 import 路径搜出引用了被改包的模块，和改动的模块一起跑 vet 和 test。再跑改动可能影响的定向脚本，每个只要几秒：改了 `Config` 跑 `scripts/check-schemas.sh`，改了 context 跑 `scripts/check-ctx-root.sh`，改了后台协程跑 `scripts/check-bare-go.sh`，改了 Driver 跑 `scripts/check-driver-name.sh`。

## 5. 示例冒烟

- **入口统一是 `cloud/smoke` 的 `smoke.Run(test)`**，需要先设属性的写 `smoke.Configure(fn).Run(test)`。示例不自己写切换工作目录、等待就绪和取 bean 的代码，这些由 `smoke.Run` 负责。`test` 返回之后它打印 `SMOKE OK`，然后给自己发 `SIGTERM`，进程以 0 退出。
- **`smoke.Run` 按调用位置找到示例目录。** 它先切到调用它的文件所在的目录，所以不管从哪里启动示例，读到的都是示例目录下的 `conf/app.properties`，示例里的相对路径也都相对这个目录。这要求 `main.go` 直接调用 `smoke.Run`，并且编译时不加 `-trimpath`，因为这两件事都会让编译器记录的文件名里丢掉目录。二进制在别的路径下运行、那个目录不存在的时候，保持启动时的工作目录。`smoke.Run` 在应用启动后固定等 500ms 再跑 `test`，因为 gs 没有「server 都起来了」这样的信号，所以 `test` 运行时 server 可能还在启动。
- **每个示例目录带一个 `check.sh`。** 现成的骨架是引入 `scripts/smoke/lib.sh`，然后依次调用 `smoke_require_docker`、`compose up -d`、`smoke_wait_healthy` 这类等待函数、`smoke_run_go_example`，最后用 `grep` 确认输出里有成功 marker。`lib.sh` 里还有 `smoke_wait_tcp`、`smoke_wait_http` 和 `smoke_cleanup`。
- **等容器就绪不靠端口（2026-12-31）。** 示例的 compose 给冒烟要等的每个容器配 healthcheck，`check.sh` 用 `smoke_wait_healthy <容器名> <秒数>` 等它。镜像里没有任何可用的探测手段、写不了 healthcheck 的时候，比如 `scratch` 镜像，改为用 `smoke_wait_http` 等服务发布的就绪端点，nats 和 Nacos 的示例是这么做的。`smoke_wait_tcp` 只用来等示例自己的进程。端口会在后面的服务能干活之前就打开；`smoke_wait_healthy` 超时会打出 Docker 自己的探测日志，能分清是容器没起来还是探测命令写错了。等待的秒数要覆盖 healthcheck 自己的预算，也就是 `start_period` 加 `interval` 乘 `retries`。检查方法：把 `smoke_wait_tcp` 的调用列出来，确认每一处等的都是示例进程自己监听的端口。
- **没跑起来的冒烟不算通过。** `check-examples.sh` 默认把 `SMOKE_REQUIRE_DOCKER` 设成 1，所以缺 docker 的时候 `smoke_require_docker` 会报错退出，而不是跳过。只有没有 docker 的机器才用 `SMOKE_REQUIRE_DOCKER=0` 主动退出，这时候汇总会把跳过和通过分开来数。CI 里每个示例一个 job。
- **示例一次跑一个。** CI 里每个示例一个 job，`scripts/check-examples.sh` 是串行循环，这是唯一支持的跑法。端口在不同示例之间复用是有意的（示例自己监听的端口和 compose 映射到宿主机的端口都算：2379 出现在 15 个示例里，20000 出现在 7 个里），所以在一台机器上同时起两个示例会相撞：第二个绑定失败但进程不退，冒烟直连时打到第一个示例的服务上，报出来的错误和端口无关。新写的示例跟着同族示例用同样的端口，监听地址写 `127.0.0.1:port`（2026-12-30）。同一个配置项同时也是冒烟客户端要拨的地址，`127.0.0.1:port` 作 URL、TLS 的 ServerName、注册地址都合法，简写 `:port` 只有监听这一半没问题。例外是要注册到跑在容器里的注册中心的地址，比如 kitex 的 `naming-consul` 示例，它保持 `:port`，这样注册出去的是宿主机自己的 IP 而不是回环地址。要给每个示例一个独占端口，得改一半以上示例的配置、`check.sh`、compose 和 README（2026-12-30 拍板）。

新写 `check.sh` 的时候，下面这几处是踩过的坑，动手前可以先看 `scripts/smoke/lib.sh` 的头注释：

- `compose` 要带显式的项目名，比如 `-p gs-<名字>-example`，否则 `down -v` 会拆掉另一个示例正在用的容器。
- 编译通过、进程退出码是 0，都不代表冒烟通过，判定靠输出里的成功 marker。
- `mqadmin` 这类命令失败了也返回 0，要按输出文本判定结果。
- 在前台的沙箱里，`/dev/tcp` 探测总是失败，就绪门槛要用容器内的探测，比如 `docker exec <容器> cqlsh -e "DESCRIBE CLUSTER"`。

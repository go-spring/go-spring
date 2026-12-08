# gs

`gs` 目录存放 Go-Spring 生态的命令行工具和项目脚手架。

- `gs` 是主入口，内置 `init`、`gen`、`add` 子命令，并会自动分发同目录下前缀为 `gs-` 的外部工具（如 `gs-http-gen`、`gs-mock`、`gs-console`）。
- `gs-http-gen`、`gs-mock`、`gs-console` 保持独立模块，各自维护，分别用于 HTTP IDL 处理、测试 mock 代码生成和治理规则本地 Web 控制台等场景。

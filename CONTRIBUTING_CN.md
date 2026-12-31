# 贡献 Go-Spring 的指南

[English](CONTRIBUTING.md) | [中文](CONTRIBUTING_CN.md)

首先，感谢你关注并支持 Go-Spring 项目！
在贡献之前，请先阅读我们的 [贡献者行为准则](CODE_OF_CONDUCT_CN.md)。

我们欢迎各种形式的贡献，包括提交 Issue、完善文档、修复 Bug、开发新功能等。请按照以下指引参与贡献。

## 目录

* [提交 Issue](#提交-issue)
* [提交 Pull Request](#提交-pull-request)
* [分支命名规范](#分支命名规范)
* [开发环境](#开发环境)
* [编码规范](#编码规范)
* [提交信息格式](#提交信息格式)
* [联系我们](#联系我们)

## 提交 Issue

* 在提交前，请先搜索现有 Issue，避免重复。
* 写清预期行为、实际结果和复现步骤。
* 如有版本、日志、截图、运行环境等信息，请一并附上。

## 提交 Pull Request

1. **Fork 仓库并创建新分支**

   ```bash
   git checkout -b feature/your-feature-name
   ```

2. **保持一致的代码风格**

    * 遵循下文的[编码规范](#编码规范)。
    * 推荐使用 [`golangci-lint`](https://github.com/golangci/golangci-lint) 进行本地检查。

3. **编写测试用例**

    * 所有新功能或 Bug 修复必须配备单元测试。
    * 使用 Go 内置 `testing` 包，测试文件命名为 `xxx_test.go`。
    * 示例：

      ```go
      func TestAdd(t *testing.T) {
          result := Add(1, 2)
          if result != 3 {
              t.Errorf("expected 3, got %d", result)
          }
      }
      ```

4. **更新文档**

    * 如果变更影响使用或接口，请同步更新 README 或代码注释。

5. **提交并创建 Pull Request**

    * 清晰说明：

        * **What**：本次修改的内容
        * **Why**：修改原因
        * **How**：实现方式
        * **Testing**：测试情况
    * 关联相关 Issue（如有）。

默认情况下，我们认为你的贡献可以按照 [Apache License 2.0](LICENSE) 授权。

## 分支命名规范

* `feature/xxx` – 新功能
* `fix/xxx` – Bug 修复
* `doc/xxx` – 文档更新
* `refactor/xxx` – 代码重构

## 开发环境

工具链、工作区、常用脚本和示例冒烟都写在 [ENVIRONMENT_CN.md](ENVIRONMENT_CN.md) 里。简单地说，构建和测试只跑 diff 触及的模块，触及的示例用 `scripts/check-examples.sh <dir|glob>` 来验证。

## 编码规范

本仓库的代码统一遵循 [CODING_GUIDELINES_CN.md](CODING_GUIDELINES_CN.md)。命名、格式、错误处理、日志、测试等约定以该文档为准。

## 提交信息格式

`项目名/模块名：提交信息`，可以多行。

提交信息可使用英文或中文，请注意拼写和表达清晰。

## 联系我们

* 可通过 GitHub Issue 提问或反馈
* 参与项目讨论区交流

感谢你为 Go-Spring 做出的贡献！

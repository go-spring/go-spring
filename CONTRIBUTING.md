# Contributing to Go-Spring

[English](CONTRIBUTING.md) | [中文](CONTRIBUTING_CN.md)

First of all, thank you for your interest in and support of the Go-Spring project!
Before contributing, please read our [Contributor Code of Conduct](CODE_OF_CONDUCT.md).

We welcome all kinds of contributions, including reporting issues, improving documentation, fixing bugs, and developing
new features. Please follow the guidelines below to contribute.

## Table of Contents

- [Submitting Issues](#submitting-issues)
- [Submitting Pull Requests](#submitting-pull-requests)
- [Branch Naming Guidelines](#branch-naming-guidelines)
- [Development Environment](#development-environment)
- [Coding Guidelines](#coding-guidelines)
- [Commit Message Format](#commit-message-format)
- [Contact Us](#contact-us)

## Submitting Issues

- Search existing issues before submitting to avoid duplicates.
- Describe the expected behavior, the actual results, and the steps to reproduce them.
- If you have them, attach the version, the logs, screenshots, and environment information.

## Submitting Pull Requests

1. **Fork the repository and create a new branch**

   ```bash
   git checkout -b feature/your-feature-name
   ```

2. **Maintain consistent coding style**

    * Follow the [Coding Guidelines](#coding-guidelines).
    * Recommended: [`golangci-lint`](https://github.com/golangci/golangci-lint) for local linting.

3. **Write tests**

    * All new features or bug fixes must include unit tests.
    * Use Go’s `testing` package; test files should be named `xxx_test.go`.
    * Example:

      ```go
      func TestAdd(t *testing.T) {
          result := Add(1, 2)
          if result != 3 {
              t.Errorf("expected 3, got %d", result)
          }
      }
      ```

4. **Update documentation**

    * If your changes affect usage or APIs, update README or code comments.

5. **Submit and create a Pull Request**

    * Clearly describe:

        * **What**: What changes are made
        * **Why**: Why the changes are needed
        * **How**: How it was implemented
        * **Testing**: How it was tested
    * Link related issues if applicable.

All contributions are assumed to be licensed under the [Apache License 2.0](LICENSE).

## Branch Naming Guidelines

* `feature/xxx` – New feature
* `fix/xxx` – Bug fix
* `doc/xxx` – Documentation updates
* `refactor/xxx` – Code refactoring

## Development Environment

The toolchain, the workspace, the scripts in daily use, and the example smoke tests are documented in [ENVIRONMENT.md](ENVIRONMENT.md). In short: build and test only the modules your diff touches, and verify an example you touched with `scripts/check-examples.sh <dir|glob>`.

## Coding Guidelines

Follow [CODING_GUIDELINES.md](CODING_GUIDELINES.md) for all code in this repository. It is the single source for naming, formatting, error handling, logging, testing, and other coding conventions.

## Commit Message Format

`project/module: commit message`, spanning one or more lines.

Commit messages may use English or Chinese. Please be aware of spelling and clarity.

## Contact Us

* Open an issue on GitHub for questions or feedback.
* Join project discussions via the community forum or chat.

Thank you for contributing to Go-Spring!

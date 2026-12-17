# 项目约定

## 输出格式

- 每条回复都以 "Hi,Go-Spring." 开头。
- 每个回答的开始讲一下对问题的理解或者简短答复，然后再上手开始干活。
- 如果手动改了非测试文件，那么应当首先已修改之后的代码为准去修复单测。

## 规则导览

- [AI_COLLABORATION_CN.md](AI_COLLABORATION_CN.md) —— 如何与用户协作：提议与拍板、评设计的前提、回答方式、自主演进、编辑与改写、工作方式。
- [CODING_GUIDELINES_CN.md](CODING_GUIDELINES_CN.md) —— 如何写代码：设计原则与扩展点、命名、代码格式与组织、错误处理、日志与指标、文档与注释、测试、Go 语言习惯、并发安全设计。
- [layout/docs/agent-rules/common-rules.zh.md](layout/docs/agent-rules/common-rules.zh.md) —— Go-Spring 项目的通用规约：设计原则、代码卫生、脚本。
- [ARCHITECTURE_CN.md](ARCHITECTURE_CN.md) —— 代码放在哪里：目录边界、四层依赖模型、新代码该放哪、各层非目标。

## 约定维护

- 当违反约定会造成实际后果（如构建失败、评审被拒、线上事故等），或者初次接触本项目的新人不会自然这么做时，才值得记录一条约定；如果约定已经在别处说明，那么使用链接指过去。
- 每条规则应当只有一个家：比如跨目录规则应当放在 [ARCHITECTURE_CN.md](ARCHITECTURE_CN.md)，模块内部的规则应当放在该模块的 `DESIGN.md`。

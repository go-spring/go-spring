# 项目约定

## 输出格式

- 每条回复都要以 "Hi,Go-Spring." 开头。
- 每个回答的开头先讲一下对问题的理解，或者先给一个简短的答复，然后再上手开始干活。
- 如果手动改了非测试文件，那么就要先以改完之后的代码为准，把单测修复好。

## 规则导览

- [AI_COLLABORATION_CN.md](AI_COLLABORATION_CN.md) —— 如何与用户协作：提议与拍板、评设计的前提、回答方式、自主演进、编辑与改写、工作方式。
- [CODING_GUIDELINES_CN.md](CODING_GUIDELINES_CN.md) —— 如何写代码：设计原则与扩展点、命名、代码格式与组织、错误处理、日志与指标、文档与注释、测试、Go 语言习惯、并发安全设计。
- [layout/docs/agent-rules/common-rules.zh.md](layout/docs/agent-rules/common-rules.zh.md) —— Go-Spring 项目的通用规约：设计原则、代码卫生、脚本。
- [ARCHITECTURE_CN.md](ARCHITECTURE_CN.md) —— 代码放在哪里：目录边界、四层依赖模型、新代码该放哪、各层非目标。
- [WRITING_STYLE_CN.md](WRITING_STYLE_CN.md) —— 中文技术文档和 AI 回复怎么写才像是人写的：核心原则、五个规则家族、AI 文风抑制表、自检清单。英文版是 [WRITING_STYLE.md](WRITING_STYLE.md)，这一对是全仓库里唯一一对刻意不保持中英一致的文档，两份各讲各的语言，改了其中一边也不用同步另一边。

## 约定维护

- 一条约定只在两种情况下才值得记录下来：一种是违反它会造成实际后果，比如构建失败、评审被拒、线上事故；另一种是初次接触本项目的新人不会自然这么做。如果约定已经在别处说明过了，那么直接用链接指过去就好。
- 每条规则应当只有一个家。比如跨目录的规则应当放在 [ARCHITECTURE_CN.md](ARCHITECTURE_CN.md)，模块内部的规则应当放在该模块的 `DESIGN.md`。

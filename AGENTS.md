# Project Conventions

## Output Format

- Start every reply with "Hi,Go-Spring.".
- Start every reply by stating your understanding of the question or a brief answer, then start the work.
- Answer only what was asked. If asked for facts, give facts only, such as call sites, dependency edges, and line numbers. Analysis, such as judging whether a design is good or suggesting how to change it, appears only when the user explicitly asks for it, and it is delivered in one pass (2026-09-28).
- Do not end with probing questions such as "do you need me to ...?"; the user will raise their own requests.
- When unsure whether to expand, default to not expanding.

## Rule Map

The documents fall into eight kinds, by the question each one answers, and each kind has one home:

- **Guidance**, how to work with the user: [AI_COLLABORATION.md](AI_COLLABORATION.md) — proposals and decisions, self-directed evolution, editing and rewriting.
- **Discovery passes**, how to run the pass the user triggers by hand, which the AI does not start on its own: [DISCOVERY.md](DISCOVERY.md) — how a pass starts, the principles, the fixed actions of a round. The Chinese version is [DISCOVERY_CN.md](DISCOVERY_CN.md).
- **Rules for code**, how to write code: [CODING_GUIDELINES.md](CODING_GUIDELINES.md) — design principles and extension points, naming, code formatting and organization, error handling, logging and metrics, documentation and comments, testing, Go idioms. It has two layers, the general one and the one that applies to this repository only. Projects stamped from the `layout/` template follow the general layer, and the template's own conventions are in [layout/docs/agent-rules/](layout/docs/agent-rules/common-rules.en.md).
- **Rules for design**, where code goes and what the framework's contracts are: [ARCHITECTURE.md](ARCHITECTURE.md) — directory boundaries, the dependency layers, where new code goes, the extension-point contract, and the closed proposals. Module-local rules live in each module's own `DESIGN.md`.
- **Runtime environment**, how to run and verify: [ENVIRONMENT.md](ENVIRONMENT.md) — toolchain, workspace, scripts in daily use, build and verification scope, example smoke tests.
- **Known issues**, what is broken and which failures are not regressions: [KNOWN_ISSUES.md](KNOWN_ISSUES.md).
- **Status**, where the project and each family stand: [STATUS.md](STATUS.md) — overall status, the status of each family, work in progress and open decisions.
- **Writing style**: [WRITING_STYLE.md](WRITING_STYLE.md) — how to write English prose so it reads as human-written: core principle, five rule families, AI-pattern suppression table, self-check list. The Chinese guide is [WRITING_STYLE_CN.md](WRITING_STYLE_CN.md); this pair is the one place where the two languages are deliberately not kept in step, since each guide describes its own language.

Before you start work, read the two short documents, which are the collaboration rules and the runtime environment. For the other six, read the relevant section when the task calls for it. A code change reads the coding guidelines and the architecture document, writing a document reads the writing-style guide, a failed verification checks the known issues first, a question about progress reads the status, and a request for a discovery pass reads how a pass runs.

## Maintaining Conventions

- Record a convention only when breaking it causes real consequences (build failure, review rejection, production incident, etc.) or a competent newcomer would not naturally do it this way; if the convention is already explained elsewhere, link to it.
- Every rule should have one home: for example, cross-directory rules belong in [ARCHITECTURE.md](ARCHITECTURE.md), and module-local rules belong in that module's `DESIGN.md`.
- Design and guidance are kept apart. How the framework resolves and assembles something is design, and it goes in the architecture document and in each module's `DESIGN.md`. How code should be written is the coding guidelines. Neither of them records how a script is run.
- When you write a rule, put in three things: when it applies, what to do, and why. State the reason as a cost in behavior and not as the user's emotional reaction, and turn a term only you understand into something concrete. A rule that can check itself also says how to check it.

When you are unsure where a piece of content belongs, go back to the rule map above and see which question it answers.

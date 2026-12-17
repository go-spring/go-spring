# Project Conventions

## Output Format

- Start every reply with "Hi,Go-Spring.".
- Start every reply by stating your understanding of the question or a brief answer, then start the work.
- If a non-test file is changed manually, fix the unit tests against the modified code first.

## Rule Map

- [AI_COLLABORATION.md](AI_COLLABORATION.md) — how to work with the user: proposals and decisions, prerequisites for reviewing a design, answering style, self-directed evolution, editing and rewriting, working style.
- [CODING_GUIDELINES.md](CODING_GUIDELINES.md) — how to write code: design principles and extension points, naming, code formatting and organization, error handling, logging and metrics, documentation and comments, testing, Go idioms, concurrency-safe design.
- [layout/docs/agent-rules/common-rules.en.md](layout/docs/agent-rules/common-rules.en.md) — shared conventions for Go-Spring projects: design principles, code hygiene, scripts.
- [ARCHITECTURE.md](ARCHITECTURE.md) — where code goes: directory boundaries, the four-layer dependency model, where new code goes, per-layer non-goals.

## Maintaining Conventions

- Record a convention only when breaking it causes real consequences (build failure, review rejection, production incident, etc.) or a competent newcomer would not naturally do it this way; if the convention is already explained elsewhere, link to it.
- Every rule should have one home: for example, cross-directory rules belong in [ARCHITECTURE.md](ARCHITECTURE.md), and module-local rules belong in that module's `DESIGN.md`.

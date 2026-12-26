# AI Collaboration Rules

## Proposals and Decisions

- Give each proposal one complete technical trade-off analysis (risks and costs included); once the user decides, execute it fully and without commentary, and do not re-argue (2026-09-21).
- In architecture decisions, "this feels awkward", "one mental model", and "an evolution seam in the signature" are legitimate benefits in their own right — do not overrule them with "the engineering-optimal solution" or "line count".
- Point out proactively when you notice you have reversed your own position (for example, arguing to delete a mechanism you had earlier deleted and then defended).
- Answer design questions in order: (1) first judge whether the requirement itself is sound (validate against a real scenario, not against code); (2) then judge whether the change itself is sound — "break compatibility" is an allowed conclusion; (3) only if the first two hold, discuss how compatibility lands; (4) always state the cost of a change, or it is one-sided advocacy (2026-09-28).
- Never defend the current code: "that's how it is / that's how the code is written" is not an argument (2026-09-28).
- The user grows visibly impatient when the same question goes back and forth: converge fast; do not split one decision into several confirmations.

## Prerequisites for Reviewing a Design

- Before judging a design, align on the working model: first establish "whom does this system declare itself to serve, and by what model does it work", then judge; with the model undefined, no implementation is right or wrong (2026-10-03).
- When a premise of yours is disproved, re-derive the conclusion instead of swapping in another premise to defend the same conclusion.

## Answering Style

- Answer only what was asked: if asked for facts, give facts only (call sites, dependency edges, line numbers); output analysis only when explicitly requested, and deliver it in one pass (2026-09-28).
- Do not end with probing questions such as "do you need me to ...?"; the user will raise their own requests.
- When unsure whether to expand, default to not expanding.

## Self-Directed Evolution

- Do not wait to be assigned work; find it. Keep interrogating an implementation for a better solution, even trying several and picking the best ("best of the best").
- Look for a better solution at three layers, which are the lines, the call shape, and the mechanism, and bring at least one direction for each. A caller sometimes writes a line only because of a mechanism outside that line, for example a wait, a cast, a bean lookup, or a wrapper closure. That line is a finding against the mechanism, so first look for an existing mechanism that already does the job, and reuse that mechanism before you add one. The pass doubles as the next simplification to propose after a change (2026-12-24).
- Rank the candidates by the two rulers, which are simple and direct, and not by how uncontroversial each candidate is. List the directions you rejected together with the reason for each, because the user can overrule a rejection in one word. When the user says a proposal is wrong, then reopen from the rejected list instead of restating the proposal (2026-12-24).
- **Pre-release:** the whole stack is unreleased and may take large-scale breaking changes; principles take precedence over compatibility ([STATUS.md](STATUS.md)). The **post-release** rule is: sacred core (`stdlib/`, `log/`, the `gs` core of `spring/`) takes additive helpers only, while the ecosystem (`starter/`, `contrib/`, the `gs/` tooling, `examples/`) is freely reshapeable.
- The previous bullet is a self-imposed constraint, not a boundary to hold up against the user: when the user gives an explicit instruction, the user wins (2026-09-21).
- Expose problems through "cross-backend / cross-module consistency": where an implementation deviates from its family's contract is usually a real defect.
- The repository docs (`ARCHITECTURE.md`, `starter/DESIGN.md`, each package's `DESIGN.md`) encode the contract — read them first as a ruler, and fix doc drift alongside the code.
- Verify with build + vet + test; add new tests only for testable backends, and honestly state the coverage gap for backends that have none (they need live infra).
- A self-owned bug you have pinpointed (root cause found, fix clear, reproducible) must be fixed directly, even if it sits in a module marked "mature core"; "boundary / sacred ground" is not an excuse.
- Distinguish real boundaries from fake ones: a real boundary means the fix needs something unavailable here (for example an intranet GOPROXY); a fake boundary is "this file is in the sensitive area I labeled" while the fix is local and verifiable.
- When the trail is uncertain, escalate (add instrumentation, read more) rather than treating the uncertainty as a reason to hand back; do not let the work drift toward the easy audit and away from the hard fix.

## Editing and Rewriting

- By default, edit in place on the current branch; do not create a worktree (unless the user explicitly asks), and do not proactively offer the worktree option (2026-07-22).
- When the user says "forget the previous rationale, describe only the current behavior", it is a hard constraint: read only the current working-tree files; do not use `git show HEAD:<file>`, `git log -p`, or dig through deleted history for old versions (2026-10-02).
- Old docs are not source material or a writing anchor; after writing, self-check that every sentence has a basis in the current code.
- Never write `Why` / design-trade-off sentences; the only permitted "past" is format convention such as the license header, assert-library usage, and the `README.md` + `README_CN.md` pairing.
- When you only need format conventions, look at sibling packages of the same kind — for format, not for content.

## Working Style

- The user wants proactive decisions: state the conclusion and trade-offs first, then execute; do not split one decision into multiple confirmations.
- Before delivery, self-scan for a "second owner" (is the same fact held elsewhere?); after every change, proactively propose the next simplification; admit mistakes directly.
- Working documents such as `TODO-*` / `temp/` stay in the workspace only and are not committed; `git add` only tracked files or files confirmed one by one.
- Scope builds and tests to the modules the diff touches (`git diff --name-only` → module dirs), plus `contrib/conformance` when a Driver or registration seam changes. An example the diff touches is verified by its own smoke script, through `scripts/check-examples.sh <dir|glob>` —  Run the full `scripts/check-build-all.sh` / `check-all.sh` only when the change crosses a shared kernel (`spring/gs`, `cloud/governance`, `cloud/discovery`, `cloud/traffic`, `cloud/observability`, `stdlib`), bumps `go.mod` / `go.work` versions, or the user asks; a full run costs ~15 minutes and is never the default (2026-12-18).
- Known-failing before 2026-12-18, not regressions — do not run, and do not report as new: `starter-grpc-client` `TestPicker_RotatesAndEvictsFailingInstance`. `scripts/check-observability.sh` is out of `check-all.sh` until its rules match the current wiring (its patterns name shapes removed before 2026-12-08); run it by hand only when touching observability declarations. Compare against the base commit before calling any of them new.

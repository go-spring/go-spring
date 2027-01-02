# Discovery Passes

This document describes what happens after the user triggers a discovery pass.

## 0. How a Pass Starts

1. First cut the scope into rounds. Which files are in scope, how many rounds there are, and what order the rounds are read in are all decided at this point, against the code as it is at that moment.
2. Then work through one round with the fixed actions in section 3, and write the conclusions into the results document as you go.
3. Report in the chat with the report format, and then wait for the user to ask for the next round or to change the direction.
4. Work one round at a time. The results document holds conclusions only, so long code listings stay out of it.

## 1. Goal and Boundaries

- The goal is a list of candidates, grouped by family.
- The user triggers a pass and gives its scope. The AI does not start a pass on its own (2026-12-30).
- No code changes happen during the pass. This rule holds for the duration of the pass only, and it takes precedence over the rule in [AI_COLLABORATION.md](AI_COLLABORATION.md) that a pinpointed bug is fixed directly. A finding is changed only after the user picks it from the list.
- The scope is handwritten Go code that is neither test code nor generated code, so `temp/` and `_test.go` files are left out. Whether a file is generated is decided by a `Code generated … DO NOT EDIT` marker before the `package` clause, not by its directory name (`idl/` may hold handwritten files; `kitex_gen/`, `proto/` and the like may hold generated ones). Tests, docs and shell scripts are left out by default, and you can add them when they are needed.
- A starter is read together with its examples, because the examples are the starter's callers and the lines that a mechanism forces out show up there.

## 2. Principles

- Look for a better solution at three layers, which are the lines, the call shape, and the mechanism, and bring at least one direction for each (2026-12-24). A caller sometimes writes a line only because of a mechanism outside that line, for example a wait, a cast, a bean lookup, or a wrapper closure. That line is a finding against the mechanism, so first look for an existing mechanism that already does the job, and reuse that mechanism before you add one.
- Rank the candidates by the two rulers, which are simple and direct, and not by how uncontroversial each candidate is (2026-12-24). Judge only the code in front of you. A problem in another caller is recorded as a limitation, and it is not a reason to reject a direction.
- List the directions you rejected together with the reason for each, because the user can overrule a rejection in one word. When the user says a proposal is wrong, then reopen from the rejected list instead of restating the proposal.
- Expose problems through "cross-backend / cross-module consistency": where an implementation deviates from its family's contract is usually a real defect.
- The repository docs (`ARCHITECTURE.md`, `starter/DESIGN.md`, each package's `DESIGN.md`, and `CODING_GUIDELINES.md`) encode the contract and the code rules. Read them first and use them as a ruler, and fix doc drift alongside the code.

The following cases are not structural findings, so they stay out of the findings list:

- Settled decisions. Duplication across families, an interface with one implementation, an unused parameter, a few repeated lines that are not extracted into a helper, a single smoke entry point, and actuator staying out of cloud are all settled decisions. When one of them comes up, record it under the rejected directions and name the decision it rests on.
- Duplication that only goes away when another layer of abstraction is added.
- Format problems that gofmt and lint can catch.
- Lines in an example that a known cause accounts for, which means a cause already registered in the known-causes section of the results document. Record the cause in one line together with the line count, and do not raise it again.

Small problems seen along the way get a section of their own in the results document, one line each. Dead code, a stale comment, and an inconsistent name are all small problems.

## 3. The Fixed Actions of a Round

1. **Read.** Read every file on the round's list from top to bottom. After each 1,000 lines or so, print one progress line in the chat that says what was read and how many candidates there are so far.
2. **Write notes per file.** For each file, first write one sentence on what the file is for, and then go block by block asking who needs each line to exist. The answer falls into one of three classes:
   - Own logic: the module's own business.
   - Forced by an outside mechanism: the line has to be there because of an API shape, a lifecycle, configuration binding, an upstream library, a script gate, or another module. Record the `file:line` and the name of the mechanism.
   - Left behind by earlier changes: dead code, duplication, and comments that no longer match the code.
3. **Look for an existing mechanism.** For each forced line, first check whether the framework already has a mechanism that does the job. Before the reading starts, write a mechanism inventory for the pass's scope, starting from the mechanism clauses in `DESIGN` and `ARCHITECTURE`. The inventory is rebuilt for each pass, and an entry is confirmed against the code before it is used.
4. **Compare with the family.** Record where the file differs in shape from its siblings in the same family.
5. **Give candidates.** For each file with a finding, give one direction per layer, and the layers are the lines, the call shape, and the mechanism. When there is no finding, record "read, no finding".
6. **Trace back.** When the round has a mechanism-level finding, then look up the mechanism it names in the mechanism index, because earlier findings may have been forced out by the same mechanism. Hang those findings under this one. The other way round also applies. When the file read in this round is a caller of a mechanism-level finding that is still open, then add one line to that finding which says whether this is another caller or whether the finding does not hold for this caller.
7. **Verify.** Verify a candidate before it goes into the findings list, as far as that is possible. A structural claim needs a check of every caller. A behavioral claim needs a prototype run with `go build -overlay`. Any candidate listed on the ground that behavior differs must be checked to actually differ before it goes into the list, by looking up the semantics of the API it calls or by a prototype run; a different way of writing the same behavior is not a finding and is deleted. When a direction is not verified, mark it as not verified and say how it can be verified.
8. **Report.** The format is below.

When the scope does not fit in one context, hand the reading to readers by family, with one family going to one reader and never split. A reader does steps 1 to 5 and the static checks, and writes its notes to disk after each module, because notes written only at the end leave nothing behind when the reader is interrupted (2027-01-02, round R01). The main session does the trace-back and the verification, which are steps 6 and 7, because a reader is reliable at the line level and weak at the mechanism level: the main session checks every candidate against the code before it enters the list, and a claim about behavior gets a real run. The progress line is then reported by the main session, per module.

Three things went wrong in the briefs given to readers, so check for them before a brief goes out:

- A symbol or a fact named in a brief is checked against the code or against the external API it cites. An expired clause in `starter/DESIGN` (sentinel's `resilience.Driver`) and an expired dubbo comment (what `Instance.NewServer` forwards) were both copied into briefs as they were, and only the reader's own reading of the code showed the premise was wrong.
- A file digest is handed over as the command that prints it (`md5 -r <first file>`), and not as a typed value. A typed md5 was wrong twice.
- Before a key or a parameter is called unread, the framework's own entry points are searched too, because `cloud/smoke` parses `-manual` by itself.

Report format, written in the chat and as short as possible:

- Scope of the round: how many files and how many lines.
- Findings: the recommended ones come first, and they are also written the shortest. Each one carries a direction per layer and a confidence.
- Trace-back: which earlier findings the round merged, and which earlier findings gained a caller.
- Rejected directions and the reasons.
- What needs the user's decision. Only four kinds qualify: a change to an exported API, a change to error text or a new config key, a direction with no precedent to follow, and a real change in behavior. Everything else is checked against the rule text and against what the sibling modules do first, and when a settled principle already fixes the outcome, the report gives the conclusion and marks it "fix directly" (2026-12-30 and 2026-12-31). The cost of leaving this open showed in the pass that ended on 2026-12-24: 125 of its 184 findings were marked as waiting for a decision, and the same kind of question came back three times in the fix stage before the rule was set. The same test applies again when a batch of parked items is worked through later, because a decision mark carried over from an earlier list is not a reason to keep an item parked.
- Scope of the next round.

## 4. When Designs Depend on Each Other

When a better design shows up in a later round, then some conclusions from the earlier rounds are out of date. Four rules handle this, and the core of them is that findings merge by mechanism and get re-checked by caller.

- **No code changes during the pass.** So when a later round is read, the code from the earlier rounds has not changed, and only the understanding of the mechanisms changes.
- **Findings merge by mechanism.** Lines forced out by the same mechanism hang under the same mechanism-level finding, no matter which round or which file they were read in. When a better design appears, it replaces the direction and not the observation. The lines are still facts, and only the solution moves under a new mechanism-level finding. The smoke case is an example, where one mechanism-level design brought 126 wait-for-startup sites together.
- **A mechanism-level finding is final only after every caller is read.** Before that its status is "pending trace-back", and the mechanism index records which rounds are still unread. Each new caller adds one line back to the finding. This step is a lookup in the document and one added line, and it is not a second read of the code.
- **When the fixes land, they land bottom-up, and a re-check covers the callers only.** The kernel lands first and the callers after it. After each fix lands, run the fixed actions again only for the diff and its callers. The whole pass does not need to be redone. The callers come from a grep, and not from a second read.

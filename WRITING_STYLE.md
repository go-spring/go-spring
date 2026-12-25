# Writing Style: How Technical Prose Reads as Human-Written

The rules in this file were written for English prose in the Go-Spring repository: READMEs, DESIGN docs, USAGE docs, code comments that turn into paragraphs, and the replies an AI gives during a review. They describe how English reveals its author, and the short answer is that English does it through compression rather than through missing function words.

## Relation to the Chinese Guide

Every other paired document in this repository (`X.md` and `X_CN.md`) keeps the English and the Chinese in step. This pair is the one exception. English and Chinese are made human by different means, so the two guides share only the core principle, the five-family split, and the intent of the AI-pattern table. The individual rules, the examples, and the self-check list are not meant to correspond, and nothing should be translated across to fill a gap on the other side. Use [WRITING_STYLE_CN.md](WRITING_STYLE_CN.md) for Chinese and this file for English; a change to one does not require a change to the other.

## Core Principle

The core principle is to **write the sentence you would actually say, with a subject and a verb, and let it be a word longer than the compressed version**.

English stops sounding human when it is compressed. A full clause becomes a noun phrase ("validates input" becomes "input validation"), a chain of reasoning becomes a colon, and three related points become a slide-style triad. None of that loses information, but none of it is how anyone talks. A quick test is to read the paragraph aloud: if it comes out as a list, a caption, or a headline, it is compressed.

## How the Rules Themselves Are Worded

Where a rule describes a habit of the language, it is stated with a qualifier ("usually", "in most cases"), never as "must" or "always". A language rule stated as an absolute will meet a counterexample sooner or later.

## Positive Rules

The rules fall into five families. When a new sample comes in, first see which family it belongs to. If a family can hold it, add the example there instead of opening a new rule. Only open a new rule when none of the five fits.

| Family | Spirit | Members |
|---|---|---|
| Connectives carried in full | The logical joints are words, not punctuation | 1 (if needs then), 2 (because spelled out), 3 (semicolon to sentence), 12 (no stacked hedging) |
| Structure restored | Compressed written forms go back to spoken ones | 5 (parentheses to sentences), 6 (enumerations as clauses), 13 (nominals to clauses) |
| The reader's vantage | Stand on the reader's side, not the layout's | 4 (repeat the full name), 7 (advice stands alone), 8 (soften with "can"), 9 (keep direct labels, drop meta) |
| Content selection | Only what the reader uses and sees | 10 (cut mechanism detail), 11 (collapse consequence lists) |
| Words on the ground | Verbs do the work, and they are the right ones | 14 (plain verb over Latinate wrapper), 15 (metaphor verbs are real) |

### 1. "If" wants a "then"

A conditional sentence usually has a word at the far end that closes it. For a short clause "then" is enough; for a longer one, "in that case" carries the weight better:

> ❌ If the registry is unreachable, the service still starts.
> ✅ If the registry is unreachable, **then** the service still starts.
> ✅ If the starter is already on the classpath, **then** there is nothing to enable.

A chain of conditions needs the markers spread across it, not all stacked at the front. One "if" followed by three bare consequences reads as a slide.

### 2. Say "because", even if the subject repeats

Causality is a word. A colon or a dash asks the reader to infer it, and that inference is where prose starts to feel written rather than said. Repeating the subject is fine:

> ❌ `gs.Module` is the only entry point that needs a caller — the frame is captured at registration.
> ✅ `gs.Module` is the only entry point that needs a caller, **because `gs.Module`** captures the frame at registration time.

Only the cause the reader needs is spelled out. A purely internal reason is deleted under rule 10, not explained.

### 3. A semicolon is two sentences

When two complete statements sit either side of a semicolon, the reader hears two lines. Write them as two sentences, or join them with "and", "so", or "which means" when the second really follows from the first:

> ❌ The default is stable; a missing value is never an error.
> ✅ The default is stable. A missing value is never an error.
> ✅ The default is stable, **so** a missing value is never an error.

### 4. Repeat the name; do not reach for a pronoun

A component is called by its full name or by exactly what the section heading calls it. "It", "this", "the latter", and "the former" make the reader hold the referent in mind:

> ❌ If you already register a `Properties` bean, then you only need to add the field to **it**.
> ✅ If you already register a `Properties` bean, then you only need to add the field to **the `Properties` bean**.

Sentence openings have a habit here as well: start from the reader's side with "For X, first ..." rather than letting a component act as the subject of a sentence a person would never say. "For a new sample, first see which family it belongs to" is opened from the reader's end.

### 5. Parentheses become sentences

A speaker does not bracket. Whatever is inside the parentheses comes out as its own sentence, with its own subject:

> ❌ Each consumer message gets one span (`process <topic>`, batches get one for the whole batch).
> ✅ Each consumer message gets one span. A single message's span is named `process <topic>`, and a batch gets one span for the whole batch.

The exception is a pure one-phrase aside, such as "(the one set in Init)" or "(a no-op returns nil)". A clause or a list inside parentheses is always brought out.

### 6. Enumerations are clauses, not a row of nouns

An enumeration is a series of small statements:

> ❌ Single send `send <topic>`, batch `send batch <topic>`, delayed `send delay <topic>`
> ✅ A single send **is** `send <topic>`, a batch **is** `send batch <topic>`, and a delayed send **is** `send delay <topic>`.

The same goes for a pair. Repeat the word rather than compressing two items into "or". "The closing word can be 'then', or it can be 'in that case'" is how it is said.

### 7. Advice stands as its own sentence

An instruction does not hang off the tail of a descriptive sentence. Close the description, then give the instruction as a sentence:

> ❌ The default is off, you have to turn it on, one of two ways:
> ✅ The default is off, so you have to turn it on. **There are two ways to turn it on.**
> ✅ **The fix is to call `SetCalleeFunc`. That lets** the handler pass the parameterized route back to the middleware, so the span name resolves to something like `GET /v1/order`.

This rule is about position only. Whether the instruction carries "can" is rule 8.

### 8. Advice carries "can"

A suggestion to the reader almost always carries "can": "you can check first", "you can follow the code below", "you can wire it the way the example does". A bare imperative ("check first", "follow the example") reads as an order.

### 9. Keep direct labels, drop the announcements

A short label followed immediately by content is how people talk, and it stays: "Note:", "Behavior:", "The result is", "There is a baseline problem here:".

The tour guide is dropped: "It's worth noting that ...", "Before we dive in, a bit of context ...", "Let's take a look at ...". Delete it and start at the point.

### 10. Cut mechanism detail hard

Describe only what the reader can see on the surface: whether there is a span, what it is named, whether the trace connects. Internal knowledge that the caller cannot use and the platform does not show does not go into the document, however neatly it is written. Things that have actually been cut: each retry attempt gets its own span, the parent span is read from the active span in ctx, a link is not a parent-child relation, the tracer degrades to a no-op. All of those are implementation.

This does not conflict with the core principle. The core principle protects the words inside a sentence; this rule deletes sentences the reader has no use for.

### 11. Collapse a list of consequences into one sentence

Lining up consequences is a habit of generated text. A person folds them into one sentence with a picture in it:

> ❌ — traceId never changes, every span lands under the same trace, lookup by traceId is useless, and the duration semantics of a span are broken.
> ✅ ... then every trigger for the life of the process hangs off the same trace, and the spans just pile up.

### 12. One hedge is enough

Stacked hedges ("might potentially", "could possibly", "it may perhaps be the case") are a written form. A person hedges once and moves on. The same goes for the openers "arguably", "in some sense", "to a certain extent": pick one, or drop them and let the qualifier in rule wording do the work.

### 13. Nominals go back to clauses

An action shut inside a noun ("during the optimization of X", "in the configuration of the registry", "the extraction of rules from edits") is written English. A speaker returns it to a clause: "while optimizing X", "when you configure the registry", "the rules were extracted from edits". The tell is a phrase built on "the ... of", or an "-ion" noun with a "by" agent after it. When one shows up, see whether a clause with a subject says the same thing.

### 14. The plain verb, not the wrapper

"Perform an initialization", "conduct a confirmation", "make a modification to" are the verb wrapped in a noun. Use the verb: "initialize", "confirm", "change". The same holds for Latinate verbs standing in for a plain one: "utilize" is "use", "configure" is not "customize" unless something is actually being made custom, "attempt to" is "try to". Technical verbs stay technical and exact: create is "create", not "produce" or "spin up", and a span is "created", not "emitted" or "fired" unless that is the term the system already uses.

### 15. A metaphor needs a real verb

A metaphor left half-finished is a dangling image. "Breathing through redundant words" hangs; "redundant words set the breathing" lands, because "set" is something words can do to a rhythm. If the verb in a comparison is missing or borrowed from nowhere, the comparison is rewritten until the verb does actual work.

## AI-Pattern Suppression

The following patterns give the text away on sight. Change them when you see them:

| AI pattern | Human pattern |
|---|---|
| Nominalized action (perform initialization / the handling of) | Plain verb (initialize / handle) |
| Input validation, error handling, retry logic (noun-triad compression) | It validates input, handles errors, and retries |
| "If X, Y" with no closing word | "If X, then Y." Longer chains add "in that case" |
| Label-led bullets (**Order**: ... / **Retry visibility**: ...) | Natural word order (Order-wise, ... / Third is retry visibility) |
| Em-dash asides (— a deliberate choice ...) | A separate sentence, joined with "This is because" |
| Parentheses holding a list | Separate sentences with their own subjects |
| Up-front table of contents ("This document covers A, B, C, D, E") | Delete it; the headings already do the job |
| Authority appeal ("this is the split the OTel spec recommends") | Delete; state the fact |
| House voice ("the Go-Spring way is ...") | "You can follow the code below" |
| Marketing ("zero changes", "works out of the box", "just one line") | The fact ("you only need to bump the dependency") |
| Imperative tails ("pick one of two: / follow the example") | A standalone sentence ("There are two ways to turn it on.") |
| Four-word verdicts ("parent-child correct" / "granularity too coarse") | A statement with structure ("the parent-child relation is also correct") |
| "Step 1 / Step 2 / Step 3" numbering voice | "First ... then ...", or just walk the flow once |
| Colon-led compressed sentence ("The fix is X: handler ...") | Two sentences ("The fix is to call X. That lets the handler ...") |
| Semicolon between two statements | Two sentences, or joined with "and" / "so" |
| "Additionally," "Moreover," "Furthermore," as paragraph openers | Drop the opener, or use "And" / "Also" the way it is said |
| Rule of three where two things are true | Say the two things |
| "Not only X but also Y" | "X, and it also Y" |
| "It's worth noting that", "In summary", "Let's dive in", "Certainly!" | Delete; start at the content |
| Backticks and bold on every noun | Only on what is to be copied and on first mention |

A few rules that are not about sentences:

- **Do not reuse a template across sections.** Each section grows to its own size. If one section's two-branch phrasing is "If you are already using ... / If you have not yet ...", that phrasing suits that section; it does not mean every other section gets the same pair.
- **AI replies are prose too.** "Done.", "Looks good.", "Sure." are the compressed form. A reply to a person is held to the same rules as a paragraph in a document.
- **Backticks and bold are rationed.** Backticks are for what a reader will copy: commands, paths, config keys, API calls. Mark a name once per passage and use plain text after that. Bold is for the one place a reader should actually stop; it is not a coat of paint on every noun. Bold inside an example, used to point at the change, is the exception.

## Self-Check List

After writing a passage, go through the five families once, then close out:

1. Connectives. Is there an "if" with no "then"? A colon or dash where "because" belongs? A semicolon between two statements? Stacked hedges where one would do?
2. Structure. Is there a list or a clause inside parentheses? Is an enumeration a row of bare nouns? Has a pair been compressed into "or"? Is there a "the ... of" phrase that would read as a clause with a subject?
3. Vantage. Is a component called "it" instead of by name? Does a sentence open with a component as the subject where "For X, ..." would be said? Is advice hanging off the tail of a description? Does the advice carry "can"? Is there an "it's worth noting" in front of the point?
4. Content. Is there mechanism the reader cannot see, which can be deleted as a whole sentence? Is a row of consequences still lying there instead of being folded into one?
5. Words. Is the verb the plain one ("initialize", not "perform initialization")? Is it the exact one ("create a span", not "emit a span")? Does every metaphor have a verb that actually does the work?
6. Layout. Are backticks and bold on every noun? Keep what is to be copied and the first mention; put the rest back into plain text.
7. Finally read the passage aloud. Wherever it comes out as a list or a caption, it is compressed.

The limit of this list should be stated plainly: it catches errors, it does not choose the better sentence. A sentence that breaks no rule has passed, which is not the same as being the best way to say it. "Breathing through redundant words" breaks nothing, and "redundant words set the breathing" is still the better line; no checklist finds that.

So the rule set is behind and incomplete by nature. It was extracted from a series of human edits, and it does not recognize a pattern it has not seen. Two loose rules sit outside the list: do not carry one section's phrasing into another, and do not let a reply turn into a telegram. The way to use this guide is to run the list once after writing, then wait to be corrected. When a correction arrives, **fold the new sample into one of the five families**. Five families is the ceiling; rules go inward, so that this guide does not grow into a pile nobody reads to the end.

#!/usr/bin/env python3
"""import-groups.py - collapse every blank line inside `import (...)` blocks.

goimports only sorts within the groups it finds and never merges them, so one
stray blank line (a hand-pasted import, an older three-group style) survives
every `goimports -w` run and keeps a file at three groups. This script removes
the blank lines first; running goimports right after yields exactly the two
groups CODING_GUIDELINES §3 asks for (standard library | everything else).

Usage:
  import-groups.py --check FILE...   list files with >2 import groups, exit 1
  import-groups.py FILE...           collapse import-block blank lines in place
"""
import re
import sys

BLOCK = re.compile(r"^import \((.*?)^\)", re.S | re.M)


def collapse(text: str, check: bool) -> tuple:
    def fix(m):
        # goimports itself puts a blank line before a commented import, so a
        # group that opens with a comment is an annotation, not a third group.
        groups = [g for g in re.split(r"\n\s*\n", m.group(1)) if g.strip()]
        real = [g for g in groups if not g.strip().startswith("//")]
        if check and len(real) <= 2:
            return m.group(0)          # two groups is the target, leave it
        lines = [l for l in m.group(1).split("\n") if l.strip()]
        return "import (\n" + "\n".join(lines) + "\n)"
    new = BLOCK.sub(fix, text)
    return new, new != text


def main() -> int:
    args = sys.argv[1:]
    check = False
    if args and args[0] == "--check":
        check, args = True, args[1:]
    offenders = []
    for path in args:
        with open(path, encoding="utf-8") as fh:
            text = fh.read()
        if not BLOCK.search(text):
            continue
        new, changed = collapse(text, check)
        if not changed:
            continue
        if check:
            offenders.append(path)
        else:
            with open(path, "w", encoding="utf-8") as fh:
                fh.write(new)
    if check and offenders:
        print("\n".join(offenders))
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())

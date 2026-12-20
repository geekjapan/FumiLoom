# Inspect manuscript structure

Read the parsed document as JSON before publishing.

## Sub-features

- `inspect-ir` shows the heading and ruby reading.
- `inspect-span` preserves unknown text and its source bytes.

## How to get to it (user POV)

Run `fumiloom inspect lantern.txt --from aozora --format json` in a terminal.

## Driving it with verify.py

Preconditions: Doctor passes and the UTF-8 fixture is intact.

- **Inspect** — Run `.agents/skills/verify-fumiloom/verify.py inspect`. Expect exit 0 and a level-two heading followed by two paragraphs in inspect.stdout. The ruby pairs 硝子 with がらす.
- **Locate** — Check the second inline of the final paragraph for type unknown, text ［＃光る］ and span [134,149). files.json contains only the binary and fixture.

## Gotchas

Use stdout for JSON. The warning goes to stderr. Byte offsets count from zero and exclude the end.

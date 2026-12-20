# Validate before publishing

Check whether an unknown annotation blocks publication under the selected policy.

## Sub-features

- `validate-normal` allows a warning.
- `validate-strict` fails on the same warning.

## How to get to it (user POV)

Run `fumiloom validate lantern.txt --from aozora --diagnostics-format json` and repeat with `--strict` appended.

## Driving it with verify.py

Preconditions: Doctor passes and the fixture includes ［＃光る］.

- **Normal** — Run `.agents/skills/verify-fumiloom/verify.py validate` for both policies. normal.exit is 0 and normal.stderr reports warning unknown-annotation at [134,149).
- **Strict** — strict.exit is 3 with the same code, severity and span in strict.stderr. Both stdout files are empty and files.json has no publication.

## Gotchas

The helper itself exits 0 when the strict child exits 3 as expected. A clean manuscript cannot prove this rejection.

# Export a book

Publish an annotated manuscript and verify what readers receive.

## Sub-features

- `convert-book` preserves content in EPUB, HTML and IR JSON.
- `convert-repeat` reproduces identical bytes per format.
- `convert-strict` withholds a warned book.

## How to get to it (user POV)

Run `fumiloom convert lantern.txt --from aozora --to epub -o book.epub`. Use `--to html -o book.html` and `--to json -o book.json` for the other exports. For strict publication use `fumiloom convert lantern.txt --from aozora --to epub --strict -o strict.epub`.

## Driving it with verify.py

Preconditions: Doctor passes, the original fixture is available and the temporary filesystem supports hard links.

- **Export** — Run `.agents/skills/verify-fumiloom/verify.py convert`. All three exports exit 0 with unknown-annotation [134,149). scripts/check_outputs.py must read back the EPUB spine, HTML and IR and confirm the heading, ruby, literal special characters and unknown text.
- **Repeat** — Each repeat.* export must match its book.* counterpart byte for byte.
- **Reject** — Check reject.exit for 3, reject.stderr for the same warning and files.json for absence of strict.epub and leftover partial files.

## Gotchas

A pre-existing output could cause exit 1 and invalidate the rejection test. Always use a new run. Compare book files only, since transcript filenames also start with book.

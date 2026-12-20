# FumiLoom CLI verification map

Start with [Launch and Doctor](../SKILL.md). Each command starts from a new copy of testdata/lantern.txt. It must contain the synthetic unknown annotation at UTF-8 bytes [134,149). Run from the repository root. The recipes show the exact CLI arguments used inside the private directory.

- [Inspect](inspect.md) checks the JSON structure and original positions.
- [Validate](validate.md) checks normal and strict diagnostics without publishing a book.
- [Convert](convert.md) checks three saved formats, repeated exports and strict rejection.

Run every listed entry for the feature. Record its ID, command, proof path, status and observable effects. Report missing prerequisites as failures with the attempted action and reason. Add newly discovered prerequisites under Gotchas. Keep skipped surfaces explicit.

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOWORK=off
export GOTOOLCHAIN=go1.26.11

go version
unformatted=$("$(go env GOROOT)/bin/gofmt" -l .)
if [[ -n "$unformatted" ]]; then
  echo "Run gofmt on these files:" >&2
  echo "$unformatted" >&2
  exit 1
fi
modules=$(go list -mod=readonly -m all)
if [[ "$modules" != "$(go list -m)" ]]; then
  echo "Review and record third-party module licenses before changing the dependency policy:" >&2
  echo "$modules" >&2
  exit 1
fi
python3 internal/decode/tables.py
python3 internal/grapheme/tables.py
go vet ./...
go test ./...
go test -race ./...
for target in reader/FuzzRead reader/FuzzReadEncoded internal/decode/FuzzDecode reader/FuzzPublishingRead document/FuzzDocument resource/FuzzResource \
  internal/grapheme/FuzzGrapheme internal/decode/FuzzClusterOffsets reader/FuzzAdvancedInline gaiji/FuzzGaiji \
  reader/FuzzMarkdown reader/FuzzMarkup reader/FuzzReadIRJSON archiveinput/FuzzRead document/FuzzMultiformatIR; do
  package="./${target%/*}"
  name="${target##*/}"
  go test "$package" -list="^${name}$" | grep -Fx "$name"
  go test "$package" -run='^$' -fuzz="^${name}$" -fuzztime=5s
done
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

if [[ -n "${EPUBCHECK_JAR:-}" ]]; then
  checker=(java -jar "$EPUBCHECK_JAR")
else
  checker=(epubcheck)
fi
version=$("${checker[@]}" --version)
if [[ "$version" != 'EPUBCheck v5.3.0' ]]; then
  echo "Expected EPUBCheck v5.3.0, got $version" >&2
  exit 1
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/fumiloom" ./cmd/fumiloom
mkdir "$tmp/repeat"
for format in epub html json; do
  for dir in "$tmp" "$tmp/repeat"; do
    "$tmp/fumiloom" convert testdata/lantern.txt --from aozora --to "$format" -o "$dir/book.$format" 2>"$dir/$format.log" || {
      cat "$dir/$format.log" >&2
      exit 1
    }
    cat "$dir/$format.log" >&2
    grep -Fq unknown-annotation "$dir/$format.log"
  done
  cmp "$tmp/book.$format" "$tmp/repeat/book.$format"
done
python3 scripts/check_outputs.py "$tmp"
"${checker[@]}" --failonwarnings "$tmp/book.epub"
status=0
"$tmp/fumiloom" convert testdata/lantern.txt --from aozora --to epub --strict -o "$tmp/strict.epub" 2>"$tmp/strict.log" || status=$?
cat "$tmp/strict.log" >&2
if [[ "$status" != 3 || -e "$tmp/strict.epub" ]]; then
  echo "Strict conversion returned $status (expected 3 and no output)" >&2
  exit 1
fi
grep -Fq unknown-annotation "$tmp/strict.log"

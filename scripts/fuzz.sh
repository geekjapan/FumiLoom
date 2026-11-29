#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOWORK=off GOTOOLCHAIN=go1.26.11
case "${1:-short}" in
  short) seconds=6; workers=default ;;
  extended) seconds=60; workers=1 ;;
  *) echo 'usage: fuzz.sh [short|extended]' >&2; exit 2 ;;
esac

go version
for target in reader/FuzzRead reader/FuzzReadEncoded internal/decode/FuzzDecode reader/FuzzPublishingRead document/FuzzDocument resource/FuzzResource \
  internal/grapheme/FuzzGrapheme internal/decode/FuzzClusterOffsets reader/FuzzAdvancedInline gaiji/FuzzGaiji \
  reader/FuzzMarkdown reader/FuzzMarkup reader/FuzzReadIRJSON archiveinput/FuzzRead document/FuzzMultiformatIR archiveinput/FuzzCBZ ./FuzzBatchState \
  application/FuzzJobState internal/localweb/FuzzUpload internal/localweb/FuzzAccessBoundary internal/mcpstdio/FuzzRequest; do
  package="./${target%/*}"
  name="${target##*/}"
  echo "target=$target seconds=$seconds workers=$workers"
  go test "$package" -list="^${name}$" | grep -Fx "$name"
  if [[ "${1:-short}" == short ]]; then
    python3 scripts/fuzz_short.py "$package" "$name" "$seconds"
    continue
  fi
  args=(-fuzztime="${seconds}s" -timeout=5m)
  if [[ "$workers" != default ]]; then args+=("-parallel=$workers"); fi
  go test "$package" -run='^$' -fuzz="^${name}$" "${args[@]}"
done

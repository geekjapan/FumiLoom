#!/bin/sh
# Upload one Markdown manuscript to a local server and verify the EPUB.
set -eu
if [ "$#" -ne 4 ]; then
  echo 'usage: rest_client.sh URL TOKEN_FILE MANUSCRIPT OUTPUT' >&2
  exit 2
fi
case "$1" in
  http://127.0.0.1:*|http://\[::1\]:*) ;;
  *) echo 'expected a loopback HTTP origin' >&2; exit 2 ;;
esac
python3 -c 'import sys,urllib.parse as u; p=u.urlsplit(sys.argv[1]); sys.exit(not(p.hostname in ("127.0.0.1","::1") and p.username is None and p.port and p.path in ("","/") and not (p.query or p.fragment)))' "$1"
base=${1%/}
umask 077
tmp=$(mktemp -d)
job=
call() {
  curl -q --noproxy '*' --max-time 30 --fail --silent --show-error --header "@$tmp/authorization" "$@"
}
cleanup() {
  if [ -n "$job" ]; then
    call -X DELETE "$base/v1/jobs/$job" >/dev/null 2>&1 || :
  fi
  rm -f "$tmp/authorization" "$tmp/job.json" "$tmp/book.epub"
  rmdir "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
printf 'Authorization: Bearer %s\n' "$(cat "$2")" > "$tmp/authorization"
# Read the manuscript through stdin to keep filesystem names out of multipart control syntax.
call -F 'options={"from":"markdown","to":"epub"}' -F 'manuscript=@-;filename=manuscript' "$base/v1/jobs" < "$3" > "$tmp/job.json"
job=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])' < "$tmp/job.json")
for attempt in $(seq 1 130); do
  call "$base/v1/jobs/$job" > "$tmp/job.json"
  state=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["state"])' < "$tmp/job.json")
  case "$state" in
    completed) break ;;
    queued|running) sleep 1 ;;
    *) echo "Conversion ended in $state" >&2; exit 1 ;;
  esac
done
[ "$state" = completed ]
artifact=$(python3 -c 'import json,sys; print(json.load(sys.stdin)["artifact"]["id"])' < "$tmp/job.json")
call "$base/v1/artifacts/$artifact" > "$tmp/book.epub"
python3 - "$tmp/job.json" "$tmp/book.epub" "$4" <<'PY'
import hashlib
import json
from pathlib import Path
import sys

job, artifact, output = map(Path, sys.argv[1:])
metadata = json.loads(job.read_bytes())["artifact"]
payload = artifact.read_bytes()
digest = hashlib.sha256(payload).hexdigest()
if len(payload) != metadata["size"] or digest != metadata["sha256"]:
    raise SystemExit("artifact does not match the reported size and SHA-256")
with output.open("xb") as destination:
    destination.write(payload)
print(digest)
PY

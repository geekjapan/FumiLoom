#!/usr/bin/env python3
"""Exercise FumiLoom's public CLI with the repository's synthetic fixture."""

import json
import os
import pty
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
INPUT = ["lantern.txt", "--from", "aozora"]
SPAN = {"start": 134, "end": 149}


def require(ok, detail):
    if not ok:
        raise ValueError(detail)


def doctor(cli, out):
    version = cli("version", "version")
    require(version.startswith(b"fumiloom "), "unexpected version banner")
    formats = json.loads(cli("formats", "formats"))
    for group, expected in (("readers", "aozora"), ("writers", "epub")):
        require(expected in {f["id"] for f in formats[group]}, group)


def inspect(cli, out):
    ir = json.loads(cli("inspect", "inspect", *INPUT, "--format", "json"))
    heading, first, last = ir["blocks"]
    require(heading["type"] == "heading" and heading["level"] == 2, "heading")
    ruby = first["inlines"][1]
    require((ruby["type"], ruby["text"], ruby["reading"]) == ("ruby", "硝子", "がらす"), "ruby")
    node = last["inlines"][1]
    require((node["type"], node["text"], node["span"]) == ("unknown", "［＃光る］", SPAN), "unknown")


def validate(cli, out):
    for name, flags, code in [("normal", [], 0), ("strict", ["--strict"], 3)]:
        stdout = cli(name, "validate", *INPUT, "--diagnostics-format", "json", *flags, code=code)
        diag = json.loads((out / f"{name}.stderr").read_bytes())
        require(not stdout and diag["code"] == "unknown-annotation" and
                diag["severity"] == "warning" and diag["span"] == SPAN, name)


def convert(cli, out):
    for fmt in ("epub", "html", "json"):
        args = ["convert", *INPUT, "--to", fmt]
        for stem in ("book", "repeat"):
            name = f"{stem}.{fmt}"
            cli(name, *args, "-o", name)
            require(b"unknown-annotation [134,149)" in (out / f"{name}.stderr").read_bytes(), name)
        require((out / f"book.{fmt}").read_bytes() == (out / f"repeat.{fmt}").read_bytes(), fmt)
    subprocess.run([sys.executable, ROOT / "scripts/check_outputs.py", out], check=True)
    cli("reject", "convert", *INPUT, "--to", "epub", "--strict", "-o", "strict.epub", code=3)
    require(b"unknown-annotation [134,149)" in (out / "reject.stderr").read_bytes(), "strict warning")
    require(not os.path.lexists(out / "strict.epub"), "strict published output")


def main(feature):
    out = Path(tempfile.mkdtemp(prefix=f"fumiloom-proof-{feature}-")).resolve()
    print(out, flush=True)
    with tempfile.TemporaryDirectory(prefix="fumiloom-build-") as scratch:
        binary = Path(scratch).resolve() / "fumiloom"
        env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOPROXY="off")
        subprocess.run(["go", "build", "-o", binary, "./cmd/fumiloom"], cwd=ROOT, env=env, check=True)
        source = ROOT / "testdata/lantern.txt"
        shutil.copyfile(source, Path(scratch) / "lantern.txt")

        def cli(name, *args, code=0):
            (out / f"{name}.argv").write_text(json.dumps(["fumiloom", *args]))
            master, slave = pty.openpty()
            try:
                result = subprocess.run([binary, *args], cwd=scratch, stdin=slave,
                                        capture_output=True, timeout=30, start_new_session=True)
            finally:
                os.close(slave)
                os.close(master)
            (out / f"{name}.stdout").write_bytes(result.stdout)
            (out / f"{name}.stderr").write_bytes(result.stderr)
            (out / f"{name}.exit").write_text(f"{result.returncode}\n")
            if "-o" in args:
                path = Path(scratch) / args[args.index("-o") + 1]
                if path.is_file():
                    shutil.copyfile(path, out / path.name)
            require(result.returncode == code, f"{name} exited {result.returncode}, expected {code}")
            return result.stdout

        doctor(cli, out)
        if feature != "doctor":
            actions[feature](cli, out)
        expected = {"fumiloom", "lantern.txt"}
        if feature == "convert":
            expected.update(f"{stem}.{fmt}" for stem in ("book", "repeat") for fmt in ("epub", "html", "json"))
        actual = sorted(p.name for p in Path(scratch).iterdir())
        (out / "files.json").write_text(json.dumps(actual))
        require(set(actual) == expected, actual)
        require((Path(scratch) / "lantern.txt").read_bytes() == source.read_bytes(), "input changed")
    (out / "PASS").write_text(feature + "\n")


actions = {"doctor": doctor, "inspect": inspect, "validate": validate, "convert": convert}
if __name__ == "__main__":
    if len(sys.argv) != 2 or sys.argv[1] not in actions:
        sys.exit("usage: verify.py doctor|inspect|validate|convert")
    main(sys.argv[1])

"""Verify service conversion while observing the server's outgoing IP connections."""
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
from m6_package_smoke import smoke_ecosystem

ROOT = Path(__file__).resolve().parents[1]


def main():
    with tempfile.TemporaryDirectory(prefix="fumiloom-network-") as name:
        folder = Path(name)
        binary = folder / "fumiloom"
        wrapper = folder / "isolated-fumiloom"
        env = {**os.environ, "GOTOOLCHAIN": "go1.26.11", "GOWORK": "off"}
        subprocess.run(["go", "build", "-trimpath", "-ldflags=-X main.releaseVersion=m6-offline",
                        "-o", binary, "./cmd/fumiloom"], cwd=ROOT, env=env, check=True)
        if sys.platform == "darwin":
            sandbox = "(version 1)(allow default)(deny network-outbound)"
            prefix = shlex.join(["/usr/bin/sandbox-exec", "-p", sandbox])
        elif sys.platform.startswith("linux") and shutil.which("strace"):
            prefix = shlex.join(["strace", "-D", "-f", "-e", "trace=connect,execve,execveat", "-o",
                                 str(folder / "trace")]) + '.$$'
        else:
            raise SystemExit("Requires macOS sandbox-exec or Linux strace")
        wrapper.write_text(f'#!/bin/sh\nexec {prefix} {shlex.quote(str(binary))} "$@"\n', encoding="ascii")
        wrapper.chmod(0o700)
        source = "# 港の観測\n\n[参照](https://example.invalid/notes)。\n".encode()
        manuscript = folder / "source.md"
        manuscript.write_bytes(source)
        expected = folder / "expected.epub"
        subprocess.run([binary, "convert", manuscript, "--from", "markdown", "--to", "epub",
                        "--strict", "-o", expected], check=True)
        smoke_ecosystem(wrapper, folder, source, expected.read_bytes(), "m6-offline")
        if sys.platform.startswith("linux"):
            traces = list(folder.glob("trace.*"))
            if len(traces) != 3:
                raise AssertionError("expected serve, studio and MCP traces")
            for trace in traces:
                log = trace.read_text()
                if re.search(r"\bAF_INET6?\b", log) or len(re.findall(r"\bexecve(?:at)?\(", log)) != 1:
                    raise AssertionError("unexpected outbound IPv4/IPv6 connect or subprocess")
        print("server, Studio and MCP passed process-level offline checks")


if __name__ == "__main__":
    main()

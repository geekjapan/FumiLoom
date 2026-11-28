"""Exercise the eight input adapters with network access denied or traced."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]


def main():
    with tempfile.TemporaryDirectory() as temp:
        folder = Path(temp)
        exe = folder / "fumiloom"
        env = {**os.environ, "GOTOOLCHAIN": "go1.26.11", "GOWORK": "off"}
        deps = set(subprocess.check_output(["go", "list", "-deps", "./cmd/fumiloom"], cwd=ROOT, env=env, text=True).splitlines())
        forbidden = deps.intersection({"net", "net/http", "os/exec", "plugin"})
        if forbidden:
            raise AssertionError(f"conversion binary gained a network, subprocess or plugin API: {sorted(forbidden)}")
        subprocess.run(["go", "build", "-o", exe, "./cmd/fumiloom"], cwd=ROOT, env=env, check=True)
        # Book paths authorize only the named inputs; this sibling must stay private.
        private = folder / "unrelated-private-file"
        marker = b"fumiloom-private-control-57d8"
        private.write_bytes(marker)
        if sys.platform == "darwin":
            policy = f"(version 1)(allow default)(deny network*)(deny file-read* (literal {json.dumps(str(private.resolve()))}))"
            prefix = ["/usr/bin/sandbox-exec", "-p", policy]
        elif sys.platform.startswith("linux") and shutil.which("strace"):
            prefix = ["strace", "-f", "-e", "trace=network,execve,execveat,openat", "-o", str(folder / "trace")]
        else:
            raise SystemExit("This gate requires macOS sandbox-exec or Linux strace")
        def observe(args, outputs):
            result = subprocess.run([*prefix, *args], check=True, capture_output=True)
            if marker in result.stdout or marker in result.stderr:
                raise AssertionError("unrelated data appeared in diagnostics")
            for output in outputs:
                content = output.read_bytes()
                if not content or marker in content:
                    raise AssertionError("empty output or unrelated data in artifact")
            if sys.platform.startswith("linux"):
                trace = (folder / "trace").read_text()
                if re.search(r"\bAF_INET6?\b", trace) or private.name in trace:
                    raise AssertionError("unexpected IP socket or unrelated file access")
                if len(re.findall(r"\bexecve(?:at)?\(", trace)) != 1:
                    raise AssertionError("conversion started an external program")

        files = {
            "plaintext": "風の記録", "aozora": "｜風《かぜ》の記録",
            "markdown": "[観測記録](https://example.invalid/weather)",
            "html": '<p><a href="https://example.invalid/weather">観測記録</a></p>',
            "xhtml": '<html xmlns="http://www.w3.org/1999/xhtml"><head><title>記録</title></head><body><p>観測記録</p></body></html>',
        }
        for fmt, value in files.items():
            (folder / fmt).write_text(value, encoding="utf-8")
        with zipfile.ZipFile(folder / "zip", "w") as z:
            z.writestr("book.md", files["markdown"])
        with zipfile.ZipFile(folder / "cbz", "w") as z:
            z.write(ROOT / "testdata/m2/assets/signal.png", "1.png")
        for fmt in [*files, "json", "zip", "cbz"]:
            output = folder / ("json" if fmt == "markdown" else fmt + ".html")
            target = "json" if fmt == "markdown" else "html"
            args = [exe, "convert", folder / fmt, "--from", fmt, "--to", target, "-o", output]
            if fmt == "zip":
                args += ["--entry", "book.md", "--entry-format", "markdown", "--encoding", "utf-8"]
            observe(args, [output])
            print(fmt, target, "offline conversion passed", flush=True)

        inbox = folder / "inbox"
        outbox = folder / "outbox"
        inbox.mkdir()
        outbox.mkdir()
        md = inbox / "record.md"
        html = inbox / "reading.html"
        md.write_text(files["markdown"], encoding="utf-8")
        html.write_text(files["html"], encoding="utf-8")
        observe([exe, "batch", "--to", "html", "--jobs", "2", "--output-dir", outbox, md, html],
                [outbox / "record.html", outbox / "reading.html"])
        print("batch: two input adapters, artifact and access checks passed")


if __name__ == "__main__":
    main()

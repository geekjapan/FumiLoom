"""Exercise the eight input adapters with network access denied or traced."""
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
        subprocess.run(["go", "build", "-o", exe, "./cmd/fumiloom"], cwd=ROOT, env=env, check=True)
        if sys.platform == "darwin":
            prefix = ["/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)(deny network*)"]
        elif sys.platform.startswith("linux") and shutil.which("strace"):
            prefix = ["strace", "-f", "-e", "trace=network", "-o", str(folder / "trace")]
        else:
            raise SystemExit("This gate requires macOS sandbox-exec or Linux strace")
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
            subprocess.run([*prefix, *args], check=True, capture_output=True)
            if not output.stat().st_size:
                raise AssertionError("empty conversion: " + fmt)
            if sys.platform.startswith("linux"):
                trace = (folder / "trace").read_text()
                if re.search(r"\bAF_INET6?\b", trace):
                    raise AssertionError("IP socket activity in " + fmt)
            print(fmt, target, "offline conversion passed", flush=True)


if __name__ == "__main__":
    main()

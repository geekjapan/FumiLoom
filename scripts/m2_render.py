"""Render the original M2 book in a local Chrome profile. Requires Python websockets."""
import argparse
import base64
import hashlib
import itertools
import json
import os
import platform
import shutil
import subprocess
import tempfile
import time
import urllib.request
import zipfile
from pathlib import Path

import websockets
from websockets.sync.client import connect


ROOT = Path(__file__).resolve().parents[1]
BOOK = ROOT / "testdata/m2/book.txt"
MEASURE = """(async () => {
    await document.fonts.ready;
    await Promise.all(Array.from(document.images, img => img.decode()));
    const rect = elem => {
        const {x, y, width, height} = elem.getBoundingClientRect();
        return {x, y, width, height};
    };
    const glyph = index => {
        const r = document.createRange();
        const text = document.querySelector('p').firstChild;
        r.setStart(text, index);
        r.setEnd(text, index + 1);
        return rect(r);
    };
    const tcy = document.querySelector('.combine');
    const dots = document.querySelector('.dot');
    const indent = tcy.closest('p');
    const p = document.querySelector('p');
    return {
        viewport: [innerWidth, innerHeight, devicePixelRatio],
        writing: getComputedStyle(p).writingMode,
        fontSize: parseFloat(getComputedStyle(indent).fontSize),
        glyphs: [glyph(0), glyph(1)],
        lines: [rect(p), rect(indent)],
        indent: parseFloat(getComputedStyle(indent).marginInlineStart),
        tcy: [tcy.textContent, getComputedStyle(tcy).textCombineUpright, rect(tcy)],
        dots: [dots.textContent, getComputedStyle(dots).textEmphasisStyle],
        mixed: ['span.horizontal-tb', 'p.horizontal-tb'].map(sel => getComputedStyle(document.querySelector(sel)).writingMode),
        ruby: [document.querySelector('ruby rt').textContent, getComputedStyle(document.querySelector('ruby')).fontWeight],
        image: [document.images[0].naturalWidth, document.images[0].naturalHeight, rect(document.images[0])]
    };
})()"""


class Tab:
    def __init__(self, socket):
        self.socket = socket
        self.ids = itertools.count(1)

    def call(self, method, **params):
        number = next(self.ids)
        self.socket.send(json.dumps(dict(id=number, method=method, params=params)))
        while True:
            reply = json.loads(self.socket.recv(timeout=15))
            if reply.get("id") == number:
                if "error" in reply:
                    raise ValueError(reply["error"])
                return reply["result"]

    def eval(self, expression):
        result = self.call("Runtime.evaluate", expression=expression, returnByValue=True, awaitPromise=True)
        if "exceptionDetails" in result:
            raise ValueError(result["exceptionDetails"])
        return result["result"].get("value")

    def loaded(self, url):
        for _ in range(150):
            if self.eval("location.href === " + json.dumps(url) + " && document.readyState === 'complete'"):
                return
            time.sleep(.1)
        raise TimeoutError(url)

    def open(self, path):
        url = path.as_uri()
        self.call("Page.navigate", url=url)
        self.loaded(url)


def verify(result, mode):
    vertical = mode == "vertical"
    inline, block = ("y", "x") if vertical else ("x", "y")
    a, b = result["glyphs"]
    p, indent = result["lines"]
    assert result["viewport"] == [1024, 768, 1], result
    assert result["writing"] == ("vertical-rl" if vertical else "horizontal-tb"), result
    assert b[inline] > a[inline] and b[block] == a[block], result
    assert (indent[block] < p[block] if vertical else indent[block] > p[block]), result
    assert indent[inline] - p[inline] == result["indent"] == 2 * result["fontSize"], result
    assert result["tcy"][:2] == ["07", "all"], result
    if vertical:
        assert result["tcy"][2]["height"] <= result["fontSize"] + 1, result
    assert result["dots"][0] == "風向" and "dot" in result["dots"][1], result
    assert result["mixed"] == ["horizontal-tb", "horizontal-tb"], result
    assert result["ruby"][0] == "ひ" and int(result["ruby"][1]) >= 700, result
    assert result["image"][:2] == [96, 64], result
    assert [result["image"][2][k] for k in ("width", "height")] == [96, 64], result


def measure(tab, binary, work, out):
    for mode in ("vertical", "horizontal"):
        for fmt in ("html", "epub"):
            name = f"{mode}-{fmt}"
            artifact = work / f"{mode}.{fmt}"
            subprocess.run([binary, "convert", BOOK, "--from", "aozora", "--to", fmt,
                            "--writing-mode", mode, "--resource-root", BOOK.parent, "-o", artifact], check=True)
            page = nav = artifact
            if fmt == "epub":
                with zipfile.ZipFile(artifact) as archive:
                    archive.extractall(work / mode)
                page = work / mode / "EPUB/content.xhtml"
                nav = page.with_name("nav.xhtml")
            tab.open(page)
            result = tab.eval(MEASURE)
            verify(result, mode)
            root = tab.call("DOM.getDocument")["root"]["nodeId"]
            para = tab.call("DOM.querySelector", nodeId=root, selector="p")["nodeId"]
            result["fonts"] = tab.call("CSS.getPlatformFontsForNode", nodeId=para)["fonts"]
            screenshot = tab.call("Page.captureScreenshot", format="png")
            (out / f"{name}.png").write_bytes(base64.b64decode(screenshot["data"]))
            tab.open(nav)
            link = "Array.from(document.querySelectorAll('nav a')).find(a => a.textContent === '夜の信号所')"
            target = tab.eval(link + ".href")
            tab.eval(link + ".click()")
            tab.loaded(target)
            assert tab.eval("document.querySelector(':target').textContent") == "夜の信号所"
            dimensions = tab.eval("""(async () => {
                const img = document.querySelector('img[alt="小屋の略図"]');
                await img.decode();
                return [img.naturalWidth, img.naturalHeight];
            })()""")
            assert dimensions == [96, 64], dimensions
            result.update(secondChapter=target.split("/")[-1], jpeg=dimensions,
                          sha256=hashlib.sha256(artifact.read_bytes()).hexdigest())
            print(name, json.dumps(result, ensure_ascii=False))


def run(measure_pages, description):
    parser = argparse.ArgumentParser(description=description)
    parser.add_argument("output", type=Path, help="directory for four viewport PNGs")
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    chrome = os.environ.get("CHROME") or shutil.which("google-chrome") or shutil.which("chromium")
    chrome = chrome or "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
    with tempfile.TemporaryDirectory() as temp:
        work = Path(temp)
        binary = work / "fumiloom"
        subprocess.run(["go", "build", "-o", binary, "./cmd/fumiloom"], cwd=ROOT, check=True)
        profile = work / "profile"
        proc = subprocess.Popen([chrome, "--headless", "--disable-background-networking",
                                 "--disable-sync", "--no-first-run", "--no-default-browser-check",
                                 "--remote-debugging-port=0", f"--user-data-dir={profile}", "about:blank"],
                                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            portfile = profile / "DevToolsActivePort"
            for _ in range(150):
                if portfile.exists():
                    break
                if proc.poll() is not None:
                    raise RuntimeError(f"Chrome exited with {proc.returncode}")
                time.sleep(.1)
            port = portfile.read_text().splitlines()[0]
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/json/list", timeout=10) as response:
                page = next(p for p in json.load(response) if p["type"] == "page")
            with connect(page["webSocketDebuggerUrl"], max_size=8 << 20) as socket:
                tab = Tab(socket)
                print(platform.platform(), tab.call("Browser.getVersion")["product"],
                      f"Python {platform.python_version()}, websockets {websockets.__version__}")
                tab.call("DOM.enable")
                tab.call("CSS.enable")
                tab.call("Emulation.setDeviceMetricsOverride", width=1024, height=768, deviceScaleFactor=1, mobile=False)
                measure_pages(tab, binary, work, args.output)
        finally:
            proc.terminate()
            proc.wait(timeout=15)


if __name__ == "__main__":
    run(measure, __doc__)

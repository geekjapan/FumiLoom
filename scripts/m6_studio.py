"""Exercise the built Studio using Chrome's DevTools protocol and temporary files."""
import argparse
import base64
import hashlib
import json
import os
import selectors
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path
from zipfile import ZipFile

sys.dont_write_bytecode = True
from m2_render import ROOT, Tab, connect
from m4_verify import prepare


def wait(callback, description, timeout=25):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if result := callback():
            return result
        time.sleep(.05)
    raise TimeoutError(description)


class Browser(Tab):
    def frame_eval(self, expression):
        def target():
            return next((item["targetId"] for item in self.call("Target.getTargets")["targetInfos"]
                         if item["type"] == "iframe" and item["url"] == "about:srcdoc"), None)

        frame = wait(target, "preview iframe")
        try:
            session = self.call("Target.attachToTarget", targetId=frame, flatten=True)["sessionId"]
        except ValueError:
            return None
        try:
            number = next(self.ids)
            params = {"expression": expression, "awaitPromise": True, "returnByValue": True}
            self.socket.send(json.dumps(dict(id=number, sessionId=session, method="Runtime.evaluate", params=params)))
            while True:
                reply = json.loads(self.socket.recv(timeout=15))
                if reply.get("id") == number:
                    if "navigated or closed" in reply.get("error", {}).get("message", ""):
                        return None
                    assert "error" not in reply and "exceptionDetails" not in reply["result"], reply
                    return reply["result"]["result"].get("value")
        finally:
            try:
                self.call("Target.detachFromTarget", sessionId=session)
            except ValueError as error:
                if "Session with given id not found" not in str(error):
                    raise

    def navigate(self, url):
        self.call("Page.navigate", url=url)
        self.loaded(url)

    def click(self, selector):
        assert self.eval(f"""(() => {{
          const control = document.querySelector({json.dumps(selector)});
          if (!control || control.disabled) return false;
          control.click();
          return true;
        }})()"""), selector

    def set(self, selector, value):
        self.eval(f"""(() => {{
            const field = document.querySelector({json.dumps(selector)});
            field.value = {json.dumps(value)};
            field.dispatchEvent(new Event("change", {{bubbles:true}}));
        }})()""")

    def files(self, selector, paths):
        root = self.call("DOM.getDocument")["root"]["nodeId"]
        node = self.call("DOM.querySelector", nodeId=root, selector=selector)["nodeId"]
        self.call("DOM.setFileInputFiles", nodeId=node, files=[str(path) for path in paths])

    def image(self, path):
        png = base64.b64decode(self.call("Page.captureScreenshot", format="png")["data"])
        path.write_bytes(png)

    def choose(self, key, report=".report", index=0):
        return self.eval(f"""(() => {{
            const item = document.querySelectorAll({json.dumps(report)})[{index}];
            const button = item?.querySelector('button[data-label="{key}"]');
            if (!button || button.disabled) return false;
            button.click();
            return true;
        }})()""")

    def status(self, index=0):
        return self.eval(f"document.querySelectorAll('.report .status')[{index}]?.dataset.label")

    def settled(self, index=0):
        return wait(lambda: self.status(index) in {"completed", "failed", "canceled"},
                    f"job {index} settles")

    def clear(self):
        while self.eval("Boolean(document.querySelector('#files button'))"):
            self.click("#files button")


DESTINATIONS = {"epub": "epub", "html": "html", "json": "json", "markdown": "md", "txt": "txt"}


def outputs_match(tab, work, binary, manuscript, source, flags=(), *, strict=False):
    outputs = {}
    for fmt, ext in DESTINATIONS.items():
        tab.set("#to", fmt)
        actual = work / f"{manuscript.stem}.{ext}"
        actual.unlink(missing_ok=True)
        tab.click("#convert")
        wait(lambda: tab.choose("download"), f"{source} to {fmt} download button")
        wait(actual.exists, f"{source} to {fmt} browser download")
        reference = work / f"cli.{ext}"
        reference.unlink(missing_ok=True)
        conversion = subprocess.run(
            [binary, "convert", manuscript, "--from", source, *flags, "--to", fmt, "-o", reference,
             "--diagnostics-format", "json"], check=True, capture_output=True, text=True)
        assert actual.read_bytes() == reference.read_bytes(), (source, fmt)
        expected = [json.loads(line) for line in conversion.stderr.splitlines()]
        displayed = tab.eval("Array.from(document.querySelectorAll('.report:first-child li'), item => item.textContent)")
        assert len(expected) == len(displayed), (source, fmt, expected, displayed)
        for diag, row in zip(expected, displayed):
            values = [diag["severity"], diag["code"], diag.get("source"), diag["message"]]
            prefix = " · ".join(value for value in values if value)
            assert row == prefix + f' [{diag["span"]["start"]}, {diag["span"]["end"]})', row
        outputs[fmt] = hashlib.sha256(actual.read_bytes()).hexdigest()
        actual.unlink()
        tab.eval("""request('/v1/jobs/' + document.querySelector('.report:first-child').dataset.job,
                            {method:'DELETE'}).then(response => { if (!response.ok) throw Error('cleanup'); })""")
        if strict and expected:
            tab.click("#strict")
            tab.click("#convert")
            wait(lambda: tab.status() == "failed" and tab.eval("document.querySelector('.report:first-child').textContent.includes('strict-warning')"),
                 f"{source} to {fmt} strict failure")
            assert not tab.eval("Boolean(document.querySelector('.report:first-child button[data-label=download]'))")
            tab.click("#strict")
            tab.eval("""request('/v1/jobs/' + document.querySelector('.report:first-child').dataset.job,
                                {method:'DELETE'}).then(response => { if (!response.ok) throw Error('cleanup'); })""")
    return outputs


def run(tab, proc, binary, work, out):
    selector = selectors.DefaultSelector()
    selector.register(proc.stdout, selectors.EVENT_READ)
    if not selector.select(timeout=10):
        raise TimeoutError("Studio address")
    url = proc.stdout.readline().strip()
    selector.close()
    assert url.startswith("http://127.0.0.1:"), "Studio must serve loopback"
    tab.navigate(url + "/")
    tab.call("Page.setDownloadBehavior", behavior="allow", downloadPath=str(work))
    tab.call("Emulation.setDeviceMetricsOverride", width=1200, height=920, deviceScaleFactor=1, mobile=False)
    tab.call("Emulation.setEmulatedMedia", features=[{"name":"prefers-color-scheme", "value":"light"}])
    assert tab.eval("document.querySelector('#convert').disabled")
    tab.set("#ui-language", "en")
    tab.call("Input.dispatchKeyEvent", type="keyDown", key="Tab", code="Tab", windowsVirtualKeyCode=9)
    tab.call("Input.dispatchKeyEvent", type="keyUp", key="Tab", code="Tab", windowsVirtualKeyCode=9)
    assert tab.eval("document.activeElement.matches('.skip')")
    tab.eval("document.activeElement.blur()")

    tab.set("#token", "synthetic-invalid")
    tab.click("#connect")
    wait(lambda: tab.eval("document.querySelector('#connection-status').dataset.label === 'auth'"), "invalid token")
    assert tab.eval("document.querySelector('#convert').disabled")
    tab.eval("document.querySelector('#token').focus()")
    token = (work / "token").read_text().strip()
    tab.call("Input.insertText", text=token)
    tab.click("#connect")
    wait(lambda: tab.eval("document.querySelector('#connection-status').dataset.label === 'connected'"), "connect")
    assert tab.eval("document.querySelector('#token').value === '' && localStorage.length === 0 && sessionStorage.length === 0")
    tab.set("#from", "markdown")
    profiles = json.loads(subprocess.check_output([binary, "formats"]))
    markdown = next(p for p in profiles["readers"] if p["id"] == "markdown")
    features = tab.eval("Array.from(document.querySelectorAll('#capabilities th'), th => th.textContent)")
    assert "block-role" in features and features == sorted(markdown["features"]), features
    manuscript = ROOT / "testdata/m4/harbor.md"
    tab.files("#manuscripts", [manuscript])
    tab.image(out / "studio-light.png")
    tab.click("#validate")
    wait(lambda: tab.status() == "completed", "validate")
    tab.click("#inspect")
    wait(lambda: tab.eval("Boolean(document.querySelector('.report pre')?.textContent.includes('波止場'))"), "inspect IR")

    outputs = outputs_match(tab, work, binary, manuscript, "markdown", strict=True)
    tab.set("#to", "html")
    tab.click("#convert")
    wait(lambda: tab.choose("preview"), "Markdown preview opens")
    wait(lambda: tab.frame_eval("document.body.textContent.includes('灯の記録') && !document.querySelector('a[href]')"), "inert preview link")

    legacy = work / "legacy.txt"
    legacy.write_text("昭和の港。\n", encoding="utf-8")
    tab.clear()
    tab.set("#from", "plaintext")
    tab.files("#manuscripts", [legacy])
    tab.click("#convert")
    wait(lambda: tab.choose("preview"), "legacy document preview opens")
    wait(lambda: tab.frame_eval("document.querySelector('p')?.textContent === '昭和の港。'"),
         "legacy body is reconstructed")

    broken = work / "bad.txt"
    broken.write_bytes(b"\xff")
    tab.clear()
    tab.set("#from", "plaintext")
    tab.files("#manuscripts", [broken])
    tab.click("#validate")
    wait(lambda: tab.status() == "failed", "invalid input reports failure")
    tab.clear()

    # Use a non-patent fictional specimen and the checked-in M2 image.
    sample = work / "proof.txt"
    sample.write_text("港には｜灯《ひ》と※［＃星、U+661F］がある。\n［＃信号（assets/signal.png）入る］\n",
                      encoding="utf-8")
    tab.set("#from", "aozora")
    tab.set("#to", "html")
    tab.set("#writing", "vertical")
    tab.files("#assets", [ROOT / "testdata/m2/assets/signal.png"])
    tab.set("#asset-names input", "assets/signal.png")
    tab.files("#gaiji-map", [ROOT / "testdata/m3/gaiji.tsv"])
    tab.files("#manuscripts", [sample])
    tab.eval("""(() => {
      const data = new DataTransfer();
      data.items.add(new File(["波止場の写生。\\n［＃信号（assets/signal.png）入る］\\n"], "second.txt"));
      document.querySelector("#drop-zone").dispatchEvent(new DragEvent("drop", {dataTransfer:data, bubbles:true, cancelable:true}));
      const observer = new MutationObserver(() => {
        observer.disconnect();
        document.querySelector("#asset-names input").value = "changed-after-submit.png";
        document.querySelector("#gaiji-map").value = "";
        document.querySelector("#writing").value = "horizontal";
      });
      observer.observe(document.querySelector("#reports"), {childList:true});
      document.querySelector("#convert").click();
    })()""")
    wait(lambda: tab.status() == "completed" and tab.status(1) == "completed", "both jobs finish")
    wait(lambda: tab.choose("preview", index=1), "preview button")
    wait(lambda: tab.eval("!document.querySelector('#preview-section').hidden"), "preview visible")
    # Use a separate DevTools world because the page itself cannot read the sandboxed DOM.
    assert tab.eval("document.querySelector('#preview').contentDocument === null")
    assert tab.eval("document.querySelector('#preview').getAttribute('sandbox')") == ""
    rendered = wait(lambda: tab.frame_eval("""(async () => {
      const pic = document.querySelector("img");
      if (!pic) return null;
      await pic.decode();
      return {
        writing: getComputedStyle(document.body).writingMode,
        ruby: document.querySelector("rt").textContent,
        gaiji: document.body.textContent.includes("星"),
        image: [pic.naturalWidth, pic.naturalHeight],
        referrers: document.querySelectorAll("a[href],script,form,iframe,link").length,
        csp: document.querySelector("meta[http-equiv='Content-Security-Policy']").content
      };
    })()"""), "vertical preview is rendered")
    assert rendered["writing"] == "vertical-rl" and rendered["ruby"] == "ひ" and rendered["gaiji"]
    assert rendered["image"] == [96, 64] and rendered["referrers"] == 0, rendered
    assert "default-src 'none'" in rendered["csp"]

    tab.set("#ui-language", "ja")
    tab.call("Emulation.setDeviceMetricsOverride", width=390, height=844, deviceScaleFactor=1, mobile=False)
    tab.call("Emulation.setEmulatedMedia", features=[{"name":"prefers-color-scheme", "value":"dark"}])
    tab.eval("document.querySelector('#preview-section').scrollIntoView()")
    measure = tab.eval("""({
      screen: [document.documentElement.scrollWidth, innerWidth],
      overflow: [...document.querySelectorAll("*")].map(e => [e.tagName, e.id, Math.round(e.getBoundingClientRect().right)])
        .filter(e => e[2] > innerWidth)
    })""")
    assert measure["screen"][0] <= measure["screen"][1], measure
    tab.image(out / "studio-dark-preview.png")

    tab.clear()
    tab.eval("document.querySelector('#assets').value=''; document.querySelector('#assets').dispatchEvent(new Event('change'))")
    many = work / "diagnostics.txt"
    many.write_text("波［＃未知の注記］。\n" * 540, encoding="utf-8")
    tab.files("#manuscripts", [many])
    tab.click("#convert")
    seen = 50
    while seen < 512:
        wait(lambda: tab.choose("more"), "next diagnostics page")
        seen = min(seen + 50, 512)
        wait(lambda: tab.eval("document.querySelectorAll('.report:first-child li').length") == seen, "diagnostics page renders")
    assert not tab.eval("Boolean(document.querySelector('.report:first-child button[data-label=more]'))")
    tab.clear()
    tab.set("#from", "plaintext")
    tab.set("#to", "json")
    matrix = {}
    tab.set("#writing", "")
    fixture_dir = work / "fixtures"
    fixture_dir.mkdir()
    for source, (file, flags) in prepare(fixture_dir).items():
        tab.clear()
        tab.set("#from", source)
        for key, value in zip(flags[::2], flags[1::2]):
            tab.set("#" + key[2:], value)
        tab.files("#manuscripts", [file])
        matrix[source] = outputs_match(tab, work, binary, file, source, flags, strict=True)
    assert matrix["markdown"] == outputs and len(matrix) == 8
    assert tab.eval("document.querySelector('#gaiji-policy').value === ''")
    gaiji_source = fixture_dir / "gaiji.txt"
    gaiji_source.write_text("外字は※［＃葛の字］です。\n", encoding="utf-8")
    saved = fixture_dir / "mapped.json"
    subprocess.run([binary, "convert", gaiji_source, "--from", "aozora", "--to", "json",
                    "--gaiji-map", ROOT / "testdata/m3/gaiji.tsv", "-o", saved], check=True)
    assert "葛\U000E0100" in saved.read_text(encoding="utf-8")
    package = fixture_dir / "mapped.zip"
    with ZipFile(package, "w") as archive:
        archive.write(saved, "mapped.json")
    mapped = {}
    for source, file, flags in [
        ("json", saved, []),
        ("zip", package, ["--entry", "mapped.json", "--entry-format", "json", "--encoding", "utf-8"]),
    ]:
        tab.clear()
        tab.set("#from", source)
        for key, value in zip(flags[::2], flags[1::2]):
            tab.set("#" + key[2:], value)
        tab.files("#manuscripts", [file])
        mapped[source] = outputs_match(tab, work, binary, file, source, flags)

    tab.clear()
    tab.set("#from", "plaintext")
    tab.set("#to", "json")
    slow = work / "slow.txt"
    slow.write_text("長" * ((8 << 20) // 3), encoding="utf-8")
    tab.files("#manuscripts", [slow])
    tab.eval("""(() => {
      const observer = new MutationObserver(() => {
        const cancel = document.querySelector('.report:first-child button[data-label=cancel]');
        if (cancel) { observer.disconnect(); cancel.click(); }
      });
      observer.observe(document.querySelector('#reports'), {childList:true, subtree:true});
      document.querySelector('#convert').click();
    })()""")
    wait(lambda: tab.status() == "canceled", "cancellation confirmed")
    assert not tab.eval("Boolean(document.querySelector('.report:first-child button[data-label=download]'))")
    proc.send_signal(signal.SIGINT)
    assert proc.wait(timeout=15) == 0
    tab.click("#validate")
    wait(lambda: tab.eval("document.querySelector('#connection-status').dataset.label === 'offline'"), "shutdown is displayed")
    return {"formats": outputs, "matrix": matrix, "savedGaiji": mapped, "features": len(features),
            "preview": rendered, "diagnosticsRetained": seen,
            "batchResourceSnapshot": True, "keyboardSkipLink": True, "cancel": "canceled", "serverStop": "offline",
            "browser": tab.call("Browser.getVersion")["product"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    chrome = os.getenv("CHROME") or shutil.which("google-chrome") or shutil.which("chromium")
    chrome = chrome or "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
    with tempfile.TemporaryDirectory(prefix="fumi-m6-studio-") as directory:
        work = Path(directory)
        binary = work / "fumiloom"
        subprocess.run(["go", "build", "-o", binary, "./cmd/fumiloom"], cwd=ROOT, check=True)
        server = subprocess.Popen([binary, "studio", "--token-file", work / "token"],
                                  stdout=subprocess.PIPE, text=True)
        profile = work / "chrome"
        browser = subprocess.Popen([chrome, "--headless", "--disable-background-networking",
                                    "--disable-sync", "--disable-extensions", "--no-first-run", "--no-default-browser-check",
                                    "--remote-debugging-port=0", f"--user-data-dir={profile}", "about:blank"],
                                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            portfile = profile / "DevToolsActivePort"
            wait(portfile.exists, "Chrome DevTools ready")
            port = portfile.read_text().splitlines()[0]
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/json/list", timeout=5) as response:
                page = next(p for p in json.load(response) if p["type"] == "page")
            with connect(page["webSocketDebuggerUrl"], max_size=8 << 20) as socket:
                evidence = run(Browser(socket), server, binary, work, args.output)
            (args.output / "results.json").write_text(json.dumps(evidence, ensure_ascii=False, indent=2) + "\n")
            print(json.dumps(evidence, ensure_ascii=False))
        finally:
            for proc in [browser, server]:
                if proc.poll() is None:
                    proc.terminate()
                    proc.wait(timeout=15)


if __name__ == "__main__":
    main()

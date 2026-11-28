"""Measure advanced annotations in HTML and packaged XHTML using a local Chrome profile."""
import base64
import hashlib
import json
import subprocess
import sys
import zipfile

sys.dont_write_bytecode = True
from m2_render import ROOT, run

BOOK = ROOT / "testdata/m3/book.txt"
MEASURE = """(async () => {
    await document.fonts.ready;
    const rect = node => {
        const {x, y, width, height} = node.getBoundingClientRect();
        return {x, y, width, height};
    };
    const range = (node, start, end) => {
        const r = document.createRange();
        r.setStart(node, start);
        r.setEnd(node, end);
        return rect(r);
    };
    const box = elem => ({text: elem.textContent, rect: rect(elem)});
    const ruby = elem => {
        const rt = elem.querySelector('rt');
        const base = document.createRange();
        base.setStart(elem, 0);
        base.setEndBefore(rt);
        return {base: base.toString(), baseRect: rect(base), reading: box(rt)};
    };
    const groups = Array.from(document.querySelectorAll('.combine-group'), e => {
        const a = e.previousSibling, b = e.nextSibling;
        return {text: e.textContent, boxes: e.getClientRects().length, rect: rect(e),
                before: range(a, a.length - 1, a.length), after: range(b, 0, 1),
                bold: e.querySelector('.bold') && getComputedStyle(e.querySelector('.bold')).fontWeight,
                ruby: e.querySelector('ruby') && ruby(e.querySelector('ruby'))};
    });
    const br = document.querySelector('.warichu br');
    const parts = [br.previousSibling, br.nextSibling];
    const marks = Array.from(document.querySelectorAll('.kanbun'), e =>
        Object.fromEntries(Array.from(e.children, child => [child.className, box(child)])));
    return {viewport: [innerWidth, innerHeight, devicePixelRatio],
            writing: getComputedStyle(br.closest('p')).writingMode,
            em: parseFloat(getComputedStyle(br.closest('p')).fontSize),
            groups, ruby: Array.from(document.querySelectorAll('ruby'), ruby),
            warichu: parts.map(p => ({text: p.textContent, rect: range(p, 0, p.length)})),
            marks};
})()"""


def overlap(a, b, axis, size):
    return min(a[axis] + a[size], b[axis] + b[size]) - max(a[axis], b[axis])


def verify(result, mode):
    vertical = mode == "vertical"
    inline, extent, cross, breadth = ("y", "height", "x", "width") if vertical else ("x", "width", "y", "height")
    assert result["viewport"] == [1024, 768, 1]
    assert result["writing"] == ("vertical-rl" if vertical else "horizontal-tb")
    plain, nested = result["groups"]
    assert plain["text"] == "12" and int(plain["bold"]) >= 700
    assert nested["ruby"]["base"] == "4" and nested["ruby"]["reading"]["text"] == "よん"
    for group in result["groups"]:
        box = group["rect"]
        advance = group["after"][inline] - (group["before"][inline] + group["before"][extent])
        assert group["boxes"] == 1 and abs(advance - box[extent]) <= 1, group
        if vertical:
            assert abs(advance - result["em"]) <= 1, group
    if vertical:
        box = nested["rect"]
        for part in [nested["ruby"]["baseRect"], nested["ruby"]["reading"]["rect"]]:
            for axis, size in [("x", "width"), ("y", "height")]:
                assert box[axis] - 1 <= part[axis] and part[axis] + part[size] <= box[axis] + box[size] + 1, nested
            for neighbor in [nested["before"], nested["after"]]:
                assert min(overlap(part, neighbor, "x", "width"), overlap(part, neighbor, "y", "height")) <= 1, nested
    r = next(r for r in result["ruby"] if r["base"] == "峰星")
    assert r["reading"]["text"] == "みねぼし"
    for item in [r, nested["ruby"]]:
        axis, size = ("x", "width") if item is r and vertical else ("y", "height")
        assert overlap(item["baseRect"], item["reading"]["rect"], axis, size) <= 1, item
    a, b = result["warichu"]
    assert [a["text"], b["text"]] == ["前", "後"]
    assert abs(a["rect"][inline] - b["rect"][inline]) <= 1
    assert (a["rect"][cross] - b["rect"][cross]) * (1 if vertical else -1) > 0
    assert overlap(a["rect"], b["rect"], cross, breadth) <= 1
    first, second = result["marks"]
    assert [first[k]["text"] for k in ("kanbun-base", "okurigana", "kaeriten")] == ["渡", "ル", "二"]
    assert [second[k]["text"] for k in ("kanbun-base", "kaeriten")] == ["橋", "一"]
    for mark in result["marks"]:
        base = mark["kanbun-base"]["rect"]
        for key in ("okurigana", "kaeriten"):
            if key in mark:
                note = mark[key]["rect"]
                assert note["width"] > 0 and note["height"] > 0
                assert min(overlap(base, note, "x", "width"), overlap(base, note, "y", "height")) <= 1, mark
    assert overlap(first["okurigana"]["rect"], first["kaeriten"]["rect"], cross, breadth) <= 1, first


def fonts(tab, selector):
    tab.eval("new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done(true))))")
    root = tab.call("DOM.getDocument")["root"]["nodeId"]
    node = tab.call("DOM.querySelector", nodeId=root, selector=selector)["nodeId"]
    return tab.call("CSS.getPlatformFontsForNode", nodeId=node)["fonts"]


def ivs(tab):
    # Isolate only the two source scalars so the CDP font count excludes the rest of the paragraph.
    sequence = "葛\U000e0100"
    tab.eval("""(() => {
        const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
        const text = """ + json.dumps(sequence) + """;
        while (walker.nextNode()) {
            const n = walker.currentNode, at = n.data.indexOf(text);
            if (at < 0) continue;
            const range = document.createRange();
            range.setStart(n, at);
            range.setEnd(n, at + text.length);
            const span = document.createElementNS('http://www.w3.org/1999/xhtml', 'span');
            span.id = 'render-ivs';
            range.surroundContents(span);
            return;
        }
        throw Error('IVS missing');
    })()""")
    details = {"sourceFonts": fonts(tab, "#render-ivs"), "samples": {}}
    assert details["sourceFonts"]
    tab.eval("""(() => {
        const e = document.querySelector('#render-ivs');
        e.style.cssText = 'position:fixed;z-index:99;top:0;left:0;width:96px;height:96px;'
                        + 'font-size:64px;line-height:1;background:white;color:black;display:block;text-align:center';
    })()""")
    for name, value in [("registered", sequence), ("base", sequence[0]), ("control", "葛\U000e01ef")]:
        tab.eval("document.querySelector('#render-ivs').textContent = " + json.dumps(value))
        sample_fonts = fonts(tab, "#render-ivs")
        assert sample_fonts, name
        png = tab.call("Page.captureScreenshot", format="png", clip=dict(x=0, y=0, width=96, height=96, scale=1))
        pixel_hash = tab.eval("""(async () => {
            const image = new Image();
            image.src = 'data:image/png;base64,' + """ + json.dumps(png["data"]) + """;
            await image.decode();
            const ctx = new OffscreenCanvas(96, 96).getContext('2d');
            ctx.drawImage(image, 0, 0);
            const pixels = ctx.getImageData(0, 0, 96, 96).data;
            const digest = await crypto.subtle.digest('SHA-256', pixels);
            return Array.from(new Uint8Array(digest), n => n.toString(16).padStart(2, '0')).join('');
        })()""")
        details["samples"][name] = {"scalars": [f"U+{ord(c):04X}" for c in value], "fonts": sample_fonts,
                                    "rgbaSHA256": pixel_hash}
    return details


def measure(tab, binary, work, out):
    for mode in ("vertical", "horizontal"):
        for fmt in ("html", "epub"):
            name = f"{mode}-{fmt}"
            artifact = work / f"{mode}.{fmt}"
            subprocess.run([binary, "convert", BOOK, "--from", "aozora", "--to", fmt, "--writing-mode", mode,
                            "-o", artifact], check=True)
            page = artifact
            if fmt == "epub":
                with zipfile.ZipFile(artifact) as archive:
                    archive.extractall(work / mode)
                page = work / mode / "EPUB/content.xhtml"
            tab.open(page)
            result = tab.eval(MEASURE)
            verify(result, mode)
            screenshot = tab.call("Page.captureScreenshot", format="png")
            (out / f"{name}.png").write_bytes(base64.b64decode(screenshot["data"]))
            result["ivs"] = ivs(tab)
            result["sha256"] = hashlib.sha256(artifact.read_bytes()).hexdigest()
            print(name, json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    run(measure, __doc__)

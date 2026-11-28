"""Verify the illustrated M2 book through the published CLI on macOS or Linux."""
import argparse
import base64
import hashlib
import json
import os
import posixpath
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
from dataclasses import dataclass
from pathlib import Path
from zipfile import ZipFile

sys.dont_write_bytecode = True
from m1_verify import ENCODINGS, ROOT, benchmark, book, run_cli, same

M1_COMMIT = "78295ceec6fd23df43c7fd6f6f30e5a82951e3af"
FIXTURE = ROOT / "testdata/m2"
ASSETS = {
    "assets/signal.png": ("image/png", "ac072178b1f7906a43492463f75c06c5b308965acab20e0375692f8ffe6c870a"),
    "assets/roof.jpg": ("image/jpeg", "09b2435ebbd4d1b3056d4531c4ee9d9eb32ebb3dfe8aac9ea16e6d2fd163e690"),
}
MODE = {"vertical": "vertical-rl", "horizontal": "horizontal-tb"}
IMG = {"灯の略図": "assets/signal.png", "灯の再掲": "assets/signal.png", "小屋の略図": "assets/roof.jpg"}
# Source line, rendered element, and ordered semantic nodes, written from the manuscript.
ROWS = [
    (8, "h1", ["朝の信号所"]), (9, "p", ["砂浜に残る線を、硝子窓の内側からなぞった。"]),
    (10, "h2", ["観測札"]), (11, "p", ["記録", "07", "を札に写す。"]),
    (12, "p", ["灯", "が沖に見える。"]), (13, "p", ["風向", "を確かめた。"]),
    (14, "p", ["札には", "NW", "と書いた。"]), (15, "figure", ["灯の略図"]),
    (16, "div", []), (17, "h3", ["対岸から"]), (19, "p", ["午後の当番は三人だった。"]),
    (21, "div", []), (22, "h1", ["夜の信号所"]), (23, "p", ["赤い屋根に雨が落ちる。"]),
    (24, "p", ["今夜の記録はここまで。"]), (25, "h2", ["観測札"]),
    (26, "p", ["絵札", "小屋の略図", "を棚に置く。"]), (27, "div", []),
    (29, "p", ["浜の灯はまだ見える。"]), (30, "p", ["次の当番が机についた。"]),
    (32, "figure", ["灯の再掲"]),
]
BOUNDARIES = {16: "page", 21: "recto", 27: "column"}
LAYOUT = {11: {"indent": 2}, 19: {"writingMode": "horizontal"}, 23: {"align": "end"},
          24: {"align": "end", "raise": 2}, 29: {"indent": 2}, 30: {"indent": 2}}
INLINE = {"07": ("combine", {"combine": True}), "灯": ("bold", {"bold": True}),
          "風向": ("dot", {"emphasis": "dot"}), "NW": ("horizontal-tb", {"writingMode": "horizontal"})}
@dataclass
class Manuscript:
    lines: list
    rows: list
    layout: dict
    headings: list
    chapters: list
    anchors: dict


def illustrated_book():
    lines = (FIXTURE / "book.txt").read_text(encoding="utf-8").splitlines()
    rows = list(ROWS)
    layout = dict(LAYOUT)
    stations = (FIXTURE / "stations.tsv").read_text(encoding="utf-8").splitlines()
    same(len(stations), 10, "additional reporting stations")

    def append(source, tag, parts):
        lines.append(source)
        rows.append((len(lines), tag, parts))

    for chapter, station in enumerate(stations, 3):
        place, observation = station.split("\t")
        title = f"第{chapter}章　{place}"
        append(f"［＃大見出し］{title}［＃大見出し終わり］", "h1", [title])
        append("［＃２字下げ］" + observation, "p", [observation])
        layout[len(lines)] = {"indent": 2}
        for watch in range(1, 25):
            if watch in (1, 13):
                heading = "午前の照合" if watch == 1 else "午後の照合"
                append(f"［＃中見出し］{heading}［＃中見出し終わり］", "h2", [heading])
            reading = f"{place}の観測帳、第{watch:02d}回。窓越しに旗を確かめ、信号の間隔を{3 + (chapter + watch) % 9}秒と記した。"
            reply = f"照合札 <{chapter}-{watch}> & 控えを机に並べ、対岸からの返答を待った。"
            append(reading, "p", [reading])
            append(reply, "p", [reply])
        append("札07［＃「07」は縦中横］を返す。", "p", ["札", "07", "を返す。"])
        append("［＃太字］｜灯《ひ》［＃太字終わり］が残った。", "p", ["灯", "が残った。"])
        if chapter % 2:
            append("［＃灯の再掲（assets/signal.png）入る］", "figure", ["灯の再掲"])
        else:
            append("手帳に［＃小屋の略図（assets/roof.jpg）入る］を貼った。", "p", ["手帳に", "小屋の略図", "を貼った。"])

    starts = [i for i, (_, tag, _) in enumerate(rows) if tag == "h1"]
    same(len(starts), 12, "manuscript chapters")
    chapters = list(zip(starts, starts[1:] + [len(rows)]))
    headings = []
    anchors = {}
    for ch, (start, end) in enumerate(chapters):
        for index in range(start, end):
            line, tag, parts = rows[index]
            if tag.startswith("h"):
                anchor = f"heading-{len(headings) + 1}"
                anchors[line] = anchor
                headings.append((int(tag[1]), ch, parts[0], anchor, index))
    return Manuscript(lines, rows, layout, headings, chapters, anchors)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def image_id(path):
    return "img-" + digest(path.encode())


def asset_href(path):
    return "images/" + image_id(path) + Path(path).suffix


def extent(start, size):
    return {"start": start, "end": start + size}


def check_ir(doc, spans, manuscript, encoding, mode):
    same(doc["schemaVersion"], "0.3", "IR version")
    same(doc["writingMode"], mode, "document writing mode")
    same(doc["resources"], [{"id": image_id(p), "path": p, "mediaType": mime, "sha256": sha,
                             "width": 96, "height": 64} for p, (mime, sha) in ASSETS.items()], "resources")
    same(len(doc["blocks"]), len(manuscript.rows), "IR block count")
    for (line, tag, parts), block in zip(manuscript.rows, doc["blocks"]):
        expected_type = {"div": "boundary", "figure": "image", "p": "paragraph"}.get(tag, "heading")
        same((block["type"], block["span"], block.get("layout"), block.get("breakKind"), block.get("level")),
             (expected_type, spans[line], manuscript.layout.get(line), BOUNDARIES.get(line),
              int(tag[1]) if tag.startswith("h") else None), f"IR block line {line}")
        same([n["text"] for n in block["inlines"]], parts, f"IR nodes line {line}")
        cursor = 0
        for part, node in zip(parts, block["inlines"]):
            raw = manuscript.lines[line - 1]
            if part in IMG:
                start = raw.index("［＃", cursor)
                source = raw[start:raw.index("］", start) + 1]
                kind = "image"
            else:
                kind = "ruby" if part == "灯" else "text"
                source = "｜灯《ひ》" if kind == "ruby" else part
                start = raw.index(source, cursor)
            pos = spans[line]["start"] + len(raw[:start].encode(encoding))
            same((node["type"], node["span"], node.get("layout"), node.get("reading"), node.get("resourceId")),
                 (kind, extent(pos, len(source.encode(encoding))), INLINE.get(part, (None, None))[1],
                  "ひ" if kind == "ruby" else None, image_id(IMG[part]) if part in IMG else None),
                 f"IR inline line {line}: {part}")
            same((node.get("width"), node.get("height")), (96, 64) if line == 15 else (None, None),
                 f"image display size line {line}")
            cursor = start + len(source)
    nav = doc["navigation"]
    same(nav["chapters"], [{"start": start, "end": end} for start, end in manuscript.chapters], "chapter ranges")
    def flatten(entries, depth=1):
        for entry in entries:
            yield (depth, entry["chapter"], entry["label"], entry["anchor"], entry["block"], entry["level"])
            yield from flatten(entry.get("children", []), depth + 1)
    same(list(flatten(nav["toc"])), [(*heading, heading[0]) for heading in manuscript.headings], "IR heading tree")


def local(element):
    return element.tag.split("}")[-1]


def check_nav(nav, headings, chapter_paths=None):
    def links(ol, depth=1):
        for item in ol:
            same(local(item), "li", "nav list item")
            link = item.find("{*}a")
            yield (depth, link.text, link.attrib["href"])
            nested = item.find("{*}ol")
            if nested is not None:
                yield from links(nested, depth + 1)
    same(list(links(nav.find("{*}ol"))), [
        (depth, label, (chapter_paths[ch] if chapter_paths else "") + "#" + anchor)
        for depth, ch, label, anchor, _ in headings], "navigation labels and destinations")


def check_body(body, manuscript, rows, chapter_paths=False):
    same([local(el) for el in body], [tag for _, tag, _ in rows], "ordered body blocks")
    for el, (line, tag, parts) in zip(body, rows):
        if tag.startswith("h"):
            same(el.get("id"), manuscript.anchors[line], "heading anchor")
        if line in BOUNDARIES:
            same(el.get("hidden"), "hidden" if chapter_paths and line == 21 else None, "boundary visibility")
            same(el.get("class"), "break-" + BOUNDARIES[line], "boundary class")
        layout = manuscript.layout.get(line, {})
        expected_styles = set()
        for field, property_name in [("indent", "margin-inline-start"), ("raise", "margin-inline-end")]:
            if field in layout:
                expected_styles.add(f"{property_name}:{layout[field]}em")
        if "align" in layout:
            expected_styles.add("text-align:end")
        same(set(el.get("style", "").split(";")) - {""}, expected_styles, "logical block margins and alignment")
        if "writingMode" in layout:
            same(el.get("class"), MODE[layout["writingMode"]], "block mode")
        def collect(node):
            if node.text:
                yield node.text
            for child in node:
                if local(child) == "span":
                    contents = list(collect(child))
                    same(child.get("class"), INLINE[contents[0]][0], "inline CSS class")
                    yield from contents
                elif local(child) == "ruby":
                    rt, = child
                    same((child.text, local(rt), rt.text), ("灯", "rt", "ひ"), "ruby")
                    yield child.text
                elif local(child) == "img":
                    alt = child.attrib["alt"]
                    path = IMG[alt]
                    same((child.get("width"), child.get("height")), ("96", "64"), "image dimensions")
                    if chapter_paths:
                        same(child.get("src"), asset_href(path), "EPUB image destination")
                    else:
                        prefix, encoded = child.attrib["src"].split(",", 1)
                        same((prefix, digest(base64.b64decode(encoded, validate=True))),
                             ("data:" + ASSETS[path][0] + ";base64", ASSETS[path][1]), "embedded image")
                    yield alt
                else:
                    raise ValueError(f"unexpected inline element {child.tag}")
                if child.tail:
                    yield child.tail
        same(list(collect(el)), parts, f"body line {line}")
        same(len(el.findall(".//{*}span")), sum(p in INLINE for p in parts), "styled inline count")


def css_check(css):
    for rule in ("writing-mode: vertical-rl", "writing-mode: horizontal-tb", "text-combine-upright: all",
                 "text-emphasis-style: filled dot", "font-weight: bold", "break-before: page", "break-before: recto"):
        same(rule in css, True, rule)


def check_epub(path, mode, manuscript):
    with ZipFile(path) as epub:
        container = ET.fromstring(epub.read("META-INF/container.xml"))
        opf = container.find(".//{*}rootfile").attrib["full-path"]
        folder = posixpath.dirname(opf)
        def read(href):
            return epub.read(posixpath.join(folder, href))
        pkg = ET.fromstring(epub.read(opf))
        entries = pkg.findall("{*}manifest/{*}item")
        hrefs = {e.attrib["id"]: e.attrib["href"] for e in entries}
        spine = pkg.find("{*}spine")
        same(spine.get("page-progression-direction"), "rtl" if mode == "vertical" else "ltr", "spine direction")
        same([ref.get("properties") for ref in spine], [("page-spread-left" if mode == "vertical" else "page-spread-right")
             if index == 1 else None for index in range(len(manuscript.chapters))], "recto chapter spread")
        chapters = [hrefs[r.attrib["idref"]] for r in spine]
        same(chapters, ["content.xhtml"] + [f"chapter-{i}.xhtml" for i in range(2, 13)], "spine order")
        nav, = [e.attrib["href"] for e in entries if e.get("properties") == "nav"]
        css, = [e.attrib["href"] for e in entries if e.get("media-type") == "text/css"]
        expected = [(name, "application/xhtml+xml") for name in [*chapters, nav]] + [(css, "text/css")]
        for source, (mime, sha) in ASSETS.items():
            expected.append((asset_href(source), mime))
            same(digest(read(asset_href(source))), sha, "packaged image")
        same(sorted((e.attrib["href"], e.attrib["media-type"]) for e in entries), sorted(expected), "manifest")
        same(sorted(epub.namelist()), sorted(["mimetype", "META-INF/container.xml", opf] +
             [posixpath.join(folder, href) for href, _ in expected]), "ZIP entries")
        css_check(read(css).decode())
        check_nav(ET.fromstring(read(nav)).find(".//{*}nav"), manuscript.headings, chapters)
        for chapter, (start, end) in zip(chapters, manuscript.chapters):
            root = ET.fromstring(read(chapter))
            same(root.get("class"), MODE[mode], "EPUB writing mode")
            same(root.find("{*}head/{*}link[@rel='stylesheet']").get("href"), css, "chapter stylesheet")
            check_body(root.find("{*}body"), manuscript, manuscript.rows[start:end], chapter_paths=True)


def verify(folder, binary, checker):
    manuscript = illustrated_book()
    for p, (_, sha) in ASSETS.items():
        same(digest((FIXTURE / p).read_bytes()), sha, "fixture hash")
    for enc in ENCODINGS:
        data = bytearray()
        spans = {}
        for i, line in enumerate(manuscript.lines, 1):
            raw = line.encode(enc)
            spans[i] = extent(len(data), len(raw))
            data.extend(raw + b"\r\n")
        source = folder / f"{enc}.txt"
        source.write_bytes(data)
        for mode in MODE:
            opts = [source, "--from", "aozora", "--encoding", enc, "--resource-root", FIXTURE,
                    "--writing-mode", mode, "--diagnostics-format", "json"]
            run_cli([binary, "validate", *opts, "--strict"])
            ir = json.loads(run_cli([binary, "inspect", *opts, "--strict"]))
            check_ir(ir, spans, manuscript, enc, mode)
            for fmt in ("json", "html", "epub"):
                diag = []
                if fmt == "html":
                    diag.append(("warning", "FL-W-OUTPUT-RECTO", spans[21]))
                if fmt in ("html", "epub"):
                    diag.append(("warning", "FL-W-OUTPUT-COLUMN", spans[27]))
                args = [binary, "convert", *opts, "--to", fmt]
                out = folder / f"{enc}-{mode}.{fmt}"
                run_cli([*args, "-o", out], warnings=diag)
                repeat = folder / f"repeat-{enc}-{mode}.{fmt}"
                run_cli([*args, "-o", repeat], warnings=diag)
                same(out.read_bytes(), repeat.read_bytes(), "repeat bytes")
                if fmt == "json":
                    same(json.loads(out.read_bytes()), ir, "inspect/convert JSON")
                elif fmt == "html":
                    root = ET.fromstring(out.read_bytes())
                    same(root.get("class"), MODE[mode], "HTML writing mode")
                    css_check(root.findtext("{*}head/{*}style"))
                    check_nav(root.find("{*}body/{*}nav"), manuscript.headings)
                    check_body(root.find("{*}body/{*}main"), manuscript, manuscript.rows)
                else:
                    check_epub(out, mode, manuscript)
                    report = folder / f"{enc}-{mode}-epubcheck.json"
                    subprocess.run([*checker, "--failonwarnings", "--json", report, out], check=True)
                    same(json.loads(report.read_bytes())["messages"], [], "EPUBCheck")
                if diag:
                    sentinel = folder / "protected"
                    sentinel.write_bytes(b"preserve")
                    run_cli([*args, "--strict", "--force", "-o", sentinel], code=3, warnings=diag)
                    same(sentinel.read_bytes(), b"preserve", "strict destination protection")
            print(f"{enc} {mode}: validated {len(manuscript.rows)} blocks, 3 outputs and repeats, 12 chapters, "
                  f"{len(manuscript.headings)} TOC links, 2 resources, positioned fallback warnings and strict protection", flush=True)


def adverse(folder, binary):
    allowed = folder / "allowed"
    allowed.mkdir()
    (allowed / "fake.png").write_bytes(b"invalid PNG")
    (allowed / "wrong.jpg").write_bytes((FIXTURE / "assets/signal.png").read_bytes())
    (allowed / "link.png").symlink_to(FIXTURE / "assets/signal.png")
    (allowed / "large.png").write_bytes(bytes((8 << 20) + 1))
    cases = [("assets/signal.png", None, "resource-root"), ("missing.png", allowed, "resource-missing"),
             ("fake.png", allowed, "resource-content"), ("wrong.jpg", allowed, "resource-content"),
             ("link.png", allowed, "resource-path"), ("large.png", allowed, "resource-limit"),
             ("../outside.png", allowed, "invalid-resource-path"), ("https://example.invalid/a.png", allowed, "invalid-resource-path")]
    source = folder / "adverse.txt"
    out = folder / "protected"
    out.write_bytes(b"preserve")
    for path, root, code in cases:
        note = f"［＃図（{path}）入る］".encode()
        prefix = "図版。".encode()
        source.write_bytes(prefix + note + b"\n")
        args = [binary, "convert", source, "--from", "aozora", "--to", "epub", "--diagnostics-format", "json",
                "--force", "-o", out]
        if root:
            args.extend(["--resource-root", root])
        run_cli(args, code=3, warnings=[("error", code, extent(len(prefix), len(note)))])
        same(out.read_bytes(), b"preserve", "unsafe input destination protection")
    print(f"{len(cases)} resource errors rejected in lenient mode with source positions and output protection", flush=True)


def comparison(folder, binary, baseline):
    manuscript, _ = book("utf-8")
    text = folder / "measure.txt"
    text.write_bytes(manuscript)
    plates = folder / "measure-plates.txt"
    image_lines = "［＃灯の略図（assets/signal.png）入る］\r\n［＃小屋の略図（assets/roof.jpg）入る］\r\n"
    plates.write_bytes(manuscript + image_lines.encode())
    candidates = [("M2-text", binary, text, []), ("M2-plates", binary, plates, ["--resource-root", FIXTURE])]
    candidates.insert(0, ("M1-text", baseline, text, []))
    accepted = {}
    for label, exe, source, flags in candidates:
        args = [exe, "convert", source, "--from", "aozora", "--to", "epub", "--strict", "--diagnostics-format", "json", *flags]
        out = folder / f"measure-{label}.epub"
        run_cli([*args, "-o", out])
        accepted[label] = (args, hashlib.sha256(out.read_bytes()).digest())
        print(f"{label} manuscript bytes={source.stat().st_size} image bytes="
              f"{sum((FIXTURE / p).stat().st_size for p in ASSETS) if flags else 0} EPUB bytes={out.stat().st_size}", flush=True)
    benchmark(accepted, folder)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--artifacts", type=Path, help="keep books and reports in a new directory")
    parser.add_argument("--m1-binary", type=Path, help="reuse an executable built from M1 commit " + M1_COMMIT)
    args = parser.parse_args()
    baseline = args.m1_binary.resolve() if args.m1_binary else None
    jar = os.environ.get("EPUBCHECK_JAR")
    checker = ["java", "-jar", jar] if jar else ["epubcheck"]
    same(subprocess.check_output([*checker, "--version"], text=True).strip(), "EPUBCheck v5.3.0", "checker version")
    with tempfile.TemporaryDirectory() as temp:
        folder = Path(temp)
        if args.artifacts:
            folder = args.artifacts.resolve()
            folder.mkdir()
        env = {**os.environ, "GOWORK": "off", "GOTOOLCHAIN": "go1.26.11"}
        if baseline is None:
            old_tree = Path(temp) / "baseline"
            old_tree.mkdir()
            archive = subprocess.check_output(["git", "archive", M1_COMMIT], cwd=ROOT)
            subprocess.run(["tar", "-x", "-C", old_tree], input=archive, check=True)
            baseline = old_tree / "fumiloom"
            subprocess.run(["go", "build", "-o", baseline, "./cmd/fumiloom"], cwd=old_tree, env=env, check=True)
        binary = folder / "fumiloom"
        subprocess.run(["go", "build", "-o", binary, "./cmd/fumiloom"], cwd=ROOT, check=True,
                       env=env)
        verify(folder, binary, checker)
        adverse(folder, binary)
        comparison(folder, binary, baseline)


if __name__ == "__main__":
    main()

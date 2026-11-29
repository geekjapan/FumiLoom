"""Exercise the eight input profiles and five destinations through the published CLI."""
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
from pathlib import Path
from zipfile import ZipFile

sys.dont_write_bytecode = True
from m1_verify import ROOT, benchmark, book, check_epub as check_common, run_cli, same
from m2_verify import ASSETS

FIXTURE = ROOT / "testdata/m4"
M3_COMMIT = "367b67e2264a61b309d272f9712833ca2c0672b7"
TITLE, SHELF, LINK = "波止場の写生帳", "灯の棚", "https://example.invalid/harbor"
PROSE = ["赤", "と", "白", "。", "灯の記録", "を読む。"]
ROWS = [TITLE, SHELF, "".join(PROSE), "白い帆", "青い帆", "潮を待つ。", "lamp = 3"]
PLAIN = "波止場で次の灯を数えた。"
ZIP_ENTRY = "manuscripts/harbor.md"
ZIP_OPTIONS = ["--entry", ZIP_ENTRY, "--entry-format", "markdown", "--encoding", "utf-8"]
PAGES = ("page2.png", "page10.jpg")
IMAGES = ("assets/signal.png", "assets/roof.jpg")
OUTPUTS = ("json", "html", "epub", "markdown", "txt")


def prepare(folder):
    md, html = FIXTURE / "harbor.md", FIXTURE / "harbor.html"
    xml = folder / "harbor.xhtml"
    xml.write_bytes(html.read_bytes().split(b"\n", 1)[1].replace(
        b'<html lang="ja">', b'<html xmlns="http://www.w3.org/1999/xhtml" lang="ja">'))
    plain = folder / "plain.txt"
    plain.write_text(PLAIN, encoding="utf-8")
    saved = folder / "legacy.json"
    # Positions belong to a different source, deliberately beyond the JSON transport.
    span = {"start": 901, "end": 901 + len(PLAIN.encode())}
    saved.write_text(json.dumps(dict(schemaVersion="0.3", metadata={"title": "Untitled", "language": "ja"},
                                     blocks=[dict(type="paragraph", span=span,
                                                  inlines=[dict(type="text", text=PLAIN, span=span)])]),
                                ensure_ascii=False), encoding="utf-8")
    assets = [(ROOT / "testdata/m2" / p).read_bytes() for p in IMAGES]
    archive, comic = folder / "harbor.zip", folder / "pages.cbz"
    with ZipFile(archive, "w") as z:
        z.writestr(ZIP_ENTRY, md.read_bytes() + b"\n" + "![灯の略図](assets/signal.png)\n".encode())
        z.writestr("manuscripts/" + IMAGES[0], assets[0])
    with ZipFile(comic, "w") as z:
        for name, data in reversed(list(zip(PAGES, assets))):
            z.writestr(name, data)
    return {"plaintext": (plain, []), "aozora": (plain, []), "markdown": (md, []), "html": (html, []),
            "xhtml": (xml, []), "json": (saved, []), "zip": (archive, ZIP_OPTIONS), "cbz": (comic, [])}


def walk(nodes):
    for node in nodes:
        yield node
        yield from walk(node.get("children", []))


def texts(node):
    return node.get("text", "") + "".join(texts(n) for n in node.get("children", []))


def span_for(data, value, start=0):
    encoded = value.encode()
    i = data.index(encoded, start)
    return {"start": i, "end": i + len(encoded)}


def check_ir(doc, fmt, source, positions=True, encoding="utf-8"):
    same(doc["metadata"]["title"], TITLE if fmt in ("html", "xhtml") else "Untitled", "title")
    same(doc["metadata"]["language"], "ja", "language")
    blocks = list(walk(doc["blocks"]))
    content = [b for b in blocks if b["type"] in ("heading", "paragraph", "code")]
    lines = ["".join(texts(n) for n in b["inlines"]).rstrip("\n") for b in content]
    if fmt in ("plaintext", "aozora", "json"):
        same(lines, [PLAIN], fmt + " prose")
        if positions:
            start = 901 if fmt == "json" else 0
            for n in (content[0], content[0]["inlines"][0]):
                same(n["span"], {"start": start, "end": start + len(PLAIN.encode())}, "original text span")
        return
    if fmt != "cbz":
        # Image references can stand alone in a paragraph or form their own block.
        same(lines, ROWS + (["灯の略図"] if fmt == "zip" and len(content) == 8 else []), fmt + " lines")
        same([(b["type"], b.get("level")) for b in doc["blocks"][:6]],
             [("heading", 1), ("heading", 2), ("paragraph", None), ("list", None), ("quote", None), ("code", None)],
             fmt + " block order")
        same([b["type"] for b in doc["blocks"][3]["children"]], ["item", "item"], "list membership")
        inline = doc["blocks"][2]["inlines"]
        same([(n["type"], texts(n)) for n in inline], list(zip(("emphasis", "text", "strong", "text", "link", "text"), PROSE)), "phrase roles")
        same(inline[4]["href"], LINK, "passive link")
        if positions:
            if fmt == "zip":
                same(doc["source"], ZIP_ENTRY, "archive provenance")
                with ZipFile(source) as z:
                    raw = z.read(ZIP_ENTRY)
            else:
                raw = source.read_bytes()
            for b, word in ((content[0], TITLE), (content[1], SHELF), (content[3], "白い帆"), (content[4], "青い帆")):
                lower = b["span"]["start"]
                token = word.encode(encoding)
                start = raw.index(token, lower)
                same(b["inlines"][0]["span"], {"start": start, "end": start + len(token)}, "leaf input bytes")
    else:
        same([b["type"] for b in blocks], ["image", "boundary", "image"], "page breaks")
        same([b["source"] for b in blocks], [PAGES[0], PAGES[1], PAGES[1]], "page origin/order")
        same(blocks[1]["breakKind"], "page", "comic page boundary")
        with ZipFile(source) as z:
            for i, page in zip((0, 2), PAGES):
                same(blocks[i]["span"], {"start": 0, "end": len(z.read(page))}, "page bytes")
    if fmt in ("zip", "cbz"):
        expected = list(zip(IMAGES[:1] if fmt == "zip" else PAGES, IMAGES))
        by_id = {r["id"]: r for r in doc["resources"]}
        image_nodes = [n for b in blocks for n in walk(b.get("inlines", [])) if n["type"] == "image"]
        same(len(image_nodes), len(expected), "image count")
        for n, (path, fixture) in zip(image_nodes, expected):
            r = by_id[n["resourceId"]]
            same((r["path"], r["mediaType"], r["sha256"], r["width"], r["height"]),
                 (path, *ASSETS[fixture], 96, 64), "image descriptor")


def check_dom(bodies, fmt):
    elements = [el for body in bodies for el in body.iter()]
    def select(tag):
        return [el for el in elements if el.tag.rsplit("}", 1)[-1] == tag]
    def words(tag):
        return ["".join(el.itertext()).rstrip("\n") for el in select(tag)]
    if fmt in ("aozora", "plaintext", "json"):
        same(words("p"), [PLAIN], "rendered prose")
    elif fmt != "cbz":
        for tag, expected in {"h1": [TITLE], "h2": [SHELF], "em": ["赤"], "strong": ["白"],
                              "a": ["灯の記録"], "li": ROWS[3:5], "blockquote": [ROWS[5]], "pre": [ROWS[6]]}.items():
            same(words(tag), expected, fmt + " " + tag)
        same(select("a")[0].attrib["href"], LINK, "rendered hyperlink")
    imgs = select("img")
    same([i.attrib["alt"] for i in imgs], ["灯の略図"] if fmt == "zip" else list(PAGES) if fmt == "cbz" else [], "image alternatives")
    return imgs


def check_rendered(out, fmt, checker, folder):
    expected = [ASSETS[k][1] for k in (IMAGES[:1] if fmt == "zip" else IMAGES if fmt == "cbz" else [])]
    if out.suffix == ".html":
        main = ET.fromstring(out.read_bytes()).find("{*}body/{*}main")
        imgs = check_dom([main], fmt)
        images = [base64.b64decode(i.attrib["src"].split(",", 1)[1], validate=True) for i in imgs]
    else:
        with ZipFile(out) as z:
            opf = ET.fromstring(z.read("META-INF/container.xml")).find(".//{*}rootfile").attrib["full-path"]
            pkg = ET.fromstring(z.read(opf))
            refs = {n.attrib["id"]: posixpath.join(posixpath.dirname(opf), n.attrib["href"]) for n in pkg.findall("{*}manifest/{*}item")}
            bodies, paths = [], []
            for item in pkg.findall("{*}spine/{*}itemref"):
                path = refs[item.attrib["idref"]]
                body = ET.fromstring(z.read(path)).find("{*}body")
                bodies.append(body)
                paths.extend(posixpath.normpath(posixpath.join(posixpath.dirname(path), i.attrib["src"])) for i in body.iterfind(".//{*}img"))
            check_dom(bodies, fmt)
            images = [z.read(p) for p in paths]
        epubcheck(out, checker, folder)
    same([hashlib.sha256(i).hexdigest() for i in images], expected, "displayed image order and bytes")


def epubcheck(out, checker, folder):
    report = folder / (out.stem + "-epubcheck.json")
    subprocess.run([*checker, "--failonwarnings", "--json", report, out], check=True)
    same(json.loads(report.read_bytes())["messages"], [], "EPUBCheck messages")


def invoke(args, code=0):
    p = subprocess.run(args, capture_output=True)
    if p.returncode != code:
        raise ValueError(f"{args}: exit {p.returncode}, stderr {p.stderr!r}")
    return [json.loads(line) for line in p.stderr.splitlines()]


def matrix(folder, binary, checker, sources):
    accepted = {}
    for fmt, (source, options) in sources.items():
        opts = [source, "--from", fmt, *options, "--diagnostics-format", "json"]
        run_cli([binary, "validate", *opts, "--strict"])
        doc = json.loads(run_cli([binary, "inspect", *opts, "--strict"]))
        check_ir(doc, fmt, source)
        for dest in OUTPUTS:
            out = folder / (fmt + "-to-" + dest + "." + dest)
            command = [binary, "convert", *opts, "--to", dest]
            ds = invoke([*command, "-o", out])
            codes = []
            if dest == "txt" and fmt in ("markdown", "html", "xhtml", "zip"):
                codes = ["HEADING", "HEADING", "EMPHASIS", "STRONG", "LINK", "LIST", "QUOTE", "CODE"]
            if dest in ("markdown", "txt") and fmt in ("zip", "cbz"):
                codes.extend(["IMAGE"] if fmt == "zip" else ["IMAGE", "BOUNDARY", "IMAGE"])
            same([d["code"] for d in ds], ["FL-W-OUTPUT-" + c for c in codes], fmt + " to " + dest + " losses")
            if fmt == "zip":
                same([d.get("source") for d in ds], [ZIP_ENTRY] * len(ds), "member diagnostics")
            if fmt == "cbz" and ds:
                same([d.get("source") for d in ds], [PAGES[0], PAGES[1], PAGES[1]], "page diagnostics")
            repeat = folder / ("repeat-" + out.name)
            same(invoke([*command, "-o", repeat]), ds, "repeat diagnostics")
            same(repeat.read_bytes() == out.read_bytes(), True, "repeat bytes")
            if ds:
                same(all(d["severity"] == "warning" for d in ds), True, "loss severity")
                protected = folder / "strict-destination"
                protected.write_bytes(b"previous edition")
                same(invoke([*command, "--strict", "--force", "-o", protected], 3), ds, "strict losses")
                same(protected.read_bytes(), b"previous edition", "strict retained destination")
            else:
                same(invoke([*command, "--strict", "--force", "-o", out]), [], "strict conversion")
            if dest == "json":
                same(json.loads(out.read_bytes()), doc, "inspect vs canonical JSON")
                root = folder / "images"
                if fmt in ("zip", "cbz"):
                    root.mkdir(exist_ok=True)
                    for path, original in zip(IMAGES[:1] if fmt == "zip" else PAGES, IMAGES):
                        (root / path).parent.mkdir(exist_ok=True)
                        (root / path).write_bytes((ROOT / "testdata/m2" / original).read_bytes())
                reinspect = [binary, "inspect", out, "--from", "json", "--strict", "--diagnostics-format", "json"]
                if fmt in ("zip", "cbz"):
                    reinspect += ["--resource-root", root]
                same(json.loads(run_cli(reinspect)), doc, "JSON semantic and provenance round trip")
            elif dest in ("epub", "html"):
                same(ds, [], "lossless rendered destination")
                check_rendered(out, fmt, checker, folder)
                if dest == "epub" and fmt in ("markdown", "html", "zip", "cbz"):
                    accepted["M4-" + fmt] = (command, hashlib.sha256(out.read_bytes()).digest())
                    print(f"M4-{fmt} source bytes={source.stat().st_size} EPUB bytes={out.stat().st_size}", flush=True)
            if dest in ("html", "markdown") and fmt in ("markdown", "html", "xhtml"):
                back = json.loads(run_cli([binary, "inspect", out, "--from", dest, "--diagnostics-format", "json", "--strict"]))
                check_ir(back, fmt, source, positions=False)
            if dest == "html" and fmt in ("zip", "cbz"):
                back = json.loads(run_cli([binary, "inspect", out, "--from", "html", "--strict", "--diagnostics-format", "json"]))
                by_id = {r["id"]: r["sha256"] for r in back["resources"]}
                shown = [(n["text"], by_id[n["resourceId"]]) for b in walk(back["blocks"])
                         for n in walk(b.get("inlines", [])) if n["type"] == "image"]
                same(shown, [(k, ASSETS[path][1]) for k, path in zip(["灯の略図"] if fmt == "zip" else PAGES, IMAGES)],
                     "reimport embedded HTML assets in reading order")
            if dest in ("markdown", "txt"):
                raw = out.read_bytes()
                same(b"\r" in raw, False, "LF output")
                value = raw.decode("utf-8")
                tokens = list(PAGES) if fmt == "cbz" else [PLAIN] if fmt in ("aozora", "plaintext", "json") else [TITLE, SHELF, *PROSE[::2], *ROWS[3:], *(["灯の略図"] if fmt == "zip" else [])]
                offset = 0
                for token in tokens:
                    if dest == "markdown" and fmt == "cbz":
                        token = token.replace(".", r"\.")
                    offset = value.index(token, offset) + len(token)
        print(f"{fmt}: validate, inspect, 5 destinations, whole-file repeats, strict outcomes, EPUBCheck=0", flush=True)
    for fmt in ("markdown", "html", "xhtml"):
        original, _ = sources[fmt]
        for codec in ("shift_jis", "cp932"):
            path = folder / f"{fmt}-{codec}"
            path.write_bytes(original.read_text(encoding="utf-8").replace("\n", "\r\n").encode(codec))
            doc = json.loads(run_cli([binary, "inspect", path, "--from", fmt, "--encoding", codec,
                                      "--strict", "--diagnostics-format", "json"]))
            check_ir(doc, fmt, path, encoding=codec)
    print("Markdown/HTML/XHTML: Shift_JIS and CP932 CRLF source spans passed", flush=True)
    return accepted


def adverse(folder, binary):
    protected = folder / "protected"
    protected.write_bytes(b"previous publication")
    for raw, code, rendered in [
        ("｜岸《きし》", "RUBY", "岸（きし）"),
        ("［＃縦中横］12［＃縦中横終わり］", "LAYOUT", "12"),
        ("［＃割り注］潮目［＃割り注終わり］", "WARICHU", "（潮目）"),
        ("渡［＃（ル）］［＃二］", "KANBUN", "渡ル二"),
        ("※［＃星、U+661F］", "GAIJI", "星"),
    ]:
        source = folder / "note.txt"
        data = ("札に" + raw + "。").encode()
        source.write_bytes(data)
        for fmt in ("markdown", "txt"):
            opts = [binary, "convert", source, "--from", "aozora", "--to", fmt, "--diagnostics-format", "json", "--force"]
            wanted = [("warning", "FL-W-OUTPUT-" + code, span_for(data, "12" if code == "LAYOUT" else raw))]
            out = folder / "note-output"
            run_cli([*opts, "-o", out], warnings=wanted)
            same(out.read_bytes().decode(), "札に" + rendered + "。\n", "readable fallback")
            run_cli([*opts, "--strict", "-o", protected], code=3, warnings=wanted)
            same(protected.read_bytes(), b"previous publication", "strict annotation protection")

    def rejects(source, fmt, *options):
        args = [binary, "convert", source, "--from", fmt, *options, "--to", "json", "--force", "-o", protected]
        p = subprocess.run(args, capture_output=True)
        same(p.returncode, 3, f"{source.name} input rejection: {p.stderr!r}")
        same(protected.read_bytes(), b"previous publication", "invalid input retained destination")

    for name, extra in [("outside.zip", "../unused.txt"), ("collision.zip", ZIP_ENTRY.upper())]:
        path = folder / name
        with ZipFile(path, "w") as z:
            z.writestr(ZIP_ENTRY, "# Main")
            z.writestr(extra, "unused")
        rejects(path, "zip", *ZIP_OPTIONS)
    corrupt = folder / "bad-checksum.cbz"
    data = bytearray((folder / "pages.cbz").read_bytes())
    signal = (ROOT / "testdata/m2" / IMAGES[0]).read_bytes()
    data[data.index(signal) + len(signal) - 1] ^= 1
    corrupt.write_bytes(data)
    rejects(corrupt, "cbz")
    for name, data, fmt in [
        ("unclosed.xhtml", b'<html xmlns="http://www.w3.org/1999/xhtml"><body><p>a</body></html>', "xhtml"),
        ("external.html", b'<p><img src="https://example.invalid/image.png" alt="test"></p>', "html"),
    ]:
        path = folder / name
        path.write_bytes(data)
        rejects(path, fmt)
    duplicate = folder / "duplicate.json"
    raw = (folder / "legacy.json").read_bytes()[:-1] + b', "schemaVersion": "0.3"}'
    duplicate.write_bytes(raw)
    key = '"schemaVersion"'
    opts = [binary, "convert", duplicate, "--from", "json", "--to", "html", "--force", "-o", protected,
            "--diagnostics-format", "json"]
    run_cli(opts, code=3, warnings=[("error", "invalid-ir-json", span_for(raw, key, raw.rindex(key.encode())))])
    same(protected.read_bytes(), b"previous publication", "transport error retained destination")
    remote = folder / "remote-image.md"
    raw = ("試験札。\n\n" + "![灯](https://example.invalid/image.png)").encode()
    remote.write_bytes(raw)
    opts = [binary, "convert", remote, "--from", "markdown", "--to", "html", "--force", "-o", protected,
            "--diagnostics-format", "json"]
    run_cli(opts, code=3, warnings=[("error", "markdown-unsafe-image", span_for(raw, "![灯](https://example.invalid/image.png)"))])
    same(protected.read_bytes(), b"previous publication", "remote image retained destination")
    for fmt, path, opts in [("cbz", folder / "pages.cbz", []), ("zip", folder / "harbor.zip", ZIP_OPTIONS)]:
        original = path.read_bytes()
        p = subprocess.run([binary, "convert", path, "--from", fmt, *opts, "--to", "json", "--force", "-o", path], capture_output=True)
        same(p.returncode, 1, "input overwrite rejected")
        same(path.read_bytes(), original, "archive input preserved")
    print("M3 annotation losses: five fixed original spans × two destinations, strict retained output; invalid inputs and archive overwrite protection passed", flush=True)


def compare(folder, binary, env, checker, accepted):
    baseline = folder / "m3"
    baseline.mkdir()
    data = subprocess.check_output(["git", "archive", M3_COMMIT], cwd=ROOT)
    subprocess.run(["tar", "-x", "-C", baseline], input=data, check=True)
    old = baseline / "fumiloom"
    subprocess.run(["go", "build", "-o", old, "./cmd/fumiloom"], cwd=baseline, env=env, check=True)
    source = folder / "common.txt"
    manuscript, expected = book("utf-8")
    source.write_bytes(manuscript)
    for label, exe in [("M3-common", old), ("M4-common", binary)]:
        args = [exe, "convert", source, "--from", "aozora", "--to", "epub", "--strict", "--diagnostics-format", "json"]
        out = folder / (label + ".epub")
        run_cli([*args, "-o", out])
        check_common(out, expected)
        epubcheck(out, checker, folder)
        accepted[label] = (args, hashlib.sha256(out.read_bytes()).digest())
        print(f"{label} source bytes={len(manuscript)} EPUB bytes={out.stat().st_size}", flush=True)
    benchmark(accepted, folder)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--artifacts", type=Path, help="keep books and reports in a new directory")
    parser.add_argument("--books-only", action="store_true", help="omit Unix timing and baseline build")
    args = parser.parse_args()
    jar = os.environ.get("EPUBCHECK_JAR")
    checker = ["java", "-jar", jar] if jar else ["epubcheck"]
    same(subprocess.check_output([*checker, "--version"], text=True).strip(), "EPUBCheck v5.3.0", "checker version")
    with tempfile.TemporaryDirectory() as temp:
        folder = Path(temp)
        if args.artifacts:
            folder = args.artifacts.resolve()
            folder.mkdir()
        binary = folder / ("fumiloom.exe" if os.name == "nt" else "fumiloom")
        env = {**os.environ, "GOWORK": "off", "GOTOOLCHAIN": "go1.26.11"}
        subprocess.run(["go", "build", "-o", binary, "./cmd/fumiloom"], cwd=ROOT, env=env, check=True)
        accepted = matrix(folder, binary, checker, prepare(folder))
        adverse(folder, binary)
        if not args.books_only:
            compare(folder, binary, env, checker, accepted)


if __name__ == "__main__":
    main()

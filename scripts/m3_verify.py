"""Verify the original M3 proofbook through the CLI, including six checked EPUBs."""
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
from m1_verify import ENCODINGS, ROOT, benchmark, book, run_cli, same
from m2_verify import ASSETS, MODE, asset_href, extent, image_id, local

M2_COMMIT = "2b350f18879d41e910d17e72a775838bf2963423"
FIXTURE = ROOT / "testdata/m3"
FORMATS = ("json", "html", "epub")
OPEN, CLOSE = "［＃縦中横］", "［＃縦中横終わり］"
BOLD, UNBOLD = "［＃太字］", "［＃太字終わり］"
WAR, BR, ENDWAR = "［＃割り注］", "［＃改行］", "［＃割り注終わり］"
STAR = "※［＃星、U+661F］"
RARE, MOUNTAIN = "※［＃試験字、U+20000］", "※［＃山の字、1-27-19］"
IVS, VOICED = "葛\U000e0100", "か\u3099"
MAP_IVS, MAP_VOICED = "※［＃葛の字］", "※［＃かの濁音］"
IMAGE_PATH = "assets/signal.png"
IMAGE = "※［＃刻印（assets/signal.png）入る］"
IMAGE_ROOT = ROOT / "testdata/m2"
HEAD, ENDHEAD = "［＃大見出し］", "［＃大見出し終わり］"


MAP_DIGEST = hashlib.sha256((FIXTURE / "gaiji.tsv").read_bytes()).hexdigest()


def manuscript(codec):
    lines = (FIXTURE / "book.txt").read_text(encoding="utf-8").splitlines()
    # The two legacy encodings cannot represent IVS or combining dakuten directly.
    if codec != "utf-8":
        lines = [line.replace(IVS, MAP_IVS).replace(VOICED, MAP_VOICED) for line in lines]
    header, rows = lines[:7], list(zip(
        ("heading", "bold-tcy", "ruby-tcy", "compound-ruby", "unicode", "warichu", "kanbun",
         "heading", "gaiji", "plain"), lines[7:]))
    same(len(lines[7:]), len(rows), "short book block count")
    rooms = (FIXTURE / "rooms.tsv").read_text(encoding="utf-8").splitlines()
    same(len(rooms), 10, "proofreading rooms")
    for chapter, room in enumerate(rooms, 3):
        name, scene = room.split("\t")
        rows.extend([("heading", f"{HEAD}第{chapter}章　{name}{ENDHEAD}"), ("plain", scene)])
        rows.append(("grapheme-ruby", "音札ｶﾞ《が》と｜木《き》｜札《ふだ》を読む。"))
        rows.append(("image", "印影は" + IMAGE + "。"))
        for proof in range(1, 25):
            rows.append(("plain", f"{name}の第{proof}刷。見本 <{chapter}-{proof}> & 控えを照合した。"))
            rows.append(rows[1 + (proof - 1) % 6])
    prefix = "\r\n".join(header) + "\r\n"
    data = bytearray(prefix.encode(codec))
    blocks = []
    for kind, line in rows:
        encoded = line.encode(codec)
        blocks.append((kind, line, extent(len(data), len(encoded))))
        data.extend(encoded + b"\r\n")
    return bytes(data), blocks


def expected_ir(kind, line, block_span, codec):
    def span(raw, start=0):
        index = line.index(raw, start)
        return extent(block_span["start"] + len(line[:index].encode(codec)), len(raw.encode(codec)))

    def node(kind, raw, text="", **fields):
        return dict(type=kind, text=text, span=span(raw), **fields)

    def text(raw, **fields):
        return node("text", raw, raw, **fields)

    def gaiji(raw, value):
        body = raw[len("※［＃"):-len("］")]
        desc, _, code = body.partition("、")
        if code.startswith("U+"):
            provenance = "Unicode notation"
        elif code:
            provenance = "JIS X 0213:2004 / Unicode SHIFTJIS.TXT v2.0"
        else:
            provenance = "峠の校字帳試験表 / 1 / MIT / sha256:" + MAP_DIGEST
        return node("gaiji", raw, gaiji=dict(raw=raw, status="resolved", description=desc,
                                            value=value, provenance=provenance, **({"code": code} if code else {})))

    if kind == "heading":
        return [text(line[len(HEAD):-len(ENDHEAD)])]
    if kind == "plain":
        return [text(line)]
    if kind.endswith("-tcy"):
        if kind == "bold-tcy":
            children = [text("1"), text("2", layout={"bold": True})]
            tail = "を開く。"
        else:
            children = [text("3"), node("ruby", "｜4《よん》", "4", reading="よん")]
            tail = "を閉じる。"
        markers = (OPEN, BOLD, UNBOLD, CLOSE) if kind == "bold-tcy" else (OPEN, CLOSE)
        raw = line[len("札"):-len(tail)]
        return [text("札"), node("group", raw, children=children, marks=[span(mark) for mark in markers],
                                 layout={"combine": True}), text(tail)]
    if kind == "compound-ruby":
        return [node("ruby", "｜峰" + STAR + "《みねぼし》", reading="みねぼし",
                     children=[text("峰"), gaiji(STAR, "星")], marks=[span(x) for x in ("｜", "《", "》")]),
                text("の版を照らす。")]
    if kind == "unicode":
        if codec == "utf-8":
            return [text(line)]
        tail = text("。")
        tail["span"] = span("。", line.index(MAP_VOICED))
        return [text("印は"), gaiji(MAP_IVS, IVS), text("。音は"), gaiji(MAP_VOICED, VOICED), tail]
    if kind == "warichu":
        return [text("札に"), node("warichu", WAR + "前" + BR + "後" + ENDWAR,
                                children=[text("前"), node("break", BR, "\n"), text("後")],
                                marks=[span(WAR), span(ENDWAR)]), text("と記す。")]
    if kind == "kanbun":
        okuri, two, one = "［＃（ル）］", "［＃二］", "［＃一］"
        return [text("夜"), node("kanbun", "渡" + okuri + two, "二", reading="ル", children=[text("渡")],
                               marks=[span(okuri), span(two)]),
                node("kanbun", "橋" + one, "一", children=[text("橋")], marks=[span(one)]), text("。")]
    if kind == "grapheme-ruby":
        return [text("音札"), node("ruby", "ｶﾞ《が》", "ｶﾞ", reading="が"), text("と"),
                node("ruby", "｜木《き》", "木", reading="き"), node("ruby", "｜札《ふだ》", "札", reading="ふだ"), text("を読む。")]
    if kind == "image":
        return [text("印影は"), node("gaiji", IMAGE, gaiji=dict(raw=IMAGE, status="image", description="刻印",
                                                         provenance="manuscript"), resourceId=image_id(IMAGE_PATH)), text("。")]
    if kind == "gaiji":
        return [text("標本は"), gaiji(RARE, "𠀀"), text("と"), gaiji(MOUNTAIN, "山"), text("。")]
    raise ValueError(kind)


def compare_nodes(actual, expected):
    same(len(actual), len(expected), "inline count")
    for a, e in zip(actual, expected):
        for key in ("type", "text", "reading", "span", "marks", "layout", "resourceId"):
            same(a.get(key), e.get(key), f"{key} at {e['span']}")
        if "gaiji" in e:
            for key, value in e["gaiji"].items():
                same(a["gaiji"].get(key), value, f"gaiji {key}")
        compare_nodes(a.get("children", []), e.get("children", []))


def check_ir(doc, rows, mode, codec):
    same((doc["schemaVersion"], doc["writingMode"]), ("0.4", mode), "IR version and direction")
    resource, = doc["resources"]
    same((resource["id"], resource["path"], resource["sha256"], resource["mediaType"]),
         (image_id(IMAGE_PATH), IMAGE_PATH, ASSETS[IMAGE_PATH][1], "image/png"), "gaiji image descriptor")
    same(len(doc["blocks"]), len(rows), "block count")
    for block, (kind, line, span) in zip(doc["blocks"], rows):
        same((block["type"], block.get("level"), block["span"]),
             ("heading" if kind == "heading" else "paragraph", 1 if kind == "heading" else None, span),
             f"block at {span}")
        compare_nodes(block["inlines"], expected_ir(kind, line, span, codec))


def check_body(body, rows, epub=False):
    same(len(body), len(rows), "rendered block count")
    for el, (kind, source, span) in zip(body, rows):
        same(local(el), "h1" if kind == "heading" else "p", f"block at {span}")
        shown = {"bold-tcy": "札12を開く。", "ruby-tcy": "札34よんを閉じる。",
                 "compound-ruby": "峰星みねぼしの版を照らす。", "unicode": "印は" + IVS + "。音は" + VOICED + "。",
                 "warichu": "札に前後と記す。", "kanbun": "夜渡ル二橋一。", "gaiji": "標本は𠀀と山。", "image": "印影は。", "grapheme-ruby": "音札ｶﾞがと木き札ふだを読む。"}
        expected = source[len(HEAD):-len(ENDHEAD)] if kind == "heading" else shown.get(kind, source)
        same("".join(el.itertext()), expected, f"rendered text at {span}")
        if kind.endswith("-tcy"):
            group, = el
            same(set(group.attrib["class"].split()), {"combine", "combine-group"}, "single TCY box")
            content, = group
            same((content.get("class"), content.text), ("combine-content", "1" if kind == "bold-tcy" else "3"), "TCY contents")
            child, = content
            if kind == "bold-tcy":
                same((local(child), child.get("class"), child.text), ("span", "bold", "2"), "second digit weight")
            else:
                same((local(child), child.text, child.findtext("{*}rt")), ("ruby", "4", "よん"), "TCY ruby")
        elif kind == "image":
            image, = el
            same((local(image), "gaiji-image" in image.get("class", "").split(), image.get("alt")), ("img", True, "刻印"), "image fallback")
            if epub:
                same(image.attrib["src"], asset_href(IMAGE_PATH), "gaiji EPUB resource")
            else:
                prefix, data = image.attrib["src"].split(",", 1)
                same((prefix, hashlib.sha256(base64.b64decode(data, validate=True)).hexdigest()),
                     ("data:image/png;base64", ASSETS[IMAGE_PATH][1]), "gaiji embedded image")
        elif kind == "grapheme-ruby":
            same([(local(ruby), ruby.text, ruby.findtext("{*}rt")) for ruby in el],
                 [("ruby", "ｶﾞ", "が"), ("ruby", "木", "き"), ("ruby", "札", "ふだ")], "intact grapheme and explicit per-character readings")
        elif kind == "compound-ruby":
            ruby, = el
            same((local(ruby), ruby.text, ruby.findtext("{*}rt")), ("ruby", "峰星", "みねぼし"), "group reading")
        elif kind == "warichu":
            note, = el
            br, = note
            same((note.get("class"), note.text, local(br), br.tail), ("warichu", "前", "br", "後"), "warichu split")
        elif kind == "kanbun":
            same([n.get("class") for n in el], ["kanbun", "kanbun"], "kanbun groups")
            same([[(c.get("class"), c.text) for c in n] for n in el],
                 [[("kanbun-base", "渡"), ("okurigana", "ル"), ("kaeriten", "二")],
                  [("kanbun-base", "橋"), ("kaeriten", "一")]], "base and marks")


def check_epub(out, rows, mode):
    with ZipFile(out) as archive:
        container = ET.fromstring(archive.read("META-INF/container.xml"))
        opf = container.find(".//{*}rootfile").attrib["full-path"]
        package = ET.fromstring(archive.read(opf))
        items = {e.attrib["id"]: e.attrib["href"] for e in package.findall("{*}manifest/{*}item")}
        same(hashlib.sha256(archive.read(posixpath.join(posixpath.dirname(opf), asset_href(IMAGE_PATH)))).hexdigest(),
             ASSETS[IMAGE_PATH][1], "gaiji packaged bytes")
        spine = package.find("{*}spine")
        same(spine.get("page-progression-direction"), "rtl" if mode == "vertical" else "ltr", "EPUB direction")
        starts = [i for i, (kind, _, _) in enumerate(rows) if kind == "heading"]
        same((len(spine), len(starts)), (12, 12), "chapter count")
        for item, start, end in zip(spine, starts, starts[1:] + [len(rows)]):
            chapter = ET.fromstring(archive.read(posixpath.join(posixpath.dirname(opf), items[item.attrib["idref"]])))
            same(chapter.get("class"), MODE[mode], "EPUB writing mode")
            check_body(chapter.find("{*}body"), rows[start:end], epub=True)


def verify(folder, binary, checker):
    for codec in ENCODINGS:
        source = folder / f"{codec}.txt"
        data, rows = manuscript(codec)
        source.write_bytes(data)
        for mode in MODE:
            opts = [source, "--from", "aozora", "--encoding", codec, "--writing-mode", mode, "--gaiji-map",
                    FIXTURE / "gaiji.tsv", "--resource-root", IMAGE_ROOT, "--diagnostics-format", "json", "--strict"]
            run_cli([binary, "validate", *opts])
            doc = json.loads(run_cli([binary, "inspect", *opts]))
            check_ir(doc, rows, mode, codec)
            for fmt in FORMATS:
                args = [binary, "convert", *opts, "--to", fmt, "-o"]
                out = folder / f"{codec}-{mode}.{fmt}"
                repeat = folder / ("repeat-" + out.name)
                run_cli([*args, out])
                run_cli([*args, repeat])
                same(out.read_bytes() == repeat.read_bytes(), True, f"repeat bytes for {out.name}")
                if fmt == "json":
                    same(json.loads(out.read_bytes()), doc, "inspect and convert JSON")
                elif fmt == "html":
                    root = ET.fromstring(out.read_bytes())
                    same(root.get("class"), MODE[mode], "HTML writing mode")
                    check_body(root.find("{*}body/{*}main"), rows)
                else:
                    check_epub(out, rows, mode)
                    report = folder / f"{codec}-{mode}-epubcheck.json"
                    subprocess.run([*checker, "--failonwarnings", "--json", report, out], check=True)
                    same(json.loads(report.read_bytes())["messages"], [], "EPUBCheck messages")
            print(f"{codec} {mode}: {len(data)} bytes, {len(rows)} positioned blocks, "
                  "12 chapters, 3 strict outputs and byte repeats, EPUBCheck messages=0", flush=True)


def adverse(folder, binary):
    source, out = folder / "bad.txt", folder / "protected"
    out.write_bytes(b"original")
    for codec in ENCODINGS:
        cases = [("※［＃未詳］", "gaiji-unresolved"), ("※［＃候補、U+2603、U+2744］", "gaiji-ambiguous"),
                 ("※［＃禁止、U+D800］", "gaiji-invalid"), ("［＃二］", "invalid-publishing-annotation"),
                 ("※［＃未登録字］", "ivs-unregistered"), ("※［＃孤立印］", "ivs-misplaced")]
        if codec == "utf-8":
            cases.extend([("葛\U000e01ef", "ivs-unregistered"), ("\U000e0100", "ivs-misplaced")])
        for raw, code in cases:
            prefix = "試験札。\r\n・"
            source.write_bytes((prefix + raw + "。\r\n").encode(codec))
            span = extent(len(prefix.encode(codec)), len(raw.encode(codec)))
            warn = [("warning", code, span)]
            opts = [source, "--from", "aozora", "--encoding", codec, "--gaiji-map", FIXTURE / "gaiji.tsv", "--diagnostics-format", "json"]
            doc = json.loads(run_cli([binary, "inspect", *opts], warnings=warn))
            def preserved(n):
                return n["gaiji"]["raw"] if "gaiji" in n else n["text"]
            same("".join(preserved(n) for n in doc["blocks"][-1]["inlines"]), "・" + raw + "。", "lenient text")
            for fmt in FORMATS:
                run_cli([binary, "convert", *opts, "--strict", "--force", "--to", fmt, "-o", out], code=3, warnings=warn)
                same(out.read_bytes(), b"original", "strict destination protection")
        # A forward reference must never select only the trailing scalar of a grapheme.
        prefix = "字札ｶﾞ"
        note = "［＃「ﾞ」は太字］"
        source.write_bytes((prefix + note).encode(codec))
        warn = [("warning", "invalid-publishing-annotation", extent(len(prefix.encode(codec)), len(note.encode(codec))))]
        run_cli([binary, "convert", *opts, "--strict", "--force", "--to", "json", "-o", out], code=3, warnings=warn)
        same(out.read_bytes(), b"original", "split grapheme protection")
        raw = WAR + "細書き" + ENDWAR
        source.write_bytes((prefix + raw).encode(codec))
        warn = [("warning", "FL-W-OUTPUT-WARICHU", extent(len(prefix.encode(codec)), len(raw.encode(codec))))]
        for fmt in ("html", "epub"):
            run_cli([binary, "convert", *opts, "--strict", "--force", "--to", fmt, "-o", out], code=3, warnings=warn)
            same(out.read_bytes(), b"original", "automatic warichu output protection")
        print(f"{codec}: {len(cases)} adverse manuscripts with positioned diagnostics and strict protection", flush=True)


def comparison(folder, binary, env):
    baseline = folder / "baseline"
    baseline.mkdir()
    archive = subprocess.check_output(["git", "archive", M2_COMMIT], cwd=ROOT)
    subprocess.run(["tar", "-x", "-C", baseline], input=archive, check=True)
    old = baseline / "fumiloom"
    subprocess.run(["go", "build", "-o", old, "./cmd/fumiloom"], cwd=baseline, env=env, check=True)
    source = folder / "common.txt"
    source.write_bytes(book("utf-8")[0])
    accepted = {}
    for label, exe, path, extra in [
        ("M2-common", old, source, []), ("M3-common", binary, source, []),
        ("M3-annotated", binary, folder / "utf-8.txt", ["--gaiji-map", FIXTURE / "gaiji.tsv", "--resource-root", IMAGE_ROOT])
    ]:
        args = [exe, "convert", path, "--from", "aozora", "--writing-mode", "vertical", "--to", "epub",
                "--strict", "--diagnostics-format", "json", *extra]
        out = folder / (label + ".epub")
        run_cli([*args, "-o", out])
        accepted[label] = (args, hashlib.sha256(out.read_bytes()).digest())
        if extra:
            same(out.read_bytes(), (folder / "utf-8-vertical.epub").read_bytes(), "timed fixture matches checked EPUB")
        print(f"{label} source bytes={path.stat().st_size} map bytes={(FIXTURE / 'gaiji.tsv').stat().st_size if extra else 0} "
              f"image bytes={(IMAGE_ROOT / IMAGE_PATH).stat().st_size if extra else 0} EPUB bytes={out.stat().st_size}", flush=True)
    benchmark(accepted, folder)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--artifacts", type=Path, help="keep books and reports in a new directory")
    parser.add_argument("--books-only", action="store_true", help="run the entire book and adverse matrix without Unix timing")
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
        verify(folder, binary, checker)
        adverse(folder, binary)
        if not args.books_only:
            comparison(folder, binary, env)


if __name__ == "__main__":
    main()

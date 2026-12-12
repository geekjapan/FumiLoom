"""Check web novel annotations and EPUB covers through the FumiLoom CLI."""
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
from m1_verify import ROOT, run_cli, same
from m4_verify import epubcheck, span_for

FIXTURE = ROOT / "testdata/web-novel"
ASSETS = ROOT / "testdata/m2"
OPTIONS = ["--from", "aozora", "--web-novel", "--diagnostics-format", "json"]


def check_body(blocks, nav, chapter=""):
    same([b.tag.split("}")[-1] for b in blocks],
         ["figure", "hr", "div", "p", "h1", "h2", "p", "figure", "p", "p"], "reading order")
    same([b.get("class") for b in blocks],
         ["cover", None, "break-page", "running-head", None, None, "preface", None, None, "afterword"],
         "block roles")
    same(["".join(b.itertext()) for b in blocks if b.text or b.find("{*}ruby") is not None],
         ["波の地図", "第一章", "第一話", "朝の記録です。", "岬みさきに虹が出た。", "次は夜の記録です。"], "text order")
    same(blocks[8].findtext("{*}ruby/{*}rt"), "みさき", "ruby")
    same("text-align:center" in blocks[3].attrib["style"], True, "running head alignment")
    chapter_item = nav.findall("{*}ol/{*}li")[1]
    links = [chapter_item.find("{*}a"), chapter_item.find("{*}ol/{*}li/{*}a")]
    for heading, link in zip(blocks[4:6], links):
        same("margin-inline-start:3em" in heading.attrib["style"], True, "heading indent")
        same((link.text, link.get("href")), (heading.text, chapter + "#" + heading.attrib["id"]), "TOC link")


def check_epub(path, cover):
    with ZipFile(path) as z:
        opf = ET.fromstring(z.read("META-INF/container.xml")).find(".//{*}rootfile").attrib["full-path"]
        pkg = ET.fromstring(z.read(opf))
        items = pkg.findall("{*}manifest/{*}item")
        covers = [i.attrib["href"] for i in items if "cover-image" in i.get("properties", "").split()]
        same(len(covers), int(cover), "cover declarations")
        if not cover:
            return

        def read(href):
            return z.read(posixpath.join(posixpath.dirname(opf), href))

        images = [i.attrib["href"] for i in items if i.attrib["media-type"].startswith("image/")]
        same(len(images), 2, "packaged images")
        same(read(covers[0]) == (ASSETS / "assets/signal.png").read_bytes(), True, "cover bytes")
        refs = {i.attrib["id"]: i.attrib["href"] for i in items}
        front, chapter = [refs[r.attrib["idref"]] for r in pkg.find("{*}spine")]
        blocks = [b for href in (front, chapter) for b in ET.fromstring(read(href)).find("{*}body")]
        nav, = [i.attrib["href"] for i in items if i.get("properties") == "nav"]
        check_body(blocks, ET.fromstring(read(nav)).find(".//{*}nav"), chapter)
        same(blocks[0].find("{*}img").get("src"), covers[0], "cover reference")
        same(sorted(i.attrib["src"] for b in blocks for i in b.findall(".//{*}img")),
             sorted(images), "one reference per image")


def verify(folder, binary):
    source = FIXTURE / "novel.txt"
    data = source.read_bytes()
    args = [source, *OPTIONS, "--resource-root", ASSETS, "--writing-mode", "vertical", "--title", "波の地図"]
    run_cli([binary, "validate", *args, "--strict"])
    saved = folder / "book.json"
    saved.write_bytes(run_cli([binary, "inspect", *args]))
    ir = json.loads(saved.read_bytes())
    same(ir["schemaVersion"], "0.5", "IR version")
    blocks = ir["blocks"]
    same([b.get("role", b["type"]) for b in blocks],
         ["cover", "rule", "boundary", "running-head", "heading", "heading", "preface", "image",
          "paragraph", "afterword"], "IR structure")
    same(blocks[2]["breakKind"], "page", "page break")
    same(blocks[3]["layout"]["align"], "center", "alignment")
    same(blocks[8]["span"], span_for(data, "｜岬《みさき》に虹が出た。"), "body before afterword")
    centered = {"start": data.index("［＃ページの左右中央］".encode()),
                "end": span_for(data, "［＃ここで柱終わり］")["end"]}
    same(blocks[3]["span"], centered, "centered running head")
    warnings = [("warning", "FL-W-OUTPUT-PAGE-CENTER", centered),
                ("warning", "FL-W-OUTPUT-RUNNING-HEAD", centered)]
    strict = folder / "strict.epub"
    run_cli([binary, "convert", *args, "--strict", "--to", "epub", "-o", strict], 3, warnings)
    same(strict.exists(), False, "strict output with layout loss")
    html, epub, replay = [folder / name for name in ("book.html", "book.epub", "replay.epub")]
    for out in (html, epub):
        run_cli([binary, "convert", *args, "--to", out.suffix[1:], "-o", out], warnings=warnings)
    root = ET.parse(html).find("{*}body")
    check_body(root.find("{*}main"), root.find("{*}nav"))
    check_epub(epub, True)
    run_cli([binary, "convert", saved, "--from", "json", "--resource-root", ASSETS,
             "--diagnostics-format", "json", "--to", "epub", "-o", replay], warnings=warnings)
    same(replay.read_bytes() == epub.read_bytes(), True, "EPUB from saved IR")
    archive = folder / "book.zip"
    with ZipFile(archive, "w") as z:
        z.write(source, "book.txt")
        for image in ("assets/signal.png", "assets/roof.jpg"):
            z.write(ASSETS / image, image)
    zipped = folder / "book-from-zip.epub"
    run_cli([binary, "convert", archive, "--from", "zip", "--entry", "book.txt", "--entry-format", "aozora",
             "--encoding", "utf-8", "--web-novel", "--title", "波の地図", "--writing-mode", "vertical",
             "--to", "epub", "-o", zipped, "--diagnostics-format", "json"], warnings=warnings)
    same(zipped.read_bytes() == epub.read_bytes(), True, "EPUB from ZIP")
    jar = os.environ.get("EPUBCHECK_JAR")
    epubcheck(epub, ["java", "-jar", jar] if jar else ["epubcheck"], folder)

    plain = folder / "plain.txt"
    for mode, alt in [([], "表紙"), (["--web-novel"], "挿絵")]:
        plain.write_text(f"［＃{alt}（assets/signal.png）入る］\n", encoding="utf-8")
        out = folder / f"{alt}.epub"
        run_cli([binary, "convert", plain, "--from", "aozora", *mode, "--resource-root", ASSETS,
                 "--strict", "--to", "epub", "-o", out])
        check_epub(out, False)


def adverse(folder, binary):
    broken = FIXTURE / "broken.txt"
    markers = ["［＃雨音］", "［＃ここから後書き］", "［＃ここで前書き終わり］"]
    warnings = [("warning", "unknown-annotation", span_for(broken.read_bytes(), m)) for m in markers]
    ir = json.loads(run_cli([binary, "inspect", broken, *OPTIONS], warnings=warnings))
    same([i["text"] for b in ir["blocks"] for i in b["inlines"] if i["type"] == "unknown"],
         markers, "retained annotations")
    recovered = folder / "recovered.html"
    run_cli([binary, "convert", broken, *OPTIONS, "--to", "html", "-o", recovered], warnings=warnings)
    body = ET.parse(recovered).find("{*}body/{*}main")
    same(["".join(p.itertext()) for p in body], broken.read_text(encoding="utf-8").splitlines(), "visible source")
    rejected = folder / "rejected.epub"
    run_cli([binary, "convert", broken, *OPTIONS, "--strict", "--to", "epub", "-o", rejected], 3, warnings)
    same(rejected.exists(), False, "strict output")
    with (folder / "large.png").open("wb") as stream:
        stream.truncate((8 << 20) + 1)
    for name, code in [("bad.gif", "resource-content"), ("large.png", "resource-limit"),
                       ("../outside.png", "invalid-resource-path")]:
        marker = f"［＃表紙（{name}）入る］"
        source = folder / "invalid.txt"
        source.write_bytes(f"序文\n{marker}\n".encode())
        run_cli([binary, "convert", source, *OPTIONS, "--resource-root", folder, "--to", "epub", "-o", rejected],
                3, [("error", code, span_for(source.read_bytes(), marker))])
        same(rejected.exists(), False, "invalid cover output")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        cli = work / "fumiloom"
        subprocess.run(["go", "build", "-o", cli, "./cmd/fumiloom"], cwd=ROOT, check=True)
        verify(work, cli)
        adverse(work, cli)
        print("Web novel IR, HTML, EPUB, saved IR replay, cover selection and failures passed.")

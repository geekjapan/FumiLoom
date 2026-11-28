"""Fetch pinned official books explicitly, or audit a local cache without network."""
import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET
import zipfile

ROOT = Path(__file__).resolve().parents[1]
MANIFEST = ROOT / "docs/verification/m5-corpus-manifest.json"
XML = "{http://www.w3.org/1999/xhtml}"
CODEC_DIFF = str.maketrans({"＼": "\\", "\\": "¥", "~": "‾"})


def require(ok, message):
    if not ok:
        raise ValueError(message)


MAX_ARCHIVE = 8 * 1024 * 1024


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise urllib.error.HTTPError(req.full_url, code, "corpus redirects disabled", headers, fp)


def bounded_read(stream):
    data = stream.read(MAX_ARCHIVE + 1)
    require(len(data) <= MAX_ARCHIVE, "archive exceeds size limit")
    return data


def manuscript(work, cache, fetch):
    require(work["work_rights"] == "なし" and all(p["rights"] == "なし" for p in work["contributors"]),
            "unknown rights")
    require(work["encoding"] == "ShiftJIS" and work["input_by"] and work["proof_by"], "unknown source profile")
    path = cache / f'{work["id"]}.zip'
    if not path.exists() and fetch:
        require(re.fullmatch(r"https://www\.aozora\.gr\.jp/cards/[0-9]+/files/[A-Za-z0-9_.-]+\.zip",
                             work["source"]), "unapproved origin")
        with urllib.request.build_opener(NoRedirect).open(work["source"], timeout=30) as response:
            require(response.url == work["source"], "redirected corpus URL")
            data = bounded_read(response)
        require(hashlib.sha256(data).hexdigest() == work["zip_sha256"], "archive changed")
        with path.open("xb") as out:
            out.write(data)
    with path.open("rb") as stream:
        data = bounded_read(stream)
    require(hashlib.sha256(data).hexdigest() == work["zip_sha256"], "archive digest")
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        require(archive.namelist() == [work["entry"]], "non-manuscript material")
        require(archive.getinfo(work["entry"]).file_size == work["bytes"] <= 8 * 1024 * 1024, "size")
        raw = archive.read(work["entry"])
    require(hashlib.sha256(raw).hexdigest() == work["text_sha256"], "manuscript digest")
    return raw


def decode(raw):
    return raw.decode("shift_jis").translate(CODEC_DIFF)


def audit_ir(raw, doc, work, diagnostics):
    warning_spans = {(d["span"]["start"], d["span"]["end"]) for d in diagnostics
                     if d["severity"] == "warning" and "span" in d}
    counts = Counter()
    readings = set()
    intervals = []

    def visit(node):
        kind = node["type"]
        counts[kind] += 1
        span = node["span"]
        a, b = span["start"], span["end"]
        require(0 <= a <= b <= len(raw), "source range")
        source = decode(raw[a:b])
        if kind == "unknown" or (kind == "gaiji" and node["gaiji"]["status"] in {"invalid", "unresolved", "ambiguous"}):
            require((a, b) in warning_spans, f"missing warning for preserved node at {a}")
        if kind in {"text", "unknown"}:
            require(source == node["text"], f"source text mismatch at {a}")
        elif kind == "gaiji":
            require(source == node["gaiji"]["raw"], f"gaiji original mismatch at {a}")
        elif kind == "ruby" and node.get("text"):
            expected = node["text"] + "《" + node["reading"] + "》"
            require(source in (expected, "｜" + expected), f"ruby original mismatch at {a}")
            readings.add((node["text"], node["reading"]))
        for child in node.get("children", []):
            visit(child)

    headings = []
    for block in doc["blocks"]:
        inlines = block["inlines"]
        if block["type"] == "heading":
            headings.append((block["level"], "".join(n.get("text", "") for n in inlines)))
        for n in inlines:
            intervals.append((n["span"]["start"], n["span"]["end"]))
            visit(n)
    end = 0
    for a, b in sorted(intervals) + [(len(raw), len(raw))]:
        if a > end:
            gap = re.sub(r"［＃[^］\r\n]*］", "", decode(raw[end:a]))
            require(not gap.strip(), f"unaccounted manuscript text at {end}")
        end = max(end, b)
    # Independently counted in the official text, before conversion.
    expectations = {
        92: (["一", "二", "三"], ("御釈迦様", "おしゃかさま")),
        179: (re.findall("［＃「([^」]+)」は中見出し］", decode(raw)), ("検非違使", "けびいし")),
        472: (["一、五月", "二、十二月"], ("黄金", "きん")),
    }
    if work["id"] in expectations:
        titles, ruby = expectations[work["id"]]
        require(headings == [(2, t) for t in titles] and ruby in readings, "independent headings/ruby")
    if work["id"] == 51731:
        require(counts["warichu"] == decode(raw).count("［＃割り注］"), "warichu count")
    if work["id"] == 1452:
        require(counts["kanbun"] > 0, "kanbun structure")
    return counts


def publication_text(node):
    children = "".join(publication_text(child) for child in node.get("children", []))
    if node["type"] == "break":
        return "\n"
    if node["type"] == "gaiji":
        gaiji = node["gaiji"]
        return gaiji["value"] if gaiji["status"] == "resolved" else gaiji["raw"]
    if node["type"] == "kanbun":
        return children + node.get("reading", "") + node.get("text", "")
    return node.get("text", "") + children + node.get("reading", "")


def shape(root):
    # itertext() otherwise omits the line break in a multiline heading.
    for br in root.iter(XML + "br"):
        br.text = "\n"
    return [(el.tag, "".join(el.itertext())) for el in root.iter()
            if el.tag in {XML + tag for tag in ("p", "h1", "h2", "h3", "ruby", "rt")}]


def annotation_family(text):
    for token in ("割り注", "小書き", "字下げ", "字上げ", "地付き", "返り点", "傍点", "見出し",
                  "傍線", "ルビ", "割注", "改ページ", "改丁", "縦中横", "改行", "罫囲み"):
        if token in text:
            return token
    if text == "［＃］":
        return "記号凡例"
    return "その他"


def audit(work, raw, binary, checker, folder):
    book = folder / str(work["id"])
    book.mkdir()
    source = book / "book.txt"
    source.write_bytes(raw)
    args = [binary, "convert", source, "--from", "aozora", "--encoding", "shift_jis",
            "--title", work["title"], "--diagnostics-format", "json"]
    for person in work["contributors"]:
        if person["role"] == "著者":
            args.extend(["--author", person["name"]])
    result = {"id": work["id"], "title": work["title"], "encoding": "shift_jis", "formats": {}}
    for fmt in ("json", "html", "epub"):
        out = book / ("book." + fmt)
        process = subprocess.run([*args, "--to", fmt, "-o", out], capture_output=True, timeout=60)
        ds = [json.loads(line) for line in process.stderr.splitlines()]
        status = "rejected" if process.returncode else "warnings" if ds else "clean"
        result["formats"][fmt] = {"status": status, "codes": dict(sorted(Counter(d["code"] for d in ds).items()))}
        require(not process.returncode, f'{work["id"]} unexpected rejection ({result["formats"][fmt]})')
        if fmt == "json":
            doc = json.loads(out.read_bytes())
            require(doc["metadata"]["title"] == work["title"], "bibliography")
            result["inlines"] = dict(sorted(audit_ir(raw, doc, work, ds).items()))
            families = Counter()
            for d in ds:
                if d["code"] == "unknown-annotation":
                    span = d["span"]
                    families[annotation_family(decode(raw[span["start"]:span["end"]]))] += 1
            result["unknown_annotations"] = dict(sorted(families.items()))
        elif fmt == "html":
            main = ET.fromstring(out.read_bytes()).find(".//" + XML + "main")
            require(main is not None, "missing HTML main")
            html_body = shape(main)
            expected = [(XML + ("p" if b["type"] == "paragraph" else f"h{b['level']}"),
                         "".join(publication_text(n) for n in b["inlines"]))
                        for b in doc["blocks"] if b["type"] in ("heading", "paragraph")]
            actual = [block for block in html_body if block[0] not in (XML + "ruby", XML + "rt")]
            require(actual == expected, f'{work["id"]} IR and HTML block text, readings and notes')
        else:
            with zipfile.ZipFile(out) as archive:
                pkg = ET.fromstring(archive.read("EPUB/book.opf"))
                manifest = {e.get("id"): e.get("href") for e in pkg.findall("{*}manifest/{*}item")}
                epub_body = []
                for ref in pkg.findall("{*}spine/{*}itemref"):
                    chapter = ET.fromstring(archive.read("EPUB/" + manifest[ref.get("idref")]))
                    epub_body.extend(shape(chapter.find(XML + "body")))
                require(epub_body == html_body, "ordered EPUB/HTML paragraphs, headings and ruby")
            report = book / "epubcheck.json"
            subprocess.run([*checker, "--failonwarnings", "--json", report, out],
                           check=True, capture_output=True, timeout=180)
            require(json.loads(report.read_bytes())["messages"] == [], "EPUBCheck messages")
            result["epubcheck_messages"] = 0
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["fetch", "verify"])
    parser.add_argument("--cache", type=Path, required=True)
    parser.add_argument("--report", type=Path)
    parser.add_argument("--workers", type=int, choices=range(1, 5), default=2)
    args = parser.parse_args()
    works = json.loads(MANIFEST.read_text())["works"]
    require(not args.cache.resolve().is_relative_to(ROOT), "store corpus outside the repository")
    if args.action == "fetch":
        args.cache.mkdir(parents=True, exist_ok=True)
        for work in works:
            manuscript(work, args.cache, True)
        print(f"{len(works)} pinned text-only archives verified")
        return
    require(args.report is not None, "verify requires --report")
    checker = (["java", "-jar", os.environ["EPUBCHECK_JAR"]] if os.getenv("EPUBCHECK_JAR") else ["epubcheck"])
    require(subprocess.check_output([*checker, "--version"], text=True).strip() == "EPUBCheck v5.3.0",
            "EPUBCheck version")
    with tempfile.TemporaryDirectory() as temp:
        folder = Path(temp)
        binary = folder / ("fumiloom.exe" if os.name == "nt" else "fumiloom")
        subprocess.run(["go", "build", "-o", binary, "./cmd/fumiloom"], cwd=ROOT, check=True,
                       env={**os.environ, "GOWORK": "off", "GOTOOLCHAIN": "go1.26.11"})
        def convert(work):
            return audit(work, manuscript(work, args.cache, False), binary, checker, folder)
        with ThreadPoolExecutor(args.workers) as pool:
            results = list(pool.map(convert, works))
    args.report.write_text(json.dumps(results, ensure_ascii=False, indent=2) + "\n")
    print(f"{len(results)} manuscripts, {len(results) * 3} conversions, EPUBCheck=0 for all")


if __name__ == "__main__":
    main()

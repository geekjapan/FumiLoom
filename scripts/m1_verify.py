"""Exercise the M1 CLI with an original small book on macOS or Linux."""
import hashlib
import json
import os
import platform
import posixpath
import statistics
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET
from pathlib import Path
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
ENCODINGS = ("utf-8", "shift_jis", "cp932")
META = {"title": "潮待ちの手帳 <巡回> & 観測", "authors": ["港 一葉", "汀 二郎"],
        "language": "ja", "identifier": "urn:fumiloom:m1:tide-notes",
        "modified": "2024-03-01T12:34:56Z"}


def same(actual, expected, label):
    if actual != expected:
        raise ValueError(f"{label}: got {str(actual)[:300]}, expected {str(expected)[:300]}")


def book(codec):
    """Build source bytes from authored pieces, recording their byte extents as we append."""
    data = bytearray()
    blocks = []
    endings = "\r\n"
    def put(raw):
        start = len(data)
        data.extend(raw.encode(codec))
        return {"start": start, "end": len(data)}

    put("#!fumiloom\r\n")
    for key, value in META.items():
        for field in (value if key == "authors" else [value]):
            put(f"{'author' if key == 'authors' else key}: {field}\r\n")
    put("#!end\r\n")

    def block(parts, level=0, multiline=False):
        start = len(data)
        size = {1: "大", 2: "中", 3: "小"}.get(level)
        if size:
            put(f"［＃ここから{size}見出し］{endings}" if multiline else f"［＃{size}見出し］")
        nodes = []
        for part in parts:
            if isinstance(part, tuple):
                raw, base, reading = part
                node = {"type": "ruby", "text": base, "reading": reading, "span": put(raw)}
            elif part == endings:
                node = {"type": "break", "text": "\n", "span": put(part)}
            else:
                node = {"type": "text", "text": part, "span": put(part)}
            nodes.append(node)
        if size:
            put(f"{endings}［＃ここで{size}見出し終わり］" if multiline else f"［＃{size}見出し終わり］")
        item = {"type": "heading" if size else "paragraph", "inlines": nodes,
                "span": {"start": start, "end": len(data)}}
        if size:
            item["level"] = level
        blocks.append(item)
        put(endings)

    chapters = (ROOT / "testdata/m1/chapters.tsv").read_text(encoding="utf-8").splitlines()
    for chapter, line in enumerate(chapters, 1):
        place, story = line.split("\t")
        block([f"第{chapter}章　{place}"], 1)
        block([story])
        block(["巡回記録", endings, place], 2, multiline=True)
        for watch in range(1, 33):
            if watch in (1, 17):
                block([f"巡回 {watch} 回目から"], 3)
            block([f"{place}、観測 {watch:02d}。", ("｜目盛《めもり》", "目盛", "めもり"),
                   "を読み、", ("水位《すいい》", "水位", "すいい"), "を帳面に写した。"])
            block([f"記録札 <{chapter}-{watch}> & 控えを照合。{story}"])
    return bytes(data), blocks


def check_markup(raw, expected, chapter=False):
    root = ET.fromstring(raw)
    same(root.get("lang"), META["language"], "HTML language")
    if not chapter:
        same(root.findtext("{*}head/{*}title"), META["title"], "HTML title")
        meta = root.findall("{*}head/{*}meta")
        for name, values in [("author", META["authors"]), ("dcterms.identifier", [META["identifier"]]),
                             ("dcterms.modified", [META["modified"]])]:
            same([m.get("content") for m in meta if m.get("name") == name], values, name)
    body = root.find("{*}body")
    if not chapter:
        nav, body = body
        same((nav.tag.split("}")[-1], body.tag.split("}")[-1]), ("nav", "main"), "HTML structure")
    same((body.text or "").strip(), "", "text before blocks")
    same(len(body), len(expected), "body block count")
    for el, block in zip(body, expected):
        tag = "h" + str(block["level"]) if "level" in block else "p"
        same(el.tag.split("}")[-1], tag, "block tag")
        same((el.tail or "").strip(), "", "text outside block")
        content = [el.text] if el.text else []
        for node in el:
            if node.tag.split("}")[-1] == "br":
                same((len(node), node.text), (0, None), "break")
                content.append("\n")
            else:
                same(node.tag.split("}")[-1], "ruby", "inline tag")
                rt, = node
                same((rt.tag.split("}")[-1], len(rt), rt.tail), ("rt", 0, None), "reading tag")
                content.append((node.text, rt.text))
            if node.tail:
                content.append(node.tail)
        wanted = [(n["text"], n["reading"]) if n["type"] == "ruby" else n["text"]
                  for n in block["inlines"]]
        same(content, wanted, f"{tag} at byte {block['span']['start']}")


def check_epub(file, expected):
    with ZipFile(file) as archive:
        container = ET.fromstring(archive.read("META-INF/container.xml"))
        opf = container.find(".//{*}rootfile").attrib["full-path"]
        pkg = ET.fromstring(archive.read(opf))
        md = pkg.find("{*}metadata")
        dc = "{http://purl.org/dc/elements/1.1/}"
        for field, tag in [("title", "title"), ("language", "language"), ("authors", "creator")]:
            same([v.text for v in md.findall(dc + tag)],
                 META[field] if field == "authors" else [META[field]], "OPF " + tag)
        ident = pkg.attrib["unique-identifier"]
        same(md.findtext(dc + f"identifier[@id='{ident}']"), META["identifier"], "OPF id")
        same(md.findtext("{*}meta[@property='dcterms:modified']"), META["modified"], "OPF modified")
        items = {e.attrib["id"]: e.attrib["href"] for e in pkg.findall("{*}manifest/{*}item")}
        chapters = pkg.findall("{*}spine/{*}itemref")
        starts = [i for i, block in enumerate(expected) if block.get("level") == 1]
        same(len(chapters), len(starts), "spine chapter count")
        for chapter, start, end in zip(chapters, starts, starts[1:] + [len(expected)]):
            body = posixpath.join(posixpath.dirname(opf), items[chapter.attrib["idref"]])
            check_markup(archive.read(body), expected[start:end], chapter=True)


def run_cli(args, code=0, warnings=()):
    result = subprocess.run(args, capture_output=True)
    if result.returncode != code:
        raise ValueError(f"{args}: exit {result.returncode}, stderr {result.stderr!r}")
    diagnostics = [json.loads(line) for line in result.stderr.splitlines()]
    same([(d["severity"], d["code"], d.get("span")) for d in diagnostics], list(warnings), "diagnostics")
    return result.stdout


def verify(folder, binary, checker):
    accepted = {}
    for encoding in ENCODINGS:
        source = folder / f"{encoding}.txt"
        data, blocks = book(encoding)
        source.write_bytes(data)
        options = [source, "--from", "aozora", "--encoding", encoding, "--diagnostics-format", "json"]
        run_cli([binary, "validate", *options, "--strict"])
        inspected = json.loads(run_cli([binary, "inspect", *options, "--strict"]))
        same(inspected["schemaVersion"], "0.3", "IR version")
        same(inspected["metadata"], META, "IR metadata")
        same(len(inspected["blocks"]), len(blocks), "IR block count")
        for actual, expected in zip(inspected["blocks"], blocks):
            same(actual, expected, f"IR at {expected['span']}")
        for fmt in ("json", "html", "epub"):
            out = folder / f"{encoding}.{fmt}"
            args = [binary, "convert", *options, "--to", fmt, "--strict"]
            run_cli([*args, "-o", out])
            repeat = folder / f"{encoding}-repeat.{fmt}"
            run_cli([*args, "-o", repeat])
            same(out.read_bytes() == repeat.read_bytes(), True, f"{fmt} byte repeat")
            if fmt == "json":
                same(json.loads(out.read_bytes()), inspected, "convert/inspect")
            elif fmt == "html":
                check_markup(out.read_bytes(), blocks)
            else:
                check_epub(out, blocks)
                report = folder / f"{encoding}-epubcheck.json"
                subprocess.run([*checker, "--failonwarnings", "--json", report, out], check=True)
                same(json.loads(report.read_bytes())["messages"], [], "EPUBCheck messages")
                accepted[encoding] = (args, hashlib.sha256(out.read_bytes()).digest())
        print(f"{encoding}: {len(data)} bytes, {len(blocks)} blocks, "
              "all IR spans, strict validate/inspect, JSON/HTML/EPUB semantics and byte repeats passed", flush=True)

        raw = "［＃潮の印］"
        prefix = "朝の岸。"
        bad = folder / f"{encoding}-warning.txt"
        bad.write_bytes((prefix + raw + "\r\n").encode(encoding))
        span = {"start": len(prefix.encode(encoding)), "end": len((prefix + raw).encode(encoding))}
        diagnostic = [("warning", "unknown-annotation", span)]
        common = [bad, *options[1:]]
        recovered = json.loads(run_cli([binary, "inspect", *common], warnings=diagnostic))
        same(recovered["blocks"][0]["inlines"][-1], {"type": "unknown", "text": raw, "span": span},
             "recoverable annotation")
        sentinel = folder / "existing"
        sentinel.write_bytes(b"keep")
        for fmt in ("json", "html", "epub"):
            run_cli([binary, "convert", *common, "--strict", "--to", fmt, "-o", sentinel, "--force"],
                    code=3, warnings=diagnostic)
            same(sentinel.read_bytes(), b"keep", "strict preservation")
        invalid = folder / f"{encoding}-invalid.txt"
        prefix_bytes = (prefix + "\r\n").encode(encoding)
        invalid.write_bytes(prefix_bytes + b"\x82")
        code = "invalid-encoding" if encoding == "utf-8" else "truncated-encoding"
        span = {"start": len(prefix_bytes), "end": len(prefix_bytes) + 1}
        run_cli([binary, "convert", invalid, *options[1:], "--to", "epub", "-o", sentinel, "--force"],
                code=3, warnings=[("error", code, span)])
        same(sentinel.read_bytes(), b"keep", "invalid encoding preservation")
        print(f"{encoding}: unknown warning, strict preservation and fatal decode span passed", flush=True)

    # Same bytes represent a Windows extension that is absent from JIS X 0208.
    extension = folder / "extension.txt"
    extension.write_bytes(b"\x87\x40")
    span = {"start": 0, "end": 2}
    opts = [extension, "--from", "plaintext", "--diagnostics-format", "json", "--encoding"]
    cp = json.loads(run_cli([binary, "inspect", *opts, "cp932"]))
    same(cp["blocks"][0]["inlines"], [{"type": "text", "text": "①", "span": span}], "CP932 extension")
    run_cli([binary, "inspect", *opts, "shift_jis"], code=3, warnings=[("error", "undefined-encoding", span)])
    print("CP932 extension and Shift_JIS rejection passed", flush=True)
    return accepted


def benchmark(accepted, folder):
    print(f"benchmark host={platform.platform()} CPUs={os.cpu_count()} load={os.getloadavg()}", flush=True)
    samples = {enc: [] for enc in accepted}
    for i in range(5):
        for enc, (args, digest) in accepted.items():
            dest = folder / f"bench-{enc}-{i}.epub"
            stats = folder / "time.txt"
            mac = sys.platform == "darwin"
            measure = ["-l"] if mac else ["-f", "%M"]
            start = time.perf_counter()
            run_cli(["/usr/bin/time", *measure, "-o", stats, *args, "-o", dest])
            elapsed = (time.perf_counter() - start) * 1000
            report = stats.read_text()
            rss_kib = (int(next(line.split()[0] for line in report.splitlines()
                                if "maximum resident set size" in line)) / 1024 if mac else int(report.strip()))
            same(hashlib.sha256(dest.read_bytes()).digest(), digest, "timed EPUB")
            samples[enc].append((elapsed, rss_kib / 1024))
    for enc, values in samples.items():
        wall, rss = zip(*values)
        print(f"{enc} EPUB CLI n=5 wall ms median={statistics.median(wall):.2f} "
              f"range=[{min(wall):.2f},{max(wall):.2f}] peak RSS MiB median={statistics.median(rss):.2f} "
              f"range=[{min(rss):.2f},{max(rss):.2f}] verified outputs=5")


def main():
    os.chdir(ROOT)
    jar = os.environ.get("EPUBCHECK_JAR")
    checker = ["java", "-jar", jar] if jar else ["epubcheck"]
    same(subprocess.check_output([*checker, "--version"], text=True).strip(), "EPUBCheck v5.3.0", "checker version")
    with tempfile.TemporaryDirectory() as temp:
        folder = Path(temp)
        binary = folder / "fumiloom"
        subprocess.run(["go", "build", "-o", binary, "./cmd/fumiloom"], check=True,
                       env={**os.environ, "GOWORK": "off", "GOTOOLCHAIN": "go1.26.11"})
        accepted = verify(folder, binary, checker)
        benchmark(accepted, folder)


if __name__ == "__main__":
    main()

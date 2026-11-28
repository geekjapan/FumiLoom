"""Compare the book's body with independently written expectations."""

import json
import posixpath
import sys
import xml.etree.ElementTree as ET
from pathlib import Path
from zipfile import ZipFile

folder = Path(sys.argv[1])
expected = [
    ("heading", ["灯りの棚"]),
    ("paragraph", ["夕方、", ("硝子", "がらす"), "が鳴った。"]),
    ("paragraph", ["札には <青> & 白", "［＃光る］", "とある。"]),
]

ir = json.loads((folder / "book.json").read_text(encoding="utf-8"))
blocks = []
for block in ir["blocks"]:
    content = []
    for node in block["inlines"]:
        if node["type"] == "ruby":
            content.append((node["text"], node["reading"]))
        elif node["type"] in {"text", "unknown"}:
            content.append(node["text"])
        else:
            raise ValueError(node)
    blocks.append((block["type"], content))
if blocks != expected or ir["blocks"][0].get("level") != 2 or ir["blocks"][-1]["inlines"][1]["type"] != "unknown":
    raise ValueError(f"JSON content: {blocks!r}")

# Markup renders the unknown annotation and neighboring text as one text run.
markup_expected = expected[:2] + [("paragraph", ["".join(expected[2][1])])]


def check_markup(source, label):
    body = ET.fromstring(source).find("{*}body")
    if body is None:
        raise ValueError(f"{label} has no body")
    if label == "HTML":
        nav, main = body
        if nav.tag.split("}")[-1] != "nav" or main.tag.split("}")[-1] != "main":
            raise ValueError("HTML missing navigation or main")
        body = main
    if (body.text or "").strip() or any((block.tail or "").strip() for block in body):
        raise ValueError(f"{label} unexpected text outside a block")
    blocks = []
    for block in body:
        kind = {"h2": "heading", "p": "paragraph"}[block.tag.split("}")[-1]]
        content = [block.text] if block.text else []
        for ruby in block:
            if ruby.tag.split("}")[-1] != "ruby" or len(ruby) != 1:
                raise ValueError(f"{label} unexpected element: {ruby.tag}")
            rt = ruby.find("{*}rt")
            if rt is None or len(rt) or rt.tail:
                raise ValueError(f"{label} missing simple ruby reading")
            content.append((ruby.text, rt.text))
            if ruby.tail:
                content.append(ruby.tail)
        blocks.append((kind, content))
    if blocks != markup_expected:
        raise ValueError(f"{label} content: {blocks!r}")


check_markup((folder / "book.html").read_bytes(), "HTML")
with ZipFile(folder / "book.epub") as epub:
    container = ET.fromstring(epub.read("META-INF/container.xml"))
    package_path = container.find(".//{*}rootfile").attrib["full-path"]
    package = ET.fromstring(epub.read(package_path))
    items = {item.attrib["id"]: item.attrib["href"]
             for item in package.findall("{*}manifest/{*}item")}
    chapter, = package.findall("{*}spine/{*}itemref")
    path = posixpath.join(posixpath.dirname(package_path), items[chapter.attrib["idref"]])
    check_markup(epub.read(path), "EPUB spine")
print("JSON, HTML, and EPUB agree with the original fixture.")

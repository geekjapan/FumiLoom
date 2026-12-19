"""Check JPEG covers and illustrations in generated EPUBs using EPUBCheck and Chrome."""
import base64
import os
import sys
import xml.etree.ElementTree as ET
from zipfile import ZipFile

sys.dont_write_bytecode = True
from m1_verify import ROOT, run_cli, same
from m2_render import run
from m4_verify import epubcheck, span_for


def app1(payload):
    return b"\xff\xe1" + (len(payload) + 2).to_bytes(2, "big") + payload


def verify(tab, binary, work, out):
    source = work / "book.txt"
    cover = "［＃表紙（art.jpg）入る］"
    source.write_bytes(f"{cover}\n本文\n［＃挿絵（art.jpg）入る］\n".encode())
    art = work / "art.jpg"
    args = [binary, "convert", source, "--from", "aozora", "--web-novel", "--resource-root", work,
            "--to", "epub", "--diagnostics-format", "json"]
    jar = os.environ.get("EPUBCHECK_JAR")
    checker = ["java", "-jar", jar] if jar else ["epubcheck"]
    base = (ROOT / "testdata/m2/assets/roof.jpg").read_bytes()
    exif = app1(b"Exif\0\0" + bytes.fromhex("49492a0008000000000000000000"))
    xmp = app1(b'http://ns.adobe.com/xap/1.0/\0<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"/>')
    fixtures = ROOT / "resource/testdata"
    gray = (fixtures / "gray.jpg").read_bytes()
    color = (fixtures / "color.jpg").read_bytes()
    for name, data, size in [
        ("exif", base[:2] + exif + base[2:], [96, 64]),
        ("exif-xmp", base[:2] + exif + xmp + base[2:], [96, 64]),
        ("gray", gray, [19, 13]),
        ("color", color, [19, 13]),
    ]:
        art.write_bytes(data)
        book = work / f"{name}.epub"
        run_cli([*args, "--strict", "-o", book])
        epubcheck(book, checker, work)
        with ZipFile(book) as archive:
            manifest = ET.fromstring(archive.read("EPUB/book.opf")).find("{*}manifest")
            image, = [i for i in manifest if "cover-image" in i.get("properties", "").split()]
            same(image.get("media-type"), "image/jpeg", "cover type")
            href = image.attrib["href"]
            same(archive.read("EPUB/" + href) == data, True, "JPEG bytes")
            archive.extract("EPUB/content.xhtml", work / name)
            for member in ("book.css", href):
                archive.extract("EPUB/" + member, work / name)
        tab.open(work / name / "EPUB/content.xhtml")
        result = tab.eval("""Promise.all(Array.from(document.images, async img => {
            await img.decode();
            const box = img.getBoundingClientRect();
            return [img.alt, img.getAttribute("src"), img.naturalWidth, img.naturalHeight,
                    box.width > 0 && box.height > 0];
        }))""")
        same(result, [[alt, href, *size, True] for alt in ("表紙", "挿絵")], name)
        shot = tab.call("Page.captureScreenshot", format="png")
        (out / f"{name}.png").write_bytes(base64.b64decode(shot["data"]))
        print(name, result)

    target = work / "invalid.epub"
    for data, code in [(base[:2] + exif[:-1] + base[2:], "resource-content"),
                       (gray[:-2], "resource-content"), (base + bytes(8 << 20), "resource-limit")]:
        art.write_bytes(data)
        errors = [("error", code, span_for(source.read_bytes(), cover))]
        run_cli([*args, "-o", target], 3, errors)
        same(target.exists(), False, "failed output")
        target.write_bytes(b"original")
        run_cli([*args, "--force", "-o", target], 3, errors)
        same(target.read_bytes(), b"original", "protected output")
        target.unlink()


if __name__ == "__main__":
    run(verify, __doc__)

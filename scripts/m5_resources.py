"""Measure fresh CLI processes at fixed conversion limits on Linux or macOS."""
import argparse
import hashlib
import os
from pathlib import Path
import platform
import statistics
import struct
import subprocess
import sys
import tempfile
import time
import zipfile
import zlib

ROOT = Path(__file__).resolve().parents[1]
MIB = 1 << 20


def png(width, height, pixels):
    def chunk(kind, data):
        return (struct.pack(">I", len(data)) + kind + data
                + struct.pack(">I", zlib.crc32(kind + data)))

    raw = b"".join(b"\0" + pixels[i:i+width] for i in range(0, len(pixels), width))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 0, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


def main():
    os.environ.update(GOTOOLCHAIN="go1.26.11", GOWORK="off")
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", type=Path, help="measure an already built comparison binary")
    binary = parser.parse_args().binary
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        exe = binary.resolve() if binary else folder / "fumiloom"
        if not binary:
            subprocess.run(["go", "build", "-o", exe, "./cmd/fumiloom"], cwd=ROOT, check=True)
        print(platform.platform(), subprocess.check_output(["go", "version"], text=True).strip(), flush=True)
        print("case,source_B,output_B,exit,wall_ms_median,wall_ms_min,wall_ms_max,rss_MiB_median,rss_MiB_min,rss_MiB_max,sha256")
        manuscript, dest = folder / "book", folder / "result"

        def test(label, fmt, target, expected, *options):
            results = []
            for _ in range(3):
                dest.write_bytes(b"prior")
                args = [exe, "convert", manuscript, "--from", fmt, "--to", target, "-o", dest, "--force", *options]
                with tempfile.TemporaryFile() as err:
                    start = time.monotonic()
                    proc = subprocess.Popen(args, stderr=err, stdout=subprocess.DEVNULL)
                    _, status, usage = os.wait4(proc.pid, 0)
                    duration = (time.monotonic()-start)*1000
                    proc.returncode = os.waitstatus_to_exitcode(status)
                    err.seek(0)
                    diag = err.read().decode()
                if (proc.returncode != (3 if expected else 0) or
                        expected and (expected not in diag or dest.read_bytes() != b"prior")):
                    raise RuntimeError(f"{label}: {proc.returncode} {diag[:300]}")
                rss = usage.ru_maxrss / (MIB if sys.platform == "darwin" else 1024)
                results.append((duration, rss, dest.stat().st_size if not expected else 0))
            wall, rss, sizes = zip(*results)
            assert len(set(sizes)) == 1
            with dest.open("rb") as result:
                digest = hashlib.file_digest(result, "sha256").hexdigest() if not expected else "-"
            print(",".join(map(str, [label, manuscript.stat().st_size, sizes[0], proc.returncode,
                  *[round(v, 2) for sample in (wall, rss) for v in (statistics.median(sample), min(sample), max(sample))], digest])), flush=True)

        manuscript.write_bytes(b"x" * (8*MIB))
        for out in ("json", "html", "epub"):
            test("text-limit-"+out, "plaintext", out, "")
        manuscript.write_bytes(b"x" * (8*MIB+1))
        test("text-over", "plaintext", "json", "input-size-limit")
        manuscript.write_bytes(b"\xb1" * (8*MIB//3+1))
        test("decoded-over", "plaintext", "json", "decoded-size-limit", "--encoding", "cp932")
        manuscript.write_bytes(b"\n" * 100000)
        test("node-limit", "plaintext", "json", "")
        manuscript.write_bytes(b"\n" * 100001)
        test("node-over", "plaintext", "json", "node-limit")

        def archive(extra):
            with zipfile.ZipFile(manuscript, "w", compression=zipfile.ZIP_STORED) as z:
                z.writestr("text.txt", b"x" * (8*MIB-len("text.txt")))
                for name in ["a", "b", "c", "d"]:
                    z.writestr(name, b"x" * (8*MIB))
                z.writestr("e", b"x" * (len("text.txt")+extra))
        for extra in (False, True):
            archive(extra)
            test("zip-expanded-"+("over" if extra else "limit"), "zip", "json",
                 "entry byte or ratio limit" if extra else "", "--entry", "text.txt", "--entry-format", "plaintext", "--encoding", "utf-8")

        note = "［＃図（plate.png）入る］\n".encode()
        def image_test(label, width, height, data, count, target, expected=""):
            (folder / "plate.png").write_bytes(png(width, height, data))
            manuscript.write_bytes(note * count)
            test(label, "aozora", target, expected, "--resource-root", folder)

        image_test("pixel-limit", 4096, 2048, bytes(8*MIB), 1, "epub")
        image_test("pixel-over", 4096, 2049, bytes(4096*2049), 1, "epub", "resource-limit")
        data = hashlib.shake_256(b"FumiLoom M5 image").digest(MIB)
        encoded = 4*((len(png(1024, 1024, data))+2)//3)
        refs = 64*MIB//encoded
        image_test("base64-limit", 1024, 1024, data, refs, "html")
        image_test("base64-over", 1024, 1024, data, refs+1, "html", "embedded HTML image")
        image_test("dedup-epub", 1024, 1024, data, refs, "epub")
        print(f"repeated image bytes={len(png(1024, 1024, data))} base64 bytes/reference={encoded} accepted references={refs}")


if __name__ == "__main__":
    main()

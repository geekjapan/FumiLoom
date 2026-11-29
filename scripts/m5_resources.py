"""Measure fresh CLI processes at fixed conversion limits on Linux or macOS."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import statistics
import struct
import subprocess
import sys
import tarfile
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


def compare_images(folder, revision):
    sys.dont_write_bytecode = True
    from m5_perf import BASE, ENV, measure, report

    bins = {}
    for key, rev in [("M4", BASE), ("M5", revision)]:
        sha = subprocess.check_output(["git", "rev-parse", "--verify", rev+"^{commit}"], cwd=ROOT, text=True).strip()
        source = folder/key
        source.mkdir()
        with tempfile.TemporaryFile() as archive:
            subprocess.run(["git", "archive", sha], cwd=ROOT, stdout=archive, check=True)
            archive.seek(0)
            with tarfile.open(fileobj=archive) as tar:
                tar.extractall(source, filter="data")
        exe = folder/(key+"-cli")
        subprocess.run(["go","build","-trimpath","-buildvcs=false","-o",exe,"./cmd/fumiloom"], cwd=source, env=ENV, check=True)
        bins[key] = exe
        with exe.open("rb") as f:
            print(f"{key} source={sha} binary_sha256={hashlib.file_digest(f, 'sha256').hexdigest()}")
    print(platform.platform(), subprocess.check_output(["go", "version"], env=ENV, text=True).strip(),
          "GOMAXPROCS=4 trials=3 alternating order")
    note = "［＃図（plate.png）入る］\n".encode()
    data = png(1024, 1024, hashlib.shake_256(b"FumiLoom M5 image").digest(MIB))
    (folder/"plate.png").write_bytes(data)
    print(f"PNG bytes={len(data)} sha256={hashlib.sha256(data).hexdigest()}")
    manuscript, dest = folder/"book", folder/"result"
    options = ["--from", "aozora", "--resource-root", folder, "--diagnostics-format", "json"]
    print("case\tinput_B\toutput_B\twall_ms median [min,max]\tCPU_ms median [min,max]\tpeak_RSS_MiB median [min,max]\tMB/s\tdestination_SHA256")
    for count in (47,48):
        manuscript.write_bytes(note*count)
        expected = 0 if count == 47 else 3
        inspected = [measure([exe, "inspect", manuscript, *options])[1:] for exe in bins.values()]
        assert inspected[0] == inspected[1] and not inspected[0][1]
        ir = json.loads(inspected[0][0])
        assert len(ir["blocks"]) == count and len(ir["resources"]) == 1
        resource = ir["resources"][0]
        assert (resource["path"],resource["mediaType"],resource["width"],resource["height"],resource["sha256"]) == (
            "plate.png","image/png",1024,1024,hashlib.sha256(data).hexdigest())
        for i,b in enumerate(ir["blocks"]):
            span = {"start":i*len(note), "end":(i+1)*len(note)-1}
            assert b["type"]=="image" and b["span"]==span
            assert b["inlines"]==[{"type":"image","text":"図","resourceId":resource["id"],"span":span}]
        print(f"references={count} IR_json_sha256={hashlib.sha256(inspected[0][0]).hexdigest()} "
              f"independent_block_and_inline_spans={count} inspect_diagnostics=[]")
        runs = {k:[] for k in bins}
        reference = None
        for trial in range(3):
            for k in list(bins)[::1 if trial%2 == 0 else -1]:
                dest.write_bytes(b"prior")
                stats, stdout, err = measure([bins[k],"convert",manuscript,*options,"--to","html","-o",dest,"--force"],expected)
                assert not stdout
                if expected:
                    assert dest.read_bytes()==b"prior" and json.loads(err)["code"]=="invalid-document"
                else:
                    assert not err
                with dest.open("rb") as f:
                    digest = hashlib.file_digest(f,"sha256").hexdigest()
                current = (digest,err)
                if reference is not None and reference!=current: raise RuntimeError("HTML or diagnostics differ")
                reference = current
                runs[k].append(stats)
        for k,v in runs.items():
            report(f"html-{count}/{k}",manuscript.stat().st_size,dest.stat().st_size if not expected else 0,v,digest)
        print(f"exit={expected} diagnostics={err.decode().strip() or '[]'} "
              f"destination={'previous content' if expected else 'generated HTML'}")


def main():
    os.environ.update(GOTOOLCHAIN="go1.26.11", GOWORK="off")
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", type=Path, help="measure an already built comparison binary")
    parser.add_argument("--compare-images", metavar="M5_COMMIT", help="compare fixed M4 and committed M5 image conversions")
    args = parser.parse_args()
    binary = args.binary
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        if args.compare_images:
            if binary:
                parser.error("--binary and --compare-images are mutually exclusive")
            compare_images(folder, args.compare_images)
            return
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

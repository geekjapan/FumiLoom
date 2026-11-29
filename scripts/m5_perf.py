"""Measure M4 and the current checkout with identical CLI fixtures on macOS or Linux."""
import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import statistics
import subprocess
import sys
import tarfile
import tempfile
import time
from pathlib import Path

sys.dont_write_bytecode = True
from m1_verify import ROOT, book
from m4_verify import prepare

BASE = "9784067ded3248d5b8bff41f254c8e15f956096e"
ENV = {**os.environ, "GOMAXPROCS": "4", "GOWORK": "off", "GOTOOLCHAIN": "go1.26.11"}


def measure(args, expected=0):
    with tempfile.TemporaryFile() as out, tempfile.TemporaryFile() as err:
        start = time.perf_counter_ns()
        with subprocess.Popen(args, env=ENV, stdout=out, stderr=err) as p:
            _, status, usage = os.wait4(p.pid, 0)
            p.returncode = os.waitstatus_to_exitcode(status)
        ms = (time.perf_counter_ns() - start) / 1e6
        out.seek(0)
        err.seek(0)
        stdout, stderr = out.read(), err.read()
        if p.returncode != expected:
            raise RuntimeError(f"{args[1]} returned {p.returncode}: {stderr[:300]!r}")
    rss = usage.ru_maxrss / (1024**2 if sys.platform == "darwin" else 1024)
    return (ms, (usage.ru_utime + usage.ru_stime)*1000, rss), stdout, stderr


def report(label, size, output, samples, digest):
    med, low, high = [[f(row[i] for row in samples) for i in range(3)]
                      for f in (statistics.median, min, max)]
    rates = size / (med[0]*1000)
    print(f"{label}\t{size}\t{output}\t{med[0]:.2f} [{low[0]:.2f},{high[0]:.2f}]"
          f"\t{med[1]:.2f} [{low[1]:.2f},{high[1]:.2f}]\t{med[2]:.2f} [{low[2]:.2f},{high[2]:.2f}]"
          f"\t{rates:.2f}\t{digest}", flush=True)


def books(folder):
    cases = []
    def add(name, raw, fmt, opts=(), status=0):
        src = folder / name
        src.write_bytes(raw)
        cases.append((name, src, fmt, list(opts), status))
    for fmt, (src, opts) in prepare(folder).items():
        cases.append((fmt, src, fmt, opts, 0))
    for enc in ("utf-8", "shift_jis", "cp932"):
        add("book-"+enc, book(enc)[0], "aozora", ("--encoding", enc))
    add("annotations", (ROOT/"testdata/m3/book.txt").read_bytes(), "aozora",
        ("--gaiji-map", ROOT/"testdata/m3/gaiji.tsv", "--resource-root", ROOT/"testdata/m2"))
    for n in (512, 2048, 8192):
        add("reference-"+str(n), ("沖岸［＃「岸」は太字］"*n).encode(), "aozora")
    add("nested-16", ("<blockquote>"*16+"<p>灯</p>"+"</blockquote>"*16).encode(), "html")
    add("short-nodes", ("**灯** と "*8192).encode(), "markdown")
    add("near-byte-limit", b"a"*((8 << 20)-128), "plaintext")
    add("over-byte-limit", b"a"*((8 << 20)+1), "plaintext", status=3)
    add("over-node-limit", b"a\n"*50001, "plaintext", status=3)
    return cases


def verify_case(folder, name, src, fmt, opts, status, bins, trials):
    output = folder/"book.epub"
    runs = {key: [] for key in bins}
    reference = None
    for i in range(trials):
        # Alternating order limits warm-cache and host-load bias.
        for key in list(bins)[::1 if i%2 == 0 else -1]:
            output.unlink(missing_ok=True)
            stats, _, err = measure([bins[key], "convert", src, "--from", fmt, *opts, "--to", "epub",
                                     "--diagnostics-format", "json", "-o", output], status)
            if output.exists() != (status == 0):
                raise ValueError(name+" output commit mismatch")
            payload = output.read_bytes() if output.exists() else b""
            digest = hashlib.sha256(payload).hexdigest()
            current = (digest, err)
            if reference is not None and current != reference:
                raise ValueError(name+" output or diagnostics differ")
            reference = current
            runs[key].append(stats)
    if not status:
        inspections = [measure([exe, "inspect", src, "--from", fmt, *opts, "--diagnostics-format", "json"])[1:]
                       for exe in bins.values()]
        if inspections[0] != inspections[1]:
            raise ValueError(name+" IR or diagnostic origin mismatch")
    for key, samples in runs.items():
        report(name+"/"+key, src.stat().st_size, len(payload), samples, digest if not status else "rejected")


def batch(folder, binary, trials):
    directory = folder/"batch-input"
    directory.mkdir()
    raw = book("utf-8")[0]
    for i in range(32):
        (directory/f"book-{i:02}.txt").write_bytes(raw)
    reference = None
    runs = {1: [], 2: [], 4: []}
    for i in range(trials):
        for workers in list(runs)[::1 if i%2 == 0 else -1]:
            dest = folder/f"batch-{i}-{workers}"
            dest.mkdir()
            stats, stdout, _ = measure([binary, "batch", "--jobs", str(workers), "--budget-mib", "1024",
                                        "--from", "aozora", "--to", "epub", "--output-dir", dest, "--input-dir", directory])
            records = json.loads(stdout)
            if len(records)!=32 or any(r["state"]!="completed" for r in records):
                raise ValueError("batch jobs incomplete")
            files = sorted(dest.glob("*.epub"))
            hashes = [(p.name, hashlib.sha256(p.read_bytes()).hexdigest()) for p in files]
            if len(files)!=32 or reference is not None and reference!=hashes:
                raise ValueError("batch repeat mismatch")
            reference = hashes
            runs[workers].append(stats)
    for count, samples in runs.items():
        report(f"batch-{count}/M5", len(raw)*32, sum(p.stat().st_size for p in files), samples,
               hashlib.sha256(json.dumps(reference).encode()).hexdigest())


def stages(old, folder, trials):
    shutil.copyfile(ROOT/"performance_test.go", old/"performance_test.go")
    allocations = {}
    for key, source in (("M4", old), ("M5", ROOT)):
        test = folder/(key+".test")
        subprocess.run(["go","test","-c","-o",test,"."],env=ENV,cwd=source,check=True)
        result = subprocess.check_output([test,"-test.run=^$","-test.bench=BenchmarkProductionStages",
                                          "-test.benchmem","-test.benchtime=200ms",
                                          f"-test.count={trials}"],env=ENV,cwd=source,text=True)
        print(key, result, sep="\n",flush=True)
        rows = re.findall(r'Parser/references-\d+.*?(\d+) B/op\s+(\d+) allocs/op',result)
        if len(rows) != trials:
            raise ValueError("missing reference allocation measurements")
        allocations[key] = [statistics.median(int(row[i]) for row in rows) for i in range(2)]
        # Profiling is a separate invocation so sampling does not change the timing table.
        cpu, heap = folder/"cpu.pprof", folder/"heap.pprof"
        subprocess.run([test,"-test.run=^$","-test.bench=BenchmarkProductionStages/Parser/references",
                        "-test.benchtime=2s",f"-test.cpuprofile={cpu}",f"-test.memprofile={heap}"],
                       env=ENV,cwd=source, check=True)
        for prop, profile in (("-sample_index=cpu",cpu),("-alloc_space",heap)):
            print(subprocess.check_output(["go","tool","pprof",prop,"-top","-nodecount=8",test,profile],
                                          env=ENV,cwd=source,text=True),flush=True)
    for i, limit in enumerate((0.90,0.75)):
        if allocations["M5"][i] > allocations["M4"][i] * limit:
            raise ValueError("dense-reference allocation target missed")


def profiles(old, folder):
    stages = ("Decoder/cp932", "Parser/references", "Unicode/clusters", "GaijiResolver",
              "IRValidator", "ResourceResolver", "ArchiveReader", "TransformPipeline/enabled-true", "Writer/epub")
    shutil.copyfile(ROOT/"performance_test.go", old/"performance_test.go")
    for name, source in (("M4", old), ("M5", ROOT)):
        test = folder/(name+".test")
        subprocess.run(["go", "test", "-c", "-o", test, "."], cwd=source, env=ENV, check=True)
        for stage in stages:
            cpu = folder/"cpu.pprof"
            run = subprocess.check_output([test, "-test.run=^$", "-test.bench=BenchmarkProductionStages/"+stage,
                                           "-test.benchtime=1s", f"-test.cpuprofile={cpu}"],
                                          cwd=source, env=ENV, text=True)
            if "BenchmarkProductionStages/"+stage+"-" not in run:
                raise ValueError(f"missing CPU sample for {stage}")
            print(f"{name} {stage}", run.strip(), sep="\n", flush=True)
            # Include children in each frame's attribution; exclude the benchmark harness from the table.
            print(subprocess.check_output(["go", "tool", "pprof", "-top", "-cum", "-nodecount=8",
                                           "-show=github.com/geekjapan/FumiLoom/",
                                           "-hide=BenchmarkProductionStages", test, cpu],
                                          env=ENV, cwd=source, text=True), flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--trials", type=int, default=5)
    mode = p.add_mutually_exclusive_group()
    mode.add_argument("--profiles", action="store_true", help="CPU sample one workload for each of nine stages")
    mode.add_argument("--stages", action="store_true", help="measure Go API stages, allocations and pprof")
    args = p.parse_args()
    if args.trials < 1 or sys.platform not in ("linux", "darwin"):
        p.error("positive trial count on macOS or Linux required for wait4 RSS")
    print(f"base={BASE} host={platform.platform()} GOMAXPROCS=4 trials={args.trials}"
          f" CPUs={os.cpu_count()} load={os.getloadavg()} go={subprocess.check_output(['go','version'],env=ENV,text=True).strip()}")
    print("case\tinput_B\toutput_B\twall_ms median [min,max]\tCPU_ms median [min,max]\tpeak_RSS_MiB median [min,max]\tMB/s\tSHA256")
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        old = folder/"source"
        old.mkdir()
        with tempfile.TemporaryFile() as archive:
            subprocess.run(["git", "archive", BASE], cwd=ROOT,stdout=archive, check=True)
            archive.seek(0)
            with tarfile.open(fileobj=archive) as tar:
                tar.extractall(old, filter="data")
        if args.profiles:
            profiles(old, folder)
            return
        if args.stages:
            stages(old, folder, args.trials)
            return
        bins = {}
        for key, source in (("M4",old), ("M5",ROOT)):
            bins[key] = folder/key
            subprocess.run(["go","build","-trimpath","-o",bins[key],"./cmd/fumiloom"],env=ENV,cwd=source, check=True)
        for case in books(folder):
            verify_case(folder, *case, bins, args.trials)
        batch(folder, bins["M5"], args.trials)


if __name__ == "__main__":
    main()

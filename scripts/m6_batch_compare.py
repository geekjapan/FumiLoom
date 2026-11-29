"""Compare the fixed M5 batch path with the current CLI on the same 32 books."""
import hashlib
import json
import os
from pathlib import Path
import statistics
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
from m1_verify import book
from m6_verify import ROOT, measure_process

M5 = "acb4a9b468a6e05ab8138c8735ceeef7580864c3"


def main():
    env = {**os.environ, "GOWORK":"off", "GOTOOLCHAIN":"go1.26.11", "GOMAXPROCS":"4"}
    with tempfile.TemporaryDirectory() as tmp:
        where = Path(tmp)
        base = where / "m5"
        base.mkdir()
        source = subprocess.check_output(["git", "archive", M5], cwd=ROOT)
        subprocess.run(["tar", "-xf", "-", "-C", base], input=source, check=True)
        bins = dict()
        for label, checkout in (("M5", base), ("M6", ROOT)):
            bins[label] = where / ("convert-" + label)
            subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-o", bins[label],
                            "./cmd/fumiloom"], cwd=checkout, env=env, check=True)
        corpus = where / "in"
        corpus.mkdir()
        raw = book("utf-8")[0]
        for i in range(32):
            (corpus / f"book-{i:02}.txt").write_bytes(raw)
        expected = None
        replies = {(label, width): [] for label in bins for width in (1, 2, 4)}
        for trial in range(5):
            for label in list(bins)[::1 if trial % 2 == 0 else -1]:
                for width in (1, 2, 4):
                    dst = where / f"{label}-{width}-{trial}"
                    dst.mkdir()
                    metrics, stdout, _ = measure_process([bins[label], "batch", "--jobs", str(width),
                        "--budget-mib", "1024", "--from", "aozora", "--to", "epub",
                        "--output-dir", dst, "--input-dir", corpus])
                    report = [{k:v for k,v in row.items() if k != "elapsed_ns"} for row in json.loads(stdout)]
                    files = [(p.name, hashlib.sha256(p.read_bytes()).hexdigest()) for p in sorted(dst.glob("*.epub"))]
                    assert len(files) == len(report) == 32
                    assert all(row["state"] == "completed" for row in report)
                    # Temporary input and output paths are constant across all relevant comparisons.
                    if expected is None:
                        expected = (report, files)
                    assert expected == (report, files)
                    replies[label, width].append(metrics)
        print(f"M5={M5}, same 32 books, {len(raw)*32} B total, 5 trials each, GOMAXPROCS=4")
        for (label, width), samples in replies.items():
            wall, cpu, rss = zip(*samples)
            print(f"{label} jobs={width} wall_ms={statistics.median(wall):.2f} "
                  f"range=[{min(wall):.2f},{max(wall):.2f}] "
                  f"input_MB/s={len(raw)*32/statistics.median(wall)/1000:.2f} "
                  f"cpu_ms={statistics.median(cpu):.2f} peak_RSS_MiB={statistics.median(rss):.2f}")
        print("All fixed output SHA-256 and stable report fields match.",
              hashlib.sha256(json.dumps(expected[1]).encode()).hexdigest())


if __name__ == "__main__":
    os.environ["GOMAXPROCS"] = "4"
    main()

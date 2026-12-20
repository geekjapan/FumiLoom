#!/usr/bin/env python3
"""Schedule the real Manager around its publication lock in a temporary Go overlay."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
APP = HERE.parents[2] / "application"


def replace_once(source, anchor, replacement):
    if source.count(anchor) != 1:
        raise SystemExit(f"Review jobs.go and resync the scheduler: {anchor!r}")
    return source.replace(anchor, replacement)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--mutant", action="store_true", help="ignore cancellation at commit")
    args = parser.parse_args()
    jobs = APP / "jobs.go"
    source = jobs.read_text(encoding="utf-8")
    if args.mutant:
        source = replace_once(source, "err = canceled\n", "_ = canceled\n")
    source = replace_once(source, "type Manager struct {",
                          "type Manager struct {\n\tcommitProbe func(bool)")
    lock = "m.mu.Lock()\n\tdefer m.mu.Unlock()\n\tm.running--"
    source = replace_once(source, lock, "m.commitProbe(false)\n\t" + lock)
    call = "m.execute(ctx, j)"
    source = replace_once(source, call, call + "\n\t\tm.commitProbe(true)")
    target = APP / "commit_schedule_test.go"
    if target.exists():
        raise SystemExit(f"Overlay would hide {target}")
    with tempfile.TemporaryDirectory(prefix="fumiloom-schedule-") as tmp:
        patched = Path(tmp) / "jobs.go"
        patched.write_text(source, encoding="utf-8")
        overlay = Path(tmp) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {
            str(jobs): str(patched), str(target): str(HERE / target.name)
        }}), encoding="utf-8")
        env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOPROXY="off")
        cmd = ["go", "test", "-overlay", str(overlay), "-count=1", "-failfast", "-v",
               "-timeout=60s", "-run", "^TestCommitSchedules$", "./application"]
        result = subprocess.run(cmd, cwd=APP.parent, env=env,
                                stdout=subprocess.PIPE, text=True)
        if result.returncode:
            sys.stderr.write(result.stdout)
            raise SystemExit(result.returncode)
        if result.stdout.count("--- PASS: TestCommitSchedules/") != 71:
            raise SystemExit("Missing schedule results: check the Go overlay and test selection")
        if args.mutant:
            raise SystemExit("Mutant survived: review the scheduler and oracle")
        print("PASS: 71 commit schedules")


if __name__ == "__main__":
    main()

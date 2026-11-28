"""Run the Go fuzzer in count-limited rounds and measure active exploration."""
import math
import re
import subprocess
import sys
import time


def explore(package, name, seconds):
    # Count-limited runs avoid the timer/cancellation race in Go issue 75804.
    minimum = float(seconds)
    covered = 0.0
    count = 4096
    total = 0
    while covered < minimum:
        start = end = None
        executions = 0
        command = ["go", "test", "-v", package, "-run=^$", "-fuzz=^" + name + "$",
                   f"-fuzztime={count}x", "-timeout=5m"]
        with subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                              text=True, bufsize=1) as process:
            for line in process.stdout:
                print(line, end="", flush=True)
                if "now fuzzing with" in line:
                    start = time.monotonic()
                stats = re.search(r"fuzz: elapsed: .*?, execs: (\d+)", line)
                if stats and start is not None:
                    end = time.monotonic()
                    executions = int(stats[1])
            if process.wait() != 0:
                raise SystemExit(f"{name} failed in count-limited fuzzing")
        if start is None or end is None or executions < count:
            raise SystemExit(f"{name} did not finish its requested exploration round")
        duration = end - start
        covered += duration
        total += executions
        if covered < minimum:
            count = max(4096, min(1_000_000, math.ceil(count * (minimum - covered) / max(duration, 0.01))))
    print(f"{name}: {covered:.3f}s measured after seed coverage; {total} executions", flush=True)


if __name__ == "__main__":
    explore(*sys.argv[1:])

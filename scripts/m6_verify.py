"""Compare public CLI, embedding, REST and MCP output across all 40 format pairs."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
import platform
import queue
import signal
from pathlib import Path
import statistics
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error

sys.dont_write_bytecode = True
from m4_verify import OUTPUTS, ROOT, invoke, prepare, same
from m1_verify import book
from m5_perf import measure as measure_process
from m3_verify import manuscript

sys.path.insert(0, str(ROOT / "examples/m6"))
from rest_client import Client


class LineReader:
    def __init__(self, stream):
        self.lines = queue.Queue(maxsize=1)

        def read():
            for line in stream:
                self.lines.put(line)
            self.lines.put(None)

        threading.Thread(target=read, daemon=True).start()

    def line(self):
        line = self.lines.get(timeout=30)
        if line is None:
            raise EOFError("peer closed before responding")
        return line


class MCP:
    def __init__(self, binary, inbox, outbox):
        self.proc = subprocess.Popen(
            [binary, "mcp", "--input-root", inbox, "--output-root", outbox],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8",
        )
        self.stdout = LineReader(self.proc.stdout)
        self.sequence = 0
        version = self.request("initialize", {"protocolVersion": "2025-11-25",
            "capabilities": {}, "clientInfo": {"name": "fumiloom-integration-test", "version": "1"}})
        same(version["protocolVersion"], "2025-11-25", "negotiated MCP")
        self.write({"method": "notifications/initialized"})

    def write(self, message):
        self.proc.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
        self.proc.stdin.flush()

    def request(self, method, params):
        self.sequence += 1
        self.write({"method": method, "params": params, "id": self.sequence})
        envelope = json.loads(self.stdout.line())
        same(envelope["id"], self.sequence, "MCP response ID")
        return envelope["result"]

    def tool(self, name, **arguments):
        result = self.request("tools/call", {"name": name, "arguments": arguments})
        if result.get("isError"):
            raise ValueError(f"{name} failed: {result}")
        return result["structuredContent"]

    def wait(self, job):
        until = time.monotonic() + 130
        while time.monotonic() < until:
            job = self.tool("get_job_status", id=job["id"])
            if job["state"] not in ("queued", "running"):
                return job
            time.sleep(.02)
        raise TimeoutError("MCP job deadline")

    def close(self):
        self.proc.stdin.close()
        try:
            if self.proc.wait(timeout=10) != 0:
                raise RuntimeError("MCP did not exit cleanly")
        finally:
            if self.proc.poll() is None:
                self.proc.kill()
                self.proc.wait()
            self.proc.stdout.close()


def diagnostics(items):
    return [(item["code"], item["severity"], item.get("span"), item.get("source", "")) for item in (items or [])]


def settings(source, output, flags):
    options = {"from": source, "to": output}
    for key, value in zip(flags[::2], flags[1::2]):
        options[key[2:].replace("-", "_")] = value
    return options


def run_path(directory, binary, embed, rest, mcp, outbox, fmt, source, dest, flags, strict, assets=None, gaiji_map=None, cli_resource_root=None):
    options = settings(fmt, dest, flags)
    args = [binary, "convert", source, "--from", fmt, *flags, "--to", dest, "--diagnostics-format", "json"]
    if strict:
        options["strict"] = True
        args.append("--strict")
    if gaiji_map:
        args.extend(["--gaiji-map", gaiji_map])
    if cli_resource_root:
        args.extend(["--resource-root", cli_resource_root])
    output = directory / "cli-output"
    output.unlink(missing_ok=True)
    expected_status = 3 if strict else 0
    expected_ds = diagnostics(invoke([*args, "-o", output], expected_status))
    resources = {"assets": {name: str(path) for name, path in (assets or {}).items()},
                 "gaiji_map": str(gaiji_map) if gaiji_map else ""}
    environment = subprocess.run([embed, json.dumps(options), source, json.dumps(resources)], capture_output=True)
    if expected_status:
        if not environment.returncode:
            raise ValueError("application embedding accepted strict losses")
    else:
        environment.check_returncode()
    embedded_ds = [json.loads(line) for line in environment.stderr.splitlines() if line.startswith(b"{")]
    same(diagnostics(embedded_ds), expected_ds, "go diagnostics")

    mcp_arguments = {"input": source.name, "options": options}
    if assets:
        mcp_arguments["assets"] = {name: path.name for name, path in assets.items()}
    if gaiji_map:
        mcp_arguments["gaiji_map"] = gaiji_map.name
    rpc = mcp.tool("convert_document", **mcp_arguments)
    job = rest.upload("/v1/jobs", source, options, assets, gaiji_map)
    try:
        remote = rest.wait(job["id"])
        rpc = mcp.wait(rpc)
        expected_state = "failed" if strict else "completed"
        same(remote["state"], expected_state, "REST conversion state")
        same(rpc["state"], expected_state, "MCP conversion state")
        res_diag = rest.json(f'/v1/jobs/{job["id"]}/diagnostics')
        mcp_diag = mcp.tool("get_diagnostics", id=rpc["id"])
        same(diagnostics(res_diag["diagnostics"]), expected_ds, "REST diagnostics")
        same(diagnostics(mcp_diag["items"]), expected_ds, "MCP diagnostics")
        if strict:
            same(remote["error_code"], "strict-warning", "REST strict failure")
            same(rpc["error_code"], "strict-warning", "MCP strict failure")
            same(remote.get("artifact"), None, "REST strict artifact")
            same(rpc.get("artifact"), None, "MCP strict artifact")
            same(output.exists(), False, "CLI strict file")
            same(environment.stdout, b"", "Go strict output")
            return expected_ds
        expected = output.read_bytes()
        same(environment.stdout, expected, "Go output bytes")
        same(rest.artifact(remote["artifact"]), expected, "REST output bytes")
        exported = mcp.tool("get_artifact", id=rpc["artifact"]["id"])
        mcp_path = outbox / exported["path"]
        same(mcp_path.read_bytes(), expected, "MCP output bytes")
        same(exported["artifact"]["sha256"], hashlib.sha256(expected).hexdigest(), "MCP SHA-256")
        mcp_path.unlink()
        return expected_ds
    finally:
        with rest.request("/v1/jobs/" + job["id"], "DELETE"):
            pass


def matrix(directory, binary, embed, rest, inbox, outbox):
    sources = prepare(directory)
    local = {fmt: (inbox / (fmt + path.suffix), flags) for fmt, (path, flags) in sources.items()}
    for fmt, (path, _) in sources.items():
        local[fmt][0].write_bytes(path.read_bytes())
    formats = rest.json("/v1/formats")
    same(formats, json.loads(subprocess.check_output([binary, "formats"])), "REST and CLI capabilities")
    same(len(formats["readers"]), 8, "input formats")
    same(len(formats["writers"]), 5, "output formats")
    lossy_paths = 0
    for fmt, (source, flags) in local.items():
        mcp = MCP(binary, inbox, outbox)
        try:
            for dest in OUTPUTS:
                warnings = run_path(directory, binary, embed, rest, mcp, outbox, fmt, source, dest, flags, False)
                if warnings:
                    lossy_paths += 1
                    run_path(directory, binary, embed, rest, mcp, outbox, fmt, source, dest, flags, True)
        finally:
            mcp.close()
        print(f"{fmt}: five destinations match bytes, source diagnostics and strict rejection", flush=True)
    same(lossy_paths, 7, "matrix loss-producing path count")
    print(f"40 equivalent conversions across four interfaces; {lossy_paths} strict rejections", flush=True)


def advanced(directory, binary, embed, rest, inbox, outbox):
    resource_root = ROOT / "testdata/m2"
    asset = inbox / "signal.png"
    asset.write_bytes((resource_root / "assets/signal.png").read_bytes())
    gaiji = inbox / "gaiji.tsv"
    gaiji.write_bytes((ROOT / "testdata/m3/gaiji.tsv").read_bytes())
    mcp = MCP(binary, inbox, outbox)
    try:
        for encoding in ("utf-8", "shift_jis", "cp932"):
            source = inbox / (encoding + ".txt")
            source.write_bytes(manuscript(encoding)[0])
            for dest in ("epub", "html", "json"):
                seen = run_path(directory, binary, embed, rest, mcp, outbox, "aozora", source, dest,
                                ["--encoding", encoding, "--writing-mode", "vertical", "--title", "同じ原稿"],
                                False, {"assets/signal.png": asset}, gaiji, resource_root)
                same(seen, [], "advanced expected lossless path")
            print(f"{encoding}: vertical EPUB/HTML/IR with authorized PNG and gaiji map match", flush=True)
    finally:
        mcp.close()


def check_examples(directory, binary, rest_executable, rest):
    manuscript = ROOT / "testdata/m4/harbor.md"
    expected = directory / "sample.epub"
    subprocess.run([binary, "convert", manuscript, "--from", "markdown", "--to", "epub", "-o", expected], check=True)
    for name, command in {
        "python": [sys.executable, ROOT / "examples/m6/rest_client.py"],
        "go": [rest_executable],
        "curl": ["/bin/sh", ROOT / "examples/m6/rest_client.sh"],
    }.items():
        if name == "curl" and os.name == "nt":
            continue
        output = directory / (name + ".epub")
        subprocess.run([*command, rest.url, directory / "token", manuscript, output], check=True)
        same(output.read_bytes(), expected.read_bytes(), name + " example")


def inspect_and_validate(binary, rest):
    source = ROOT / "testdata/m4/harbor.md"
    args = {"from": "markdown", "strict": True}
    val = rest.upload("/v1/validate", source, args)
    same(val["diagnostics"], [], "REST validate warnings")
    inspect = rest.upload("/v1/inspect", source, args)
    cli = json.loads(subprocess.check_output([binary, "inspect", source, "--from", "markdown", "--strict"]))
    same(inspect["document"], cli, "REST inspect IR")
    same(inspect["diagnostics"], [], "REST inspect warnings")
    print("REST validate and inspect return matching diagnostics and IR", flush=True)


def parallel_jobs(source, rest, expected):
    options = {"from": "aozora", "to": "epub"}
    jobs = []

    def submit(_):
        try:
            return rest.upload("/v1/jobs", source, options)
        except urllib.error.HTTPError as err:
            with err:
                if err.code != 429:
                    raise
                same(json.load(err)["error_code"], "busy", "REST admission")
                same(err.headers.get("Retry-After"), "1", "REST Retry-After")
            return None

    start = time.monotonic()
    try:
        with ThreadPoolExecutor(max_workers=8) as pool:
            wave = list(pool.map(submit, range(40)))
        jobs = [job for job in wave if job is not None]
        if not 1 <= len(jobs) <= 32:
            raise ValueError("REST admission did not honor max retained jobs")
        for done in map(rest.wait, (job["id"] for job in jobs)):
            same(done["state"], "completed", "parallel REST job")
            same(rest.artifact(done["artifact"]), expected, "parallel artifact")
    finally:
        for job in jobs:
            with rest.request("/v1/jobs/" + job["id"], "DELETE"):
                pass
    next_job = rest.upload("/v1/jobs", source, options)
    same(rest.wait(next_job["id"])["state"], "completed", "admission after reclamation")
    with rest.request("/v1/jobs/" + next_job["id"], "DELETE"):
        pass
    print(f"REST 40 submissions (8 callers): {len(jobs)} completed, "
          f"{40-len(jobs)} HTTP 429; reclaimed capacity; wall ms={(time.monotonic()-start)*1000:.2f}", flush=True)


def measure(directory, binary, rest, server):
    source = directory / "measured.txt"
    source.write_bytes(book("utf-8")[0])
    cli_times = []
    cli_rss = []
    rest_times = []
    memory_samples = []
    stop = threading.Event()

    def sample():
        while not stop.wait(.025):
            value = subprocess.check_output(["ps", "-o", "rss=", "-p", str(server.pid)], text=True)
            memory_samples.append(int(value.strip()))

    monitor = threading.Thread(target=sample)
    monitor.start()
    try:
        for i in range(7):
            if i % 2 == 0:
                actions = ("cli", "rest")
            else:
                actions = ("rest", "cli")
            for action in actions:
                start = time.monotonic()
                if action == "cli":
                    output = directory / "measured.epub"
                    (elapsed, _, rss), _, _ = measure_process(
                        [binary, "convert", source, "--from", "aozora", "--to", "epub", "-o", output, "--force"])
                    cli_times.append(elapsed / 1000)
                    cli_rss.append(rss)
                else:
                    job = rest.upload("/v1/jobs", source, {"from": "aozora", "to": "epub"})
                    done = rest.wait(job["id"])
                    same(done["state"], "completed", "benchmark REST state")
                    data = rest.artifact(done["artifact"])
                    rest_times.append(time.monotonic() - start)
                    with rest.request("/v1/jobs/" + job["id"], "DELETE"):
                        pass
            same(data, output.read_bytes(), "benchmark equivalent output")
        parallel_jobs(source, rest, data)
    finally:
        stop.set()
        monitor.join()
    for label, values in (("CLI", cli_times), ("REST", rest_times)):
        med, low, high = (x * 1000 for x in (statistics.median(values), min(values), max(values)))
        print(f"{label} n={len(values)} wall ms median={med:.2f} range=[{low:.2f},{high:.2f}]")
    print(f"CLI median peak RSS MiB={statistics.median(cli_rss):.2f}")
    print(f"REST max sampled server RSS KiB={max(memory_samples)} samples={len(memory_samples)} "
          f"source={source.stat().st_size} output={len(data)} sha256={hashlib.sha256(data).hexdigest()}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--measure", action="store_true")
    args = parser.parse_args()
    if args.measure and not hasattr(os, "wait4"):
        parser.error("--measure requires wait4 and ps (macOS/Linux)")
    print("host=" + platform.platform(), flush=True)
    with tempfile.TemporaryDirectory() as temp:
        directory = Path(temp)
        suffix = ".exe" if os.name == "nt" else ""
        binary, embed, rest_executable = [directory / (name + suffix) for name in ("fumiloom", "embed", "rest-client")]
        env = {**os.environ, "GOWORK": "off", "GOTOOLCHAIN": "go1.26.11"}
        for destination, command in ((binary, "./cmd/fumiloom"), (embed, "./examples/m6/embed"),
                                     (rest_executable, "./examples/m6/go-client")):
            subprocess.run(["go", "build", "-o", destination, command], check=True, cwd=ROOT, env=env)
        inbox, outbox = directory / "in", directory / "out"
        inbox.mkdir()
        outbox.mkdir()
        server = subprocess.Popen([binary, "serve", "--listen", "127.0.0.1:0", "--token-file", directory / "token"],
                                  stdout=subprocess.PIPE, text=True)
        try:
            rest = Client(LineReader(server.stdout).line().strip(), directory / "token")
            matrix(directory, binary, embed, rest, inbox, outbox)
            advanced(directory, binary, embed, rest, inbox, outbox)
            inspect_and_validate(binary, rest)
            check_examples(directory, binary, rest_executable, rest)
            if args.measure:
                measure(directory, binary, rest, server)
        finally:
            if server.poll() is None:
                if os.name == "nt":
                    server.terminate()
                else:
                    server.send_signal(signal.SIGINT)
            try:
                server.wait(timeout=10)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()
            server.stdout.close()


if __name__ == "__main__":
    main()

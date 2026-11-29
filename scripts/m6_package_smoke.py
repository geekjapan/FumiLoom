"""Exercise the ecosystem features of an extracted release binary using local clients."""
import base64
from contextlib import contextmanager
import hashlib
import http.client
import json
import os
from pathlib import Path
import stat
from queue import Empty, Queue
import re
import subprocess
from threading import Thread
import time


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def require(condition, message):
    if not condition:
        raise ValueError(message)


@contextmanager
def running(binary, stage, *args):
    # A forced shutdown must leave even server scratch files in the test workspace.
    scratch = stage / "scratch"
    scratch.mkdir(exist_ok=True)
    env = {**os.environ, "TMPDIR": str(scratch), "TEMP": str(scratch), "TMP": str(scratch)}
    with subprocess.Popen([binary, *args], cwd=stage, env=env, stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as process:
        output = Queue(maxsize=1)

        def read_lines():
            while line := process.stdout.readline():
                output.put(line)
            output.put(None)

        reader = Thread(target=read_lines, daemon=True)
        reader.start()

        def receive():
            try:
                line = output.get(timeout=15)
            except Empty as err:
                raise ValueError("packaged process did not answer") from err
            require(line is not None, "packaged process exited before answering")
            return line

        try:
            yield process, receive
        finally:
            process.stdin.close()
            try:
                process.wait(timeout=1)
            except subprocess.TimeoutExpired:
                process.terminate()
                try:
                    process.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=3)
            # Drain any final output to release the reader on error as well as success.
            while reader.is_alive():
                try:
                    output.get(timeout=0.1)
                except Empty:
                    pass
            reader.join()


def wait_job(status):
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        job = status()
        if job["state"] == "completed":
            return job
        require(job["state"] not in {"failed", "canceled"}, "packaged conversion did not succeed")
        time.sleep(0.05)
    raise ValueError("packaged job did not complete")


def web(binary, stage, source, expected, version, *, studio=False):
    token_file = stage / ("studio.token" if studio else "server.token")
    with running(binary, stage, "studio" if studio else "serve", "--listen", "127.0.0.1:0",
                 "--token-file", str(token_file)) as (_, receive):
        url = receive().decode("ascii").strip()
        address = re.fullmatch(r"http://127\.0\.0\.1:(\d+)", url)
        require(address is not None, "packaged HTTP listener did not advertise loopback")
        if os.name != "nt":
            require(stat.S_IMODE(token_file.stat().st_mode) == 0o600, "bearer token permissions must be private")
        token = token_file.read_text(encoding="ascii").strip()
        require(len(token) >= 32, "packaged HTTP bearer credential was not generated")

        def call(method, path, status, body=None, mime="", authorized=True):
            conn = http.client.HTTPConnection("127.0.0.1", int(address[1]), timeout=10)
            headers = {"Authorization": "Bearer " + token} if authorized else {}
            if mime:
                headers["Content-Type"] = mime
            try:
                conn.request(method, path, body=body, headers=headers)
                res = conn.getresponse()
                require(res.status == status, f"{method} {path.partition('?')[0]} returned {res.status}, expected {status}")
                return res.read(), dict((name.lower(), val) for name, val in res.getheaders())
            finally:
                conn.close()

        if studio:
            page, headers = call("GET", "/", 200, authorized=False)
            require(b"FumiLoom" in page and "text/html" in headers.get("content-type", ""),
                    "embedded Studio entry page missing")
            assets = re.findall(rb'(?:src|href)="(/[^"]+\.(?:js|css))"', page)
            require(any(path.endswith(b".js") for path in assets) and any(path.endswith(b".css") for path in assets),
                    "embedded Studio assets absent")
            for path in assets:
                body, _ = call("GET", path.decode("ascii"), 200, authorized=False)
                require(body, "Studio served an empty asset")
            return

        call("GET", "/v1/formats", 401, authorized=False)
        formats = json.loads(call("GET", "/v1/formats", 200)[0])
        require(len(formats["readers"]) == 8 and len(formats["writers"]) == 5, "REST format registry mismatch")
        info = json.loads(call("GET", "/v1/version", 200)[0])
        require(info["version"] == version, "REST version does not match packaged binary")
        options = b'{"from":"markdown","to":"epub","strict":true}'
        body = (b'--FumiLoom\r\nContent-Disposition: form-data; name="options"\r\n\r\n' + options +
                b'\r\n--FumiLoom\r\nContent-Disposition: form-data; name="manuscript"; filename="smoke.md"\r\n'
                b'Content-Type: application/octet-stream\r\n\r\n' + source + b'\r\n--FumiLoom--\r\n')
        job = json.loads(call("POST", "/v1/jobs", 202, body, "multipart/form-data; boundary=FumiLoom")[0])
        job = wait_job(lambda: json.loads(call("GET", "/v1/jobs/" + job["id"], 200)[0]))
        artifact = job["artifact"]
        book, headers = call("GET", "/v1/artifacts/" + artifact["id"], 200)
        require(book == expected and sha256(book) == artifact["sha256"] and len(book) == artifact["size"],
                "REST artifact differs from CLI smoke EPUB")
        require(headers.get("content-disposition", "").startswith("attachment"), "REST EPUB must be a download")
        digest = base64.b64encode(hashlib.sha256(book).digest()).decode("ascii")
        require(headers.get("content-digest") == f"sha-256=:{digest}:", "REST digest header does not match the EPUB")


def mcp(binary, stage, source, expected, version):
    source_root, output_root = stage / "input-root", stage / "output-root"
    source_root.mkdir()
    output_root.mkdir()
    (source_root / "smoke.md").write_bytes(source)
    with running(binary, stage, "mcp", "--input-root", str(source_root), "--output-root", str(output_root)) as (process, receive):
        next_id = 0

        def send(message):
            process.stdin.write(json.dumps({"jsonrpc": "2.0", **message}).encode() + b"\n")
            process.stdin.flush()

        def request(method, params=None):
            nonlocal next_id
            next_id += 1
            send({"id": next_id, "method": method, "params": params or {}})
            result = json.loads(receive())
            require(result.get("jsonrpc") == "2.0" and result.get("id") == next_id
                    and "result" in result, "unexpected MCP response to " + method)
            return result["result"]

        def tool(name, arguments):
            result = request("tools/call", {"name": name, "arguments": arguments})
            require(not result.get("isError") and "structuredContent" in result, "MCP tool failed: " + name)
            return result["structuredContent"]

        init = request("initialize", {"protocolVersion": "2025-11-25", "capabilities": {},
                                      "clientInfo": {"name": "fumiloom-package-smoke", "version": "1"}})
        require(init["protocolVersion"] == "2025-11-25" and init["serverInfo"]["version"] == version,
                "MCP version does not match packaged binary")
        send({"method": "notifications/initialized"})
        listed = {item["name"] for item in request("tools/list")["tools"]}
        require({"convert_document", "get_job_status", "get_artifact"} <= listed, "MCP tools missing")
        job = tool("convert_document", {"input": "smoke.md", "options": {"from": "markdown", "to": "epub", "strict": True}})
        job = wait_job(lambda: tool("get_job_status", {"id": job["id"]}))
        result = tool("get_artifact", {"id": job["artifact"]["id"]})
        path = result["path"]
        require(path == Path(path).name and "/" not in path and "\\" not in path, "MCP download must be a basename")
        artifact = result["artifact"]
        book = (output_root / path).read_bytes()
        require(book == expected and sha256(book) == artifact["sha256"] and len(book) == artifact["size"],
                "MCP artifact differs from CLI smoke EPUB")
        process.stdin.close()
        require(process.wait(timeout=10) == 0, "MCP did not cleanly exit after EOF")


def smoke_ecosystem(binary, stage, source, expected, version):
    web(binary, stage, source, expected, version)
    web(binary, stage, source, expected, version, studio=True)
    mcp(binary, stage, source, expected, version)
    print("packaged CLI/REST/MCP EPUB bytes agree; Studio HTML, CSS and JavaScript served", flush=True)

"""Check FumiLoom's stdio server with the independently maintained Python MCP SDK."""
import argparse
import asyncio
import json
import os
import signal
import select
import subprocess
from hashlib import sha256
from importlib.metadata import version
from pathlib import Path
import tempfile
from zipfile import ZipFile

from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client


async def verify(binary, work):
    source = work / "input"
    output = work / "output"
    source.mkdir()
    output.mkdir()
    (source / "book.md").write_bytes("# 波止場\n\n潮を待つ。\n".encode())
    params = StdioServerParameters(command=str(binary), args=[
        "mcp", "--input-root", str(source), "--output-root", str(output),
    ])
    async with asyncio.timeout(20):
        async with stdio_client(params) as (read, write):
            async with ClientSession(read, write) as client:
                initialized = await client.initialize()
                assert initialized.protocolVersion == "2025-11-25"
                assert initialized.serverInfo.name == "FumiLoom"
                tools = {tool.name for tool in (await client.list_tools()).tools}
                assert len(tools) == 10 and "convert_document" in tools

                async def call(name, args=None):
                    result = await client.call_tool(name, args or {})
                    assert not result.isError, (name, result.structuredContent)
                    return result.structuredContent

                formats = await call("list_formats")
                assert len(formats["readers"]) == 8 and len(formats["writers"]) == 5
                inspection = await call("inspect_document", {
                    "input": "book.md", "options": {"from": "markdown"}, "limit": 1,
                })
                assert inspection["inspection"]["total"] == 2
                assert inspection["inspection"]["blocks"][0]["type"] == "heading"
                assert "港" not in str(inspection)
                job = await call("convert_document", {
                    "input": "book.md", "options": {"from": "markdown", "to": "epub"},
                })
                while job["state"] in ("queued", "running"):
                    await asyncio.sleep(0.01)
                    job = await call("get_job_status", {"id": job["id"]})
                assert job["state"] == "completed", job
                diagnostics = await call("get_diagnostics", {"id": job["id"]})
                assert diagnostics["total"] == 0
                artifact = await call("get_artifact", {"id": job["artifact"]["id"]})
                relative = Path(artifact["path"])
                assert relative.name == str(relative)
                epub = output / relative
                contents = epub.read_bytes()
                assert len(contents) == artifact["artifact"]["size"]
                assert sha256(contents).hexdigest() == artifact["artifact"]["sha256"]
                with ZipFile(epub) as book:
                    assert book.read("mimetype") == b"application/epub+zip"
                    assert any("潮を待つ。".encode() in book.read(name)
                               for name in book.namelist() if name.endswith(".xhtml"))
                repeat = await client.call_tool("get_artifact", {"id": job["artifact"]["id"]})
                assert repeat.isError and repeat.structuredContent["error_code"] == "conflict"
                print("MCP Python SDK", version("mcp"), "|", initialized.protocolVersion)
                print("10 tools; 8 readers; 5 writers; paged inspection; EPUB", len(contents),
                      "bytes; SHA-256", sha256(contents).hexdigest(), "; replacement refused")


def verify_unread_output(binary, work):
    proc = subprocess.Popen(
        [str(binary), "mcp", "--input-root", str(work / "input"),
         "--output-root", str(work / "output")],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    try:
        frames = [
            {"jsonrpc": "2.0", "method": "initialize", "id": 1, "params": {
                "protocolVersion": "2025-11-25", "capabilities": {},
                "clientInfo": {"name": "unread-output-test", "version": "1"},
            }},
            {"jsonrpc": "2.0", "method": "notifications/initialized"},
            *({"jsonrpc": "2.0", "method": "tools/list", "id": i}
              for i in range(2, 14)),
        ]
        try:
            proc.stdin.write("".join(json.dumps(f) + "\n" for f in frames).encode())
            proc.stdin.close()
        except BrokenPipeError:
            pass
        code = proc.wait(timeout=5)
        diagnostic = proc.stderr.read()
        assert code == 0 or (code == 1 and diagnostic.startswith(b"MCP stopped:")), diagnostic
        print("Native stdio process exited with an unread response pipe")
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()
        for stream in (proc.stdin, proc.stdout, proc.stderr):
            try:
                stream.close()
            except BrokenPipeError:
                pass


def verify_idle_signal(binary, work):
    if os.name != "posix":
        return
    with subprocess.Popen(
        [str(binary), "mcp", "--input-root", str(work / "input"),
         "--output-root", str(work / "output")],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    ) as proc:
        try:
            proc.stdin.write(b'{"jsonrpc":"2.0","method":"ping","id":17}\n')
            proc.stdin.flush()
            ready, _, _ = select.select([proc.stdout], [], [], 5)
            assert ready, "stdio ping did not return"
            reply = json.loads(proc.stdout.readline())
            assert reply["id"] == 17 and reply["result"] == {}
            proc.send_signal(signal.SIGINT)
            assert proc.wait(timeout=5) == 0
            print("Native stdio process handled SIGINT while the input pipe was kept open")
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()


def verify_closed_stdout(binary, work):
    if os.name != "posix":
        return
    staging = work / "staging"
    staging.mkdir()
    with subprocess.Popen(
        [str(binary), "mcp", "--input-root", str(work / "input"),
         "--output-root", str(work / "output")],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        env={**os.environ, "TMPDIR": str(staging)},
    ) as proc:
        try:
            proc.stdin.write(b'{"jsonrpc":"2.0","method":"ping","id":18}\n')
            proc.stdin.flush()
            ready, _, _ = select.select([proc.stdout], [], [], 5)
            assert ready, "stdio ping did not return"
            assert json.loads(proc.stdout.readline())["id"] == 18
            proc.stdout.close()
            proc.stdin.write(b'{"jsonrpc":"2.0","method":"ping","id":19}\n')
            proc.stdin.flush()
            code = proc.wait(timeout=5)
            assert code == 1, (code, proc.stderr.read())
            assert not list(staging.iterdir()), "MCP staging was retained after transport failure"
            print("Native stdio process released job storage after its output pipe closed")
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp:
        binary = args.binary.resolve()
        work = Path(temp)
        asyncio.run(verify(binary, work))
        verify_unread_output(binary, work)
        verify_idle_signal(binary, work)
        verify_closed_stdout(binary, work)


if __name__ == "__main__":
    main()

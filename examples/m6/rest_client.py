"""Upload one manuscript, wait for completion, and verify the downloaded artifact."""
import argparse
import base64
import hashlib
import json
from pathlib import Path
import time
import urllib.parse
import urllib.request
from uuid import uuid4


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Client:
    def __init__(self, url, token_file):
        parsed = urllib.parse.urlsplit(url)
        if (
            parsed.scheme != "http" or parsed.hostname not in ("127.0.0.1", "::1")
            or parsed.username is not None or parsed.path not in ("", "/")
            or parsed.query or parsed.fragment or parsed.port is None
        ):
            raise ValueError("expected a loopback HTTP origin")
        self.url = url.rstrip("/")
        self.token = token_file.read_text().strip()
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

    def request(self, path, method="GET", data=None, content_type=None):
        headers = {"Authorization": "Bearer " + self.token}
        if content_type:
            headers["Content-Type"] = content_type
        req = urllib.request.Request(self.url + path, data=data, method=method, headers=headers)
        return self.opener.open(req, timeout=30)

    def json(self, path, method="GET", data=None, content_type=None):
        with self.request(path, method, data, content_type) as response:
            return json.load(response)

    def upload(self, path, manuscript, options, assets=None, gaiji_map=None):
        boundary = uuid4().hex
        parts = [("options", None, json.dumps(options).encode()), ("manuscript", "manuscript", manuscript.read_bytes())]
        for name, asset in (assets or {}).items():
            if any(c in name for c in '\r\n"\\'):
                raise ValueError("invalid multipart field name")
            parts.append(("asset:" + name, "asset", asset.read_bytes()))
        if gaiji_map:
            parts.append(("gaiji_map", "map", gaiji_map.read_bytes()))
        body = bytearray()
        for name, filename, data in parts:
            body += f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"'.encode()
            if filename:
                body += f'; filename="{filename}"\r\nContent-Type: application/octet-stream'.encode()
            body += b"\r\n\r\n" + data + b"\r\n"
        body += f"--{boundary}--\r\n".encode()
        return self.json(path, "POST", bytes(body), "multipart/form-data; boundary=" + boundary)

    def wait(self, job_id):
        until = time.monotonic() + 130
        while time.monotonic() < until:
            job = self.json("/v1/jobs/" + job_id)
            if job["state"] not in ("queued", "running"):
                return job
            time.sleep(.02)
        raise TimeoutError("job did not reach a terminal state")

    def artifact(self, item):
        with self.request("/v1/artifacts/" + item["id"]) as response:
            if response.headers.get_content_disposition() != "attachment":
                raise ValueError("artifact was not an attachment")
            expected = "sha-256=:" + base64.b64encode(bytes.fromhex(item["sha256"])).decode() + ":"
            if response.headers.get("Content-Digest") != expected:
                raise ValueError("artifact digest does not agree with the HTTP response")
            if not 0 <= item["size"] <= 128 << 20:
                raise ValueError("unreasonable artifact size")
            payload = response.read(item["size"] + 1)
        if len(payload) != item["size"] or hashlib.sha256(payload).hexdigest() != item["sha256"]:
            raise ValueError("artifact does not match the reported size and SHA-256")
        return payload


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("token_file", type=Path)
    parser.add_argument("manuscript", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--from", dest="source", default="markdown")
    parser.add_argument("--to", default="epub")
    args = parser.parse_args()
    client = Client(args.url, args.token_file)
    job = client.upload("/v1/jobs", args.manuscript, {"from": args.source, "to": args.to})
    try:
        result = client.wait(job["id"])
        if result["state"] != "completed":
            raise SystemExit(f'conversion ended in {result["state"]}: {result.get("error_code", "")}')
        payload = client.artifact(result["artifact"])
        with args.output.open("xb") as output:
            output.write(payload)
        print(result["artifact"]["sha256"])
    finally:
        with client.request("/v1/jobs/" + job["id"], "DELETE"):
            pass


if __name__ == "__main__":
    main()

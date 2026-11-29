"""Build an unpublished candidate twice from separate checkouts and compiler caches."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile
from zipfile import ZIP_STORED, ZipFile, ZipInfo

sys.dont_write_bytecode = True
from m6_package_smoke import smoke_ecosystem

ROOT = Path(__file__).resolve().parents[1]
VERSION = "0.1.0-rc.2"
GO = "go1.26.11"
TARGETS = [f"{system}-{arch}" for system in ("linux", "darwin", "windows") for arch in ("amd64", "arm64")]
METADATA = {"sbom.spdx.json", "provenance.json", "THIRD_PARTY_NOTICES.txt", "GO-LICENSE.txt", "GO-PATENTS.txt", "UNICODE-LICENSE.txt"}


def digest(data):
    return hashlib.sha256(data).hexdigest()


def smoke(binary, stage, commit):
    def cli(*args):
        return subprocess.check_output([binary, *args], cwd=stage)

    if cli("version").decode().strip() != f"fumiloom {VERSION} {commit}":
        raise ValueError("candidate version or revision mismatch")
    if len(json.loads(cli("formats"))["readers"]) != 8:
        raise ValueError("candidate format registry mismatch")
    manuscript = "# 波止場\n\n潮を待つ。\n".encode()
    (stage / "smoke.md").write_bytes(manuscript)
    cli("convert", "smoke.md", "--from", "markdown", "--to", "epub", "--strict", "-o", "smoke.epub")
    with ZipFile(stage / "smoke.epub") as book:
        if book.read("mimetype") != b"application/epub+zip" or not any(
                "潮を待つ。".encode() in book.read(name) for name in book.namelist() if name.endswith(".xhtml")):
            raise ValueError("packaged CLI produced an incomplete book")
    smoke_ecosystem(binary, stage, manuscript, (stage / "smoke.epub").read_bytes(), VERSION)


def build(checkout, work, commit, target, env, native):
    goos, arch = target.split("-")
    settings = dict(env, GOOS=goos, GOARCH=arch)
    stage = work / target
    stage.mkdir()
    binary = stage / ("fumiloom.exe" if goos == "windows" else "fumiloom")
    ldflags = f"-buildid= -X main.releaseVersion={VERSION} -X main.sourceCommit={commit}"
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags", ldflags,
                    "-o", binary, "./cmd/fumiloom"], cwd=checkout, env=settings, check=True)
    shutil.copyfile(checkout / "LICENSE", stage / "LICENSE")
    shutil.copyfile(checkout / "docs/DISTRIBUTION.md", stage / "README.md")
    supply = [sys.executable, checkout / "scripts/m5_supply.py"]
    inputs = ["--binary", binary, "--goos", goos, "--goarch", arch, "--version", VERSION,
              "--commit", commit, "--stage", stage]
    for command in ("build", "verify"):
        subprocess.run(supply + [command] + inputs, cwd=checkout, env=settings, check=True)
    names = {binary.name, "LICENSE", "README.md"} | METADATA
    if {file.name for file in stage.iterdir()} != names:
        raise ValueError("unexpected distribution inventory")
    sums = {name: digest((stage / name).read_bytes()) for name in sorted(names)}
    (stage / "SHA256SUMS").write_bytes("".join(f"{sha}  {name}\n" for name, sha in sums.items()).encode())
    archive = work / f"fumiloom-{VERSION}-{target}.zip"
    with ZipFile(archive, "x", compression=ZIP_STORED) as package:
        for file in sorted(stage.iterdir(), key=lambda entry: entry.name):
            info = ZipInfo(file.name, date_time=(1980, 1, 1, 0, 0, 0))
            info.create_system = 3
            mode = 0o755 if file == binary else 0o644
            info.external_attr = (stat.S_IFREG | mode) << 16
            package.writestr(info, file.read_bytes())
    with ZipFile(archive) as package:
        if package.namelist() != sorted(names | {"SHA256SUMS"}):
            raise ValueError("archive members are out of canonical order")
        if package.testzip() or any(digest(package.read(name)) != sha for name, sha in sums.items()):
            raise ValueError("archive contents disagree with stage")
        if native:
            smoke_dir = work / f"smoke-{target}"
            smoke_dir.mkdir()
            exe = Path(package.extract(binary.name, smoke_dir))
            exe.chmod(0o755)
            smoke(exe, smoke_dir, commit)
    return archive, sums[binary.name]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, type=Path, help="new directory for verified candidates")
    parser.add_argument("--target", action="append", choices=TARGETS)
    parser.add_argument("--require-native", action="store_true")
    args = parser.parse_args()
    targets = args.target or TARGETS
    env = dict(os.environ, GOTOOLCHAIN=GO, CGO_ENABLED="0", GOWORK="off", GOENV="off", GOFLAGS="",
               GOAMD64="v1", GOARM64="v8.0", GOEXPERIMENT="", GODEBUG="", GOPROXY="off", GOSUMDB="sum.golang.org")
    info = json.loads(subprocess.check_output(["go", "env", "-json", "GOVERSION", "GOHOSTOS", "GOHOSTARCH"], env=env))
    host = info["GOHOSTOS"] + "-" + info["GOHOSTARCH"]
    if info["GOVERSION"] != GO or (args.require_native and targets != [host]):
        raise ValueError(f"toolchain or requested native target mismatch: {info}")
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    env["SOURCE_DATE_EPOCH"] = subprocess.check_output(
        ["git", "show", "-s", "--format=%ct", commit], cwd=ROOT, text=True).strip()
    output = args.output.resolve()
    if output.exists():
        raise ValueError("output directory already exists")
    with tempfile.TemporaryDirectory() as tmp:
        rows = {}
        for attempt in ("first", "second"):
            work = Path(tmp).resolve() / attempt
            checkout = work / "source"
            work.mkdir()
            subprocess.run(["git", "clone", "-q", "--no-checkout", "--", ROOT, checkout], check=True)
            subprocess.run(["git", "-c", "core.autocrlf=false", "checkout", "-q", "--detach", commit],
                           cwd=checkout, check=True)
            env["GOCACHE"] = str(work / "gocache")
            for target in targets:
                archive, binary_sha = build(checkout, work, commit, target, env, target == host)
                row = (binary_sha, digest(archive.read_bytes()))
                if attempt == "first":
                    rows[target] = row
                elif rows[target] != row:
                    raise ValueError(f"non-reproducible binary or archive: {target}")
                print(attempt, target, "binary", row[0], "zip", row[1],
                      "native smoke passed" if target == host else "cross build", flush=True)
        output.mkdir(parents=True)
        sums = []
        for archive in sorted(work.glob("*.zip")):
            shutil.copyfile(archive, output / archive.name)
            sums.append(f"{digest(archive.read_bytes())}  {archive.name}\n")
        (output / "SHA256SUMS").write_bytes("".join(sums).encode())
        statement = {"version": VERSION, "commit": commit, "toolchain": GO,
                     "targets": {t: {"binarySHA256": b, "archiveSHA256": a} for t, (b, a) in rows.items()}}
        (output / "candidate.json").write_bytes((json.dumps(statement, indent=2, sort_keys=True) + "\n").encode())
        print("reproduced", len(rows), "candidate(s) from", commit, flush=True)


if __name__ == "__main__":
    main()

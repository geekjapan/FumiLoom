"""Generate or independently recompute the candidate's offline supply-chain metadata."""
import argparse
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
MODULE = "github.com/geekjapan/FumiLoom"
REPO = "https://" + MODULE
TOOLCHAIN = "go1.26.11"
TABLES = {
    "internal/decode/shift_jis.bin": "SHIFTJIS.TXT v2.0",
    "internal/decode/cp932.bin": "CP932.TXT v2.01",
    "internal/grapheme/han.bin": "Unicode 17.0.0",
    "internal/grapheme/ivs.bin": "IVD 2026-08-03",
    "internal/grapheme/nfc-name.bin": "Unicode 17.0.0",
    "internal/grapheme/properties.bin": "Unicode 17.0.0",
}
STUDIO = {"internal/studio/index.html", "internal/studio/studio.css", "internal/studio/studio.js"}
LICENSES = {
    "LICENSE": "7c2ef7f0ab04a72b051afa18b61418294c5ad190742c627a3a9f276efe2dbfaa",
    "GO-LICENSE.txt": "911f8f5782931320f5b8d1160a76365b83aea6447ee6c04fa6d5591467db9dad",
    "GO-PATENTS.txt": "96f408bfae65bf137fc2525d3ecb030271c50c1e90799f87abf8846d8dd505cc",
    "UNICODE-LICENSE.txt": "e7a93b009565cfce55919a381437ac4db883e9da2126fa28b91d12732bc53d96",
}
TOOLS = {
    "honnef.co/go/tools/cmd/staticcheck@v0.8.2": "h1:+jPbCzuYxYrcoOvCecYUFDj+XJQRmzIhJmlbpps21Zk=",
    "golang.org/x/vuln/cmd/govulncheck@v1.10.0": "h1:W/Im35AGknunDiqBysVe9VoMfaeTJE7lptrD+1s//aE=",
}


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def encode(value):
    return (json.dumps(value, sort_keys=True, indent=2, ensure_ascii=False) + "\n").encode()


def go(*args, env=None):
    return subprocess.check_output(["go", *args], cwd=ROOT, text=True, env={
        **os.environ, "GOTOOLCHAIN": TOOLCHAIN, "GOWORK": "off", "GOENV": "off",
        "GOFLAGS": "", **(env or {}),
    }).strip()


def audit():
    require(go("list", "-mod=readonly", "-m", "all") == MODULE, "unapproved product module")
    for folder in ("decode", "grapheme"):
        subprocess.run([sys.executable, ROOT / "internal" / folder / "tables.py"], check=True)
    goroot = Path(go("env", "GOROOT"))
    licenses = {
        "LICENSE": ROOT / "LICENSE", "GO-LICENSE.txt": goroot / "LICENSE",
        "GO-PATENTS.txt": goroot / "PATENTS",
        "UNICODE-LICENSE.txt": ROOT / "internal/decode/UNICODE-LICENSE.txt",
    }
    for name, path in licenses.items():
        require(digest(path.read_bytes()) == LICENSES[name], "unreviewed license: " + name)
    return licenses


def package(key, name, version, location, license_id, copyright_notice, checksum=None):
    p = {"SPDXID": "SPDXRef-" + key, "name": name, "versionInfo": version,
         "downloadLocation": location, "filesAnalyzed": False, "licenseDeclared": license_id,
         "licenseConcluded": license_id, "copyrightText": copyright_notice}
    if checksum:
        p["checksums"] = [{"algorithm": "SHA256", "checksumValue": checksum}]
    return p


def metadata(args):
    licenses = audit()
    commit = args.commit
    require(re.fullmatch("[0-9a-f]{40}", commit), "expected a full source commit")
    epoch = subprocess.check_output(["git", "show", "-s", "--format=%ct", commit], cwd=ROOT, text=True)
    require(subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip() == commit,
            "metadata checkout must match requested commit")
    require(not subprocess.check_output(["git", "status", "--porcelain"], cwd=ROOT).strip(),
            "candidate provenance requires a clean source checkout")
    timestamp = datetime.datetime.fromtimestamp(int(epoch), datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    target = args.goos + "-" + args.goarch
    binary = args.binary.read_bytes()
    sha = digest(binary)
    info = go("version", "-m", str(args.binary.resolve())).splitlines()
    records = [line.strip().split("\t") for line in info[1:]]
    require(info[0].endswith(": " + TOOLCHAIN) and ["path", MODULE + "/cmd/fumiloom"] in records,
            "wrong compiler or executable")
    require(any(row[:2] == ["mod", MODULE] for row in records) and all(row[0] != "dep" for row in records),
            "unexpected linked module")
    for setting in ("GOOS=" + args.goos, "GOARCH=" + args.goarch, "CGO_ENABLED=0", "-trimpath=true"):
        require(["build", setting] in records, "binary metadata mismatch: " + setting)
    require(commit.encode() in binary and args.version.encode() in binary, "release identity absent from binary")
    env = {"GOOS": args.goos, "GOARCH": args.goarch, "CGO_ENABLED": "0"}
    imports = sorted(go("list", "-deps", "-f", "{{if .Standard}}{{.ImportPath}}{{end}}",
                        "./cmd/fumiloom", env=env).splitlines())
    embed = go("list", "-deps", "-f",
               "{{if and .EmbedFiles (not .Standard)}}{{.ImportPath}} {{join .EmbedFiles \" \"}}{{end}}",
               "./cmd/fumiloom", env=env)
    embedded = {f"{pkg.removeprefix(MODULE + '/')}/{file}"
                for line in embed.splitlines() for pkg, *files in [line.split()] for file in files}
    require(embedded == TABLES.keys() | STUDIO, "review new or missing embedded material")
    binary_name = "fumiloom.exe" if args.goos == "windows" else "fumiloom"
    packages = [package("Binary", binary_name, args.version, "NOASSERTION", "NOASSERTION",
                        "See LICENSE and THIRD_PARTY_NOTICES.txt", sha),
                package("Source", "FumiLoom", commit, REPO + "/tree/" + commit, "MIT", "Copyright (c) 2026 geekjapan"),
                package("Stdlib", "Go runtime and standard library", TOOLCHAIN, "https://go.dev/dl/",
                        "NOASSERTION", "The Go Authors and additional holders in THIRD_PARTY_NOTICES.txt"),
                package("Toolchain", "Go compiler and linker", TOOLCHAIN, "https://go.dev/dl/",
                        "NOASSERTION", "The Go Authors and contributors")]
    packages[2]["licenseDeclared"] = "BSD-3-Clause"
    packages[2]["comment"] = "Standard packages in the target build dependency graph: " + ", ".join(imports)
    links = [("SPDXRef-DOCUMENT", "DESCRIBES", "SPDXRef-Binary"),
             ("SPDXRef-Binary", "GENERATED_FROM", "SPDXRef-Source"),
             ("SPDXRef-Binary", "STATIC_LINK", "SPDXRef-Stdlib"),
             ("SPDXRef-Toolchain", "BUILD_TOOL_OF", "SPDXRef-Binary")]
    for path, version in TABLES.items():
        table = (ROOT / path).read_bytes()
        require(table in binary, "table bytes not present in binary: " + path)
        key = "Table-" + Path(path).stem.replace("_", "-")
        packages.append(package(key, path, version, REPO + "/blob/" + commit + "/" + path,
                                "Unicode-3.0", "Copyright Unicode, Inc.", digest(table)))
        links.append(("SPDXRef-Binary", "CONTAINS", "SPDXRef-" + key))
    for path in sorted(STUDIO):
        asset = (ROOT / path).read_bytes()
        require(asset in binary, "Studio asset bytes not present in binary: " + path)
        key = "Studio-" + Path(path).name.replace(".", "-")
        packages.append(package(key, path, commit, REPO + "/blob/" + commit + "/" + path,
                                "MIT", "Copyright (c) 2026 geekjapan", digest(asset)))
        links.append(("SPDXRef-Binary", "CONTAINS", "SPDXRef-" + key))
    sbom = {"SPDXID": "SPDXRef-DOCUMENT", "spdxVersion": "SPDX-2.3", "dataLicense": "CC0-1.0",
            "name": f"FumiLoom-{args.version}-{target}",
            "documentNamespace": REPO + "/sbom/" + commit + "/" + sha,
            "creationInfo": {"created": timestamp, "creators": ["Tool: FumiLoom-m5_supply"],
                             "comment": "Reproducible metadata timestamp uses the source commit."},
            "packages": packages, "relationships": [{"spdxElementId": a, "relationshipType": r,
                                                     "relatedSpdxElement": b} for a, r, b in links]}
    files = {name: path.read_bytes() for name, path in licenses.items() if name != "LICENSE"}
    files["THIRD_PARTY_NOTICES.txt"] = (ROOT / "THIRD_PARTY_NOTICES.txt").read_bytes()
    files["sbom.spdx.json"] = encode(sbom)
    manuals = {"LICENSE": ROOT / "LICENSE", "README.md": ROOT / "docs/DISTRIBUTION.md"}
    for name, path in manuals.items():
        require((args.stage / name).read_bytes() == path.read_bytes(), "packaged document mismatch: " + name)
    provenance = {"format": "fumiloom-build-record-v1", "source": REPO, "sourceCommit": commit,
                  "sourceDateEpoch": int(epoch), "version": args.version, "toolchain": TOOLCHAIN,
                  "target": target, "binary": {"name": binary_name, "sha256": sha},
                  "buildSettings": [row[1] for row in records if row[0] == "build"],
                  "buildRecipe": "scripts/m5_dist.py", "signed": False,
                  "embeddedMaterialsSHA256": {path: digest((ROOT / path).read_bytes()) for path in sorted(embedded)},
                  "materialsSHA256": {**{name: digest(path.read_bytes()) for name, path in manuals.items()},
                                      **{key: digest(data) for key, data in files.items()}}}
    files["provenance.json"] = encode(provenance)
    return files


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(required=True, dest="command")
    modes.add_parser("audit", help="check product modules, notices, tables and pinned development Go tools")
    for mode in ("build", "verify"):
        p = modes.add_parser(mode)
        for flag in ("binary", "stage"):
            p.add_argument("--" + flag, type=Path, required=True)
        for flag in ("version", "commit"):
            p.add_argument("--" + flag, required=True)
        p.add_argument("--goos", choices=("linux", "darwin", "windows"), required=True)
        p.add_argument("--goarch", choices=("amd64", "arm64"), required=True)
    args = parser.parse_args()
    if args.command == "audit":
        audit()
        commands = (ROOT / "scripts/verify.sh").read_text().splitlines()
        invoked = {line.split()[2] for line in commands if line.startswith("go run ")}
        require(invoked == TOOLS.keys(), "verification tool command differs from the reviewed checksum gate")
        for command, checksum in TOOLS.items():
            path, version = command.split("@")
            name = path.split("/cmd/")[0] + "@" + version
            module = json.loads(go("mod", "download", "-json", name))
            require(module.get("Sum") == checksum, "unreviewed verification tool: " + name)
        print("Product module, embedded tables, four license hashes and two development tool sums verified")
        return
    for name, data in metadata(args).items():
        path = args.stage / name
        if args.command == "build":
            path.write_bytes(data)
        else:
            require(path.read_bytes() == data, "distribution metadata mismatch: " + name)
    print(f"{args.command} {args.goos}/{args.goarch}: executable, embedded Unicode and Studio assets, SBOM and unsigned build record")


if __name__ == "__main__":
    main()

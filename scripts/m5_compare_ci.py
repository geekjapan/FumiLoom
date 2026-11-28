"""Compare six locally built candidate ZIPs with the completed native verification jobs."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
from zipfile import ZipFile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("run", type=int)
    args = parser.parse_args()
    candidate = json.loads((args.candidate / "candidate.json").read_bytes())
    repo = "geekjapan/FumiLoom"
    run = json.loads(subprocess.check_output(["gh", "run", "view", str(args.run), "--repo", repo,
                    "--json", "headSha,name,conclusion,jobs,url"]))
    if run["headSha"] != candidate["commit"] or run["name"] != "Unpublished candidate" or run["conclusion"] != "success":
        raise ValueError("expected a successful candidate workflow for this commit")
    observed = {}
    for job in run["jobs"]:
        if job["conclusion"] != "success":
            raise ValueError("native job incomplete")
        logs = subprocess.check_output(["gh", "api", "--allow-escape-sequences",
                                        f"repos/{repo}/actions/jobs/{job['databaseId']}/logs"]).decode(errors="replace")
        matches = re.findall(r"(first|second) ([a-z]+-(?:amd64|arm64)) binary ([0-9a-f]{64}) zip ([0-9a-f]{64}) native smoke passed", logs)
        if len(matches) != 2 or [m[0] for m in matches] != ["first", "second"] or matches[0][1:] != matches[1][1:]:
            raise ValueError("native reproducibility or smoke evidence missing")
        _, target, binary_sha, archive_sha = matches[1]
        hashes = {"binarySHA256": binary_sha, "archiveSHA256": archive_sha}
        archive = args.candidate / f"fumiloom-{candidate['version']}-{target}.zip"
        if target in observed or candidate["targets"].get(target) != hashes or hashlib.sha256(archive.read_bytes()).hexdigest() != archive_sha:
            raise ValueError(f"{target} candidate differs from native builds")
        with ZipFile(archive) as z:
            contents = z.read("fumiloom.exe" if target.startswith("windows-") else "fumiloom")
            if hashlib.sha256(contents).hexdigest() != binary_sha:
                raise ValueError(f"{target} packaged executable differs from native builds")
        observed[target] = {**hashes, "nativeJob": job["url"], "sizeBytes": archive.stat().st_size}
    if len(observed) != 6 or observed.keys() != candidate["targets"].keys():
        raise ValueError("missing target")
    print(json.dumps({"commit": candidate["commit"], "workflow": run["url"], "version": candidate["version"],
                      "targets": observed}, indent=2, sort_keys=True))


if __name__ == "__main__":
    main()

"""Verify bundled mappings, or reproduce them from pinned local Unicode data files."""

from argparse import ArgumentParser
from hashlib import sha256
from pathlib import Path

ROOT = Path(__file__).resolve().parent
TABLES = [
    ("SHIFTJIS.TXT", "52d6467329db0753c4a658591a3b2b2efdf9bef39ea11d6d1c0c4187917a2368",
     "shift_jis.bin", "75f85096d2cc02a52437dcb2df89016c7f3508cc0934bc110ff5b97a7fa0b657"),
    ("CP932.TXT", "c9bc0b0cd42e0fbcb82a09635bb5abed86afbdd4abc9e76fa5716638217cb59f",
     "cp932.bin", "2b23245289bc81626223cf34f8f703d93b9597a8a6625525b96cc7ac8a5f21a8"),
]


def check(data, digest, name):
    if sha256(data).hexdigest() != digest:
        raise SystemExit(f"SHA-256 mismatch: {name}")


def compile_table(raw):
    mapping = {}
    for line in raw.decode("utf-8").splitlines():
        fields = line.partition("#")[0].split()
        if len(fields) == 2:
            code, scalar = (int(field, 16) for field in fields)
            mapping[code] = scalar
    leads = [*range(0x81, 0xa0), *range(0xe0, 0xfd)]
    trails = [*range(0x40, 0x7f), *range(0x80, 0xfd)]
    return b"".join(mapping.get((lead << 8) | trail, 0).to_bytes(2, "big")
                    for lead in leads for trail in trails)


if __name__ == "__main__":
    parser = ArgumentParser(description=__doc__)
    parser.add_argument("--rebuild-from", type=Path, metavar="DIRECTORY")
    args = parser.parse_args()
    license_file = ROOT / "UNICODE-LICENSE.txt"
    check(license_file.read_bytes(), "e7a93b009565cfce55919a381437ac4db883e9da2126fa28b91d12732bc53d96",
          license_file)
    for source, source_hash, name, digest in TABLES:
        if args.rebuild_from:
            raw = (args.rebuild_from / source).read_bytes()
            check(raw, source_hash, source)
            data = compile_table(raw)
            check(data, digest, name)
            (ROOT / name).write_bytes(data)
        else:
            check((ROOT / name).read_bytes(), digest, name)

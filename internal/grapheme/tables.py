"""Verify bundled Unicode tables offline or regenerate them from pinned local files."""
import argparse
from hashlib import sha256
from itertools import groupby
from pathlib import Path
import struct

ROOT = Path(__file__).resolve().parent
SOURCES = {
    "Scripts.txt": "9f5e50d3abaee7d6ce09480f325c706f485ae3240912527e651954d2d6b035bf",
    "GraphemeBreakProperty.txt": "d6b51d1d2ae5c33b451b7ed994b48f1f4dc62b2272a5831e7fd418514a6bae89",
    "emoji-data.txt": "2cb2bb9455cda83e8481541ecf5b6dfda66a3bb89efa3fa7c5297eccf607b72b",
    "DerivedCoreProperties.txt": "24c7fed1195c482faaefd5c1e7eb821c5ee1fb6de07ecdbaa64b56a99da22c08",
    "PropList.txt": "130dcddcaadaf071008bdfce1e7743e04fdfbc910886f017d9f9ac931d8c64dd",
    "DerivedNormalizationProps.txt": "71fd6a206a2c0cdd41feb6b7f656aa31091db45e9cedc926985d718397f9e488",
    "IVD_Sequences.txt": "2b466659c2bfde1c52e60bd9fc883ab14dfa5c583df024b80352420265d2cd87",
    "GraphemeBreakTest.txt": "e2d134d2c52919bace503ebb6a551c1855fe1a1faec18478c78fff254a1793ec",
}
OUTPUTS = {
    "nfc-name.bin": "3eac5e1f3d068bbca9d2649b0377c5a34d1f60b71dc3f43dea86243018db177c",
    "han.bin": "2eff84e40272c0b437a61db3d2f96fcea1b875feab1bfcb2da9c035d50f4fa99",
    "properties.bin": "1d0b56a4b4c9dcbbf0e6226a06cdd51ab04828ebef483fd2a20561f2b982b107",
    "ivs.bin": "f2e833437e99747dbff248aa5ce7d4046895be5817d336fd9acdf28d946f29c7",
    "testdata/GraphemeBreakTest.txt": SOURCES["GraphemeBreakTest.txt"],
}
GCB = "Other CR LF Control L V T LV LVT Extend ZWJ SpacingMark Prepend Regional_Indicator".split()


def checked(raw, digest, name):
    if sha256(raw).hexdigest() != digest:
        raise SystemExit(f"SHA-256 mismatch: {name}")
    return raw


def records(raw):
    for line in raw.decode().splitlines():
        line = line.partition("#")[0].strip()
        if line:
            yield [part.strip() for part in line.split(";")]


def nfc_name_table(source):
    values = bytearray(0x110000)
    for line in source["Scripts.txt"].decode().splitlines():
        row, _, note = line.partition("#")
        if row.strip() and note.split()[0] in ("Mn", "Mc", "Me"):
            bounds = [int(x, 16) for x in row.split(";")[0].strip().split("..")]
            values[bounds[0]:bounds[-1] + 1] = bytes([1]) * (bounds[-1] - bounds[0] + 1)
    for field, *props in records(source["DerivedNormalizationProps.txt"]):
        if props in (["NFC_QC", "N"], ["NFC_QC", "M"]):
            bounds = [int(x, 16) for x in field.split("..")]
            values[bounds[0]:bounds[-1] + 1] = bytes([2]) * (bounds[-1] - bounds[0] + 1)
    return range_table(values)


def range_table(values):
    ranges = bytearray()
    end = -1
    for bits, group in groupby(values):
        end += sum(1 for _ in group)
        ranges.extend(struct.pack(">IB", end, bits))
    return ranges


def compile_tables(directory):
    source = {name: checked((directory / name).read_bytes(), digest, name)
              for name, digest in SOURCES.items()}
    props = bytearray(0x110000)
    for name in ("GraphemeBreakProperty.txt", "emoji-data.txt", "DerivedCoreProperties.txt",
                 "PropList.txt", "DerivedNormalizationProps.txt"):
        for field, *values in records(source[name]):
            if name == "GraphemeBreakProperty.txt":
                bits = GCB.index(values[0])
            elif values == ["Extended_Pictographic"]:
                bits = 16
            elif values[0] == "InCB":
                bits = ["None", "Consonant", "Extend", "Linker"].index(values[1]) << 5
            elif values == ["Ideographic"]:
                bits = 128
            elif values == ["NFKD_QC", "N"]:
                bits = -128
            else:
                continue
            bounds = [int(x, 16) for x in field.split("..")]
            for i in range(bounds[0], bounds[-1] + 1):
                if bits < 0:
                    props[i] &= ~128
                else:
                    props[i] |= bits

    keys = set()
    for field, *_ in records(source["IVD_Sequences.txt"]):
        base, selector = (int(cp, 16) for cp in field.split())
        if not props[base] & 128 or not 0xE0100 <= selector <= 0xE01EF:
            raise ValueError(f"Invalid IVS in source: {field}")
        keys.add(base << 8 | (selector - 0xE0100))
    han = bytearray()
    for field, script in records(source["Scripts.txt"]):
        if script == "Han":
            bounds = [int(x, 16) for x in field.split("..")]
            han.extend(struct.pack(">II", bounds[0], bounds[-1]))
    return {"nfc-name.bin": nfc_name_table(source), "han.bin": han, "properties.bin": range_table(props), "ivs.bin": b"".join(struct.pack(">I", k) for k in sorted(keys)),
            "testdata/GraphemeBreakTest.txt": source["GraphemeBreakTest.txt"]}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--rebuild-from", type=Path)
    directory = parser.parse_args().rebuild_from
    outputs = compile_tables(directory) if directory else {}
    for name, digest in OUTPUTS.items():
        data = outputs[name] if directory else (ROOT / name).read_bytes()
        checked(data, digest, name)
        if directory:
            (ROOT / name).write_bytes(data)

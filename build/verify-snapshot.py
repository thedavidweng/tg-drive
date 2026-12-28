#!/usr/bin/env python3
"""Check all seven GoReleaser snapshot outputs from their binary headers."""

import argparse
import struct
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def unpack(fmt, data, offset):
    require(0 <= offset <= len(data) - struct.calcsize(fmt), "truncated header")
    return struct.unpack_from(fmt, data, offset)


def check_elf(data, machine):
    require(len(data) >= 64, "truncated ELF64 header")
    require(data[:7] == b"\x7fELF\x02\x01\x01", "expected 64-bit little-endian ELF")
    kind, actual = unpack("<HH", data, 16)
    require(kind in (2, 3) and actual == machine, "incorrect ELF type or machine")


def check_pe(data, machine):
    require(data[:2] == b"MZ", "expected DOS header")
    offset, = unpack("<I", data, 0x3C)
    require(offset >= 64 and data[offset:offset + 4] == b"PE\x00\x00", "expected PE header")
    actual, _, _, _, _, optional_size, flags = unpack("<HHIIIHH", data, offset + 4)
    require(actual == machine and flags & 2 and not flags & 0x2000, "incorrect PE machine or type")
    require(optional_size >= 112 and offset + 24 + optional_size <= len(data), "truncated PE optional header")
    magic, = unpack("<H", data, offset + 24)
    require(magic == 0x20B, "expected PE32+ executable")


def check_macho(data, cpu):
    require(len(data) >= 32, "truncated Mach-O64 header")
    magic, actual, _, kind = unpack("<IIII", data, 0)
    require(magic == 0xFEEDFACF and actual == cpu and kind == 2, "incorrect 64-bit Mach-O executable")


def check_universal(data, thin):
    magic, count = unpack(">II", data, 0)
    require(magic == 0xCAFEBABE and count == len(thin) == 2, "expected two-slice fat Mach-O")
    seen = set()
    regions = []
    for i in range(count):
        cpu, subtype, offset, size, alignment = unpack(">IIIII", data, 8 + i * 20)
        require(cpu in thin and cpu not in seen, "unknown or repeated fat CPU")
        original = thin[cpu]
        require(0 <= alignment <= 31 and offset >= 8 + count * 20, "invalid fat alignment/header overlap")
        require(offset % (1 << alignment) == 0 and size == len(original), "invalid fat slice alignment/size")
        require(offset + size <= len(data), "fat slice outside file")
        require(all(offset + size <= lo or offset >= hi for lo, hi in regions), "fat slices overlap")
        require(subtype == unpack("<I", original, 8)[0], "incorrect fat CPU subtype")
        require(memoryview(data)[offset:offset + size] == original, "fat slice differs from verified thin binary")
        seen.add(cpu)
        regions.append((offset, offset + size))
    require(seen == set(thin), "missing fat slice")


def read(path):
    require(path.is_file() and not path.is_symlink(), f"missing or non-regular binary: {path}")
    return path.read_bytes()


def verify(dist):
    thin = {}
    for arch, suffix, elf, pe, macho in (
        ("amd64", "v1", 0x3E, 0x8664, 0x01000007),
        ("arm64", "v8.0", 0xB7, 0xAA64, 0x0100000C),
    ):
        for system, name, check, machine in (
            ("linux", "td", check_elf, elf),
            ("windows", "td.exe", check_pe, pe),
            ("darwin", "td", check_macho, macho),
        ):
            path = dist / f"td_{system}_{arch}_{suffix}" / name
            try:
                data = read(path)
                check(data, machine)
            except ValueError as exc:
                raise ValueError(f"{path}: {exc}") from exc
            if system == "darwin":
                thin[machine] = data
            print(f"Verified {system}/{arch}: {path.name} ({len(data)} bytes)")
    path = dist / "td_darwin_all" / "td"
    try:
        data = read(path)
        check_universal(data, thin)
    except ValueError as exc:
        raise ValueError(f"{path}: {exc}") from exc
    print(f"Verified darwin/universal: two exact thin slices ({len(data)} bytes)")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dist", type=Path)
    args = parser.parse_args()
    try:
        verify(args.dist)
    except (OSError, ValueError) as exc:
        raise SystemExit(str(exc)) from exc


if __name__ == "__main__":
    main()

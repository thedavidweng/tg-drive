#!/usr/bin/env python3
"""Regression fixtures for the snapshot verifier; no real executable is run."""

import io
import runpy
import struct
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import patch

main = runpy.run_path(str(Path(__file__).with_name("verify-snapshot.py")))["main"]

AMD64 = 0x01000007
ARM64 = 0x0100000C


def elf(machine):
    data = bytearray(64)
    data[:7] = b"\x7fELF\x02\x01\x01"
    struct.pack_into("<HH", data, 16, 2, machine)
    return bytes(data)


def pe(machine, optional_size=112):
    offset = 64
    data = bytearray(offset + 24 + optional_size)
    data[:2] = b"MZ"
    struct.pack_into("<I", data, 0x3C, offset)
    data[offset:offset + 4] = b"PE\x00\x00"
    struct.pack_into("<HHIIIHH", data, offset + 4, machine, 1, 0, 0, 0, optional_size, 2)
    struct.pack_into("<H", data, offset + 24, 0x20B)
    return bytes(data)


def macho(cpu, subtype):
    return struct.pack("<IIIIIIII", 0xFEEDFACF, cpu, subtype, 2, 0, 0, 0, 0)


def universal(amd64, arm64):
    data = bytearray(128 + len(arm64))
    struct.pack_into(">II", data, 0, 0xCAFEBABE, 2)
    struct.pack_into(">IIIII", data, 8, AMD64, 3, 64, len(amd64), 6)
    struct.pack_into(">IIIII", data, 28, ARM64, 0, 128, len(arm64), 6)
    data[64:64 + len(amd64)] = amd64
    data[128:] = arm64
    return bytes(data)


class SnapshotVerifierTest(unittest.TestCase):
    def setUp(self):
        self.dist = Path("dist")
        self.amd64 = macho(AMD64, 3)
        self.arm64 = macho(ARM64, 0)
        self.files = {
            self.dist / "td_linux_amd64_v1/td": elf(0x3E),
            self.dist / "td_linux_arm64_v8.0/td": elf(0xB7),
            self.dist / "td_windows_amd64_v1/td.exe": pe(0x8664),
            self.dist / "td_windows_arm64_v8.0/td.exe": pe(0xAA64),
            self.dist / "td_darwin_amd64_v1/td": self.amd64,
            self.dist / "td_darwin_arm64_v8.0/td": self.arm64,
            self.dist / "td_darwin_all/td": universal(self.amd64, self.arm64),
        }

    def run_cli(self):
        output = io.StringIO()
        with patch.dict(main.__globals__, {"read": self.files.__getitem__}):
            with patch("sys.argv", ["verify-snapshot.py", str(self.dist)]), redirect_stdout(output):
                main()
        return output.getvalue()

    def test_complete_fixed_headers_and_exact_universal_slices(self):
        lines = self.run_cli().splitlines()
        self.assertEqual(len(lines), 7)
        self.assertIn("Verified darwin/universal: two exact thin slices", lines[-1])

    def test_truncated_elf64_header(self):
        for size in (20, 63):
            with self.subTest(size=size):
                self.files[self.dist / "td_linux_amd64_v1/td"] = elf(0x3E)[:size]
                with self.assertRaisesRegex(SystemExit, "truncated ELF64 header"):
                    self.run_cli()

    def test_short_pe32_plus_optional_header(self):
        for size in (2, 111):
            with self.subTest(size=size):
                self.files[self.dist / "td_windows_amd64_v1/td.exe"] = pe(0x8664, size)
                with self.assertRaisesRegex(SystemExit, "truncated PE optional header"):
                    self.run_cli()

    def test_declared_pe_optional_header_extends_beyond_file(self):
        self.files[self.dist / "td_windows_arm64_v8.0/td.exe"] = pe(0xAA64)[:-1]
        with self.assertRaisesRegex(SystemExit, "truncated PE optional header"):
            self.run_cli()

    def test_truncated_macho64_even_if_universal_matches(self):
        for size in (16, 31):
            with self.subTest(size=size):
                broken = self.amd64[:size]
                self.files[self.dist / "td_darwin_amd64_v1/td"] = broken
                self.files[self.dist / "td_darwin_all/td"] = universal(broken, self.arm64)
                with self.assertRaisesRegex(SystemExit, "truncated Mach-O64 header"):
                    self.run_cli()

    def test_universal_slice_differs_from_verified_thin(self):
        broken = self.amd64[:-1] + b"\x01"
        self.files[self.dist / "td_darwin_all/td"] = universal(broken, self.arm64)
        with self.assertRaisesRegex(SystemExit, "fat slice differs"):
            self.run_cli()

    def test_wrong_machine_types(self):
        for name, binary, message in (
            ("td_linux_amd64_v1/td", elf(0xB7), "incorrect ELF type or machine"),
            ("td_windows_amd64_v1/td.exe", pe(0xAA64), "incorrect PE machine or type"),
            ("td_darwin_amd64_v1/td", self.arm64, "incorrect 64-bit Mach-O executable"),
        ):
            with self.subTest(name=name):
                path = self.dist / name
                original = self.files[path]
                self.files[path] = binary
                try:
                    with self.assertRaisesRegex(SystemExit, message):
                        self.run_cli()
                finally:
                    self.files[path] = original


if __name__ == "__main__":
    unittest.main()

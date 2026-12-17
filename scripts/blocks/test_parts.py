#!/usr/bin/env python3
"""Tests for parts.py stub-registry checks. Run: python3 scripts/blocks/test_parts.py"""
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))


class StubRegistry(unittest.TestCase):
    def setUp(self):
        # parts.py finds data/ relative to itself, so work on a copy of scripts/ and data/.
        self.tmp = tempfile.mkdtemp()
        for d in ("scripts", "data", "reports"):
            if os.path.isdir(os.path.join(ROOT, d)):
                shutil.copytree(os.path.join(ROOT, d), os.path.join(self.tmp, d))
        self.stubs = os.path.join(self.tmp, "data", "stubs.tsv")
        self.tidb_rs = os.path.join(self.tmp, "tidb-rs")
        os.makedirs(os.path.join(self.tidb_rs, "crates"))

    def tearDown(self):
        shutil.rmtree(self.tmp)

    def parts(self, *args):
        return subprocess.run([sys.executable, os.path.join(self.tmp, "scripts", "blocks", "parts.py"), *args],
                              capture_output=True, text=True)

    def rows(self):
        with open(self.stubs, encoding="utf-8") as f:
            return f.read().splitlines()

    def write(self, lines):
        with open(self.stubs, "w", encoding="utf-8") as f:
            f.write("\n".join(lines) + "\n")

    def test_main_registry_passes(self):
        r = self.parts("check")
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)

    def test_empty_note_fails_check(self):
        lines = self.rows()
        f = lines[1].split("\t")
        f[4] = ""
        lines[1] = "\t".join(f)
        self.write(lines)
        r = self.parts("check")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("empty note", r.stdout + r.stderr)

    def test_duplicate_key_fails_check_and_scan_write(self):
        lines = self.rows()
        f = lines[1].split("\t")
        f[4] = f[4] + " (other side)"
        lines.insert(2, "\t".join(f))  # same key, different note, still sorted
        self.write(lines)
        r = self.parts("check")
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("duplicate row", r.stdout + r.stderr)
        before = self.rows()
        r = self.parts("scan", "--write", self.tidb_rs)
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("duplicate:", r.stdout)
        self.assertEqual(self.rows(), before, "scan --write must not rewrite the file")

    def test_scan_cfg_test_item_vs_inline_mod(self):
        # Match tidb-rs check_stub_ratchet.py: item-level `#[cfg(test)]` (use / `mod tests;`)
        # must not hide real stubs below it, whereas `#[cfg(test)] mod tests {` ends scanning.
        lib_dir = os.path.join(self.tidb_rs, "crates", "demo", "src")
        os.makedirs(lib_dir)
        with open(os.path.join(lib_dir, "lib.rs"), "w", encoding="utf-8") as f:
            f.write(
                "#[cfg(test)]\n"
                "mod tests;\n"
                "#[cfg(test)]\n"
                "use crate::fake::Stub;\n"
                "pub fn real_fn() -> Result<(), ()> {\n"
                "    Err(blocked(\"D07.1\", \"needed\"))\n"
                "}\n"
                "#[cfg(test)]\n"
                "mod tests {\n"
                "    fn test_only() { blocked(\"D06.5\", \"ignored in test mod\"); }\n"
                "}\n"
            )
        r = self.parts("scan", "--write", self.tidb_rs)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        rows = self.rows()
        self.assertEqual(rows[1:], ["crates/demo/src/lib.rs\treal_fn\tD07.1\ttemporary\t"])

    def test_scan_exc_alphanumeric_block_id(self):
        lib_dir = os.path.join(self.tidb_rs, "crates", "demo", "src")
        os.makedirs(lib_dir)
        with open(os.path.join(lib_dir, "lib.rs"), "w", encoding="utf-8") as f:
            f.write(
                "// glue: blocked-by:EXC.A3 (plan-cache exception A3)\n"
                "pub fn non_prep() -> Result<(), ()> {\n"
                "    Err(blocked(\"EXC.A3\", \"non-prepared plan cache\"))\n"
                "}\n"
            )
        r = self.parts("scan", "--write", self.tidb_rs)
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)
        self.assertEqual(self.rows()[1:], ["crates/demo/src/lib.rs\tnon_prep\tEXC.A3\ttemporary\t"])


if __name__ == "__main__":
    unittest.main()

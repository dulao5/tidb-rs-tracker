#!/usr/bin/env python3
"""Unit tests for scripts/blocks/check_blocks_done_converge.py."""

import os
import tempfile
import unittest

import check_blocks_done_converge as mod


class CheckBlocksDoneConvergeTest(unittest.TestCase):
    def _setup_fixture(self, func_rows, done_blocks, allow_rows, rs_files):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        data_dir = os.path.join(tmp.name, "data")
        rs_dir = os.path.join(tmp.name, "tidb-rs")
        os.makedirs(data_dir)
        os.makedirs(os.path.join(rs_dir, "crates"))

        with open(os.path.join(data_dir, "func_blocks.tsv"), "w", encoding="utf-8") as f:
            f.write("package\tfile\tsymbol\tstart_line\tblock\n")
            for row in func_rows:
                f.write("\t".join(row) + "\n")

        with open(os.path.join(data_dir, "blocks_done.tsv"), "w", encoding="utf-8") as f:
            f.write("block\tconverge\tevidence\n")
            for b in done_blocks:
                f.write(f"{b}\tdone\ttest\n")

        allow_path = os.path.join(data_dir, mod.ALLOWLIST_NAME)
        with open(allow_path, "w", encoding="utf-8") as f:
            f.write("\t".join(mod.ALLOWLIST_COLS) + "\n")
            for row in allow_rows:
                f.write("\t".join(row) + "\n")

        for rel, content in rs_files.items():
            full = os.path.join(rs_dir, "crates", rel)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "w", encoding="utf-8") as f:
                f.write(content)

        return data_dir, rs_dir, allow_path

    def test_clean_block_passes(self):
        data_dir, rs_dir, _ = self._setup_fixture(
            func_rows=[
                ("pkg/a", "pkg/a/a.go", "Foo", "10", "D01.1"),
                ("pkg/a", "pkg/a/a.go", "Bar", "20", "D01.1"),
                ("pkg/a", "pkg/a/a.go", "Baz", "30", "D01.1"),
            ],
            done_blocks=["D01.1"],
            allow_rows=[],
            rs_files={
                "a/src/lib.rs": (
                    "//! go-file: pkg/a/a.go\n"
                    "// go: Foo L1\n"
                    "fn foo() {}\n"
                    "// go-exception: EXC.A Bar (replaced)\n"
                    "// glue: stub of Baz, blocked-by:D02.1 (deferred)\n"
                    "fn baz() {}\n"
                )
            },
        )
        rc = mod.main(["--data-dir", data_dir, rs_dir])
        self.assertEqual(rc, 0)

    def test_unallowlisted_missing_header_or_func_or_own_stub_fails(self):
        # Missing //! go-file: header -> missing_files=1
        data_dir, rs_dir, _ = self._setup_fixture(
            func_rows=[("pkg/a", "pkg/a/a.go", "Foo", "10", "D03.2")],
            done_blocks=["D03.2"],
            allow_rows=[],
            rs_files={"a/src/lib.rs": "// go: Foo L1\nfn foo() {}\n"},
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)

        # Bad level -> not counted as ported -> missing_funcs=1
        data_dir, rs_dir, _ = self._setup_fixture(
            func_rows=[("pkg/a", "pkg/a/a.go", "Foo", "10", "D03.2")],
            done_blocks=["D03.2"],
            allow_rows=[],
            rs_files={
                "a/src/lib.rs": "//! go-file: pkg/a/a.go\n// go: Foo L2 missing parens\nfn foo() {}\n"
            },
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)

        # Own-block stub on a done block -> own_stubs=1
        data_dir, rs_dir, _ = self._setup_fixture(
            func_rows=[("pkg/a", "pkg/a/a.go", "Foo", "10", "D03.2")],
            done_blocks=["D03.2"],
            allow_rows=[],
            rs_files={
                "a/src/lib.rs": (
                    "//! go-file: pkg/a/a.go\n"
                    "// glue: stub of Foo, blocked-by:D03.2 (still stubbed)\n"
                    "fn foo() {}\n"
                )
            },
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)

    def test_allowlist_exact_match_regression_and_shrink(self):
        # Exact match passes
        data_dir, rs_dir, allow_path = self._setup_fixture(
            func_rows=[
                ("pkg/a", "pkg/a/a.go", "Foo", "10", "D01.1"),
                ("pkg/a", "pkg/a/a.go", "Bar", "20", "D01.1"),
            ],
            done_blocks=["D01.1"],
            allow_rows=[("D01.1", "0", "2", "0", "historical")],
            rs_files={"a/src/lib.rs": "//! go-file: pkg/a/a.go\n"},
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 0)

        # Regression (2 > 1) fails even with --shrink
        with open(allow_path, "w", encoding="utf-8") as f:
            f.write("\t".join(mod.ALLOWLIST_COLS) + "\nD01.1\t0\t1\t0\thistorical\n")
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)
        self.assertEqual(mod.main(["--data-dir", data_dir, "--shrink", rs_dir]), 1)

        # Improvement (1 < 2) fails without --shrink, passes with --shrink and lowers row
        with open(allow_path, "w", encoding="utf-8") as f:
            f.write("\t".join(mod.ALLOWLIST_COLS) + "\nD01.1\t0\t2\t0\thistorical\n")
        with open(os.path.join(rs_dir, "crates/a/src/lib.rs"), "w", encoding="utf-8") as f:
            f.write("//! go-file: pkg/a/a.go\n// go: Foo L1\nfn foo() {}\n")
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)
        self.assertEqual(mod.main(["--data-dir", data_dir, "--shrink", rs_dir]), 0)
        entries, errs = mod.load_allowlist(allow_path)
        self.assertEqual(errs, [])
        self.assertEqual(entries["D01.1"]["missing_funcs"], 1)

        # Fully fixed (0/0/0) fails without --shrink, removes row with --shrink
        with open(os.path.join(rs_dir, "crates/a/src/lib.rs"), "w", encoding="utf-8") as f:
            f.write("//! go-file: pkg/a/a.go\n// go: Foo L1\nfn foo() {}\n// go: Bar L1\nfn bar() {}\n")
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)
        self.assertEqual(mod.main(["--data-dir", data_dir, "--shrink", rs_dir]), 0)
        entries, errs = mod.load_allowlist(allow_path)
        self.assertEqual(errs, [])
        self.assertEqual(entries, {})

    def test_stale_allowlist_entry_fails(self):
        data_dir, rs_dir, _ = self._setup_fixture(
            func_rows=[("pkg/a", "pkg/a/a.go", "Foo", "10", "D01.1")],
            done_blocks=["D01.1"],
            allow_rows=[("D99.9", "1", "0", "0", "stale")],
            rs_files={"a/src/lib.rs": "//! go-file: pkg/a/a.go\n// go: Foo L1\nfn foo() {}\n"},
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)


if __name__ == "__main__":
    unittest.main()

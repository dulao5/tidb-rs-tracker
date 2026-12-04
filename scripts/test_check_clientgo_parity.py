#!/usr/bin/env python3
"""Unit tests for scripts/check_clientgo_parity.py."""

import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import check_clientgo_parity as mod


def write_tsv(path, rows):
    with open(path, "w", encoding="utf-8") as f:
        f.write("\t".join(mod.HEADER) + "\n")
        for r in rows:
            f.write("\t".join(r) + "\n")


class CheckClientgoParityTest(unittest.TestCase):
    def test_valid_rows_and_summary(self):
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "clientgo_funcs.tsv")
            rust_dir = os.path.join(d, "rust")
            os.makedirs(os.path.join(rust_dir, "src"), exist_ok=True)
            with open(os.path.join(rust_dir, "src", "backoff.rs"), "w") as f:
                f.write("// go: client-go retry.Backoffer.Fork L1\npub fn fork() {}\nline3\n")
            with open(os.path.join(rust_dir, "src", "pd.rs"), "w") as f:
                f.write("// go: pd/client pd.client.GetRegion L2\n// go: pd/client tso.Request.Wait L2\npub fn get_region() {}\n")
            write_tsv(p, [
                ["client-go", "config/retry", "config/retry/backoff.go", "Backoffer.Fork", "method",
                 "10", "20", "11", "yes", "mapped", "src/backoff.rs:2", "L1", "", "", "exact"],
                ["client-go", "internal/locate", "internal/locate/region_cache.go", "Foo", "func",
                 "1", "5", "5", "yes", "gap", "", "", "availability", "P1", "missing helper"],
                ["client-go", "internal/locate", "internal/locate/region_cache.go", "Bar", "func",
                 "10", "12", "3", "no", "X", "", "", "", "", "test-only helper"],
                ["client-go", "zfuture/pkg", "zfuture/pkg/future.go", "NewClient", "func",
                 "1", "10", "10", "no", "todo", "", "", "", "", ""],
                ["pd-client", ".", "client.go", "client.GetRegion", "method",
                 "865", "904", "40", "yes", "mapped", "src/pd.rs:3", "L2", "", "", "pd root"],
                ["pd-client", "clients/tso", "clients/tso/request.go", "Request.Wait", "method",
                 "71", "73", "3", "yes", "mapped", "src/pd.rs:3", "L2", "", "", "tso wait"],
            ])
            self.assertEqual(mod.check_tsv(p, rust_root=rust_dir), [])
            s = mod.format_summary(p)
            self.assertIn("`config/retry`", s)
            self.assertIn("100.0%", s)

    def test_check_rust_verifies_provenance_marker_and_fidelity(self):
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "clientgo_funcs.tsv")
            rust_dir = os.path.join(d, "rust")
            os.makedirs(os.path.join(rust_dir, "src"), exist_ok=True)
            with open(os.path.join(rust_dir, "src", "backoff.rs"), "w") as f:
                f.write("// go: client-go retry.Backoffer.Fork L2\npub fn fork() {}\npub fn other() {}\n")
            write_tsv(p, [
                ["client-go", "config/retry", "config/retry/backoff.go", "Backoffer.Fork", "method",
                 "10", "20", "11", "yes", "mapped", "src/backoff.rs:2", "L1", "", "", "exact"],
                ["client-go", "config/retry", "config/retry/backoff.go", "Backoffer.Other", "method",
                 "21", "30", "10", "yes", "mapped", "src/backoff.rs:3", "L2", "", "", "missing marker"],
            ])
            errs = mod.check_tsv(p, rust_root=rust_dir)
            self.assertEqual(len(errs), 2, errs)
            self.assertIn("fidelity mismatch", errs[0])
            self.assertIn("missing provenance marker", errs[1])

    def test_rejects_audited_todo_and_bare_write_path_x(self):
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "clientgo_funcs.tsv")
            write_tsv(p, [
                ["client-go", "config/retry", "config/retry/backoff.go", "A", "func",
                 "1", "2", "2", "yes", "todo", "", "", "", "", ""],
                ["client-go", "internal/locate", "internal/locate/region_cache.go", "B", "func",
                 "1", "2", "2", "yes", "X", "", "", "", "", "write path"],
            ])
            errs = mod.check_tsv(p)
            self.assertEqual(len(errs), 2, errs)
            self.assertIn("unmapped todo", errs[0])
            self.assertIn("write path", errs[1])

    def test_rejects_bad_rust_loc_and_missing_gap_fields(self):
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "clientgo_funcs.tsv")
            write_tsv(p, [
                ["client-go", "config/retry", "config/retry/backoff.go", "A", "func",
                 "1", "2", "2", "yes", "mapped", "badloc", "L9", "", "", ""],
                ["client-go", "config/retry", "config/retry/backoff.go", "B", "func",
                 "3", "4", "2", "yes", "gap", "", "", "bad", "P9", ""],
            ])
            errs = mod.check_tsv(p)
            self.assertGreaterEqual(len(errs), 4, errs)


if __name__ == "__main__":
    unittest.main()

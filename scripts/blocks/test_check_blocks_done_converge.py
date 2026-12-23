#!/usr/bin/env python3
"""Unit tests for scripts/blocks/check_blocks_done_converge.py."""

import os
import shutil
import tempfile
import unittest

import check_blocks_done_converge as mod


def find_real_converge_script(root=mod.ROOT, env=None):
    """Locates tidb-rs/scripts/converge.py in CI checkout or sibling workspace.

    Returns the path if found, or None if unavailable.
    """
    env = os.environ if env is None else env
    candidates = [
        os.path.join(root, "tidb-rs", "scripts", "converge.py"),
        os.path.join(os.path.dirname(root), "tidb-rs", "scripts", "converge.py"),
    ]
    env_dir = env.get("TIDB_RS_DIR")
    if env_dir:
        candidates.insert(0, os.path.join(env_dir, "scripts", "converge.py"))
    for p in candidates:
        if os.path.isfile(p):
            return p
    return None


def require_real_converge_script(root=mod.ROOT, env=None):
    """Returns converge.py path; fails closed in GitHub Actions, skips with hint locally."""
    env = os.environ if env is None else env
    found = find_real_converge_script(root=root, env=env)
    if found is not None:
        return found
    msg = (
        "cannot locate tidb-rs/scripts/converge.py; "
        "set TIDB_RS_DIR=/path/to/tidb-rs to run converge-dependent tests"
    )
    if env.get("GITHUB_ACTIONS") == "true":
        raise RuntimeError(msg)
    raise unittest.SkipTest(msg)


class CheckBlocksDoneConvergeTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.converge_script = require_real_converge_script()

    def _write_allowlist(self, path, rows):
        with open(path, "w", encoding="utf-8") as f:
            f.write("\t".join(mod.ALLOWLIST_COLS) + "\n")
            for row in rows:
                f.write("\t".join(row) + "\n")

    def _setup_fixture(self, func_rows, done_blocks, allow_rows, rs_files, base_allow_rows=None):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        data_dir = os.path.join(tmp.name, "data")
        rs_dir = os.path.join(tmp.name, "tidb-rs")
        os.makedirs(data_dir)
        os.makedirs(os.path.join(rs_dir, "crates"))
        os.makedirs(os.path.join(rs_dir, "scripts"))
        shutil.copy2(self.converge_script, os.path.join(rs_dir, "scripts", "converge.py"))

        with open(os.path.join(data_dir, "func_blocks.tsv"), "w", encoding="utf-8") as f:
            f.write("package\tfile\tsymbol\tstart_line\tblock\n")
            for row in func_rows:
                f.write("\t".join(row) + "\n")

        with open(os.path.join(data_dir, "blocks_done.tsv"), "w", encoding="utf-8") as f:
            f.write("block\tconverge\tevidence\n")
            for b in done_blocks:
                f.write(f"{b}\tdone\ttest\n")

        allow_path = os.path.join(data_dir, mod.ALLOWLIST_NAME)
        self._write_allowlist(allow_path, allow_rows)

        base_allow_path = None
        if base_allow_rows is not None:
            base_allow_path = os.path.join(tmp.name, "base_allowlist.tsv")
            self._write_allowlist(base_allow_path, base_allow_rows)

        for rel, content in rs_files.items():
            full = os.path.join(rs_dir, "crates", rel)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "w", encoding="utf-8") as f:
                f.write(content)

        return data_dir, rs_dir, allow_path, base_allow_path

    def test_clean_block_passes(self):
        data_dir, rs_dir, _, _ = self._setup_fixture(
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
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 0)

    def test_unallowlisted_missing_header_or_func_or_own_stub_fails(self):
        # Missing //! go-file: header -> missing_files=1
        data_dir, rs_dir, _, _ = self._setup_fixture(
            func_rows=[("pkg/a", "pkg/a/a.go", "Foo", "10", "D03.2")],
            done_blocks=["D03.2"],
            allow_rows=[],
            rs_files={"a/src/lib.rs": "// go: Foo L1\nfn foo() {}\n"},
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)

        # Bad level -> rejected by real converge.parse_go_annotation -> missing_funcs=1
        data_dir, rs_dir, _, _ = self._setup_fixture(
            func_rows=[("pkg/a", "pkg/a/a.go", "Foo", "10", "D03.2")],
            done_blocks=["D03.2"],
            allow_rows=[],
            rs_files={
                "a/src/lib.rs": "//! go-file: pkg/a/a.go\n// go: Foo L2 missing parens\nfn foo() {}\n"
            },
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)

        # Own-block stub on a done block -> own_stubs=1
        data_dir, rs_dir, _, _ = self._setup_fixture(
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

    def test_allowlist_exact_match_regression_and_nonfatal_improvement(self):
        # Exact match passes
        data_dir, rs_dir, allow_path, _ = self._setup_fixture(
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
        self._write_allowlist(allow_path, [("D01.1", "0", "1", "0", "historical")])
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)
        self.assertEqual(mod.main(["--data-dir", data_dir, "--shrink", rs_dir]), 1)

        # Improvement (1 < 2) warns without failing CI, and --shrink lowers the row
        self._write_allowlist(allow_path, [("D01.1", "0", "2", "0", "historical")])
        with open(os.path.join(rs_dir, "crates/a/src/lib.rs"), "w", encoding="utf-8") as f:
            f.write("//! go-file: pkg/a/a.go\n// go: Foo L1\nfn foo() {}\n")
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 0)
        self.assertEqual(mod.main(["--data-dir", data_dir, "--shrink", rs_dir]), 0)
        entries, errs = mod.load_allowlist(allow_path)
        self.assertEqual(errs, [])
        self.assertEqual(entries["D01.1"]["missing_funcs"], 1)

        # Fully fixed (0/0/0) warns without failing CI, and --shrink removes the row
        with open(os.path.join(rs_dir, "crates/a/src/lib.rs"), "w", encoding="utf-8") as f:
            f.write("//! go-file: pkg/a/a.go\n// go: Foo L1\nfn foo() {}\n// go: Bar L1\nfn bar() {}\n")
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 0)
        self.assertEqual(mod.main(["--data-dir", data_dir, "--shrink", rs_dir]), 0)
        entries, errs = mod.load_allowlist(allow_path)
        self.assertEqual(errs, [])
        self.assertEqual(entries, {})

    def test_base_monotonicity_blocks_adding_new_allowlist_entry(self):
        # PR closes D03.2 AND tries to add D03.2 to allowlist in the same PR -> blocked vs base
        data_dir, rs_dir, _, base_allow = self._setup_fixture(
            func_rows=[
                ("pkg/a", "pkg/a/a.go", "Foo", "10", "D01.1"),
                ("pkg/b", "pkg/b/b.go", "Bar", "20", "D03.2"),
            ],
            done_blocks=["D01.1", "D03.2"],
            allow_rows=[
                ("D01.1", "0", "1", "0", "historical"),
                ("D03.2", "1", "0", "0", "sneaked in"),
            ],
            base_allow_rows=[
                ("D01.1", "0", "1", "0", "historical"),
            ],
            rs_files={"a/src/lib.rs": "//! go-file: pkg/a/a.go\n"},
        )
        self.assertEqual(
            mod.main(["--data-dir", data_dir, "--base-allowlist", base_allow, rs_dir]),
            1,
        )
        # Explicit --allow-expand override permits it
        self.assertEqual(
            mod.main(
                ["--data-dir", data_dir, "--base-allowlist", base_allow, "--allow-expand", rs_dir]
            ),
            0,
        )

    def test_base_monotonicity_blocks_raising_existing_allowlist_count(self):
        # PR raises D01.1 missing_funcs from 1 (base) to 2 (current) -> blocked vs base
        data_dir, rs_dir, allow_path, base_allow = self._setup_fixture(
            func_rows=[
                ("pkg/a", "pkg/a/a.go", "Foo", "10", "D01.1"),
                ("pkg/a", "pkg/a/a.go", "Bar", "20", "D01.1"),
            ],
            done_blocks=["D01.1"],
            allow_rows=[("D01.1", "0", "2", "0", "bumped")],
            base_allow_rows=[("D01.1", "0", "1", "0", "historical")],
            rs_files={"a/src/lib.rs": "//! go-file: pkg/a/a.go\n"},
        )
        self.assertEqual(
            mod.main(["--data-dir", data_dir, "--base-allowlist", base_allow, rs_dir]),
            1,
        )
        # Explicit --allow-expand override permits it
        self.assertEqual(
            mod.main(
                ["--data-dir", data_dir, "--base-allowlist", base_allow, "--allow-expand", rs_dir]
            ),
            0,
        )
        # Shrinking vs base passes without override
        with open(os.path.join(rs_dir, "crates/a/src/lib.rs"), "w", encoding="utf-8") as f:
            f.write("//! go-file: pkg/a/a.go\n// go: Foo L1\nfn foo() {}\n// go: Bar L1\nfn bar() {}\n")
        self._write_allowlist(allow_path, [])
        self.assertEqual(
            mod.main(["--data-dir", data_dir, "--base-allowlist", base_allow, rs_dir]),
            0,
        )

    def test_stale_allowlist_entry_fails(self):
        data_dir, rs_dir, _, _ = self._setup_fixture(
            func_rows=[("pkg/a", "pkg/a/a.go", "Foo", "10", "D01.1")],
            done_blocks=["D01.1"],
            allow_rows=[("D99.9", "1", "0", "0", "stale")],
            rs_files={"a/src/lib.rs": "//! go-file: pkg/a/a.go\n// go: Foo L1\nfn foo() {}\n"},
        )
        self.assertEqual(mod.main(["--data-dir", data_dir, rs_dir]), 1)

class LoadAllowlistFromGitTest(unittest.TestCase):
    """Tests that do not require a tidb-rs checkout."""

    def _write_allowlist(self, path, rows):
        with open(path, "w", encoding="utf-8") as f:
            f.write("\t".join(mod.ALLOWLIST_COLS) + "\n")
            for row in rows:
                f.write("\t".join(row) + "\n")

    def test_load_allowlist_from_git_fails_closed_when_missing_or_invalid_ref(self):
        import subprocess

        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        repo = tmp.name
        env = {
            **os.environ,
            "GIT_AUTHOR_NAME": "test",
            "GIT_AUTHOR_EMAIL": "test@example.com",
            "GIT_COMMITTER_NAME": "test",
            "GIT_COMMITTER_EMAIL": "test@example.com",
        }
        subprocess.run(["git", "init", "-q", repo], check=True, env=env)
        os.makedirs(os.path.join(repo, "data"))
        with open(os.path.join(repo, "data", "readme.txt"), "w", encoding="utf-8") as f:
            f.write("init\n")
        subprocess.run(["git", "-C", repo, "add", "."], check=True, env=env)
        subprocess.run(["git", "-C", repo, "commit", "-q", "-m", "init"], check=True, env=env)
        c1 = subprocess.check_output(
            ["git", "-C", repo, "rev-parse", "HEAD"], text=True, env=env
        ).strip()

        # Commit without allowlist file -> fails closed with explicit error
        entries, errs = mod.load_allowlist_from_git(c1, repo_root=repo)
        self.assertIsNone(entries)
        self.assertTrue(errs)
        self.assertIn(mod.ALLOWLIST_REL_GIT_PATH, errs[0])

        # Commit with allowlist file -> loads entries
        self._write_allowlist(
            os.path.join(repo, "data", mod.ALLOWLIST_NAME),
            [("D01.1", "0", "1", "0", "historical")],
        )
        subprocess.run(["git", "-C", repo, "add", "."], check=True, env=env)
        subprocess.run(["git", "-C", repo, "commit", "-q", "-m", "add allowlist"], check=True, env=env)
        c2 = subprocess.check_output(
            ["git", "-C", repo, "rev-parse", "HEAD"], text=True, env=env
        ).strip()
        entries, errs = mod.load_allowlist_from_git(c2, repo_root=repo)
        self.assertEqual(errs, [])
        self.assertEqual(entries["D01.1"]["missing_funcs"], 1)

        # Invalid git ref -> fails closed with error
        entries, errs = mod.load_allowlist_from_git("nonexistent-ref-xyz", repo_root=repo)
        self.assertIsNone(entries)
        self.assertTrue(errs)

    def test_require_converge_script_skips_locally_and_fails_closed_in_ci(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        isolated_root = os.path.join(tmp.name, "tracker")
        os.makedirs(isolated_root)

        with self.assertRaises(unittest.SkipTest) as ctx:
            require_real_converge_script(root=isolated_root, env={})
        self.assertIn("TIDB_RS_DIR", str(ctx.exception))

        with self.assertRaises(RuntimeError) as ctx:
            require_real_converge_script(root=isolated_root, env={"GITHUB_ACTIONS": "true"})
        self.assertIn("TIDB_RS_DIR", str(ctx.exception))


if __name__ == "__main__":
    unittest.main()

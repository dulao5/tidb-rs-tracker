#!/usr/bin/env python3
"""Offline unit tests for scripts/metrics.py (spec §8.1).

Zero network access, Python stdlib only. Wired into .github/workflows/ci.yml.
"""

from __future__ import annotations

import csv
import datetime as dt
import json
import os
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "scripts"))

import metrics  # noqa: E402


class MetricsTest(unittest.TestCase):
    def test_1_bot_canonicalization_and_agents_tsv(self) -> None:
        agents_rows = metrics.read_tsv(
            os.path.join(ROOT, "metrics", "agents.tsv"),
            metrics.TABLE_SPECS["agents"][0],
        )
        known_bots = metrics.load_known_bot_logins(agents_rows)
        self.assertIn("du-diana[bot]", known_bots)
        self.assertIn("du-linda[bot]", known_bots)
        self.assertIn("du-nora[bot]", known_bots)
        self.assertIn("du-maya[bot]", known_bots)
        self.assertIn("du-lucky-agent[bot]", known_bots)

        # GraphQL Bot.login omits [bot], REST includes [bot]: both canonicalize identically.
        self.assertEqual(metrics.canonicalize_login("du-linda", "Bot", known_bots), "du-linda[bot]")
        self.assertEqual(metrics.canonicalize_login("du-linda[bot]", "Bot", known_bots), "du-linda[bot]")
        self.assertEqual(metrics.canonicalize_login("du-linda", None, known_bots), "du-linda[bot]")
        self.assertEqual(metrics.canonicalize_login("du-maya", "Bot", known_bots), "du-maya[bot]")
        self.assertEqual(metrics.canonicalize_login("app/du-maya", None, known_bots), "du-maya[bot]")
        self.assertEqual(metrics.canonicalize_login("dulao5", "User", known_bots), "dulao5")
        self.assertEqual(metrics.canonicalize_login("new-contributor", "User", known_bots), "new-contributor")
        self.assertEqual(metrics.canonicalize_login(None, None, known_bots), "ghost")

    def test_2_review_rounds_real_cases_and_edge_cases(self) -> None:
        # Real #684: 2 CHANGES_REQUESTED on 592fdd01, 2 APPROVED on 5a14c830 -> 4 reviews, 2 rounds.
        c, r, first = metrics.compute_review_metrics(
            "du-diana[bot]",
            [
                {"author_login": "du-lucky-agent[bot]", "state": "CHANGES_REQUESTED", "commit_id": "592fdd01", "submitted_at": "2026-12-03T06:39:28Z"},
                {"author_login": "du-linda[bot]", "state": "CHANGES_REQUESTED", "commit_id": "592fdd01", "submitted_at": "2026-12-03T06:45:39Z"},
                {"author_login": "du-lucky-agent[bot]", "state": "APPROVED", "commit_id": "5a14c830", "submitted_at": "2026-12-03T07:00:14Z"},
                {"author_login": "du-linda[bot]", "state": "APPROVED", "commit_id": "5a14c830", "submitted_at": "2026-12-03T07:04:22Z"},
                # Self-review and PENDING must be ignored.
                {"author_login": "du-diana[bot]", "state": "COMMENTED", "commit_id": "5a14c830", "submitted_at": "2026-12-03T06:50:00Z"},
                {"author_login": "du-linda[bot]", "state": "PENDING", "commit_id": "5a14c830", "submitted_at": "2026-12-03T06:55:00Z"},
            ],
        )
        self.assertEqual((c, r, first), (4, 2, "2026-12-03T06:39:28Z"))

        # Real #691: 2 APPROVED on 369f31cf -> 2 reviews, 1 round.
        c, r, _ = metrics.compute_review_metrics(
            "du-diana[bot]",
            [
                {"author_login": "du-lucky-agent[bot]", "state": "APPROVED", "commit_id": "369f31cf", "submitted_at": "2026-12-03T10:12:50Z"},
                {"author_login": "du-linda[bot]", "state": "APPROVED", "commit_id": "369f31cf", "submitted_at": "2026-12-03T10:34:54Z"},
            ],
        )
        self.assertEqual((c, r), (2, 1))

        # Real #690: 1 APPROVED -> 1 review, 1 round.
        c, r, _ = metrics.compute_review_metrics(
            "du-diana[bot]",
            [
                {"author_login": "du-linda[bot]", "state": "APPROVED", "commit_id": "30d93d1e", "submitted_at": "2026-12-03T09:50:00Z"},
            ],
        )
        self.assertEqual((c, r), (1, 1))

        # COMMENTED-only -> review_count=1, review_rounds=0.
        c, r, _ = metrics.compute_review_metrics(
            "du-diana[bot]",
            [
                {"author_login": "du-linda[bot]", "state": "COMMENTED", "commit_id": "aaaa1111", "submitted_at": "2026-12-03T09:00:00Z"},
            ],
        )
        self.assertEqual((c, r), (1, 0))

        # DISMISSED on old commit + APPROVED on new commit -> 2 rounds; DISMISSED+APPROVED on same commit -> 1 round.
        _, r_two, _ = metrics.compute_review_metrics(
            "du-diana[bot]",
            [
                {"author_login": "du-linda[bot]", "state": "DISMISSED", "commit_id": "old111", "submitted_at": "2026-12-03T01:00:00Z"},
                {"author_login": "du-linda[bot]", "state": "APPROVED", "commit_id": "new222", "submitted_at": "2026-12-03T02:00:00Z"},
            ],
        )
        self.assertEqual(r_two, 2)
        _, r_one, _ = metrics.compute_review_metrics(
            "du-diana[bot]",
            [
                {"author_login": "du-linda[bot]", "state": "DISMISSED", "commit_id": "same111", "submitted_at": "2026-12-03T01:00:00Z"},
                {"author_login": "du-linda[bot]", "state": "APPROVED", "commit_id": "same111", "submitted_at": "2026-12-03T01:05:00Z"},
            ],
        )
        self.assertEqual(r_one, 1)

        # Fallback when commit_id is empty/null.
        _, r_null, _ = metrics.compute_review_metrics(
            "du-diana[bot]",
            [
                {"author_login": "du-linda[bot]", "state": "CHANGES_REQUESTED", "commit_id": "", "submitted_at": "2026-12-03T01:00:00Z"},
                {"author_login": "du-linda[bot]", "state": "APPROVED", "commit_id": "", "submitted_at": "2026-12-03T01:30:00Z"},
            ],
        )
        self.assertEqual(r_null, 2)

    def test_3_nightly_weekly_verdict_classification(self) -> None:
        wf = ".github/workflows/weekly.yml"
        repo = "dulao5/tidb-rs"

        # Non-weekly workflow -> none/none
        self.assertEqual(
            metrics.classify_nightly_run(repo, ".github/workflows/ci.yml", "push", "2026-12-02T18:00:00Z", "completed", "success", []),
            ("none", "none"),
        )

        # Green nightly
        self.assertEqual(
            metrics.classify_nightly_run(
                repo, wf, "schedule", "2026-12-02T18:00:00Z", "completed", "success",
                [
                    {"name": "part (ab)", "steps": []},
                    {"name": "report", "steps": [{"name": metrics.YELLOW_STEP_NAME, "conclusion": "skipped"}]},
                ],
            ),
            ("nightly", "green"),
        )

        # Yellow nightly (continue-on-error step failed while run conclusion == success)
        self.assertEqual(
            metrics.classify_nightly_run(
                repo, wf, "schedule", "2026-12-02T18:00:00Z", "completed", "success",
                [
                    {"name": "part (ab)", "steps": []},
                    {"name": "report", "steps": [{"name": metrics.YELLOW_STEP_NAME, "conclusion": "failure"}]},
                ],
            ),
            ("nightly", "yellow"),
        )

        # Red weekly (Friday 09:00 UTC or tpch job)
        self.assertEqual(
            metrics.classify_nightly_run(
                repo, wf, "schedule", "2026-11-27T09:00:00Z", "completed", "failure",
                [{"name": "part (tpch)", "steps": []}],
            ),
            ("weekly", "red"),
        )

        # Manual workflow_dispatch with weekly jobs (sysbench/tpch) MUST still classify as manual, NOT weekly!
        self.assertEqual(
            metrics.classify_nightly_run(
                repo, wf, "workflow_dispatch", "2026-11-30T16:38:21Z", "completed", "failure",
                [{"name": "part (sysbench)", "steps": []}, {"name": "part (tpch)", "steps": []}],
            ),
            ("manual", "red"),
        )
        # Manual cancelled & pending
        self.assertEqual(
            metrics.classify_nightly_run(repo, wf, "workflow_dispatch", "2026-12-01T12:00:00Z", "completed", "cancelled", []),
            ("manual", "cancelled"),
        )
        self.assertEqual(
            metrics.classify_nightly_run(repo, wf, "schedule", "2026-12-03T18:00:00Z", "in_progress", None, []),
            ("nightly", "pending"),
        )

    def test_4_idle_windows_and_empty_window(self) -> None:
        w0 = dt.datetime(2026, 12, 1, 0, 0, 0, tzinfo=dt.timezone.utc)
        w1 = dt.datetime(2026, 12, 2, 0, 0, 0, tzinfo=dt.timezone.utc)
        # Empty events -> single 24h idle window (100% idle).
        wins, max_h, pct = metrics.compute_idle_windows([], w0, w1, 4.0)
        self.assertEqual(len(wins), 1)
        self.assertEqual(max_h, 24.0)
        self.assertEqual(pct, 100.0)

        events = [
            {"ts": "2026-12-01T02:00:00Z", "repo": "dulao5/tidb-rs", "agent": "Diana", "kind": "pr_opened", "ref": 1},
            {"ts": "2026-12-01T08:00:00Z", "repo": "dulao5/tidb-rs", "agent": "Lydia", "kind": "review", "ref": 1},
            {"ts": "2026-12-01T20:00:00Z", "repo": "dulao5/tidb-rs", "agent": "Maya", "kind": "pr_merged", "ref": 1},
        ]
        wins, max_h, pct = metrics.compute_idle_windows(events, w0, w1, 4.0)
        # Gaps: 00->02 (2h, skip), 02->08 (6h), 08->20 (12h), 20->24 (4h).
        self.assertEqual([w["duration_hours"] for w in wins], [12.0, 6.0, 4.0])
        self.assertEqual(max_h, 12.0)
        self.assertAlmostEqual(pct, round(100.0 * 22.0 / 24.0, 1))

    def test_5_wip_blocks_synthetic_and_live_data(self) -> None:
        parts_tsv = "\n".join(
            [
                "block\tpart\titem\tstatus\tevidence",
                "D01.1\t1\t\tdone\tok",
                "D06.2\t1\t\tdone\tbetween parts",
                "D09.1\t1\t\tin-progress\twip",
                "D09.1\t2\t\tplanned\twip",
                "D09.2\t1\t\tplanned\tonly planned",
            ]
        )
        done_tsv = "block\tconverge\tevidence\nD01.1\tdone\tok\n"
        stubs_tsv = "file\tsymbol\tblock\tkind\tnote\na.rs\tf\tD09.1\ttemporary\tn\nb.rs\tg\tD09.2\ttemporary\tn\n"
        wip = metrics.compute_wip_from_tsvs(parts_tsv, done_tsv, stubs_tsv)
        self.assertEqual(wip["wip_in_progress_blocks"], 1)
        self.assertEqual(wip["wip_planned_only_blocks"], 1)
        self.assertEqual(wip["wip_between_parts_blocks"], 1)
        self.assertEqual(wip["wip_open_blocks"], 2)
        self.assertEqual(wip["wip_done_blocks"], 1)
        self.assertEqual(wip["wip_deferred_blocks"], 0)
        self.assertEqual(wip["wip_stub_count"], 2)
        self.assertEqual(wip["wip_cap"], 15)

        # Rule 15 (2026-12-17): a phase-deferred block no longer counts as open,
        # and is counted in wip_deferred_blocks alongside wip_done_blocks.
        deferred_tsv = "block\treopen_phase\treason\tevidence\nD09.2\tP-write\tonly write-path left\tx\n"
        wip_d = metrics.compute_wip_from_tsvs(parts_tsv, done_tsv, stubs_tsv, deferred_tsv)
        self.assertEqual(wip_d["wip_planned_only_blocks"], 0)
        self.assertEqual(wip_d["wip_open_blocks"], 1)
        self.assertEqual(wip_d["wip_deferred_blocks"], 1)

        # Consistency against live repository data/.
        with (
            open(os.path.join(ROOT, "data", "block_parts.tsv"), encoding="utf-8") as f_parts,
            open(os.path.join(ROOT, "data", "blocks_done.tsv"), encoding="utf-8") as f_done,
            open(os.path.join(ROOT, "data", "stubs.tsv"), encoding="utf-8") as f_stubs,
            open(os.path.join(ROOT, "data", "blocks_deferred.tsv"), encoding="utf-8") as f_def,
        ):
            live_done = f_done.read()
            live_def = f_def.read()
            live_wip = metrics.compute_wip_from_tsvs(f_parts.read(), live_done, f_stubs.read(), live_def)
        self.assertEqual(
            live_wip["wip_open_blocks"],
            live_wip["wip_in_progress_blocks"] + live_wip["wip_planned_only_blocks"],
        )
        self.assertGreaterEqual(live_wip["wip_between_parts_blocks"], 1)  # D06.2
        # Every phase-deferred block may be closed out (the file then holds only its header),
        # so compare with the file instead of requiring at least one row.
        def tsv_blocks(text: str) -> set[str]:
            return {
                (r.get("block") or "").strip()
                for r in csv.DictReader(text.splitlines(), delimiter="\t")
                if (r.get("block") or "").strip()
            }

        self.assertEqual(live_wip["wip_deferred_blocks"], len(tsv_blocks(live_def) - tsv_blocks(live_done)))

    def test_5b_tracker_check_blocks_deferred(self) -> None:
        import tracker

        # Live data/ passes cleanly.
        self.assertEqual(tracker.check_blocks_deferred(os.path.join(ROOT, "data")), [])

        tmp = tempfile.mkdtemp(prefix="blocks_deferred_test_")
        try:
            with open(os.path.join(tmp, "blocks.tsv"), "w", encoding="utf-8", newline="\n") as f:
                f.write("block\tdomain\ttitle\tphase\nD07.3\tD07\tdistsql\tP2\nD09.10\tD09\tjoin\tP3\n")
            with open(os.path.join(tmp, "blocks_done.tsv"), "w", encoding="utf-8", newline="\n") as f:
                f.write("block\tconverge\tevidence\nD09.10\t75/131\tok\n")

            def write_def(rows: list[str]) -> list[str]:
                with open(os.path.join(tmp, "blocks_deferred.tsv"), "w", encoding="utf-8", newline="\n") as f:
                    f.write("block\treopen_phase\treason\tevidence\n" + "".join(rows))
                return tracker.check_blocks_deferred(tmp)

            self.assertEqual(write_def(["D07.3\tP-write\twrite only\tproof\n"]), [])
            self.assertTrue(any("unknown block" in e for e in write_def(["D99.9\tP-write\tx\ty\n"])))
            self.assertTrue(any("blocks_done.tsv" in e for e in write_def(["D09.10\tP-write\tx\ty\n"])))
            self.assertTrue(any("empty reopen_phase" in e for e in write_def(["D07.3\t\tx\ty\n"])))
            self.assertTrue(any("empty reason" in e for e in write_def(["D07.3\tP-write\t\ty\n"])))
            self.assertTrue(any("empty evidence" in e for e in write_def(["D07.3\tP-write\tx\t\n"])))
            self.assertTrue(
                any("duplicate" in e for e in write_def(["D07.3\tP-write\tx\ty\n", "D07.3\tP-write\tx\ty\n"]))
            )
            self.assertTrue(
                any("not sorted" in e for e in write_def(["D09.10\tP-write\tx\ty\n", "D07.3\tP-write\tx\ty\n"]))
            )
        finally:
            shutil.rmtree(tmp)

    def test_6_first_party_loc_poc_separation_and_blob_cache(self) -> None:
        tmp = tempfile.mkdtemp(prefix="metrics_loc_test_")
        try:
            def git(*cmd: str) -> str:
                p = subprocess.run(
                    ["git", *cmd], cwd=tmp, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True
                )
                return p.stdout.strip()

            git("init")
            git("config", "user.email", "test@example.com")
            git("config", "user.name", "Tester")

            def put(rel: str, content: str) -> None:
                p = os.path.join(tmp, rel)
                os.makedirs(os.path.dirname(p), exist_ok=True)
                with open(p, "w", encoding="utf-8", newline="\n") as f:
                    f.write(content)

            put("crates/chunk/src/lib.rs", "fn a() {}\nfn b() {}\nfn c() {}\n")  # 3 lines (new-stack)
            put("crates/poc/session/src/lib.rs", "fn old1() {}\nfn old2() {}\n")  # 2 lines (poc)
            put("crates/spike/exp/src/lib.rs", "fn ignored_spike() {}\n")  # excluded
            put("third_party/tikv/src/lib.rs", "fn ignored_3p() {}\n")  # excluded
            put("tools/check.py", "print(1)\n")  # 1 line (first-party)
            git("add", ".")
            git("commit", "-m", "c1")
            sha1 = git("rev-parse", "HEAD")

            put("crates/chunk/src/lib.rs", "fn a() {}\nfn b() {}\nfn c() {}\nfn d() {}\n")  # +1 line
            put("crates/poc/session/src/lib.rs", "fn old1() {}\n")  # -1 poc line
            git("add", ".")
            git("commit", "-m", "c2")
            sha2 = git("rev-parse", "HEAD")

            cache: dict[str, int] = {}
            gd = metrics.resolve_git_dir(tmp)
            c1 = metrics.count_repo_loc_at_commit(gd, "dulao5/tidb-rs", sha1, cache)
            self.assertEqual(c1, (3, 6, 2))  # 3 files, 6 first-party lines, 2 poc lines
            blobs_after_c1 = len(cache)
            c2 = metrics.count_repo_loc_at_commit(gd, "dulao5/tidb-rs", sha2, cache)
            self.assertEqual(c2, (3, 6, 1))  # net 0 total, poc shrank 2->1, new-stack grew 4->5!
            self.assertEqual(len(cache), blobs_after_c1 + 2)  # tools/check.py blob reused from cache
        finally:
            shutil.rmtree(tmp)

    def test_7_idempotent_tsv_check_and_usage_graceful_degradation(self) -> None:
        tmp = tempfile.mkdtemp(prefix="metrics_build_test_")
        try:
            mdir = os.path.join(tmp, "metrics")
            os.makedirs(mdir)
            shutil.copy(os.path.join(ROOT, "metrics", "repos.tsv"), os.path.join(mdir, "repos.tsv"))
            shutil.copy(os.path.join(ROOT, "metrics", "agents.tsv"), os.path.join(mdir, "agents.tsv"))

            # Write out-of-order + duplicate rows -> write_tsv must deduplicate & sort deterministically.
            pr_cols, pr_pk = metrics.TABLE_SPECS["pull_requests"][:2]
            pr_rows = [
                {
                    "repo": "dulao5/tidb-rs", "number": "2", "title": "PR two\twith\nctrl",
                    "author_login": "du-nora[bot]", "state": "closed", "is_draft": "0",
                    "created_at": "2026-12-02T01:00:00Z", "updated_at": "2026-12-02T05:00:00Z",
                    "closed_at": "2026-12-02T05:00:00Z", "merged_at": "2026-12-02T05:00:00Z",
                    "merged_by": "du-maya[bot]", "merge_commit_sha": "bbbb", "base_ref": "main",
                    "head_ref": "nora/pr2", "additions": "50", "deletions": "10", "changed_files": "2",
                    "review_count": "1", "review_rounds": "1", "open_to_merge_sec": "14400",
                    "first_review_at": "2026-12-02T04:00:00Z", "html_url": "https://github.com/dulao5/tidb-rs/pull/2",
                },
                {
                    "repo": "dulao5/tidb-rs", "number": "1", "title": "PR one",
                    "author_login": "du-diana[bot]", "state": "closed", "is_draft": "0",
                    "created_at": "2026-12-02T00:00:00Z", "updated_at": "2026-12-02T05:01:00Z",
                    "closed_at": "2026-12-02T05:01:00Z", "merged_at": "2026-12-02T05:01:00Z",
                    "merged_by": "du-maya[bot]", "merge_commit_sha": "aaaa", "base_ref": "main",
                    "head_ref": "diana/pr1", "additions": "100", "deletions": "20", "changed_files": "3",
                    "review_count": "2", "review_rounds": "1", "open_to_merge_sec": "18060",
                    "first_review_at": "2026-12-02T03:00:00Z", "html_url": "https://github.com/dulao5/tidb-rs/pull/1",
                },
                {
                    "repo": "dulao5/tidb-rs", "number": "3", "title": "Open draft",
                    "author_login": "du-diana[bot]", "state": "open", "is_draft": "1",
                    "created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-02T00:00:00Z",
                    "closed_at": "", "merged_at": "", "merged_by": "", "merge_commit_sha": "",
                    "base_ref": "main", "head_ref": "diana/draft", "additions": "5", "deletions": "0",
                    "changed_files": "1", "review_count": "0", "review_rounds": "0",
                    "open_to_merge_sec": "", "first_review_at": "", "html_url": "https://github.com/dulao5/tidb-rs/pull/3",
                },
            ]
            metrics.write_tsv(os.path.join(mdir, "pull_requests.tsv"), pr_cols, pr_pk, pr_rows + [pr_rows[0]])
            with open(os.path.join(mdir, "pull_requests.tsv"), "rb") as f:
                first_bytes = f.read()
            metrics.write_tsv(os.path.join(mdir, "pull_requests.tsv"), pr_cols, pr_pk, list(reversed(pr_rows)))
            with open(os.path.join(mdir, "pull_requests.tsv"), "rb") as f:
                self.assertEqual(first_bytes, f.read())

            # Write external unmapped commenter & reviewer rows (SHOULD-2): must remain in raw tables
            # but NOT pollute v_activity_events, v_daily_agent_activity, reviews_by_agent_7d, or agents list.
            cm_cols, cm_pk = metrics.TABLE_SPECS["comments"][:2]
            metrics.write_tsv(
                os.path.join(mdir, "comments.tsv"), cm_cols, cm_pk,
                [
                    {
                        "repo": "dulao5/tidb-rs", "comment_kind": "issue", "comment_id": "9999001",
                        "issue_or_pr_number": "1", "is_pr": "1", "author_login": "driveby_external",
                        "created_at": "2026-12-02T04:30:00Z", "updated_at": "2026-12-02T04:30:00Z",
                        "in_reply_to_id": "",
                    },
                    {
                        "repo": "dulao5/tidb-rs", "comment_kind": "issue", "comment_id": "9999002",
                        "issue_or_pr_number": "1", "is_pr": "1", "author_login": "du-linda[bot]",
                        "created_at": "2026-12-02T04:40:00Z", "updated_at": "2026-12-02T04:40:00Z",
                        "in_reply_to_id": "",
                    },
                ],
            )
            rv_cols, rv_pk = metrics.TABLE_SPECS["pr_reviews"][:2]
            metrics.write_tsv(
                os.path.join(mdir, "pr_reviews.tsv"), rv_cols, rv_pk,
                [
                    {
                        "repo": "dulao5/tidb-rs", "pr_number": "1", "review_id": "8888001",
                        "author_login": "driveby_external", "state": "COMMENTED",
                        "commit_id": "aaaa", "submitted_at": "2026-12-02T04:35:00Z",
                    },
                    {
                        "repo": "dulao5/tidb-rs", "pr_number": "1", "review_id": "8888002",
                        "author_login": "du-linda[bot]", "state": "APPROVED",
                        "commit_id": "aaaa", "submitted_at": "2026-12-02T04:45:00Z",
                    },
                ],
            )

            # Write sync_state anchored at 2026-12-03T00:35:00Z.
            ss_cols, ss_pk = metrics.TABLE_SPECS["sync_state"][:2]
            metrics.write_tsv(
                os.path.join(mdir, "sync_state.tsv"), ss_cols, ss_pk,
                [{"repo": "dulao5/tidb-rs", "stream": "pulls", "cursor_iso": "2026-12-03T00:35:00Z", "last_run_at": "2026-12-03T00:35:00Z", "items_synced": "3", "notes": ""}],
            )
            ds_cols, ds_pk = metrics.TABLE_SPECS["daily_snapshots"][:2]
            metrics.write_tsv(
                os.path.join(mdir, "daily_snapshots.tsv"), ds_cols, ds_pk,
                [
                    {
                        "date_utc": "2026-12-03",
                        "wip_in_progress_blocks": "2",
                        "wip_planned_only_blocks": "1",
                        "wip_between_parts_blocks": "34",
                        "wip_open_blocks": "3",
                        "wip_done_blocks": "49",
                        "wip_deferred_blocks": "5",
                        "wip_part_rows": "225",
                        "wip_stub_count": "230",
                        "wip_cap": "15",
                        "tidb_rs_first_party_loc": "900000",
                        "tidb_rs_poc_loc": "60000",
                        "tracker_first_party_loc": "120000",
                        "client_rust_first_party_loc": "100000",
                        "computed_at": "2026-12-03T00:35:00Z",
                    }
                ],
            )

            # Check passes with usage.tsv absent.
            self.assertEqual(metrics.main(["check", "--metrics-dir", mdir, "--json-path", os.path.join(tmp, "none.json")]), 0)

            db_path = os.path.join(tmp, "metrics.db")
            json_a = os.path.join(tmp, "a.json")
            json_b = os.path.join(tmp, "b.json")
            self.assertEqual(metrics.main(["build", "-o", db_path, "--metrics-dir", mdir]), 0)

            # Verify all 7 SQL views + SHOULD-1 attribution split (Maya merged both PRs!).
            con = sqlite3.connect(db_path)
            views = sorted(r[0] for r in con.execute("SELECT name FROM sqlite_master WHERE type='view'").fetchall())
            self.assertEqual(
                views,
                [
                    "v_activity_events",
                    "v_ci_daily_summary",
                    "v_daily_agent_activity",
                    "v_nightly_timeline",
                    "v_pr_review_summary",
                    "v_pull_requests_enriched",
                    "v_wip_vs_cap",
                ],
            )
            merged_activity_agents = [
                r[0] for r in con.execute("SELECT agent_name FROM v_activity_events WHERE kind='pr_merged'").fetchall()
            ]
            self.assertEqual(merged_activity_agents, ["Maya", "Maya"])
            merged_throughput = {
                r[0]: r[1]
                for r in con.execute("SELECT agent_name, prs_merged FROM v_daily_agent_activity WHERE prs_merged > 0").fetchall()
            }
            self.assertEqual(merged_throughput, {"Diana": 1, "Nora": 1})
            # External unmapped commenter stays in raw comments but is filtered out of team activity views.
            raw_comment_authors = {r[0] for r in con.execute("SELECT author_login FROM comments").fetchall()}
            self.assertIn("driveby_external", raw_comment_authors)
            activity_agents = {r[0] for r in con.execute("SELECT agent_name FROM v_activity_events").fetchall()}
            daily_agents = {r[0] for r in con.execute("SELECT agent_name FROM v_daily_agent_activity").fetchall()}
            self.assertNotIn("driveby_external", activity_agents)
            self.assertNotIn("driveby_external", daily_agents)
            self.assertIn("Lydia", activity_agents)
            wip_row = con.execute("SELECT wip_done_blocks, wip_deferred_blocks FROM v_wip_vs_cap").fetchone()
            self.assertEqual(wip_row, (49, 5))
            con.close()

            # Deterministic export-json: anchored to sync_state.last_run_at, NOT wall clock!
            self.assertEqual(metrics.main(["export-json", "-d", db_path, "-o", json_a]), 0)
            self.assertEqual(metrics.main(["export-json", "-d", db_path, "-o", json_b]), 0)
            with open(json_a, "rb") as fa, open(json_b, "rb") as fb:
                self.assertEqual(fa.read(), fb.read())
            with open(json_a, encoding="utf-8") as fa:
                data = json.load(fa)
            self.assertEqual(data["wip_current"]["done_blocks"], 49)
            self.assertEqual(data["wip_current"]["deferred_blocks"], 5)
            self.assertEqual(data["wip_history"][0]["deferred_blocks"], 5)
            self.assertEqual(data["data_as_of_utc"], "2026-12-03T00:35:00Z")
            self.assertEqual(data["window"]["end_utc"], "2026-12-03T00:35:00Z")
            self.assertNotIn("driveby_external", {a["name"] for a in data["agents"]})
            self.assertNotIn("driveby_external", {r["agent"] for r in data["reviews_by_agent_7d"]})
            self.assertIn("Lydia", {r["agent"] for r in data["reviews_by_agent_7d"]})
            self.assertEqual(data["quota"]["status"], "not_configured")
            self.assertEqual(len(data["open_prs_snapshot"]), 1)
            self.assertEqual(data["open_prs_snapshot"][0]["age_hours"], 48.6)
            self.assertTrue(data["open_prs_snapshot"][0]["is_draft"])

            # Optional --now override shifts anchor cleanly.
            json_c = os.path.join(tmp, "c.json")
            self.assertEqual(metrics.main(["export-json", "-d", db_path, "-o", json_c, "--now", "2026-12-03T12:35:00Z"]), 0)
            with open(json_c, encoding="utf-8") as fc:
                data_c = json.load(fc)
            self.assertEqual(data_c["data_as_of_utc"], "2026-12-03T12:35:00Z")
            self.assertEqual(data_c["open_prs_snapshot"][0]["age_hours"], 60.6)

            # usage.tsv header-only -> still not_configured; populated -> ok.
            ucols = metrics.USAGE_SPEC[0]
            usage_path = os.path.join(mdir, "usage.tsv")
            with open(usage_path, "w", encoding="utf-8", newline="\n") as f:
                f.write("\t".join(ucols) + "\n")
            self.assertEqual(metrics.main(["check", "--metrics-dir", mdir]), 0)
            self.assertEqual(metrics.main(["build", "-o", db_path, "--metrics-dir", mdir]), 0)
            self.assertEqual(metrics.main(["export-json", "-d", db_path, "-o", json_a]), 0)
            with open(json_a, encoding="utf-8") as fa:
                self.assertEqual(json.load(fa)["quota"]["status"], "not_configured")

            with open(usage_path, "a", encoding="utf-8", newline="\n") as f:
                f.write("2026-12-02T12:00:00Z\tclaude-max-1\tquota_used_pct\t5h\t68.5\t100\tpct\tok\n")
            self.assertEqual(metrics.main(["check", "--metrics-dir", mdir]), 0)
            self.assertEqual(metrics.main(["build", "-o", db_path, "--metrics-dir", mdir]), 0)
            self.assertEqual(metrics.main(["export-json", "-d", db_path, "-o", json_a]), 0)
            with open(json_a, encoding="utf-8") as fa:
                q = json.load(fa)["quota"]
            self.assertEqual(q["status"], "ok")
            self.assertEqual(len(q["series"]), 1)
            self.assertEqual(q["latest"][0]["used"], 68.5)
        finally:
            shutil.rmtree(tmp)


if __name__ == "__main__":
    unittest.main()

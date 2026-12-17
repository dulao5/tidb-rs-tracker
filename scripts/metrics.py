#!/usr/bin/env python3
"""Collect, validate, build, and export tidb-rs activity dashboard metrics.

Strictly isolated from tracker.db / sql/tracker.sql / scripts/tracker.py / data/*.tsv:
- Source of truth: sorted TSV tables under `metrics/*.tsv`.
- Standalone SQLite DB: built from `sql/metrics.sql` into `metrics.db`.
- Lightweight 7-day frontend payload: `site/activity/data.json` (< 50 KB), anchored
  deterministically to `MAX(sync_state.last_run_at)` (or `--now`).

Subcommands:
    metrics.py collect [--backfill-days 7] [--repo-cache owner/repo=path ...] [--rest-only]
    metrics.py check [--metrics-dir metrics] [--json-path site/activity/data.json]
    metrics.py build -o metrics.db [--metrics-dir metrics] [--sql sql/metrics.sql]
    metrics.py export-json -d metrics.db -o site/activity/data.json [--days 7] [--now ISO]
"""

from __future__ import annotations

import argparse
import collections
import csv
import datetime as dt
import json
import os
import re
import sqlite3
import subprocess
import sys
import time
import urllib.error
import urllib.request
from typing import Any

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DEFAULT_METRICS_DIR = os.path.join(ROOT, "metrics")
DEFAULT_DATA_DIR = os.path.join(ROOT, "data")
DEFAULT_SQL_PATH = os.path.join(ROOT, "sql", "metrics.sql")

WIP_CAP = 15
DEFAULT_LOOKBACK_DAYS = 7
DEFAULT_IDLE_THRESHOLD_HOURS = 4.0
GRAPHQL_BATCH_SIZE = 25
NIGHTLY_WORKFLOW_REPO = "dulao5/tidb-rs"
NIGHTLY_WORKFLOW_PATH = ".github/workflows/weekly.yml"
YELLOW_STEP_NAME = "Incomplete or regressed (warning, not a pass)"

# Canonical TSV schemas: (columns, primary_key_columns, int_columns, float_columns, required)
TABLE_SPECS: dict[str, tuple[list[str], list[str], set[str], set[str], bool]] = {
    "repos": (
        ["repo", "short_name", "default_branch", "enabled"],
        ["repo"],
        {"enabled"},
        set(),
        True,
    ),
    "agents": (
        ["github_login", "agent_name", "role", "is_bot", "include_in_coding"],
        ["github_login"],
        {"is_bot", "include_in_coding"},
        set(),
        True,
    ),
    "pull_requests": (
        [
            "repo",
            "number",
            "title",
            "author_login",
            "state",
            "is_draft",
            "created_at",
            "updated_at",
            "closed_at",
            "merged_at",
            "merged_by",
            "merge_commit_sha",
            "base_ref",
            "head_ref",
            "additions",
            "deletions",
            "changed_files",
            "review_count",
            "review_rounds",
            "open_to_merge_sec",
            "first_review_at",
            "html_url",
        ],
        ["repo", "number"],
        {
            "number",
            "is_draft",
            "additions",
            "deletions",
            "changed_files",
            "review_count",
            "review_rounds",
            "open_to_merge_sec",
        },
        set(),
        False,
    ),
    "pr_reviews": (
        [
            "repo",
            "pr_number",
            "review_id",
            "author_login",
            "state",
            "commit_id",
            "submitted_at",
        ],
        ["repo", "pr_number", "review_id"],
        {"pr_number", "review_id"},
        set(),
        False,
    ),
    "issues": (
        [
            "repo",
            "number",
            "title",
            "author_login",
            "state",
            "labels",
            "created_at",
            "updated_at",
            "closed_at",
            "html_url",
        ],
        ["repo", "number"],
        {"number"},
        set(),
        False,
    ),
    "comments": (
        [
            "repo",
            "comment_kind",
            "comment_id",
            "issue_or_pr_number",
            "is_pr",
            "author_login",
            "created_at",
            "updated_at",
            "in_reply_to_id",
        ],
        ["repo", "comment_kind", "comment_id"],
        {"comment_id", "issue_or_pr_number", "is_pr", "in_reply_to_id"},
        set(),
        False,
    ),
    "ci_runs": (
        [
            "repo",
            "run_id",
            "workflow_id",
            "workflow_name",
            "workflow_path",
            "run_number",
            "event",
            "head_branch",
            "head_sha",
            "status",
            "conclusion",
            "nightly_kind",
            "nightly_verdict",
            "created_at",
            "updated_at",
            "run_started_at",
            "duration_sec",
            "html_url",
        ],
        ["repo", "run_id"],
        {"run_id", "workflow_id", "run_number", "duration_sec"},
        set(),
        False,
    ),
    "merge_loc": (
        [
            "repo",
            "pr_number",
            "merge_commit_sha",
            "merged_at",
            "pr_additions",
            "pr_deletions",
            "pr_changed_files",
            "first_party_files",
            "first_party_loc",
            "poc_loc",
            "loc_scope",
        ],
        ["repo", "pr_number"],
        {
            "pr_number",
            "pr_additions",
            "pr_deletions",
            "pr_changed_files",
            "first_party_files",
            "first_party_loc",
            "poc_loc",
        },
        set(),
        False,
    ),
    "daily_snapshots": (
        [
            "date_utc",
            "wip_in_progress_blocks",
            "wip_planned_only_blocks",
            "wip_between_parts_blocks",
            "wip_open_blocks",
            "wip_done_blocks",
            "wip_deferred_blocks",
            "wip_part_rows",
            "wip_stub_count",
            "wip_cap",
            "tidb_rs_first_party_loc",
            "tidb_rs_poc_loc",
            "tracker_first_party_loc",
            "client_rust_first_party_loc",
            "computed_at",
        ],
        ["date_utc"],
        {
            "wip_in_progress_blocks",
            "wip_planned_only_blocks",
            "wip_between_parts_blocks",
            "wip_open_blocks",
            "wip_done_blocks",
            "wip_deferred_blocks",
            "wip_part_rows",
            "wip_stub_count",
            "wip_cap",
            "tidb_rs_first_party_loc",
            "tidb_rs_poc_loc",
            "tracker_first_party_loc",
            "client_rust_first_party_loc",
        },
        set(),
        False,
    ),
    "sync_state": (
        ["repo", "stream", "cursor_iso", "last_run_at", "items_synced", "notes"],
        ["repo", "stream"],
        {"items_synced"},
        set(),
        False,
    ),
}

USAGE_SPEC = (
    ["ts_utc", "account", "metric", "window", "used", "limit", "unit", "note"],
    ["ts_utc", "account", "metric", "window"],
    set(),
    {"used", "limit"},
)

# SQLite insert order respecting foreign keys.
BUILD_ORDER = [
    "repos",
    "agents",
    "pull_requests",
    "pr_reviews",
    "issues",
    "comments",
    "ci_runs",
    "merge_loc",
    "daily_snapshots",
    "sync_state",
]

LOC_RULES: dict[str, dict[str, Any]] = {
    "dulao5/tidb-rs": {
        "scope": "crates+tools+scripts(.rs,.py,.sh,.sql)!third_party,!crates/spike",
        "prefixes": ("crates/", "tools/", "scripts/"),
        "exts": (".rs", ".py", ".sh", ".sql"),
        "exclude_prefixes": ("third_party/", "crates/spike/"),
        "poc_prefix": "crates/poc/",
    },
    "dulao5/tidb-rs-tracker": {
        "scope": "cmd+govec+scripts+site+sql(.go,.py,.sh,.sql,.html,.js,.css)!site/lite,!site/progress/*.svg",
        "prefixes": ("cmd/", "govec/", "scripts/", "site/", "sql/"),
        "exts": (".go", ".py", ".sh", ".sql", ".html", ".js", ".css"),
        "exclude_prefixes": ("site/lite/", "vectors/", "data/", "reports/", "metrics/"),
        "poc_prefix": None,
    },
    "dulao5/client-rust": {
        "scope": "src+tests+benches+scripts(.rs,.py,.sh)!third_party,!vendor",
        "prefixes": ("src/", "tests/", "benches/", "scripts/"),
        "exts": (".rs", ".py", ".sh"),
        "exclude_prefixes": ("third_party/", "vendor/"),
        "poc_prefix": None,
    },
}

CTRL_RE = re.compile(r"[\x00-\x1f\x7f]+")


def clean_str(val: Any) -> str:
    """Sanitize a value for safe single-line TSV storage."""
    if val is None:
        return ""
    s = str(val)
    return CTRL_RE.sub(" ", s).strip()


def utc_now() -> dt.datetime:
    return dt.datetime.now(dt.timezone.utc).replace(microsecond=0)


def iso_utc(t: dt.datetime) -> str:
    return t.astimezone(dt.timezone.utc).replace(microsecond=0).strftime("%Y-%m-%dT%H:%M:%SZ")


def parse_iso(s: str | None) -> dt.datetime | None:
    if not s:
        return None
    s = s.strip()
    if not s:
        return None
    if s.endswith("Z"):
        s = s[:-1] + "+00:00"
    return dt.datetime.fromisoformat(s).astimezone(dt.timezone.utc)


def canonicalize_login(
    login: str | None,
    typename: str | None = None,
    known_bot_logins: set[str] | None = None,
) -> str:
    """Normalize REST and GraphQL actor logins so bot identities never split.

    GitHub REST returns `du-linda[bot]`, whereas GraphQL Bot.login omits `[bot]`
    (`du-linda`). When `__typename == "Bot"` or `<login>[bot]` exists in known_bot_logins,
    canonicalize to `<login>[bot]`.
    """
    raw = clean_str(login)
    if not raw:
        return "ghost"
    if raw.startswith("app/"):
        raw = raw[4:]
    if raw.endswith("[bot]"):
        return raw
    if typename == "Bot":
        return f"{raw}[bot]"
    if known_bot_logins and f"{raw}[bot]" in known_bot_logins:
        return f"{raw}[bot]"
    return raw


def load_known_bot_logins(agents_rows: list[dict[str, str]]) -> set[str]:
    return {
        r["github_login"]
        for r in agents_rows
        if r.get("is_bot") == "1" and r["github_login"].endswith("[bot]")
    }


def read_tsv(path: str, expected_cols: list[str]) -> list[dict[str, str]]:
    if not os.path.exists(path):
        return []
    with open(path, encoding="utf-8", newline="") as f:
        reader = csv.reader(f, delimiter="\t")
        rows = list(reader)
    if not rows:
        return []
    if rows[0] != expected_cols:
        raise ValueError(f"{path}: header {rows[0]} != expected {expected_cols}")
    out: list[dict[str, str]] = []
    for line_no, raw in enumerate(rows[1:], 2):
        if not raw or (len(raw) == 1 and raw[0] == ""):
            continue
        if len(raw) != len(expected_cols):
            raise ValueError(f"{path}:{line_no}: expected {len(expected_cols)} fields, got {len(raw)}")
        out.append(dict(zip(expected_cols, raw)))
    return out


def write_tsv(path: str, cols: list[str], pk_cols: list[str], rows: list[dict[str, Any]]) -> None:
    os.makedirs(os.path.dirname(path), exist_ok=True)
    # Deduplicate by PK (last write wins) and sort strictly by PK strings.
    by_pk: dict[tuple[str, ...], dict[str, str]] = {}
    for row in rows:
        cleaned = {c: clean_str(row.get(c, "")) for c in cols}
        key = tuple(cleaned[c] for c in pk_cols)
        by_pk[key] = cleaned
    sorted_keys = sorted(by_pk.keys())
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        f.write("\t".join(cols) + "\n")
        for key in sorted_keys:
            r = by_pk[key]
            f.write("\t".join(r[c] for c in cols) + "\n")


def compute_review_metrics(
    pr_author_login: str,
    reviews: list[dict[str, Any]],
) -> tuple[int, int, str]:
    """Compute (review_count, review_rounds, first_review_at) per spec §4.3(3).

    - Excludes PENDING reviews and self-reviews (author_login == pr_author_login).
    - Substantive states for review_rounds: APPROVED, CHANGES_REQUESTED, DISMISSED.
    - Distinct commit_id count among substantive reviews, with 2h/CHANGES_REQUESTED
      clustering fallback when commit_id is empty.
    """
    valid: list[dict[str, Any]] = []
    for r in reviews:
        state = (r.get("state") or "").upper()
        if state not in ("APPROVED", "CHANGES_REQUESTED", "COMMENTED", "DISMISSED"):
            continue
        author = r.get("author_login") or ""
        if author == pr_author_login:
            continue
        submitted_at = r.get("submitted_at") or ""
        if not submitted_at:
            continue
        valid.append(
            {
                "state": state,
                "commit_id": clean_str(r.get("commit_id") or ""),
                "submitted_at": submitted_at,
            }
        )

    valid.sort(key=lambda x: x["submitted_at"])
    review_count = len(valid)
    first_review_at = valid[0]["submitted_at"] if valid else ""

    substantive = [r for r in valid if r["state"] in ("APPROVED", "CHANGES_REQUESTED", "DISMISSED")]
    if not substantive:
        return review_count, 0, first_review_at

    round_keys: set[str] = set()
    null_round_idx = 0
    prev_null_dt: dt.datetime | None = None
    prev_null_state: str | None = None
    for r in substantive:
        cid = r["commit_id"]
        if cid:
            round_keys.add(cid)
        else:
            cur_dt = parse_iso(r["submitted_at"])
            if (
                prev_null_dt is None
                or prev_null_state == "CHANGES_REQUESTED"
                or (cur_dt is not None and (cur_dt - prev_null_dt).total_seconds() > 7200)
            ):
                null_round_idx += 1
            round_keys.add(f"null_round_{null_round_idx}")
            prev_null_dt = cur_dt
            prev_null_state = r["state"]

    return review_count, len(round_keys), first_review_at


def classify_nightly_run(
    repo: str,
    workflow_path: str,
    event: str,
    created_at: str,
    status: str,
    conclusion: str | None,
    jobs: list[dict[str, Any]] | None = None,
) -> tuple[str, str]:
    """Classify (nightly_kind, nightly_verdict) per spec §4.3(7)."""
    if repo != NIGHTLY_WORKFLOW_REPO or workflow_path != NIGHTLY_WORKFLOW_PATH:
        return "none", "none"

    jobs = jobs or []
    job_names = {j.get("name", "") for j in jobs}
    is_weekly_jobs = any(
        n in job_names for n in ("part (sysbench)", "part (tpch)", "part (faults)", "part (integrationtest)")
    )
    created_dt = parse_iso(created_at)
    is_fri_weekly_window = (
        created_dt is not None
        and created_dt.weekday() == 4
        and (8, 30) <= (created_dt.hour, created_dt.minute) <= (10, 30)
    )

    if event != "schedule":
        kind = "manual"
    elif is_weekly_jobs or is_fri_weekly_window:
        kind = "weekly"
    else:
        kind = "nightly"

    if status != "completed":
        return kind, "pending"
    if conclusion in ("cancelled", "skipped"):
        return kind, "cancelled"
    if conclusion in ("failure", "timed_out", "startup_failure"):
        return kind, "red"
    if conclusion == "success":
        for j in jobs:
            if j.get("name") == "report":
                for step in j.get("steps") or []:
                    if step.get("name") == YELLOW_STEP_NAME and step.get("conclusion") == "failure":
                        return kind, "yellow"
        return kind, "green"
    return kind, "pending"


def compute_wip_from_tsvs(
    block_parts_text: str,
    blocks_done_text: str,
    stubs_text: str | None = None,
    blocks_deferred_text: str | None = None,
) -> dict[str, int]:
    """Compute WIP block counts per spec §4.3(8).

    Blocks listed in data/blocks_deferred.tsv (Rule 15 as redefined by the owner on
    2026-12-17: every remaining function is write-path or TiFlash/MPP) are closed as
    phase-deferred and excluded from the open counts, like finished blocks.
    """
    done_blocks: set[str] = set()
    if blocks_done_text:
        reader = csv.DictReader(blocks_done_text.splitlines(), delimiter="\t")
        for r in reader:
            b = (r.get("block") or "").strip()
            if b:
                done_blocks.add(b)
    deferred_blocks: set[str] = set()
    if blocks_deferred_text:
        reader = csv.DictReader(blocks_deferred_text.splitlines(), delimiter="\t")
        for r in reader:
            b = (r.get("block") or "").strip()
            if b and b not in done_blocks:
                deferred_blocks.add(b)

    by_block: dict[str, set[str]] = collections.defaultdict(set)
    part_rows = 0
    if block_parts_text:
        reader = csv.DictReader(block_parts_text.splitlines(), delimiter="\t")
        for r in reader:
            b = (r.get("block") or "").strip()
            st = (r.get("status") or "").strip()
            if b:
                by_block[b].add(st)
                part_rows += 1

    in_progress = 0
    planned_only = 0
    between_parts = 0
    for b, statuses in by_block.items():
        if b in done_blocks or b in deferred_blocks:
            continue
        if "in-progress" in statuses:
            in_progress += 1
        elif statuses == {"planned"}:
            planned_only += 1
        elif statuses == {"done"}:
            between_parts += 1
        elif "planned" in statuses:
            planned_only += 1

    stub_count = 0
    if stubs_text:
        lines = [ln for ln in stubs_text.splitlines() if ln.strip()]
        stub_count = max(0, len(lines) - 1)

    return {
        "wip_in_progress_blocks": in_progress,
        "wip_planned_only_blocks": planned_only,
        "wip_between_parts_blocks": between_parts,
        "wip_open_blocks": in_progress + planned_only,
        "wip_done_blocks": len(done_blocks),
        "wip_deferred_blocks": len(deferred_blocks),
        "wip_part_rows": part_rows,
        "wip_stub_count": stub_count,
        "wip_cap": WIP_CAP,
    }


def is_first_party_path(repo: str, path: str) -> tuple[bool, bool]:
    """Return (is_first_party, is_poc) for a repo file path per spec §4.3(5)."""
    rule = LOC_RULES.get(repo)
    if not rule:
        return False, False
    for exc in rule["exclude_prefixes"]:
        if path.startswith(exc):
            return False, False
    if repo == "dulao5/tidb-rs-tracker" and path.startswith("site/progress/") and path.endswith(".svg"):
        return False, False
    if not any(path.startswith(p) for p in rule["prefixes"]):
        return False, False
    if not any(path.endswith(ext) for ext in rule["exts"]):
        return False, False
    poc_prefix = rule["poc_prefix"]
    is_poc = bool(poc_prefix and path.startswith(poc_prefix))
    return True, is_poc


def count_repo_loc_at_commit(
    git_dir: str,
    repo: str,
    sha: str,
    blob_cache: dict[str, int],
) -> tuple[int, int, int | None] | None:
    """Count (first_party_files, first_party_loc, poc_loc) at `sha` via git ls-tree + cat-file --batch."""
    if not git_dir or not os.path.exists(git_dir) or not sha:
        return None
    proc = subprocess.run(
        ["git", f"--git-dir={git_dir}", "ls-tree", "-r", "-z", sha],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if proc.returncode != 0:
        return None

    matched: list[tuple[str, bool]] = []
    missing_blobs: list[str] = []
    seen_missing: set[str] = set()
    for entry in proc.stdout.split(b"\x00"):
        if not entry:
            continue
        tab = entry.find(b"\t")
        if tab < 0:
            continue
        meta = entry[:tab].decode("utf-8", "replace").split()
        if len(meta) < 3 or meta[1] != "blob":
            continue
        blob_sha = meta[2]
        path = entry[tab + 1 :].decode("utf-8", "replace")
        ok, is_poc = is_first_party_path(repo, path)
        if not ok:
            continue
        matched.append((blob_sha, is_poc))
        if blob_sha not in blob_cache and blob_sha not in seen_missing:
            missing_blobs.append(blob_sha)
            seen_missing.add(blob_sha)

    if missing_blobs:
        chunk_size = 400
        for idx in range(0, len(missing_blobs), chunk_size):
            chunk = missing_blobs[idx : idx + chunk_size]
            p = subprocess.Popen(
                ["git", f"--git-dir={git_dir}", "cat-file", "--batch"],
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
            )
            out, _err = p.communicate(("\n".join(chunk) + "\n").encode("ascii"))
            if p.returncode != 0:
                return None
            pos = 0
            out_len = len(out)
            while pos < out_len:
                nl = out.find(b"\n", pos)
                if nl < 0:
                    break
                header = out[pos:nl].decode("ascii", "replace").split()
                pos = nl + 1
                if len(header) >= 3 and header[1] == "blob":
                    bsha = header[0]
                    size = int(header[2])
                    content = out[pos : pos + size]
                    pos += size + 1  # trailing LF
                    lines = content.count(b"\n")
                    if size > 0 and not content.endswith(b"\n"):
                        lines += 1
                    blob_cache[bsha] = lines
                elif len(header) >= 2 and header[1] == "missing":
                    blob_cache[header[0]] = 0

    total_files = len(matched)
    total_loc = 0
    poc_loc = 0
    has_poc = LOC_RULES.get(repo, {}).get("poc_prefix") is not None
    for bsha, is_poc in matched:
        n = blob_cache.get(bsha, 0)
        total_loc += n
        if is_poc:
            poc_loc += n
    return total_files, total_loc, (poc_loc if has_poc else None)


def resolve_git_dir(path: str) -> str:
    """Resolve either a bare repo dir or a working tree's .git dir."""
    if os.path.isdir(os.path.join(path, "objects")) and os.path.isfile(os.path.join(path, "HEAD")):
        return path
    dot_git = os.path.join(path, ".git")
    if os.path.isdir(dot_git):
        return dot_git
    if os.path.isfile(dot_git):
        proc = subprocess.run(
            ["git", "-C", path, "rev-parse", "--git-dir"],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        if proc.returncode == 0:
            gd = proc.stdout.strip()
            return gd if os.path.isabs(gd) else os.path.join(path, gd)
    return path


def compute_idle_windows(
    event_rows: list[dict[str, Any]],
    window_start: dt.datetime,
    window_end: dt.datetime,
    threshold_hours: float = DEFAULT_IDLE_THRESHOLD_HOURS,
) -> tuple[list[dict[str, Any]], float, float]:
    """Compute contiguous idle windows >= threshold_hours inside [window_start, window_end].

    Returns (windows_sorted_desc, max_idle_gap_hours, idle_pct).
    """
    if window_end <= window_start:
        return [], 0.0, 0.0

    parsed: list[tuple[dt.datetime, dict[str, Any]]] = []
    for ev in event_rows:
        t = parse_iso(ev.get("ts"))
        if t is not None and window_start <= t <= window_end:
            parsed.append((t, ev))
    parsed.sort(key=lambda x: x[0])

    threshold_sec = threshold_hours * 3600.0
    total_sec = (window_end - window_start).total_seconds()
    windows: list[dict[str, Any]] = []
    max_gap_sec = 0.0
    idle_sec = 0.0

    boundaries: list[tuple[dt.datetime, dict[str, Any] | None]] = [(window_start, None)]
    boundaries.extend(parsed)
    boundaries.append((window_end, None))

    for i in range(len(boundaries) - 1):
        t0, ev0 = boundaries[i]
        t1, ev1 = boundaries[i + 1]
        gap = (t1 - t0).total_seconds()
        if gap > max_gap_sec:
            max_gap_sec = gap
        if gap >= threshold_sec:
            idle_sec += gap
            windows.append(
                {
                    "start_utc": iso_utc(t0),
                    "end_utc": iso_utc(t1),
                    "duration_hours": round(gap / 3600.0, 2),
                    "preceding_event": (
                        f"{ev0['agent']} {ev0['kind']} {ev0['repo'].split('/')[-1]}#{ev0['ref']}"
                        if ev0
                        else "window_start"
                    ),
                    "resuming_event": (
                        f"{ev1['agent']} {ev1['kind']} {ev1['repo'].split('/')[-1]}#{ev1['ref']}"
                        if ev1
                        else "window_end"
                    ),
                }
            )

    windows.sort(key=lambda w: (-w["duration_hours"], w["start_utc"]))
    idle_pct = round(100.0 * idle_sec / total_sec, 1) if total_sec > 0 else 0.0
    return windows, round(max_gap_sec / 3600.0, 2), idle_pct


def percentile(sorted_vals: list[float], pct: float) -> float | None:
    if not sorted_vals:
        return None
    if len(sorted_vals) == 1:
        return round(sorted_vals[0], 2)
    k = (len(sorted_vals) - 1) * (pct / 100.0)
    f = int(k)
    c = min(f + 1, len(sorted_vals) - 1)
    val = sorted_vals[f] + (k - f) * (sorted_vals[c] - sorted_vals[f])
    return round(val, 2)


class GitHubClient:
    """Thin `gh api` wrapper with exponential backoff and optional unauthenticated REST fallback."""

    def __init__(self, token: str | None = None, rest_only: bool = False) -> None:
        self.token = token
        self.rest_only = rest_only
        self.rest_calls = 0
        self.graphql_calls = 0

    def _env(self) -> dict[str, str]:
        env = os.environ.copy()
        if self.token:
            env["GH_TOKEN"] = self.token
        return env

    def rest_get(self, path: str, allow_anon_fallback: bool = True) -> Any:
        delays = [2, 4, 8, 16]
        last_err = ""
        for attempt in range(len(delays) + 1):
            self.rest_calls += 1
            proc = subprocess.run(
                ["gh", "api", "-H", "Accept: application/vnd.github+json", path],
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
                env=self._env(),
            )
            if proc.returncode == 0:
                return json.loads(proc.stdout) if proc.stdout.strip() else None
            last_err = (proc.stderr or proc.stdout).strip()
            # Cross-repo 403 fallback for public REST read endpoints.
            if allow_anon_fallback and "403" in last_err and "Resource not accessible" in last_err:
                url = f"https://api.github.com/{path.lstrip('/')}"
                req = urllib.request.Request(
                    url,
                    headers={
                        "Accept": "application/vnd.github+json",
                        "User-Agent": "tidb-rs-tracker-metrics",
                    },
                )
                try:
                    with urllib.request.urlopen(req, timeout=20) as resp:
                        return json.loads(resp.read().decode("utf-8"))
                except urllib.error.URLError as exc:
                    last_err = f"{last_err}; anon fallback failed: {exc}"
            retryable = any(code in last_err for code in ("429", "500", "502", "503", "504", "rate limit"))
            if retryable and attempt < len(delays):
                time.sleep(delays[attempt])
                continue
            break
        raise RuntimeError(f"gh api REST GET {path} failed: {last_err}")

    def graphql(self, query: str) -> dict[str, Any]:
        delays = [2, 4, 8, 16]
        last_err = ""
        for attempt in range(len(delays) + 1):
            self.graphql_calls += 1
            proc = subprocess.run(
                ["gh", "api", "graphql", "-f", f"query={query}"],
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
                env=self._env(),
            )
            if proc.returncode == 0:
                payload = json.loads(proc.stdout)
                if payload.get("errors") and not payload.get("data"):
                    last_err = json.dumps(payload["errors"])
                else:
                    return payload
            else:
                last_err = (proc.stderr or proc.stdout).strip()
            retryable = any(code in last_err for code in ("429", "500", "502", "503", "504", "rate limit"))
            if retryable and attempt < len(delays):
                time.sleep(delays[attempt])
                continue
            break
        raise RuntimeError(f"gh api graphql failed: {last_err}")


def fetch_pr_details_batch(
    gh: GitHubClient,
    repo: str,
    pr_numbers: list[int],
    known_bots: set[str],
) -> dict[int, dict[str, Any]]:
    """Fetch PR diff stats, mergedBy, mergeCommit, and reviews (GraphQL batched or REST fallback)."""
    owner, name = repo.split("/", 1)
    out: dict[int, dict[str, Any]] = {}

    if not gh.rest_only and pr_numbers:
        try:
            for idx in range(0, len(pr_numbers), GRAPHQL_BATCH_SIZE):
                batch = pr_numbers[idx : idx + GRAPHQL_BATCH_SIZE]
                parts = []
                for n in batch:
                    parts.append(
                        f"pr_{n}: pullRequest(number: {n}) {{ "
                        "number additions deletions changedFiles "
                        "mergedBy { __typename login } "
                        "mergeCommit { oid } "
                        "reviews(first: 100) { nodes { databaseId author { __typename login } "
                        "state commit { oid } submittedAt } } }"
                    )
                query = f'query {{ repository(owner: "{owner}", name: "{name}") {{ ' + " ".join(parts) + " } }"
                res = gh.graphql(query)
                repo_node = (res.get("data") or {}).get("repository") or {}
                for n in batch:
                    node = repo_node.get(f"pr_{n}")
                    if not node:
                        continue
                    mb = node.get("mergedBy") or {}
                    merged_by = (
                        canonicalize_login(mb.get("login"), mb.get("__typename"), known_bots)
                        if mb.get("login")
                        else ""
                    )
                    reviews = []
                    for rv in (node.get("reviews") or {}).get("nodes") or []:
                        if not rv or rv.get("databaseId") is None:
                            continue
                        auth = rv.get("author") or {}
                        reviews.append(
                            {
                                "review_id": int(rv["databaseId"]),
                                "author_login": canonicalize_login(
                                    auth.get("login"), auth.get("__typename"), known_bots
                                ),
                                "state": rv.get("state") or "",
                                "commit_id": (rv.get("commit") or {}).get("oid") or "",
                                "submitted_at": rv.get("submittedAt") or "",
                            }
                        )
                    out[n] = {
                        "additions": int(node.get("additions") or 0),
                        "deletions": int(node.get("deletions") or 0),
                        "changed_files": int(node.get("changedFiles") or 0),
                        "merged_by": merged_by,
                        "merge_commit_sha": (node.get("mergeCommit") or {}).get("oid") or "",
                        "reviews": reviews,
                    }
            return out
        except Exception as exc:
            print(f"[warn] GraphQL batch failed for {repo}, falling back to REST: {exc}", file=sys.stderr)

    # REST fallback
    for n in pr_numbers:
        detail = gh.rest_get(f"repos/{repo}/pulls/{n}")
        mb = detail.get("merged_by") or {}
        merged_by = canonicalize_login(mb.get("login"), mb.get("type"), known_bots) if mb.get("login") else ""
        revs_raw = gh.rest_get(f"repos/{repo}/pulls/{n}/reviews?per_page=100") or []
        reviews = []
        for rv in revs_raw:
            if rv.get("id") is None:
                continue
            u = rv.get("user") or {}
            reviews.append(
                {
                    "review_id": int(rv["id"]),
                    "author_login": canonicalize_login(u.get("login"), u.get("type"), known_bots),
                    "state": rv.get("state") or "",
                    "commit_id": rv.get("commit_id") or "",
                    "submitted_at": rv.get("submitted_at") or "",
                }
            )
        out[n] = {
            "additions": int(detail.get("additions") or 0),
            "deletions": int(detail.get("deletions") or 0),
            "changed_files": int(detail.get("changed_files") or 0),
            "merged_by": merged_by,
            "merge_commit_sha": detail.get("merge_commit_sha") or "",
            "reviews": reviews,
        }
    return out


def collect_repo(
    gh: GitHubClient,
    repo: str,
    window_start: dt.datetime,
    run_at_iso: str,
    tables: dict[str, dict[tuple[str, ...], dict[str, str]]],
    known_bots: set[str],
    repo_git_dir: str | None,
    blob_cache: dict[str, int],
) -> None:
    """Incrementally collect all streams for one repo into `tables` (in-place upsert)."""
    since_iso = iso_utc(window_start)
    since_date = since_iso[:10]

    # 1. Pull requests (paginated by updated desc with early stop).
    pr_map = tables["pull_requests"]
    rev_map = tables["pr_reviews"]
    loc_map = tables["merge_loc"]

    existing_open_nums = {
        int(r["number"])
        for r in pr_map.values()
        if r["repo"] == repo and r["state"] == "open"
    }
    pr_summaries: dict[int, dict[str, Any]] = {}
    page = 1
    while True:
        items = gh.rest_get(
            f"repos/{repo}/pulls?state=all&sort=updated&direction=desc&per_page=100&page={page}"
        ) or []
        if not items:
            break
        reached_old = False
        for item in items:
            upd = parse_iso(item.get("updated_at"))
            if upd is not None and upd < window_start:
                reached_old = True
                break
            pr_summaries[int(item["number"])] = item
        if reached_old or len(items) < 100:
            break
        page += 1

    # Also refresh any previously-open PRs that fell outside the lookback window.
    stale_open = sorted(existing_open_nums - set(pr_summaries.keys()))
    for n in stale_open:
        try:
            pr_summaries[n] = gh.rest_get(f"repos/{repo}/pulls/{n}")
        except Exception as exc:
            print(f"[warn] refresh open PR {repo}#{n} failed: {exc}", file=sys.stderr)

    # Fetch diff stats + reviews for PRs whose updated_at changed or that are new.
    need_details: list[int] = []
    for n, item in sorted(pr_summaries.items()):
        old = pr_map.get((repo, str(n)))
        if (
            old is None
            or old.get("updated_at") != clean_str(item.get("updated_at"))
            or (item.get("merged_at") and not old.get("merged_by"))
        ):
            need_details.append(n)

    details_by_num = fetch_pr_details_batch(gh, repo, need_details, known_bots) if need_details else {}
    for n, item in pr_summaries.items():
        u = item.get("user") or {}
        author_login = canonicalize_login(u.get("login"), u.get("type"), known_bots)
        det = details_by_num.get(n)
        old = pr_map.get((repo, str(n)))

        if det is not None:
            # Replace reviews for this PR in rev_map.
            for k in [k for k in rev_map if k[0] == repo and k[1] == str(n)]:
                del rev_map[k]
            for rv in det["reviews"]:
                rev_row = {
                    "repo": repo,
                    "pr_number": str(n),
                    "review_id": str(rv["review_id"]),
                    "author_login": rv["author_login"],
                    "state": rv["state"],
                    "commit_id": rv["commit_id"],
                    "submitted_at": rv["submitted_at"],
                }
                rev_map[(repo, str(n), str(rv["review_id"]))] = rev_row
            rev_count, rev_rounds, first_rev_at = compute_review_metrics(author_login, det["reviews"])
            additions = str(det["additions"])
            deletions = str(det["deletions"])
            changed_files = str(det["changed_files"])
            merged_by = det["merged_by"]
            merge_sha = det["merge_commit_sha"] or clean_str(item.get("merge_commit_sha"))
        elif old is not None:
            rev_count = int(old.get("review_count") or 0)
            rev_rounds = int(old.get("review_rounds") or 0)
            first_rev_at = old.get("first_review_at") or ""
            additions = old.get("additions") or "0"
            deletions = old.get("deletions") or "0"
            changed_files = old.get("changed_files") or "0"
            merged_by = old.get("merged_by") or ""
            merge_sha = old.get("merge_commit_sha") or clean_str(item.get("merge_commit_sha"))
        else:
            rev_count, rev_rounds, first_rev_at = 0, 0, ""
            additions, deletions, changed_files = "0", "0", "0"
            merged_by = ""
            merge_sha = clean_str(item.get("merge_commit_sha"))

        created_at = clean_str(item.get("created_at"))
        merged_at = clean_str(item.get("merged_at"))
        open_to_merge_sec = ""
        if merged_at:
            cdt = parse_iso(created_at)
            mdt = parse_iso(merged_at)
            if cdt and mdt:
                open_to_merge_sec = str(max(0, int((mdt - cdt).total_seconds())))

        pr_row = {
            "repo": repo,
            "number": str(n),
            "title": clean_str(item.get("title")),
            "author_login": author_login,
            "state": clean_str(item.get("state")),
            "is_draft": "1" if item.get("draft") else "0",
            "created_at": created_at,
            "updated_at": clean_str(item.get("updated_at")),
            "closed_at": clean_str(item.get("closed_at")),
            "merged_at": merged_at,
            "merged_by": merged_by,
            "merge_commit_sha": merge_sha,
            "base_ref": clean_str((item.get("base") or {}).get("ref")),
            "head_ref": clean_str((item.get("head") or {}).get("ref")),
            "additions": additions,
            "deletions": deletions,
            "changed_files": changed_files,
            "review_count": str(rev_count),
            "review_rounds": str(rev_rounds),
            "open_to_merge_sec": open_to_merge_sec,
            "first_review_at": first_rev_at,
            "html_url": clean_str(item.get("html_url")),
        }
        pr_map[(repo, str(n))] = pr_row

        # Merge LOC row for merged PRs (incremental: skip git counting if SHA unchanged and LOC present).
        if merged_at and merge_sha:
            loc_key = (repo, str(n))
            prev_loc = loc_map.get(loc_key)
            if (
                prev_loc
                and prev_loc.get("merge_commit_sha") == merge_sha
                and prev_loc.get("first_party_loc")
            ):
                fp_files = prev_loc["first_party_files"]
                fp_loc = prev_loc["first_party_loc"]
                poc_loc = prev_loc.get("poc_loc", "")
            else:
                counted = (
                    count_repo_loc_at_commit(repo_git_dir, repo, merge_sha, blob_cache)
                    if repo_git_dir
                    else None
                )
                if counted is not None:
                    fp_files = str(counted[0])
                    fp_loc = str(counted[1])
                    poc_loc = "" if counted[2] is None else str(counted[2])
                else:
                    fp_files, fp_loc, poc_loc = "", "", ""
            loc_map[loc_key] = {
                "repo": repo,
                "pr_number": str(n),
                "merge_commit_sha": merge_sha,
                "merged_at": merged_at,
                "pr_additions": additions,
                "pr_deletions": deletions,
                "pr_changed_files": changed_files,
                "first_party_files": fp_files,
                "first_party_loc": fp_loc,
                "poc_loc": poc_loc,
                "loc_scope": LOC_RULES.get(repo, {}).get("scope", "custom"),
            }

    tables["sync_state"][(repo, "pulls")] = {
        "repo": repo,
        "stream": "pulls",
        "cursor_iso": run_at_iso,
        "last_run_at": run_at_iso,
        "items_synced": str(len(pr_summaries)),
        "notes": f"details={len(need_details)}",
    }

    # 2. Issues (excluding PRs).
    issue_map = tables["issues"]
    issues_synced = 0
    page = 1
    while True:
        items = gh.rest_get(
            f"repos/{repo}/issues?state=all&sort=updated&direction=desc&since={since_iso}&per_page=100&page={page}"
        ) or []
        if not items:
            break
        for item in items:
            if "pull_request" in item:
                continue
            u = item.get("user") or {}
            labels = sorted(clean_str(lb.get("name")) for lb in (item.get("labels") or []) if lb.get("name"))
            num = str(item["number"])
            issue_map[(repo, num)] = {
                "repo": repo,
                "number": num,
                "title": clean_str(item.get("title")),
                "author_login": canonicalize_login(u.get("login"), u.get("type"), known_bots),
                "state": clean_str(item.get("state")),
                "labels": ",".join(labels),
                "created_at": clean_str(item.get("created_at")),
                "updated_at": clean_str(item.get("updated_at")),
                "closed_at": clean_str(item.get("closed_at")),
                "html_url": clean_str(item.get("html_url")),
            }
            issues_synced += 1
        if len(items) < 100:
            break
        page += 1
    tables["sync_state"][(repo, "issues")] = {
        "repo": repo,
        "stream": "issues",
        "cursor_iso": run_at_iso,
        "last_run_at": run_at_iso,
        "items_synced": str(issues_synced),
        "notes": "",
    }

    # 3. Comments (issue_comment + pr_review_comment).
    comment_map = tables["comments"]
    for kind, endpoint in (
        ("issue_comment", f"repos/{repo}/issues/comments"),
        ("pr_review_comment", f"repos/{repo}/pulls/comments"),
    ):
        synced = 0
        page = 1
        while True:
            items = gh.rest_get(
                f"{endpoint}?sort=updated&direction=desc&since={since_iso}&per_page=100&page={page}"
            ) or []
            if not items:
                break
            for item in items:
                cid = str(item["id"])
                u = item.get("user") or {}
                html_url = clean_str(item.get("html_url"))
                if kind == "pr_review_comment":
                    pr_url = clean_str(item.get("pull_request_url"))
                    m = re.search(r"/pulls/(\d+)$", pr_url)
                    num = m.group(1) if m else "0"
                    is_pr = "1"
                else:
                    issue_url = clean_str(item.get("issue_url"))
                    m = re.search(r"/issues/(\d+)$", issue_url)
                    num = m.group(1) if m else "0"
                    is_pr = "1" if "/pull/" in html_url else "0"
                comment_map[(repo, kind, cid)] = {
                    "repo": repo,
                    "comment_kind": kind,
                    "comment_id": cid,
                    "issue_or_pr_number": num,
                    "is_pr": is_pr,
                    "author_login": canonicalize_login(u.get("login"), u.get("type"), known_bots),
                    "created_at": clean_str(item.get("created_at")),
                    "updated_at": clean_str(item.get("updated_at")),
                    "in_reply_to_id": clean_str(item.get("in_reply_to_id")),
                }
                synced += 1
            if len(items) < 100:
                break
            page += 1
        tables["sync_state"][(repo, f"{kind}s")] = {
            "repo": repo,
            "stream": f"{kind}s",
            "cursor_iso": run_at_iso,
            "last_run_at": run_at_iso,
            "items_synced": str(synced),
            "notes": "",
        }

    # 4. CI runs + weekly.yml nightly/weekly verdict detection.
    ci_map = tables["ci_runs"]
    existing_pending_runs = {
        int(r["run_id"])
        for r in ci_map.values()
        if r["repo"] == repo and r["status"] != "completed"
    }
    runs_by_id: dict[int, dict[str, Any]] = {}
    page = 1
    while True:
        payload = gh.rest_get(
            f"repos/{repo}/actions/runs?per_page=100&created=%3E%3D{since_date}&page={page}"
        ) or {}
        items = payload.get("workflow_runs") or []
        if not items:
            break
        for item in items:
            runs_by_id[int(item["id"])] = item
        if len(items) < 100 or page >= 10:
            break
        page += 1

    if repo == NIGHTLY_WORKFLOW_REPO:
        # Unfiltered /actions/runs caps at 1,000 runs (~7-10 days of ci.yml); fetch the latest
        # 30 weekly.yml runs directly so Row 5's 30-run timeline is never truncated.
        try:
            wk_payload = (
                gh.rest_get(f"repos/{NIGHTLY_WORKFLOW_REPO}/actions/workflows/weekly.yml/runs?per_page=30")
                or {}
            )
            for item in wk_payload.get("workflow_runs") or []:
                runs_by_id[int(item["id"])] = item
        except Exception as exc:
            print(f"[warn] fetch weekly.yml runs failed: {exc}", file=sys.stderr)

    for rid in sorted(existing_pending_runs - set(runs_by_id.keys())):
        try:
            runs_by_id[rid] = gh.rest_get(f"repos/{repo}/actions/runs/{rid}")
        except Exception as exc:
            print(f"[warn] refresh pending run {repo}#{rid} failed: {exc}", file=sys.stderr)

    for rid, item in runs_by_id.items():
        wf_path = clean_str(item.get("path"))
        status = clean_str(item.get("status"))
        conclusion = clean_str(item.get("conclusion"))
        event = clean_str(item.get("event"))
        created_at = clean_str(item.get("created_at"))
        updated_at = clean_str(item.get("updated_at"))
        started_at = clean_str(item.get("run_started_at"))

        old_ci = ci_map.get((repo, str(rid)))
        jobs: list[dict[str, Any]] | None = None
        if repo == NIGHTLY_WORKFLOW_REPO and wf_path == NIGHTLY_WORKFLOW_PATH:
            if (
                old_ci
                and old_ci.get("status") == "completed"
                and old_ci.get("nightly_verdict") in ("green", "yellow", "red", "cancelled")
                and (event != "schedule") == (old_ci.get("nightly_kind") == "manual")
            ):
                nightly_kind = old_ci["nightly_kind"]
                nightly_verdict = old_ci["nightly_verdict"]
            else:
                if status == "completed":
                    try:
                        jp = gh.rest_get(f"repos/{repo}/actions/runs/{rid}/jobs?per_page=100") or {}
                        jobs = jp.get("jobs") or []
                    except Exception as exc:
                        print(f"[warn] fetch jobs for {repo} run {rid} failed: {exc}", file=sys.stderr)
                nightly_kind, nightly_verdict = classify_nightly_run(
                    repo, wf_path, event, created_at, status, conclusion or None, jobs
                )
        else:
            nightly_kind, nightly_verdict = "none", "none"

        dur_sec = ""
        if status == "completed":
            sdt = parse_iso(started_at or created_at)
            udt = parse_iso(updated_at)
            if sdt and udt:
                dur_sec = str(max(0, int((udt - sdt).total_seconds())))

        ci_map[(repo, str(rid))] = {
            "repo": repo,
            "run_id": str(rid),
            "workflow_id": clean_str(item.get("workflow_id") or 0),
            "workflow_name": clean_str(item.get("name")),
            "workflow_path": wf_path,
            "run_number": clean_str(item.get("run_number") or 0),
            "event": event,
            "head_branch": clean_str(item.get("head_branch")),
            "head_sha": clean_str(item.get("head_sha")),
            "status": status,
            "conclusion": conclusion,
            "nightly_kind": nightly_kind,
            "nightly_verdict": nightly_verdict,
            "created_at": created_at,
            "updated_at": updated_at,
            "run_started_at": started_at,
            "duration_sec": dur_sec,
            "html_url": clean_str(item.get("html_url")),
        }

    tables["sync_state"][(repo, "ci_runs")] = {
        "repo": repo,
        "stream": "ci_runs",
        "cursor_iso": run_at_iso,
        "last_run_at": run_at_iso,
        "items_synced": str(len(runs_by_id)),
        "notes": "",
    }


def collect_daily_snapshots(
    tracker_git_dir: str,
    data_dir: str,
    backfill_days: int,
    now_dt: dt.datetime,
    tables: dict[str, dict[tuple[str, ...], dict[str, str]]],
    repo_caches: dict[str, str],
    blob_cache: dict[str, int],
) -> None:
    """Compute today's and historical daily WIP + LOC snapshots."""
    snap_map = tables["daily_snapshots"]
    run_at_iso = iso_utc(now_dt)
    today_str = now_dt.strftime("%Y-%m-%d")

    # Current snapshot from live data/ directory + HEAD of each repo cache.
    def _read_text(p: str) -> str:
        if not os.path.exists(p):
            return ""
        with open(p, encoding="utf-8") as f:
            return f.read()

    wip_today = compute_wip_from_tsvs(
        _read_text(os.path.join(data_dir, "block_parts.tsv")),
        _read_text(os.path.join(data_dir, "blocks_done.tsv")),
        _read_text(os.path.join(data_dir, "stubs.tsv")),
        _read_text(os.path.join(data_dir, "blocks_deferred.tsv")),
    )

    def _head_loc(repo: str) -> tuple[str, str]:
        gd = repo_caches.get(repo)
        if not gd:
            return "", ""
        c = count_repo_loc_at_commit(gd, repo, "HEAD", blob_cache)
        if c is None:
            return "", ""
        return str(c[1]), ("" if c[2] is None else str(c[2]))

    tidb_loc, tidb_poc_loc = _head_loc("dulao5/tidb-rs")
    tracker_loc, _ = _head_loc("dulao5/tidb-rs-tracker")
    client_loc, _ = _head_loc("dulao5/client-rust")

    snap_map[(today_str,)] = {
        "date_utc": today_str,
        **{k: str(v) for k, v in wip_today.items()},
        "tidb_rs_first_party_loc": tidb_loc,
        "tidb_rs_poc_loc": tidb_poc_loc,
        "tracker_first_party_loc": tracker_loc,
        "client_rust_first_party_loc": client_loc,
        "computed_at": run_at_iso,
    }

    # Backfill historical dates via tracker git history if missing.
    for delta in range(1, max(1, backfill_days) + 1):
        d_str = (now_dt - dt.timedelta(days=delta)).strftime("%Y-%m-%d")
        if (d_str,) in snap_map and snap_map[(d_str,)].get("wip_open_blocks"):
            continue
        rev = subprocess.run(
            ["git", f"--git-dir={tracker_git_dir}", "rev-list", "-n", "1", f"--before={d_str}T23:59:59Z", "HEAD"],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        if rev.returncode != 0 or not rev.stdout.strip():
            continue
        commit = rev.stdout.strip()

        def _git_show(rel: str) -> str:
            p = subprocess.run(
                ["git", f"--git-dir={tracker_git_dir}", "show", f"{commit}:{rel}"],
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
            )
            return p.stdout if p.returncode == 0 else ""

        wip = compute_wip_from_tsvs(
            _git_show("data/block_parts.tsv"),
            _git_show("data/blocks_done.tsv"),
            _git_show("data/stubs.tsv"),
            _git_show("data/blocks_deferred.tsv"),
        )
        # Historical LOC from merge_loc.tsv up to d_str if available.
        def _loc_as_of(repo: str) -> tuple[str, str]:
            best_ts = ""
            best_loc = ""
            best_poc = ""
            for r in tables["merge_loc"].values():
                if r["repo"] == repo and r["merged_at"][:10] <= d_str and r["first_party_loc"]:
                    if r["merged_at"] >= best_ts:
                        best_ts = r["merged_at"]
                        best_loc = r["first_party_loc"]
                        best_poc = r.get("poc_loc", "")
            return best_loc, best_poc

        tl, tp = _loc_as_of("dulao5/tidb-rs")
        trl, _ = _loc_as_of("dulao5/tidb-rs-tracker")
        cl, _ = _loc_as_of("dulao5/client-rust")

        snap_map[(d_str,)] = {
            "date_utc": d_str,
            **{k: str(v) for k, v in wip.items()},
            "tidb_rs_first_party_loc": tl,
            "tidb_rs_poc_loc": tp,
            "tracker_first_party_loc": trl,
            "client_rust_first_party_loc": cl,
            "computed_at": run_at_iso,
        }


def cmd_collect(args: argparse.Namespace) -> int:
    metrics_dir = args.metrics_dir
    data_dir = args.data_dir
    now_dt = utc_now()
    run_at_iso = iso_utc(now_dt)

    # Load all existing TSVs into in-memory dicts keyed by PK.
    tables: dict[str, dict[tuple[str, ...], dict[str, str]]] = {}
    for name, (cols, pk_cols, _ic, _fc, required) in TABLE_SPECS.items():
        path = os.path.join(metrics_dir, f"{name}.tsv")
        if required and not os.path.exists(path):
            raise FileNotFoundError(f"required config TSV missing: {path}")
        rows = read_tsv(path, cols)
        tables[name] = {tuple(r[c] for c in pk_cols): r for r in rows}

    agents_rows = list(tables["agents"].values())
    known_bots = load_known_bot_logins(agents_rows)
    known_logins = {r["github_login"] for r in agents_rows}

    repo_caches: dict[str, str] = {}
    for entry in args.repo_cache or []:
        if "=" not in entry:
            raise ValueError(f"--repo-cache expects owner/repo=path, got: {entry}")
        rname, rpath = entry.split("=", 1)
        repo_caches[rname] = resolve_git_dir(rpath)

    token = os.environ.get("METRICS_GH_TOKEN") or os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN")
    gh = GitHubClient(token=token, rest_only=args.rest_only)

    blob_cache: dict[str, int] = {}
    enabled_repos = [
        r["repo"] for r in sorted(tables["repos"].values(), key=lambda x: x["repo"]) if r.get("enabled") == "1"
    ]

    failures = 0
    for repo in enabled_repos:
        # Determine incremental window_start = min(last_cursor - 7d, now - backfill_days).
        base_start = now_dt - dt.timedelta(days=args.backfill_days)
        pull_state = tables["sync_state"].get((repo, "pulls"))
        if pull_state and args.backfill_days <= DEFAULT_LOOKBACK_DAYS:
            prev_cursor = parse_iso(pull_state.get("cursor_iso"))
            if prev_cursor:
                candidate = prev_cursor - dt.timedelta(days=DEFAULT_LOOKBACK_DAYS)
                window_start = min(base_start, candidate)
            else:
                window_start = base_start
        else:
            window_start = base_start

        try:
            collect_repo(
                gh=gh,
                repo=repo,
                window_start=window_start,
                run_at_iso=run_at_iso,
                tables=tables,
                known_bots=known_bots,
                repo_git_dir=repo_caches.get(repo),
                blob_cache=blob_cache,
            )
            print(f"[ok] collected {repo} since {iso_utc(window_start)}")
        except Exception as exc:
            failures += 1
            print(f"[error] collection failed for {repo} (keeping prior rows): {exc}", file=sys.stderr)

    tracker_git_dir = repo_caches.get("dulao5/tidb-rs-tracker") or resolve_git_dir(ROOT)
    collect_daily_snapshots(
        tracker_git_dir=tracker_git_dir,
        data_dir=data_dir,
        backfill_days=args.backfill_days,
        now_dt=now_dt,
        tables=tables,
        repo_caches=repo_caches,
        blob_cache=blob_cache,
    )

    # Report any unmapped logins (informational only).
    observed_logins: set[str] = set()
    for tname, col in (
        ("pull_requests", "author_login"),
        ("pull_requests", "merged_by"),
        ("pr_reviews", "author_login"),
        ("issues", "author_login"),
        ("comments", "author_login"),
    ):
        for r in tables[tname].values():
            lg = r.get(col)
            if lg:
                observed_logins.add(lg)
    for unknown in sorted(observed_logins - known_logins):
        print(f"[info] unmapped login observed: {unknown}")

    # Persist all generated TSVs (never overwrite repos.tsv / agents.tsv config).
    for name, (cols, pk_cols, _ic, _fc, _req) in TABLE_SPECS.items():
        if name in ("repos", "agents"):
            continue
        write_tsv(os.path.join(metrics_dir, f"{name}.tsv"), cols, pk_cols, list(tables[name].values()))

    print(
        f"[done] API calls: rest={gh.rest_calls}, graphql={gh.graphql_calls}, "
        f"cached_blobs={len(blob_cache)}, repo_failures={failures}"
    )
    if failures >= len(enabled_repos) and enabled_repos:
        return 1
    return 0


def cmd_check(args: argparse.Namespace) -> int:
    metrics_dir = args.metrics_dir
    errors: list[str] = []

    for name, (cols, pk_cols, int_cols, float_cols, required) in TABLE_SPECS.items():
        path = os.path.join(metrics_dir, f"{name}.tsv")
        if not os.path.exists(path):
            if required:
                errors.append(f"missing required file: {path}")
            continue
        try:
            rows = read_tsv(path, cols)
        except ValueError as exc:
            errors.append(str(exc))
            continue
        prev_key: tuple[str, ...] | None = None
        for idx, r in enumerate(rows, 2):
            key = tuple(r[c] for c in pk_cols)
            if prev_key is not None and key <= prev_key:
                errors.append(f"{path}:{idx}: key {key} not strictly greater than {prev_key}")
                break
            prev_key = key
            for ic in int_cols:
                if r[ic] != "":
                    try:
                        int(r[ic])
                    except ValueError:
                        errors.append(f"{path}:{idx}: invalid integer in {ic}={r[ic]!r}")
            for fc in float_cols:
                if r[fc] != "":
                    try:
                        float(r[fc])
                    except ValueError:
                        errors.append(f"{path}:{idx}: invalid float in {fc}={r[fc]!r}")

    # Optional usage.tsv validation (absent or header-only is valid!).
    usage_path = os.path.join(metrics_dir, "usage.tsv")
    if os.path.exists(usage_path):
        ucols, upk, _uic, ufc = USAGE_SPEC
        try:
            urows = read_tsv(usage_path, ucols)
            prev_key = None
            for idx, r in enumerate(urows, 2):
                key = tuple(r[c] for c in upk)
                if prev_key is not None and key <= prev_key:
                    errors.append(f"{usage_path}:{idx}: key {key} not strictly greater than {prev_key}")
                    break
                prev_key = key
                for fc in ufc:
                    if r[fc] != "":
                        try:
                            float(r[fc])
                        except ValueError:
                            errors.append(f"{usage_path}:{idx}: invalid float in {fc}={r[fc]!r}")
        except ValueError as exc:
            errors.append(str(exc))

    if args.json_path and os.path.exists(args.json_path):
        try:
            with open(args.json_path, encoding="utf-8") as f:
                data = json.load(f)
            if data.get("schema_version") != 1:
                errors.append(f"{args.json_path}: unexpected schema_version={data.get('schema_version')!r}")
        except Exception as exc:
            errors.append(f"{args.json_path}: invalid JSON: {exc}")

    if errors:
        for e in errors:
            print(f"metrics check FAIL: {e}", file=sys.stderr)
        return 1
    print("metrics check ok")
    return 0


def _coerce_value(val: str, col: str, int_cols: set[str], float_cols: set[str], allow_null: bool = True) -> Any:
    if val == "":
        return None if allow_null else ""
    if col in int_cols:
        return int(val)
    if col in float_cols:
        return float(val)
    return val


def cmd_build(args: argparse.Namespace) -> int:
    metrics_dir = args.metrics_dir
    out_db = args.output
    sql_path = args.sql

    os.makedirs(os.path.dirname(os.path.abspath(out_db)), exist_ok=True)
    if os.path.exists(out_db):
        os.remove(out_db)

    with open(sql_path, encoding="utf-8") as f:
        schema_sql = f.read()
    con = sqlite3.connect(out_db)
    try:
        con.executescript(schema_sql)
        con.execute("PRAGMA foreign_keys = ON;")

        # Track loaded PR keys so FK-dependent tables skip any stray orphan rows cleanly.
        loaded_prs: set[tuple[str, int]] = set()
        loaded_repos: set[str] = set()

        for name in BUILD_ORDER:
            cols, _pk, int_cols, float_cols, required = TABLE_SPECS[name]
            path = os.path.join(metrics_dir, f"{name}.tsv")
            if not os.path.exists(path):
                if required:
                    raise FileNotFoundError(f"missing required TSV: {path}")
                continue
            rows = read_tsv(path, cols)
            if not rows:
                continue

            # Determine NOT NULL text columns where empty string should remain "" instead of NULL.
            non_null_text = {
                "title",
                "labels",
                "head_branch",
                "head_sha",
                "workflow_name",
                "workflow_path",
                "base_ref",
                "head_ref",
                "html_url",
                "loc_scope",
                "short_name",
                "default_branch",
                "agent_name",
                "role",
                "notes",
            }
            placeholders = ", ".join("?" for _ in cols)
            col_list = ", ".join(f'"{c}"' for c in cols)
            sql = f'INSERT INTO "{name}" ({col_list}) VALUES ({placeholders})'

            batch = []
            for r in rows:
                if name in ("pull_requests", "issues", "ci_runs") and r["repo"] not in loaded_repos:
                    continue
                if name in ("pr_reviews", "merge_loc") and (r["repo"], int(r["pr_number"])) not in loaded_prs:
                    continue
                vals = [
                    _coerce_value(r[c], c, int_cols, float_cols, allow_null=(c not in non_null_text))
                    for c in cols
                ]
                batch.append(vals)
                if name == "repos":
                    loaded_repos.add(r["repo"])
                elif name == "pull_requests":
                    loaded_prs.add((r["repo"], int(r["number"])))

            con.executemany(sql, batch)

        # Optional usage.tsv -> quota_usage table.
        usage_path = os.path.join(metrics_dir, "usage.tsv")
        if os.path.exists(usage_path):
            ucols, _upk, uic, ufc = USAGE_SPEC
            urows = read_tsv(usage_path, ucols)
            if urows:
                placeholders = ", ".join("?" for _ in ucols)
                col_list = ", ".join(f'"{c}"' for c in ucols)
                sql = f'INSERT INTO quota_usage ({col_list}) VALUES ({placeholders})'
                batch = [
                    [
                        _coerce_value(r[c], c, uic, ufc, allow_null=(c in ("limit", "note")))
                        for c in ucols
                    ]
                    for r in urows
                ]
                con.executemany(sql, batch)

        con.commit()
    finally:
        con.close()

    print(f"built {out_db}")
    return 0


def cmd_export_json(args: argparse.Namespace) -> int:
    con = sqlite3.connect(args.db)
    con.row_factory = sqlite3.Row
    try:
        # Deterministic as_of anchor per spec §4.3(6) [MUST-2]:
        # MAX(sync_state.last_run_at) by default; optional --now override; wall-clock only if empty.
        if args.now:
            as_of_dt = parse_iso(args.now)
            if as_of_dt is None:
                raise ValueError(f"invalid --now ISO timestamp: {args.now}")
        else:
            row = con.execute("SELECT MAX(last_run_at) AS ts FROM sync_state").fetchone()
            as_of_dt = parse_iso(row["ts"]) if (row and row["ts"]) else utc_now()

        as_of_iso = iso_utc(as_of_dt)
        window_start_dt = as_of_dt - dt.timedelta(days=args.days)
        window_start_iso = iso_utc(window_start_dt)

        repos = [
            r["repo"]
            for r in con.execute("SELECT repo FROM repos WHERE enabled = 1 ORDER BY repo").fetchall()
        ]

        # Canonical agent list (unique agent_name, preserving include_in_coding = 1),
        # plus any unmapped logins that actually appear in 7d activity/PRs so indices stay complete.
        agents_seen: dict[str, str] = {}
        for r in con.execute(
            "SELECT agent_name, role, include_in_coding FROM agents WHERE include_in_coding = 1 ORDER BY agent_name"
        ).fetchall():
            if r["agent_name"] not in agents_seen:
                agents_seen[r["agent_name"]] = r["role"]

        # WIP snapshots (latest + last 30 days history).
        snap_rows = con.execute(
            "SELECT * FROM daily_snapshots ORDER BY date_utc DESC LIMIT 30"
        ).fetchall()
        wip_current = None
        if snap_rows:
            s = snap_rows[0]
            wip_current = {
                "date_utc": s["date_utc"],
                "in_progress_blocks": s["wip_in_progress_blocks"],
                "planned_only_blocks": s["wip_planned_only_blocks"],
                "between_parts_blocks": s["wip_between_parts_blocks"],
                "open_blocks": s["wip_open_blocks"],
                "done_blocks": s["wip_done_blocks"],
                "deferred_blocks": s["wip_deferred_blocks"],
                "part_rows": s["wip_part_rows"],
                "stub_count": s["wip_stub_count"],
                "cap": s["wip_cap"],
            }
        wip_history = [
            {
                "date_utc": s["date_utc"],
                "in_progress_blocks": s["wip_in_progress_blocks"],
                "planned_only_blocks": s["wip_planned_only_blocks"],
                "between_parts_blocks": s["wip_between_parts_blocks"],
                "open_blocks": s["wip_open_blocks"],
                "done_blocks": s["wip_done_blocks"],
                "deferred_blocks": s["wip_deferred_blocks"],
                "cap": s["wip_cap"],
                "tidb_rs_first_party_loc": s["tidb_rs_first_party_loc"],
                "tidb_rs_poc_loc": s["tidb_rs_poc_loc"],
            }
            for s in reversed(snap_rows)
        ]

        # Activity events inside [window_start_iso, as_of_iso] via v_activity_events
        # (pr_merged attributed to COALESCE(merged_by, author_login) per [SHOULD-1]).
        ev_rows = con.execute(
            """
            SELECT ts_utc, repo, agent_name, kind, ref_number
            FROM v_activity_events
            WHERE ts_utc >= ? AND ts_utc <= ?
            ORDER BY ts_utc ASC
            """,
            (window_start_iso, as_of_iso),
        ).fetchall()

        # Pull requests touched (created or merged) inside 7-day window.
        pr_rows = con.execute(
            """
            SELECT
              p.repo, p.number, p.title, p.agent_name, p.state, p.is_draft,
              p.created_at, p.merged_at, p.open_to_merge_hours,
              p.review_count, p.review_rounds,
              p.additions, p.deletions, p.changed_files,
              m.first_party_loc, m.poc_loc
            FROM v_pull_requests_enriched p
            LEFT JOIN merge_loc m ON m.repo = p.repo AND m.pr_number = p.number
            WHERE p.include_in_coding = 1
              AND (
                (p.created_at >= ? AND p.created_at <= ?)
                OR (p.merged_at IS NOT NULL AND p.merged_at >= ? AND p.merged_at <= ?)
              )
            ORDER BY COALESCE(p.merged_at, p.created_at) DESC, p.repo, p.number DESC
            """,
            (window_start_iso, as_of_iso, window_start_iso, as_of_iso),
        ).fetchall()

        for r in ev_rows:
            if r["agent_name"] not in agents_seen:
                agents_seen[r["agent_name"]] = "other"
        for r in pr_rows:
            if r["agent_name"] not in agents_seen:
                agents_seen[r["agent_name"]] = "other"

        agents_list = [{"name": n, "role": role} for n, role in agents_seen.items()]
        repo_idx = {r: i for i, r in enumerate(repos)}
        agent_idx = {a["name"]: i for i, a in enumerate(agents_list)}
        event_kinds = ["pr_opened", "pr_merged", "review", "comment", "issue_opened"]
        kind_idx = {k: i for i, k in enumerate(event_kinds)}

        activity_events_objs = [
            {
                "ts": r["ts_utc"],
                "repo": r["repo"],
                "agent": r["agent_name"],
                "kind": r["kind"],
                "ref": r["ref_number"],
            }
            for r in ev_rows
        ]
        idle_windows, max_idle_gap_hours, idle_pct = compute_idle_windows(
            activity_events_objs, window_start_dt, as_of_dt, args.idle_threshold_hours
        )

        # Compact tuple encoding keeps data.json < 50 KB even at 200+ PRs / 1300+ events per week:
        # activity_events rows: [offset_sec_from_window_start, repo_idx, agent_idx, kind_idx, ref]
        activity_events_compact = []
        for r in ev_rows:
            tdt = parse_iso(r["ts_utc"])
            off = int((tdt - window_start_dt).total_seconds()) if tdt else 0
            ri = repo_idx.get(r["repo"], -1)
            ai = agent_idx.get(r["agent_name"], -1)
            ki = kind_idx.get(r["kind"], -1)
            if ri >= 0 and ai >= 0 and ki >= 0:
                activity_events_compact.append([off, ri, ai, ki, r["ref_number"]])

        # Compact PR rows: [repo_idx, number, title_trunc, agent_idx, state_0open_1closed,
        #   is_draft, created_off_sec, merged_off_sec_or_null, open_to_merge_hours,
        #   review_count, review_rounds, additions, deletions, changed_files,
        #   first_party_loc, poc_loc]
        pr_columns = [
            "repo_idx",
            "number",
            "title",
            "agent_idx",
            "closed",
            "is_draft",
            "created_off_sec",
            "merged_off_sec",
            "open_to_merge_hours",
            "review_count",
            "review_rounds",
            "additions",
            "deletions",
            "changed_files",
            "first_party_loc",
            "poc_loc",
        ]
        pull_requests_7d = []
        for r in pr_rows:
            ri = repo_idx.get(r["repo"], -1)
            ai = agent_idx.get(r["agent_name"], -1)
            if ri < 0 or ai < 0:
                continue
            cdt = parse_iso(r["created_at"])
            mdt = parse_iso(r["merged_at"]) if r["merged_at"] else None
            c_off = int((cdt - window_start_dt).total_seconds()) if cdt else 0
            m_off = int((mdt - window_start_dt).total_seconds()) if mdt else None
            title = r["title"] if len(r["title"]) <= 84 else (r["title"][:81] + "...")
            pull_requests_7d.append(
                [
                    ri,
                    r["number"],
                    title,
                    ai,
                    1 if r["state"] == "closed" else 0,
                    1 if r["is_draft"] else 0,
                    c_off,
                    m_off,
                    r["open_to_merge_hours"],
                    r["review_count"],
                    r["review_rounds"],
                    r["additions"],
                    r["deletions"],
                    r["changed_files"],
                    r["first_party_loc"],
                    r["poc_loc"],
                ]
            )

        # Open PRs snapshot (age_hours anchored to as_of_dt, never wall clock).
        open_rows = con.execute(
            """
            SELECT
              p.repo, p.number, p.title, p.agent_name, p.is_draft,
              p.created_at, p.updated_at, p.review_count, p.review_rounds, p.html_url,
              (
                SELECT r.state FROM pr_reviews r
                WHERE r.repo = p.repo AND r.pr_number = p.number
                  AND r.state IN ('APPROVED', 'CHANGES_REQUESTED', 'DISMISSED')
                  AND r.author_login != p.author_login
                ORDER BY r.submitted_at DESC LIMIT 1
              ) AS latest_review_state
            FROM v_pull_requests_enriched p
            WHERE p.state = 'open' AND p.include_in_coding = 1
            ORDER BY p.created_at ASC
            """
        ).fetchall()
        open_prs_snapshot = []
        for r in open_rows:
            cdt = parse_iso(r["created_at"])
            age_h = round(max(0.0, (as_of_dt - cdt).total_seconds() / 3600.0), 1) if cdt else 0.0
            open_prs_snapshot.append(
                {
                    "repo": r["repo"],
                    "number": r["number"],
                    "title": r["title"],
                    "agent": r["agent_name"],
                    "is_draft": bool(r["is_draft"]),
                    "created_at": r["created_at"],
                    "updated_at": r["updated_at"],
                    "age_hours": age_h,
                    "review_count": r["review_count"],
                    "review_rounds": r["review_rounds"],
                    "latest_review_state": r["latest_review_state"],
                    "url": r["html_url"],
                }
            )

        # Reviews & comments by agent inside 7-day window.
        rev_agg: dict[tuple[str, str], dict[str, int]] = collections.defaultdict(
            lambda: {"approved": 0, "changes_requested": 0, "commented": 0, "comments_total": 0}
        )
        for r in con.execute(
            """
            SELECT rv.repo, COALESCE(a.agent_name, rv.author_login) AS agent_name, rv.state
            FROM pr_reviews rv
            JOIN pull_requests pr ON pr.repo = rv.repo AND pr.number = rv.pr_number
            LEFT JOIN agents a ON a.github_login = rv.author_login
            WHERE COALESCE(a.include_in_coding, 0) = 1
              AND rv.author_login != pr.author_login
              AND rv.submitted_at >= ? AND rv.submitted_at <= ?
            """,
            (window_start_iso, as_of_iso),
        ).fetchall():
            d = rev_agg[(r["repo"], r["agent_name"])]
            st = r["state"]
            if st == "APPROVED":
                d["approved"] += 1
            elif st == "CHANGES_REQUESTED":
                d["changes_requested"] += 1
            elif st == "COMMENTED":
                d["commented"] += 1

        for r in con.execute(
            """
            SELECT c.repo, COALESCE(a.agent_name, c.author_login) AS agent_name, COUNT(*) AS cnt
            FROM comments c
            LEFT JOIN agents a ON a.github_login = c.author_login
            WHERE COALESCE(a.include_in_coding, 0) = 1
              AND c.created_at >= ? AND c.created_at <= ?
            GROUP BY c.repo, agent_name
            """,
            (window_start_iso, as_of_iso),
        ).fetchall():
            rev_agg[(r["repo"], r["agent_name"])]["comments_total"] += int(r["cnt"])

        reviews_by_agent_7d = [
            {"repo": repo, "agent": agent, **counts}
            for (repo, agent), counts in sorted(rev_agg.items())
        ]

        # CI workflow summary (7d) & recent failed CI runs (7d, capped at 40).
        ci_wf_rows = con.execute(
            """
            SELECT
              repo, workflow_name, workflow_path,
              COUNT(*) AS total,
              SUM(CASE WHEN status = 'completed' AND conclusion = 'success' THEN 1 ELSE 0 END) AS success,
              SUM(CASE WHEN status = 'completed' AND conclusion IN ('failure', 'timed_out', 'startup_failure') THEN 1 ELSE 0 END) AS failed,
              SUM(CASE WHEN status = 'completed' AND conclusion IN ('cancelled', 'skipped') THEN 1 ELSE 0 END) AS other
            FROM ci_runs
            WHERE created_at >= ? AND created_at <= ?
            GROUP BY repo, workflow_name, workflow_path
            ORDER BY failed DESC, total DESC, repo, workflow_name
            """,
            (window_start_iso, as_of_iso),
        ).fetchall()
        ci_workflows_7d = []
        for r in ci_wf_rows:
            denom = r["success"] + r["failed"]
            rate = round(100.0 * r["failed"] / denom, 1) if denom > 0 else 0.0
            ci_workflows_7d.append(
                {
                    "repo": r["repo"],
                    "workflow_name": r["workflow_name"],
                    "workflow_path": r["workflow_path"],
                    "total": r["total"],
                    "success": r["success"],
                    "failed": r["failed"],
                    "other": r["other"],
                    "failure_rate_pct": rate,
                }
            )

        failed_rows = con.execute(
            """
            SELECT repo, run_id, workflow_name, head_branch, conclusion, created_at, duration_sec, html_url
            FROM ci_runs
            WHERE created_at >= ? AND created_at <= ?
              AND status = 'completed'
              AND conclusion IN ('failure', 'timed_out', 'startup_failure')
            ORDER BY created_at DESC
            LIMIT 40
            """,
            (window_start_iso, as_of_iso),
        ).fetchall()
        ci_failed_runs_7d = [
            {
                "repo": r["repo"],
                "run_id": r["run_id"],
                "workflow_name": r["workflow_name"],
                "head_branch": r["head_branch"],
                "conclusion": r["conclusion"],
                "created_at": r["created_at"],
                "duration_sec": r["duration_sec"],
                "url": r["html_url"],
            }
            for r in failed_rows
        ]

        # Nightly & weekly runs (last 30 runs of tidb-rs weekly.yml).
        nightly_rows = con.execute(
            """
            SELECT run_id, run_number, date_utc, created_at, nightly_kind, nightly_verdict, duration_sec, html_url
            FROM v_nightly_timeline
            LIMIT 30
            """
        ).fetchall()
        nightly_runs = [
            {
                "run_id": r["run_id"],
                "run_number": r["run_number"],
                "date_utc": r["date_utc"],
                "created_at": r["created_at"],
                "kind": r["nightly_kind"],
                "verdict": r["nightly_verdict"],
                "duration_sec": r["duration_sec"],
                "url": r["html_url"],
            }
            for r in reversed(nightly_rows)
        ]

        # Quota usage (7d window + latest per (account, metric, window)).
        q_rows = con.execute(
            """
            SELECT ts_utc, account, metric, window, used, "limit", unit, note
            FROM quota_usage
            WHERE ts_utc >= ? AND ts_utc <= ?
            ORDER BY ts_utc ASC, account, metric, window
            """,
            (window_start_iso, as_of_iso),
        ).fetchall()
        all_q_count = con.execute("SELECT COUNT(*) FROM quota_usage").fetchone()[0]
        if all_q_count == 0:
            quota = {
                "status": "not_configured",
                "source_path": "metrics/usage.tsv",
                "latest": [],
                "series": [],
            }
        else:
            latest_map: dict[tuple[str, str, str], dict[str, Any]] = {}
            series = []
            for r in q_rows:
                pt = {
                    "ts_utc": r["ts_utc"],
                    "account": r["account"],
                    "metric": r["metric"],
                    "window": r["window"],
                    "used": r["used"],
                    "limit": r["limit"],
                    "unit": r["unit"],
                    "note": r["note"],
                }
                series.append(pt)
                latest_map[(r["account"], r["metric"], r["window"])] = pt
            quota = {
                "status": "ok",
                "source_path": "metrics/usage.tsv",
                "latest": list(latest_map.values()),
                "series": series,
            }

        payload = {
            "schema_version": 1,
            "generated_at": as_of_iso,
            "data_as_of_utc": as_of_iso,
            "window": {
                "start_utc": window_start_iso,
                "end_utc": as_of_iso,
                "days": args.days,
                "idle_threshold_hours": args.idle_threshold_hours,
                "max_idle_gap_hours": max_idle_gap_hours,
                "idle_pct": idle_pct,
            },
            "repos": repos,
            "agents": agents_list,
            "wip_current": wip_current,
            "wip_history": wip_history,
            "event_kinds": event_kinds,
            "activity_events": activity_events_compact,
            "idle_windows": idle_windows[:10],
            "pr_columns": pr_columns,
            "pull_requests_7d": pull_requests_7d,
            "open_prs_snapshot": open_prs_snapshot,
            "reviews_by_agent_7d": reviews_by_agent_7d,
            "ci_workflows_7d": ci_workflows_7d,
            "ci_failed_runs_7d": ci_failed_runs_7d,
            "nightly_runs": nightly_runs,
            "quota": quota,
        }
    finally:
        con.close()

    os.makedirs(os.path.dirname(os.path.abspath(args.output)), exist_ok=True)
    with open(args.output, "w", encoding="utf-8", newline="\n") as f:
        json.dump(payload, f, separators=(",", ":"), ensure_ascii=False)
        f.write("\n")
    size_kb = os.path.getsize(args.output) / 1024.0
    print(f"exported {args.output} ({size_kb:.1f} KB, as_of={as_of_iso})")
    return 0


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description="tidb-rs activity metrics pipeline")
    sub = ap.add_subparsers(dest="cmd", required=True)

    p_col = sub.add_parser("collect", help="Collect GitHub events, merge LOC, and WIP snapshots")
    p_col.add_argument("--backfill-days", type=int, default=DEFAULT_LOOKBACK_DAYS)
    p_col.add_argument("--repo-cache", action="append", default=[], help="owner/repo=local_git_path")
    p_col.add_argument("--rest-only", action="store_true")
    p_col.add_argument("--metrics-dir", default=DEFAULT_METRICS_DIR)
    p_col.add_argument("--data-dir", default=DEFAULT_DATA_DIR)
    p_col.set_defaults(func=cmd_collect)

    p_chk = sub.add_parser("check", help="Offline validation of metrics/*.tsv and data.json")
    p_chk.add_argument("--metrics-dir", default=DEFAULT_METRICS_DIR)
    p_chk.add_argument("--json-path", default=os.path.join(ROOT, "site", "activity", "data.json"))
    p_chk.set_defaults(func=cmd_check)

    p_bld = sub.add_parser("build", help="Build standalone SQLite metrics.db from metrics/*.tsv")
    p_bld.add_argument("-o", "--output", required=True)
    p_bld.add_argument("--metrics-dir", default=DEFAULT_METRICS_DIR)
    p_bld.add_argument("--sql", default=DEFAULT_SQL_PATH)
    p_bld.set_defaults(func=cmd_build)

    p_exp = sub.add_parser("export-json", help="Export compact 7-day data.json from metrics.db")
    p_exp.add_argument("-d", "--db", required=True)
    p_exp.add_argument("-o", "--output", required=True)
    p_exp.add_argument("--days", type=int, default=DEFAULT_LOOKBACK_DAYS)
    p_exp.add_argument("--idle-threshold-hours", type=float, default=DEFAULT_IDLE_THRESHOLD_HOURS)
    p_exp.add_argument("--now", default=None, help="Optional ISO-8601 UTC override for as_of anchor")
    p_exp.set_defaults(func=cmd_export_json)

    args = ap.parse_args(argv)
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())

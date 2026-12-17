-- Activity metrics DB, built deterministically from metrics/*.tsv by `scripts/metrics.py build`.
-- Strictly isolated from tracker.db / sql/tracker.sql.
-- Natural primary keys only; all timestamps stored as ISO-8601 UTC (`YYYY-MM-DDTHH:MM:SSZ`).

PRAGMA foreign_keys = ON;

CREATE TABLE repos (
  repo                 TEXT PRIMARY KEY, -- e.g. 'dulao5/tidb-rs'
  short_name           TEXT NOT NULL,    -- e.g. 'tidb-rs', 'tracker', 'client-rust'
  default_branch       TEXT NOT NULL,
  enabled              INTEGER NOT NULL  -- 1 = active
);

-- Config-driven login mapping. Unknown logins remain usable via COALESCE in views.
CREATE TABLE agents (
  github_login         TEXT PRIMARY KEY,
  agent_name           TEXT NOT NULL,    -- Diana / Nora / Lydia / Lucky / Maya / Owner (dulao5) / CI Bot
  role                 TEXT NOT NULL,    -- agent / maintainer / maintainer_or_owner / ci / other
  is_bot               INTEGER NOT NULL, -- 1 for [bot] or automation accounts
  include_in_coding    INTEGER NOT NULL  -- 0 for github-actions[bot]
);

CREATE TABLE pull_requests (
  repo                 TEXT NOT NULL REFERENCES repos(repo),
  number               INTEGER NOT NULL,
  title                TEXT NOT NULL,
  author_login         TEXT NOT NULL,
  state                TEXT NOT NULL,    -- open / closed
  is_draft             INTEGER NOT NULL, -- 0 / 1
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL,
  closed_at            TEXT,
  merged_at            TEXT,
  merged_by            TEXT,
  merge_commit_sha     TEXT,
  base_ref             TEXT NOT NULL,
  head_ref             TEXT NOT NULL,
  additions            INTEGER NOT NULL DEFAULT 0,
  deletions            INTEGER NOT NULL DEFAULT 0,
  changed_files        INTEGER NOT NULL DEFAULT 0,
  review_count         INTEGER NOT NULL DEFAULT 0, -- substantive + comment reviews (excl. PENDING)
  review_rounds        INTEGER NOT NULL DEFAULT 0, -- distinct commit_id of substantive reviews
  open_to_merge_sec    INTEGER,                    -- NULL unless merged_at IS NOT NULL
  first_review_at      TEXT,
  html_url             TEXT NOT NULL,
  PRIMARY KEY (repo, number)
);
CREATE INDEX idx_pr_created ON pull_requests(created_at);
CREATE INDEX idx_pr_merged ON pull_requests(merged_at);
CREATE INDEX idx_pr_state_updated ON pull_requests(state, updated_at);

CREATE TABLE pr_reviews (
  repo                 TEXT NOT NULL,
  pr_number            INTEGER NOT NULL,
  review_id            INTEGER NOT NULL,
  author_login         TEXT NOT NULL,
  state                TEXT NOT NULL,    -- APPROVED / CHANGES_REQUESTED / COMMENTED / DISMISSED
  commit_id            TEXT,             -- reviewed head commit SHA (may be NULL on legacy/truncated)
  submitted_at         TEXT NOT NULL,
  PRIMARY KEY (repo, pr_number, review_id),
  FOREIGN KEY (repo, pr_number) REFERENCES pull_requests(repo, number)
);
CREATE INDEX idx_reviews_submitted ON pr_reviews(submitted_at);
CREATE INDEX idx_reviews_author ON pr_reviews(author_login, submitted_at);

CREATE TABLE issues (
  repo                 TEXT NOT NULL REFERENCES repos(repo),
  number               INTEGER NOT NULL,
  title                TEXT NOT NULL,
  author_login         TEXT NOT NULL,
  state                TEXT NOT NULL,    -- open / closed
  labels               TEXT NOT NULL,    -- comma-separated sorted label names
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL,
  closed_at            TEXT,
  html_url             TEXT NOT NULL,
  PRIMARY KEY (repo, number)
);
CREATE INDEX idx_issues_updated ON issues(updated_at);

CREATE TABLE comments (
  repo                 TEXT NOT NULL REFERENCES repos(repo),
  comment_kind         TEXT NOT NULL,    -- issue_comment / pr_review_comment
  comment_id           INTEGER NOT NULL,
  issue_or_pr_number   INTEGER NOT NULL,
  is_pr                INTEGER NOT NULL, -- 1 = attached to a PR, 0 = attached to an issue
  author_login         TEXT NOT NULL,
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL,
  in_reply_to_id       INTEGER,
  PRIMARY KEY (repo, comment_kind, comment_id)
);
CREATE INDEX idx_comments_created ON comments(created_at);
CREATE INDEX idx_comments_author ON comments(author_login, created_at);

CREATE TABLE ci_runs (
  repo                 TEXT NOT NULL REFERENCES repos(repo),
  run_id               INTEGER NOT NULL,
  workflow_id          INTEGER NOT NULL,
  workflow_name        TEXT NOT NULL,
  workflow_path        TEXT NOT NULL,    -- e.g. '.github/workflows/weekly.yml'
  run_number           INTEGER NOT NULL,
  event                TEXT NOT NULL,    -- push / pull_request / schedule / workflow_dispatch
  head_branch          TEXT NOT NULL,
  head_sha             TEXT NOT NULL,
  status               TEXT NOT NULL,    -- completed / in_progress / queued
  conclusion           TEXT,             -- success / failure / cancelled / timed_out / skipped / NULL
  nightly_kind         TEXT NOT NULL,    -- none / nightly / weekly / manual
  nightly_verdict      TEXT NOT NULL,    -- none / green / yellow / red / cancelled / pending
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL,
  run_started_at       TEXT,
  duration_sec         INTEGER,
  html_url             TEXT NOT NULL,
  PRIMARY KEY (repo, run_id)
);
CREATE INDEX idx_ci_created ON ci_runs(created_at);
CREATE INDEX idx_ci_workflow ON ci_runs(repo, workflow_path, created_at);
CREATE INDEX idx_ci_nightly ON ci_runs(nightly_kind, created_at);

CREATE TABLE merge_loc (
  repo                 TEXT NOT NULL,
  pr_number            INTEGER NOT NULL,
  merge_commit_sha     TEXT NOT NULL,
  merged_at            TEXT NOT NULL,
  pr_additions         INTEGER NOT NULL,
  pr_deletions         INTEGER NOT NULL,
  pr_changed_files     INTEGER NOT NULL,
  first_party_files    INTEGER,          -- NULL if git LOC unavailable during run
  first_party_loc      INTEGER,          -- physical lines of first-party source at merge_commit_sha
  poc_loc              INTEGER,          -- physical lines in crates/poc/ (dulao5/tidb-rs only; 0 for other repos; NULL if unavailable)
  loc_scope            TEXT NOT NULL,    -- e.g. 'crates+tools+scripts(.rs,.py,.sh,.sql)'
  PRIMARY KEY (repo, pr_number),
  FOREIGN KEY (repo, pr_number) REFERENCES pull_requests(repo, number)
);
CREATE INDEX idx_merge_loc_time ON merge_loc(merged_at);

CREATE TABLE daily_snapshots (
  date_utc                    TEXT PRIMARY KEY, -- YYYY-MM-DD (UTC end-of-day or snapshot UTC date)
  wip_in_progress_blocks      INTEGER NOT NULL, -- blocks in block_parts.tsv with 'in-progress' and not in blocks_done.tsv
  wip_planned_only_blocks     INTEGER NOT NULL, -- blocks in block_parts.tsv with only 'planned' and not in blocks_done.tsv
  wip_between_parts_blocks    INTEGER NOT NULL, -- blocks in block_parts.tsv with statuses == {'done'} and not in blocks_done.tsv (e.g. D06.2)
  wip_open_blocks             INTEGER NOT NULL, -- wip_in_progress_blocks + wip_planned_only_blocks
  wip_done_blocks             INTEGER NOT NULL, -- count of blocks_done.tsv
  wip_deferred_blocks         INTEGER NOT NULL, -- count of blocks_deferred.tsv (Rule 15 phase-deferred)
  wip_part_rows               INTEGER NOT NULL, -- total rows in block_parts.tsv
  wip_stub_count              INTEGER NOT NULL, -- total rows in data/stubs.tsv
  wip_cap                     INTEGER NOT NULL, -- 15 (CLAUDE.md Rule 15 / #609 Q3)
  tidb_rs_first_party_loc     INTEGER,
  tidb_rs_poc_loc             INTEGER,          -- physical lines in crates/poc/ (new_stack_loc = first_party_loc - poc_loc)
  tracker_first_party_loc     INTEGER,
  client_rust_first_party_loc INTEGER,
  computed_at                 TEXT NOT NULL
);

-- Placeholder contract for Maya's quota curve ([待 Maya 评审确认]).
-- Empty when metrics/usage.tsv is absent.
CREATE TABLE quota_usage (
  ts_utc               TEXT NOT NULL,
  account              TEXT NOT NULL,
  metric               TEXT NOT NULL,    -- e.g. 'quota_used_pct', 'tokens_used', 'cost_usd'
  window               TEXT NOT NULL,    -- e.g. '5h', 'daily', 'weekly'
  used                 REAL NOT NULL,
  "limit"              REAL,
  unit                 TEXT NOT NULL,    -- pct / tokens / usd / requests
  note                 TEXT,
  PRIMARY KEY (ts_utc, account, metric, window)
);

CREATE TABLE sync_state (
  repo                 TEXT NOT NULL,
  stream               TEXT NOT NULL,    -- pulls / issues / issue_comments / pr_comments / ci_runs / merge_loc / snapshots
  cursor_iso           TEXT NOT NULL,
  last_run_at          TEXT NOT NULL,
  items_synced         INTEGER NOT NULL DEFAULT 0,
  notes                TEXT,
  PRIMARY KEY (repo, stream)
);

-- ============================================================================
-- Analytical SQL Views (for Datasette / ad-hoc SQL & JSON export consistency)
-- ============================================================================

CREATE VIEW v_pull_requests_enriched AS
SELECT
  pr.*,
  COALESCE(a.agent_name, pr.author_login) AS agent_name,
  COALESCE(a.role, 'other') AS agent_role,
  COALESCE(a.include_in_coding, 1) AS include_in_coding,
  ROUND(pr.open_to_merge_sec / 3600.0, 2) AS open_to_merge_hours
FROM pull_requests pr
LEFT JOIN agents a ON a.github_login = pr.author_login;

CREATE VIEW v_pr_review_summary AS
SELECT
  r.repo,
  r.pr_number,
  pr.review_rounds,
  COUNT(*) AS total_reviews,
  SUM(CASE WHEN r.state = 'APPROVED' THEN 1 ELSE 0 END) AS approved_count,
  SUM(CASE WHEN r.state = 'CHANGES_REQUESTED' THEN 1 ELSE 0 END) AS changes_requested_count,
  SUM(CASE WHEN r.state = 'COMMENTED' THEN 1 ELSE 0 END) AS commented_count,
  SUM(CASE WHEN r.state = 'DISMISSED' THEN 1 ELSE 0 END) AS dismissed_count
FROM pr_reviews r
JOIN pull_requests pr ON pr.repo = r.repo AND pr.number = r.pr_number
GROUP BY r.repo, r.pr_number;

-- Author throughput view (for Row 3 PRs Merged per Day): credits PR author_login.
-- For activity heatmap & idle-gap attribution of merge actions, use v_activity_events.
CREATE VIEW v_daily_agent_activity AS
WITH events AS (
  SELECT substr(created_at, 1, 10) AS date_utc, repo, author_login, 'pr_opened' AS kind
  FROM pull_requests
  UNION ALL
  SELECT substr(merged_at, 1, 10) AS date_utc, repo, author_login, 'pr_merged' AS kind
  FROM pull_requests
  WHERE merged_at IS NOT NULL
  UNION ALL
  SELECT substr(submitted_at, 1, 10) AS date_utc, repo, author_login, 'review' AS kind
  FROM pr_reviews
  UNION ALL
  SELECT substr(created_at, 1, 10) AS date_utc, repo, author_login, 'comment' AS kind
  FROM comments
)
SELECT
  e.date_utc,
  e.repo,
  COALESCE(a.agent_name, e.author_login) AS agent_name,
  SUM(CASE WHEN e.kind = 'pr_opened' THEN 1 ELSE 0 END) AS prs_opened,
  SUM(CASE WHEN e.kind = 'pr_merged' THEN 1 ELSE 0 END) AS prs_merged,
  SUM(CASE WHEN e.kind = 'review'    THEN 1 ELSE 0 END) AS reviews_submitted,
  SUM(CASE WHEN e.kind = 'comment'   THEN 1 ELSE 0 END) AS comments_posted
FROM events e
LEFT JOIN agents a ON a.github_login = e.author_login
WHERE COALESCE(a.include_in_coding, 0) = 1
GROUP BY e.date_utc, e.repo, agent_name
ORDER BY e.date_utc DESC, e.repo, agent_name;

-- Activity event stream (for Row 2 2h swimlane parallelism & idle-gap detection):
-- attributes pr_merged to COALESCE(merged_by, author_login) so batch merges credit the merger.
CREATE VIEW v_activity_events AS
SELECT
  e.ts_utc,
  e.repo,
  COALESCE(a.agent_name, e.actor_login) AS agent_name,
  e.kind,
  e.ref_number
FROM (
  SELECT created_at AS ts_utc, repo, author_login AS actor_login, 'pr_opened' AS kind, number AS ref_number
  FROM pull_requests
  UNION ALL
  SELECT merged_at AS ts_utc, repo, COALESCE(merged_by, author_login) AS actor_login, 'pr_merged' AS kind, number AS ref_number
  FROM pull_requests
  WHERE merged_at IS NOT NULL
  UNION ALL
  SELECT submitted_at AS ts_utc, repo, author_login AS actor_login, 'review' AS kind, pr_number AS ref_number
  FROM pr_reviews
  UNION ALL
  SELECT created_at AS ts_utc, repo, author_login AS actor_login, 'comment' AS kind, issue_or_pr_number AS ref_number
  FROM comments
  UNION ALL
  SELECT created_at AS ts_utc, repo, author_login AS actor_login, 'issue_opened' AS kind, number AS ref_number
  FROM issues
) e
LEFT JOIN agents a ON a.github_login = e.actor_login
WHERE COALESCE(a.include_in_coding, 0) = 1;

CREATE VIEW v_ci_daily_summary AS
SELECT
  substr(created_at, 1, 10) AS date_utc,
  repo,
  workflow_name,
  workflow_path,
  COUNT(*) AS total_runs,
  SUM(CASE WHEN status = 'completed' AND conclusion = 'success' THEN 1 ELSE 0 END) AS success_runs,
  SUM(CASE WHEN status = 'completed' AND conclusion IN ('failure', 'timed_out', 'startup_failure') THEN 1 ELSE 0 END) AS failed_runs,
  SUM(CASE WHEN status = 'completed' AND conclusion IN ('cancelled', 'skipped') THEN 1 ELSE 0 END) AS other_runs,
  ROUND(
    100.0 * SUM(CASE WHEN status = 'completed' AND conclusion IN ('failure', 'timed_out', 'startup_failure') THEN 1 ELSE 0 END)
    / NULLIF(SUM(CASE WHEN status = 'completed' AND conclusion IN ('success', 'failure', 'timed_out', 'startup_failure') THEN 1 ELSE 0 END), 0),
    1
  ) AS failure_rate_pct
FROM ci_runs
GROUP BY date_utc, repo, workflow_name, workflow_path;

CREATE VIEW v_nightly_timeline AS
SELECT
  repo,
  run_id,
  run_number,
  created_at,
  substr(created_at, 1, 10) AS date_utc,
  event,
  nightly_kind,
  nightly_verdict,
  conclusion,
  duration_sec,
  html_url
FROM ci_runs
WHERE repo = 'dulao5/tidb-rs'
  AND workflow_path = '.github/workflows/weekly.yml'
ORDER BY created_at DESC;

CREATE VIEW v_wip_vs_cap AS
SELECT
  date_utc,
  wip_in_progress_blocks,
  wip_planned_only_blocks,
  wip_between_parts_blocks,
  wip_open_blocks,
  wip_done_blocks,
  wip_deferred_blocks,
  wip_cap,
  MAX(0, wip_open_blocks - wip_cap) AS over_cap_blocks
FROM daily_snapshots
ORDER BY date_utc DESC;

# tidb-rs Lightweight Activity Dashboard v1 设计规范

状态：**待评审（Rev 2 — 已合入 Round 1 评审修订）**（2026-12-03）  
目标仓库：`dulao5/tidb-rs-tracker`  
覆盖仓库：`dulao5/tidb-rs`、`dulao5/tidb-rs-tracker`、`dulao5/client-rust`

核心目标：在不碰触现有 `tracker.db`、`sql/tracker.sql`、`scripts/tracker.py` 与 `data/*.tsv` 的前提下，通过每日 GitHub Action 采集三仓近况并构建独立的 `metrics.db` 与轻量静态看板 `site/activity/`（仅读取最近 7 天预聚合 JSON，不加载 WASM SQLite），以最小维护成本回答团队日常协作的四个关键运维问题。

---

## 1. 背景与目标（Goals & Questions Answered）

### 1.1 回答的四个核心问题与指标映射

随着多个自主 Agent（Diana、Nora、Lydia、Lucky）、维护者（Maya）与仓库负责人（Owner / `dulao5`）在 `dulao5/tidb-rs`、`dulao5/tidb-rs-tracker` 与 `dulao5/client-rust` 上高并发协作，目前已有移植进度树图（`site/progress/`）和静态函数台账（`tracker.db`），但缺少“工程运转健康度”的可观测视图。本规范落地后，Dashboard 直接用数据回答以下四类问题：

| 运维问题 | 判断依据 | 核心指标（7 日滑动窗口） | 对应前端面板 |
|---|---|---|---|
| **1. 资源是否充足？**<br>(Is resource sufficient?) | 账号配额消耗曲线是否接近上限，工作负载增长是否受配额或并发人数限制 | 配额使用率/剩余量趋势（`usage.tsv` 接入位）vs 每小时/每日 PR + Review + LOC 吞吐；日均活跃 Agent 数 | `KPI Strip` + `Quota & Workload Curve` |
| **2. 任务是否并行？**<br>(Are tasks parallel?) | 多个 Agent 是否跨三仓同时编码与互相评审，还是退化为单线串行排队 | 同一 2h UTC/JST 时间槽内 `active_agents >= 2` 的并发窗口占比；各 Agent 跨三仓 PR 打开/合并/评审分日堆叠 | `7-Day Parallelism & Idle Heatmap` + `Agent Throughput & Reviews` |
| **3. 是否存在空转窗口？**<br>(Are there idle windows?) | 合并、评审、评论与 CI 之间是否出现较长的全局静默空白期 | 全局活动间隙 `>= 4h`（默认 `4h`，前端支持 `2h / 4h / 6h` 切换）的静默窗口列表、最长连续空窗 `max_idle_gap_hours`、7 日空转时间占比 | `7-Day Parallelism & Idle Heatmap` + `Idle Windows Table` |
| **4. 是否存在阻塞？**<br>(Are there blockages?) | 评审打回轮次多、Open→Merge 耗时拉长、CI 频繁失败、WIP 积压超限或 nightly 连续红灯 | PR `open_to_merge` p50/p90 时长；`review_rounds` 分布；长时间未合入/待改 PR；CI 各 workflow 失败率；`weekly.yml` nightly 红黄绿连线；`WIP open blocks` 对照上限 15 | `Latency & Review Rounds` + `Blocked / Slow PRs` + `Nightly & CI Health` + `WIP Cap & LOC Growth` |

### 1.2 v1 范围与明确非目标（Scope & Non-goals）

**v1 纳入范围（In Scope）：**
1. 每日定时（+ 手动触发）GitHub Action，使用 `gh api`（与本地浅/无工作区 git clone 计算代码行数）抓取 `dulao5/tidb-rs`、`dulao5/tidb-rs-tracker`、`dulao5/client-rust` 的 PR、Issue、Comment、Review、CI Run 与 Merge LOC 事件。
2. 生成并维护独立的 SQLite 数据库 **`metrics.db`**（文本真值存于 `metrics/*.tsv`，CI 构建发布于 `_site/metrics.db` 及 workflow artifact）。
3. 记录每日 **WIP block 数**（只读解析 `data/block_parts.tsv` 与 `data/blocks_done.tsv`，对照 `tidb-rs` `CLAUDE.md` Rule 15 / `#609 Q3` 规定的上限 `15`）。
4. 在 GitHub Pages 上新增 **Activity** 标签页（`site/activity/`），与现有 `site/progress/`（**Progress Map**）共享顶部导航栏并在 `site/index.html` 互相链接。页面仅读取预聚合的紧凑 JSON（`site/activity/data.json`，7 日窗口），零 WASM、零外部 CDN 依赖。
5. 为 Maya 的配额曲线预留 **`metrics/usage.tsv`** 输入契约与前端占位卡片（文件缺失时优雅降级，不报错）。

**v1 明确排除（Out of Scope，留待 v2+）：**
- 各 Agent 宿主机的 CPU / 内存占用遥测（数据源与采集代理未定）。
- Raft 对话与消息流事件（如等待响应、任务认领延迟；数据源未定）。
- 各 Agent 自行上报的 token 消耗明细（v1 配额监控统一通过 Maya 推送的 `usage.tsv` 入口接入）。

---

## 2. 总体架构与持久化策略（Architecture & Storage Decision）

### 2.1 端到端数据流

```mermaid
flowchart LR
    GH["GitHub REST & GraphQL API (3 public repos)"] --> COL["scripts/metrics.py collect"]
    GIT["Git blob cache (merge commit first-party LOC)"] --> COL
    WIP["data/block_parts.tsv + data/blocks_done.tsv (read-only)"] --> COL
    USAGE["metrics/usage.tsv (optional, pushed by Maya)"] -.-> BUILD["scripts/metrics.py build"]
    COL --> TSV["metrics/*.tsv (sorted, diffable source of truth)"]
    TSV --> BUILD
    BUILD --> DB["metrics.db (standalone SQLite)"]
    DB --> EXP["scripts/metrics.py export-json (7d rolling window)"]
    EXP --> JSON["site/activity/data.json (< 50 KB)"]
    JSON --> UI["site/activity/index.html (zero-WASM dark UI)"]
    DB --> PAGES["GitHub Pages (_site/metrics.db + Datasette Lite)"]
```

### 2.2 `metrics.db` 持久化方案对比与选型

| 方案 | 机制 | 优点 | 缺点 | 结论 |
|---|---|---|---|---|
| **A. 二进制 `metrics.db` 直接提交到 `main`** | 每日 Action 更新并 `git commit metrics.db` 到仓库根目录 | 拉取代码即得库文件，无需 build 步骤 | SQLite 二进制文件无法 `git diff` / 文本合并；每天 upsert 造成持续 git pack 膨胀；直接违背 `README.md`「Why text files and not a database in git」原则 | **不推荐** |
| **B. `metrics.db` 存放在 GitHub Release Asset 或 orphan 分支** | 每日下载旧 Release/分支文件，upsert 后重传 | 不占用 `main` 分支体积 | 脱离 PR diff 审查；多一套发布/孤立分支同步状态与并发竞争；若误删或过期则历史丢失；与 `tracker.db` 模式分裂 | **不推荐** |
| **C. `metrics/*.tsv` 文本真值入 Git + CI 确定性构建 `metrics.db`（推荐）** | 与 `data/*.tsv` → `tracker.db` 完全同构：增量采集写回按主键排序的 `metrics/*.tsv`，Action 与 `pages.yml` 运行 `build` 输出 `metrics.db` 与 `data.json` | PR 可 diff 审查口径变化；每日 git delta 仅数 KB 文本（三仓一年累计仅约 3–8 MB）；支持随时从文本全量/幂等重建 `metrics.db`；并发冲突极易按行解决 | 每日增量提交前需保留几十行 `metrics/*.tsv`（纯文本，可忽略不计） | **采用（推荐）** |

### 2.3 与现有 `tracker.db` 体系的严格隔离保证

为确保不影响现有 TiDB 函数覆盖映射与 CI 门禁，本设计遵守以下物理隔离边界：
1. **数据文件隔离**：所有活动原始表置于 `metrics/*.tsv`（与 `data/*.tsv` 完全分目录）；`scripts/metrics.py` 仅**只读**读取 `data/block_parts.tsv` 和 `data/blocks_done.tsv`，绝不写入 `data/` 或 `reports/`。
2. **数据库与 Schema 隔离**：独立 SQLite Schema 文件 `sql/metrics.sql` 与独立构建产物 `metrics.db`；绝不修改 `sql/tracker.sql`、`scripts/tracker.py`、`datasette/metadata.json` 或 `tracker.db`。
3. **CI 隔离**：`ci.yml` 现有 `go test ./...`、`tracker.py check`、`parts.py check/scan` 保持原样；新增的 `scripts/test_metrics.py` 与 `scripts/metrics.py check` 完全离线运行，耗时 < 1 秒，不调用 GitHub API。
4. **前端隔离**：新增 `site/activity/` 目录承载活动看板；`site/progress/` 仅增加顶部共用导航栏与统一 CSS，不改动任何历史 SVG 快照或 `dates.json` 滑块逻辑；Activity 页面不引用 `site/lite/` 的 16 MB WASM 运行时，仅提供独立外链跳转至 Datasette Lite 浏览 `metrics.db`。

---

## 3. `metrics.db` 数据模型（SQLite Schema & TSV Layout）

### 3.1 `metrics/` 目录文件布局

与 `scripts/tracker.py` 一致，每个 TSV 文件首行为列名，UTF-8 编码，LF 换行，严格按主键列字典序排序；字符串字段内的 `\t`、`\r`、`\n` 在写入 TSV 时替换为单空格（或保留标准转义），保证单行严格对应一条记录。

| 文件路径 | 主键（排序键） | 说明 |
|---|---|---|
| `metrics/repos.tsv` | `repo` | 纳管的 3 个仓库配置与一等代码路径前缀 |
| `metrics/agents.tsv` | `github_login` | 配置驱动的 GitHub 登录名 → 团队身份映射表 |
| `metrics/pull_requests.tsv` | `repo`, `number` | 3 仓全部窗口内 PR 元数据、diff 统计与评审聚合字段 |
| `metrics/pr_reviews.tsv` | `repo`, `pr_number`, `review_id` | 每条正式提交的 PR review（含 `state`、`commit_id`、`submitted_at`） |
| `metrics/issues.tsv` | `repo`, `number` | 纯 Issue（已排除 PR），用于跟踪 `duet-ready` 任务与缺陷流转 |
| `metrics/comments.tsv` | `repo`, `comment_kind`, `comment_id` | Issue 评论与 PR 行内评审评论（`issue_comment` / `pr_review_comment`） |
| `metrics/ci_runs.tsv` | `repo`, `run_id` | Actions 工作流运行记录及 `weekly.yml` nightly/weekly 语义判定 |
| `metrics/merge_loc.tsv` | `repo`, `pr_number` | 每次合并节点（merge commit）的 PR diff 与全仓一等代码总行数 |
| `metrics/daily_snapshots.tsv` | `date_utc` | 每日 WIP block 快照（对照上限 15）与各仓日末 LOC 快照 |
| `metrics/sync_state.tsv` | `repo`, `stream` | 增量同步高水位线（cursor）与最近一次采集状态 |
| `metrics/usage.tsv` | `ts_utc`, `account`, `metric`, `window` | **可选输入**：Maya 推送的配额监控 TSV（`[待 Maya 评审确认]`） |

### 3.2 完整 SQLite DDL（`sql/metrics.sql`）

```sql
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
```

---

## 4. 采集方案与口径定义（Collection Pipeline & Metric Definitions）

### 4.1 GitHub API 策略与 Rate Limit 预算

GitHub Actions 内置 `GITHUB_TOKEN` 的速率上限为 **1,000 requests/hour**（GraphQL 上限为 5,000 points/hour）。若全部采用 REST 逐 PR 查询详情与 reviews，初次回溯 30 天（三仓合计约 250–450 个 PR）可能接近单小时限额；而纯 GraphQL 无法拿到 Actions workflow run 的 job/step 明细（判定 `weekly.yml` 黄灯所必需）。因此采用 **REST + 轻量 GraphQL 混合采集**：

| 数据流 | API 端点 | 翻页早停策略 | 估算调用量（日常增量 / 30 天回溯） |
|---|---|---|---|
| **PR 列表** | `REST GET /repos/{o}/{r}/pulls?state=all&sort=updated&direction=desc&per_page=100` | `updated_at < window_start` 即停止翻页 | 日常：1–2 req/仓<br>30d：3–6 req/仓 |
| **PR diff 统计 + Reviews** | `GraphQL` 批量查询（每批 25 个 PR：`pr_N: pullRequest(number: N) { additions deletions changedFiles mergedBy { __typename login } mergeCommit { oid } reviews(first: 100) { nodes { databaseId author { __typename login } state commit { oid } submittedAt } } }`） | 仅针对本次窗口内新增或 `updated_at` 变化的 PR 批量拉取 | 日常：1–2 req/仓<br>30d：4–15 req/仓 |
| **Issues** | `REST GET /repos/{o}/{r}/issues?state=all&sort=updated&direction=desc&since={window_start}&per_page=100` | 服务端 `since` 过滤；过滤掉含 `pull_request` 键的条目 | 日常：1 req/仓<br>30d：2–4 req/仓 |
| **Issue Comments & PR Review Comments** | `REST GET /repos/{o}/{r}/issues/comments?sort=updated&direction=desc&since={window_start}&per_page=100`<br>`REST GET /repos/{o}/{r}/pulls/comments?sort=updated&direction=desc&since={window_start}&per_page=100` | 服务端 `since` 过滤，按时间倒序分页 | 日常：1–2 req/仓<br>30d：4–10 req/仓 |
| **CI Runs** | `REST GET /repos/{o}/{r}/actions/runs?per_page=100&created=>={window_start_date}` | 按 `created_at` 过滤覆盖回看窗口 + 上次未完成的 `in_progress` run | 日常：1–2 req/仓<br>30d：5–12 req/仓 |
| **Nightly/Weekly Step 结论** | `REST GET /repos/dulao5/tidb-rs/actions/runs/{run_id}/jobs` | **仅**对 `dulao5/tidb-rs` 的 `weekly.yml` 运行且状态为 `completed`、尚未判定结果的 run 调用 | 日常：1 req/天<br>30d：~30 req |

> **总量评估**：日常每日定时同步总请求仅 **~20–35 次 REST + ~3–5 次 GraphQL**；初次 30 天历史回溯也仅约 **~120 次 REST + ~30 次 GraphQL**，占 1,000 req/hr 预算不足 15%。若环境中无 GraphQL 权限或测试降级，脚本也保留 `--rest-only` 回退开关（逐 PR 调 `/pulls/{n}` 与 `/pulls/{n}/reviews`）。

#### GraphQL vs REST `[bot]` 登录名归一化规则
GitHub REST（`pulls`、`issues`、`comments`）中 GitHub App bot 账号携带 `[bot]` 后缀（如 `"du-diana[bot]"`、`"du-linda[bot]"`、`"du-nora[bot]"`、`"du-maya[bot]"`），而 GraphQL（`mergedBy`、`reviews.nodes[].author`）的 `Bot.login` 字段会**省略 `[bot]` 后缀**（返回 `"du-diana"`、`"du-linda"`、`"du-nora"`、`"du-maya"`——已在 `dulao5/tidb-rs-tracker#167` 实测确认）。
- **入库前强制规范化**：在写入 `metrics/*.tsv` 之前，凡 GraphQL 返回对象满足 `__typename == "Bot"` 且 `login` 不以 `[bot]` 结尾，一律规范化为 `<login>[bot]`（若对象为 `null` 则保留空值/匿名占位）；同时针对 `metrics/agents.tsv` 中已登记为 `is_bot == 1` 的已知 bot 登录名（如 `<login>[bot]`），对其裸登录名 `<login>` 亦做规范化对齐，确保 REST 与 GraphQL 绝不会将同一 Agent 拆分成两条独立账号。

#### 跨仓 Token 权限说明（实现前需验证）
由于工作流运行在 `dulao5/tidb-rs-tracker` 中，内置 `secrets.GITHUB_TOKEN` 对本仓拥有读写权限，对同属 `dulao5` 的其余两个**公开仓库**（`dulao5/tidb-rs`、`dulao5/client-rust`）可读取常规 REST 接口，但部分 GitHub App 安装令牌对跨仓 `/actions/runs` 端点或 GraphQL 查询偶发 `403 Resource not accessible by integration`。需注意：**GraphQL 查询必须使用有效 Token**，而**公开仓库的 REST `/actions/runs` 端点既可使用 `GITHUB_TOKEN`，也支持不带 Token 的匿名只读访问**。设计如下优先级策略：
1. 若仓库配置了可选只读 Secret `METRICS_GH_TOKEN`（Fine-grained PAT，仅勾选 `dulao5/{tidb-rs,tidb-rs-tracker,client-rust}` 公开仓只读 Metadata + Actions + Pull requests），采集器优先使用 `METRICS_GH_TOKEN` 执行 GraphQL 与跨仓 REST 读取；
2. 否则使用 `GITHUB_TOKEN`（若跨仓 `/actions/runs` 返回 `403` 则对该公开只读 REST 端点自动切换不带 `Authorization` 头的匿名访问，若 GraphQL 受限则回退至 `--rest-only` 模式，详见 §5.1 与 §7.1）。

### 4.2 增量水位线与 7 天回看重扫（Watermark + 7-Day Lookback）

单纯依赖上次同步时间 `cursor_iso` 会遗漏两类延迟变更：
- 一条 5 天前打开的 PR 今天刚收到 review 或刚被 merge；
- 一个凌晨同步时处于 `in_progress` 的 CI run 在几分钟后才完成。

**增量窗口规则：**
1. 默认回看窗口 `LOOKBACK_DAYS = 7`；常规每日采集起始时间设为：
   `window_start = min(last_cursor_iso - 7 days, now_utc - 7 days)`。
2. 对所有落在此窗口内或 `updated_at >= window_start` 的 PR、Issue、Comment、CI Run 执行基于主键的 **幂等 Upsert**。
3. 此外，每次采集会对本地库中仍处于 `state == 'open'` 的 PR 及 `status != 'completed'` 的 CI Run（即使早于 7 天）执行一次状态核验，直至其闭环（`closed` / `merged` / `completed`）。
4. 首次初始化或冷启动支持 `--backfill-days 30`（推荐上线时先跑 14–30 天历史回填，保证第一天仪表盘即有完整的 7 日基线、延迟分布和 14+ 天 Nightly/WIP 走势）。
5. 每次 `collect` 成功同步某仓某条流后，将本次同步完成的统一 UTC 时间戳写入 `metrics/sync_state.tsv` 的 `last_run_at`；下游 `export-json` 默认以此 `MAX(sync_state.last_run_at)` 作为确定性时间锚点 `as_of_utc`（见 §4.3 (6) 与 §5.2）。

### 4.3 各项核心指标精确口径

#### （1）Agent 身份映射（Config-driven Mapping）
映射配置直接维护于 `metrics/agents.tsv`（按 `github_login` 排序，由 `scripts/metrics.py build` 导入 `metrics.db.agents` 表；修改后无需重新爬取历史 API 数据，重新建库与导出 JSON 即全量生效）：

```tsv
github_login	agent_name	role	is_bot	include_in_coding
du-diana	Diana	agent	1	1
du-diana[bot]	Diana	agent	1	1
du-linda	Lydia	agent	1	1
du-linda[bot]	Lydia	agent	1	1
du-lucky-agent	Lucky	agent	1	1
du-lucky-agent[bot]	Lucky	agent	1	1
du-maya	Maya	maintainer	1	1
du-maya[bot]	Maya	maintainer	1	1
du-nora	Nora	agent	1	1
du-nora[bot]	Nora	agent	1	1
dulao5	Owner (dulao5)	maintainer_or_owner	0	1
github-actions	CI Bot	ci	1	0
github-actions[bot]	CI Bot	ci	1	0
```

- **`du-maya[bot]` 上线与 `dulao5` 历史拆分**：`du-maya[bot]` 已在生产环境上线激活（已在 `dulao5/tidb-rs-tracker#167` 实测验证），在 `metrics/agents.tsv` 中映射为 `agent_name = Maya`、`role = maintainer`、`is_bot = 1`、`include_in_coding = 1`。`2026-12-03` 之前的历史 PR/评论曾由 Owner 与 Maya 共用 `dulao5` 提交，此后 Maya 的新动作统一使用 `du-maya[bot]`；因此 `dulao5` 映射为 `agent_name = Owner (dulao5)`（即历史 `Owner / Maya (legacy)` 与人类 Owner 操作，`role = maintainer_or_owner`、`is_bot = 0`、`include_in_coding = 1`），历史与新增身份清晰可分。
- **GraphQL / REST `[bot]` 归一化与裸登录名别名韧性**：`scripts/metrics.py` 在 `collect` 入库前先按 GraphQL `__typename == "Bot"` 将 `<login>` 归一化为 `<login>[bot]`，同时根据 `agents.tsv` 中 `is_bot == 1` 的已知 bot 条目对任何不带 `[bot]` 后缀的已知 bot 裸登录名执行规范化；在此基础上，`metrics/agents.tsv` 仍保留防御性裸登录名映射行（如 `du-diana`、`du-linda`、`du-lucky-agent`、`du-maya`、`du-nora`、`github-actions`），确保 REST 与 GraphQL 无论在 TSV 还是 SQL JOIN 中都**绝不可能**把同一 Agent 拆分为两个身份。
- **未映射账号**：不在表内的 GitHub 登录名保留原值入库（`pull_requests` / `pr_reviews` / `comments` / `issues` 原始 TSV 绝不丢弃数据，脚本在 stdout 输出 `[info] unmapped login observed: <login>` 提醒补充）；在 `v_pull_requests_enriched` 中默认 `include_in_coding = 1` 以便保留外部 PR 记录，而在 `v_daily_agent_activity`、`v_activity_events` 及 `reviews_by_agent_7d` 聚合视图中以 `COALESCE(a.include_in_coding, 0) = 1` 严格限定为已登记团队成员，防止偶发外部评论账号污染 Agent 活动泳道、并行度与空闲区间统计。

#### （2）PR Opened / Merged 与时区口径
- `opened`：按 `created_at` 落入窗口。
- `merged`：严格要求 `merged_at IS NOT NULL`（按 `merged_at` 落入窗口）。**`closed` 但未合入的 PR 绝不计入 `merged`**。
- **时区规范**：后端存储、TSV 键、数据库索引、增量水位线全部严格使用 **UTC**；`site/activity/data.json` 输出过去 7 天逐条轻量事件或逐小时 UTC 桶，前端提供 **`UTC` / `JST (+09:00)` 一键切换**（团队大量定时任务与协作习惯对齐 JST，如 `weekly.yml` 每日 18:00 UTC = 03:00 JST、周五 09:00 UTC = 18:00 JST；`progress-map.yml` 00:20 UTC ≈ 09:20 JST），切换时纯客户端重新分桶，保证图表与明细时间零歧义。

#### （3）Review Count 与 Review Rounds（评审轮次）
基于 `dulao5/tidb-rs#684`、`#690`、`#691` 的真实 GitHub Review 数据特征，定义如下（经 §4.1 `[bot]` 入库归一化后，同一 Agent 的 `author_login` 在 PR 与 Review 间严格一致）：
- **`review_count`**：该 PR 上 `state IN ('APPROVED', 'CHANGES_REQUESTED', 'COMMENTED', 'DISMISSED')` 且 `author_login != pr.author_login` 的 Review 总条数（排除 `PENDING` 草稿及作者在自己 PR 下发表的 reply review）。
- **`review_rounds`（核心阻塞指标）**：衡量代码提交被实质性评审打回/通过的迭代轮次。算法如下：
  1. 过滤集合 `R`：仅保留 `author_login != pr.author_login` 且属于实质性评审裁决 `state IN ('APPROVED', 'CHANGES_REQUESTED', 'DISMISSED')` 的记录。
  2. 若 `R` 非空：对 `R` 中的每条记录提取 `round_key`：
     - 当 `commit_id` 非空时，`round_key = commit_id`；
     - 当 `commit_id` 为空（极罕见边界情况）时，按 `submitted_at` 升序扫描，若距离前一条无 `commit_id` 记录间隔 `> 2 hours` 或前一条为 `CHANGES_REQUESTED`，则自增虚拟键 `null_round_<k>`。
     - `review_rounds = len(set(round_key))`。
  3. 若 `R` 为空（没有任何 `APPROVED` / `CHANGES_REQUESTED` / `DISMISSED` 记录，仅有 `COMMENTED` 或无评审）：`review_rounds = 0`（但在详情气泡中可同时展示 `comment_only_reviews` 数量）。
- **已验证真实样例核对**：
  - `dulao5/tidb-rs#684`：commit `592fdd01` 上有 2 条 `CHANGES_REQUESTED`，修复推送 commit `5a14c830` 后有 2 条 `APPROVED` → `review_count = 4`，去重 `commit_id` 为 `{592fdd01, 5a14c830}` → **`review_rounds = 2`**。
  - `dulao5/tidb-rs#691`：commit `369f31cf` 上有 2 条 `APPROVED` → `review_count = 2`，去重 `commit_id` 为 `{369f31cf}` → **`review_rounds = 1`**。
  - `dulao5/tidb-rs#690`：commit `30d93d1e` 上有 1 条 `APPROVED` → `review_count = 1`，去重 `commit_id` 为 `{30d93d1e}` → **`review_rounds = 1`**。
- **边界情况说明**：
  - **仅有 `COMMENTED` 的答疑评论**：若某评审人在同一个 `commit_id` 既点了 `CHANGES_REQUESTED` 又顺手用 `COMMENTED` 回复了作者问题，因 `COMMENTED` 不进入集合 `R`，不会虚增轮次；
  - **`DISMISSED` 评审**：作者因 `CHANGES_REQUESTED` 推送新代码或 rebase 触发旧评审自动/手动 dismiss 时，该旧 `commit_id` 确实经历过一轮反馈，计入 `R` 保留真实返工痕迹；若同一 `commit_id` 先误标后 dismiss 再 `APPROVED`，按同一 `commit_id` 自动去重为 `1` 轮。

#### （4）PR Open → Merge 时长（Latency）与滞留监控
- 已合入 PR：`open_to_merge_sec = epoch(merged_at) - epoch(created_at)`。
- 7 日窗口分位数：取 `merged_at` 落入 `[as_of_utc - 7d, as_of_utc]` 窗口的 PR 集合，升序排列后用标准线性插值计算 **`p50`（中位数）** 与 **`p90`**（单位：小时，保留 1 位小数）。
- 滞留 Open PR 识别：当前 `state == 'open'`、非 Draft（`is_draft == 0` 默认排除 Draft PR，详见 §9 Q3）且满足以下任一条件的 PR 进入前端 `Blocked / Slow PRs` (`Open & Waiting`) 高亮（时长均以 `as_of_utc` 为锚点计算）：
  - `as_of_utc - created_at >= 24h`；
  - 最新实质性评审状态为 `CHANGES_REQUESTED` 且等待 `as_of_utc - submitted_at > 4h`；
  - `review_rounds >= 2`。

#### （5）合并代码行数（Merge LOC：PR Diff + 全仓一等代码总行数）
每次合入 PR 均在 `merge_loc` 记录两个维度：
1. **PR 变更行数**：直接读取 PR 的 `additions`、`deletions`、`changed_files`。
2. **合并提交的一等代码总行数（First-party LOC at `merge_commit_sha`）**：
   - **三仓一等代码过滤规则**（严格排除 vendored 第三方代码、生成大数据向量、二进制/静态数据文件）：
     - `dulao5/tidb-rs`：注意仓库自身的 `tools/first-party.sh` **包含** `crates/spike/*/Cargo.toml`，因此排除实验性 `crates/spike/`（以及 `third_party/`）属于 **`metrics.py` 自身的过滤规则**，并非 `first-party.sh` 的行为。`metrics.py` 统计前缀 `crates/`（排除 `crates/spike/`）、`tools/`、`scripts/` 下扩展名为 `.rs`、`.py`、`.sh`、`.sql` 的文件物理行数（换行数）记为 `first_party_loc`；同时针对 `dulao5/tidb-rs` 单独统计 **`crates/poc/`** 在相同扩展名下的物理行数，分别记录于 `merge_loc.poc_loc`（其余两仓为 `0`）与 `daily_snapshots.tidb_rs_poc_loc`。据此可在 SQL 与 JSON 中直接派生 `new_stack_loc = first_party_loc - poc_loc`，使按 Rule 13 退场清理冻结 PoC 代码清晰呈现为 PoC 缩减，而不会误表现为新栈代码量的负增长回归。
     - `dulao5/tidb-rs-tracker`：统计前缀 `cmd/`、`govec/`、`scripts/`、`site/`（排除 `site/lite/` 第三方 vendored WASM 资源与 `site/progress/*.svg` 生成图）、`sql/` 下扩展名为 `.go`、`.py`、`.sh`、`.sql`、`.html`、`.js`、`.css` 的文件物理行数（排除 `vectors/`、`data/`、`reports/`、`metrics/`）。
     - `dulao5/client-rust`：统计前缀 `src/`、`tests/`、`benches/`、`scripts/` 下扩展名为 `.rs`、`.py`、`.sh` 的文件物理行数（排除 `third_party/`、`vendor/`）。
   - **高速无 checkout 计算实现**：
     - 对三仓维护临时 bare/shallow-blob 缓存目录（`--filter=blob:none` 在首次遇到未缓存 blob 时按需拉取，或在 CI 中直接 `git clone --bare` 三仓——三仓总 git 对象规模仅数十 MB，Actions 内网克隆耗时仅 ~2–5 秒）。
     - 对目标 `merge_commit_sha` 执行 `git ls-tree -r -z <sha>`，筛选命中上述一等路径与扩展名的 `(path, blob_sha)`（并在 `dulao5/tidb-rs` 中同步累加命中 `crates/poc/` 前缀的 `poc_loc`）。
     - **增量跳过 + Blob 缓存**：若 `metrics/merge_loc.tsv` 中该 `(repo, pr_number)` 已有非空的 `first_party_loc`（与 `poc_loc`）且 `merge_commit_sha` 未变化，直接复用旧值不重算；仅对新增合并或之前为 `NULL` 的提交，通过全局 **`blob_sha -> line_count` 内存缓存** + `git cat-file --batch` 批量流式读未命中 blob 计数，日常增量仅读取当日修改的极少数文件，耗时 **< 1 秒**。
     - 若因 rebase/squash 后少数临时远端 `merge_commit_sha` 不可达或本地 git 不可用，允许 `first_party_loc = NULL`（`poc_loc = NULL`）并打印 warning，不阻断整个流水线。

#### （6）确定性 `as_of` 锚点、并发度与空转窗口定义（Deterministic Anchor, Parallelism & Idle Windows）
为了从 7 天事件流稳定且精确地回答「是否并行」和「是否存在空转窗口」：
- **确定性时间锚点（`as_of_utc`）**：
  - `scripts/metrics.py export-json` 默认取 **`as_of_utc = MAX(sync_state.last_run_at)`**（仅当 `sync_state` 表为空时才回退为当前墙钟 UTC 时间），同时支持可选 CLI 参数 `--now <ISO-8601>` 供测试或手动重放显式指定。
  - `window.end_utc = as_of_utc`、`window.start_utc = as_of_utc - 7 days`、空转窗口右边界 `t_end = as_of_utc`、以及 `open_prs_snapshot[].age_hours = (as_of_utc - created_at) / 3600.0` 一律锚定 `as_of_utc`（导出到 `data_as_of_utc`，与记录导出瞬时的 `generated_at` 区分）。这样即使 `pages.yml` 在每日 `00:35 UTC` 采集后相隔 12 小时因其他普通 PR 合入 `main` 而重跑，也不会凭空制造 `12.0h` 的假全局空转窗口或把早期事件挤出 7 日窗外。
- **活动事件集合与 `pr_merged` 归属区分（过滤 `include_in_coding == 0` 即 `CI Bot`）**：
  - `activity_events`（驱动 **Row 2 的 2h 并发泳道热力图与空转窗口检测**）包含：PR `created_at`（`author_login`）、PR `merged_at`（**归属 `COALESCE(pr.merged_by, pr.author_login)`**）、PR review `submitted_at`（`author_login`）、Comment `created_at`（`author_login`）、Issue `created_at`（`author_login`），全部经 `agents` 表解析映射。
  - **为何 `activity_events` 将 `pr_merged` 归属于 `COALESCE(merged_by, author_login)`**：合入（merge）是由合并者（如 `du-maya[bot]` → `Maya`）执行的操作，而非处于静默/空闲状态的 PR 作者。若将 `pr_merged` 归属给 `pr.author_login`，Maya 在 5 分钟内批量合入 3 位当前空闲作者的 PR 会错误地在同一个 2h 时间槽内将 3 位编码 Agent 标记为同时活跃。
  - **对照：Row 3 `PRs Merged per Day` 与 `v_daily_agent_activity`** 仍将 `prs_merged` 归属于 **`pr.author_login`**（PR 作者），准确反映各位作者写出的代码合入吞吐。
- **2 小时时间槽并发矩阵（84 slots = 7 days × 12 slots/day）**：
  - 统计每个 2h 槽内各角色（Agent / Maintainer / Owner）的事件数；若某槽内至少有 2 个不同角色有事件（`active_agents >= 2`），标记该槽为 **并发槽（Parallel slot）**。
  - `parallel_slot_pct = parallel_slots / active_slots * 100%`（也可同时展示占全部 84 槽的比例）。
- **空转窗口（Idle Windows）**：
  - 将确定性 7 天窗口边界 `[window.start_utc, window.end_utc]`（即 `[as_of_utc - 7d, as_of_utc]`）与窗口内全部已过滤 `CI Bot` 的有效 `activity_events` 时间戳升序排列：`t_0 = window.start_utc <= e_1 <= ... <= e_k <= t_end = as_of_utc`。
  - 计算相邻时间戳间隔 `gap = e_{i+1} - e_i`（含首尾边界间隙）；所有 **`gap >= 4.0 hours`（默认阈值 `idle_threshold_hours = 4.0`）** 的区间写入预计算 `idle_windows` 列表，同时前端 Row 2 支持基于 `activity_events` 在内存中即时切换 `2h / 4h / 6h` 阈值。
  - 输出：`max_idle_gap_hours`、空转总小时数与占比 `idle_pct`、以及 Top-5 最长空转窗口明细（含起止时间、时长、前后相邻事件简述）。

#### （7）CI 失败率与 `weekly.yml` Nightly / Weekly 红黄绿判定
- **通用 CI 失败率**：仅统计 `status == 'completed'` 且 `conclusion IN ('success', 'failure', 'timed_out', 'startup_failure')` 作为有效分母（`cancelled` 与 `skipped` 单独计入 `other_runs` 不扭曲失败率）。
- **`dulao5/tidb-rs/.github/workflows/weekly.yml` 专属判定**：
  根据 `weekly.yml` 源码结构：
  1. `nightly_kind` 判定（优先判定非定时触发，因为 `workflow_dispatch` 默认 inputs 会执行 `mode=weekly` 包含 `part (sysbench)`/`part (tpch)`）：
     - `event != 'schedule'`（如 `workflow_dispatch`）→ **`manual`**；
     - `event == 'schedule'` 且（UTC 时间为周五 `08:30–10:30`，对应 `cron: "0 9 * * 5"`，或 jobs 中包含 `part (sysbench)` / `part (tpch)`）→ **`weekly`**；
     - 其余 `event == 'schedule'`（对应 `cron: "0 18 * * *"`，仅跑 `ab` 与 `locks`）→ **`nightly`**。
  2. `nightly_verdict` 红/黄/绿判定（查询 `/actions/runs/{run_id}/jobs`）：
     - 若 run 处于未完成状态 → **`pending`**；若 `conclusion IN ('cancelled', 'skipped')` → **`cancelled`**；
     - 若 run `conclusion IN ('failure', 'timed_out', 'startup_failure')`（包括 `build`、`part` 或 `Verdict` rc=1 失败）→ **`red`**；
     - 若 run `conclusion == 'success'`，检查 `report` job 下名为 `Incomplete or regressed (warning, not a pass)` 的 step：
       - 由于 `weekly.yml` 为该 step 设置了 `continue-on-error: true` 并在 `rc == '2'` 时 `exit 1`，当该 step 的 `conclusion == 'failure'` 时判定为 **`yellow`**（`INCOMPLETE` / `REGRESSED`）；
       - 当该 step 的 `conclusion IN ('skipped', 'success')` 时判定为 **`green`**。
  3. **连红 / 连绿（Streak）**：按 `created_at` 倒序扫描最近已完成的 scheduled runs（`nightly` + `weekly`），计算自最新一次起连续同色天数与历史对比。

#### （8）WIP Block Count 口径（对照上限 15）
只读扫描仓库中 `data/block_parts.tsv`、`data/blocks_done.tsv` 与 `data/stubs.tsv`：
- `done_blocks = { row.block for row in data/blocks_done.tsv }`
- 将 `data/block_parts.tsv` 按 `block` 分组收集 `statuses`：
  - `wip_in_progress_blocks`：`block ∉ done_blocks` 且 `'in-progress' ∈ statuses` 的 block 数量；
  - `wip_planned_only_blocks`：`block ∉ done_blocks` 且 `statuses == {'planned'}` 的 block 数量；
  - `wip_between_parts_blocks`：`block ∉ done_blocks` 且 `statuses == {'done'}` 的 block 数量。这属于**正常的 part 间衔接状态（between-parts）**，**并非孤儿错误**：例如当前 `main` 上的 `D06.2` 在 `data/block_parts.tsv` 中已有 part 均已 `done`，但全 block 移植进度为 `130/239 = 54%`、剩余函数尚未切出新 part，故尚未进入 `data/blocks_done.tsv`；
  - `wip_open_blocks = wip_in_progress_blocks + wip_planned_only_blocks`（保持将开放 WIP 计为 `40 + 3 = 43` 对照 Rule 15 上限 `15`，不把 `between-parts` 误算为 `in-progress`，而是通过 `wip_between_parts_blocks` 单独观测）。
  - **phase-deferred（负责人 2026-12-17 改 Rule 15 口径）**：`data/blocks_deferred.tsv`（`block`、`reopen_phase`、`reason`、`evidence`）列出的 block 剩余函数全部属于写路径或 TiFlash/MPP，和已完成 block 一样不计入 `wip_open_blocks`，并单独计入 `wip_deferred_blocks`（与 `wip_done_blocks` 并列）；进入对应阶段时从该文件删除即重新计入。
- **当前真实基线核对**（以 `tidb-rs-tracker` 当前 `main` 实测）：
  - `blocks_done.tsv`: `29` 个已完成 block；
  - `block_parts.tsv`: `109` 条 part 记录，对应 `40` 个 `in-progress` block + `3` 个仅 `planned` block = **`43` 个开放 block**（对照 Rule 15 / `#609 Q3` 上限 `15`，当前超额 `+28`）；另有 `1` 个 `between-parts` block（`D06.2`，`statuses == {'done'}` 且尚未完成全 block 移植）。
- **历史曲线回填**：在 `--backfill-days N` 模式下，脚本对过去 `N` 天每日 23:59:59 UTC 读取 `git rev-list -n 1 --before="<date>T23:59:59Z" main`，通过 `git show <rev>:data/block_parts.tsv` 与 `data/blocks_done.tsv` 直接重建每日 WIP 走势，第一天上线即可得到真实 14–30 天 WIP 曲线。

#### （9）Maya 配额曲线接入契约 `[待 Maya 评审确认 / TBD by Maya in spec review]`
- **约定输入路径**：`metrics/usage.tsv`（由 Maya 的自动化任务或脚本提交到 `dulao5/tidb-rs-tracker` 的 `main` 分支，遵循全仓 sorted TSV 规范）。
- **拟定表头与字段格式**（Tab 分隔，按 `ts_utc, account, metric, window` 升序排列）：

| 列名 | 类型 | 必填 | 说明与示例 |
|---|---|---|---|
| `ts_utc` | TEXT | 是 | ISO-8601 UTC 采样时间，如 `2026-12-03T00:30:00Z` |
| `account` | TEXT | 是 | 账号或订阅池标识，如 `claude-max-1`、`openai-team`、`maya-pool` |
| `metric` | TEXT | 是 | 指标名称，如 `quota_used_pct`、`tokens_used`、`cost_usd`、`requests_used` |
| `window` | TEXT | 是 | 配额重置窗口，如 `5h`、`daily`、`weekly`、`monthly` |
| `used` | REAL | 是 | 已使用量，如 `72.5`（对应 `pct`）或 `1250000` |
| `limit` | REAL | 否 | 配额上限（如 `100` 或 `5000000`，未知留空） |
| `unit` | TEXT | 是 | 单位：`pct` / `tokens` / `usd` / `requests` |
| `note` | TEXT | 否 | 补充说明（如受限/降级提示） |

- **优雅降级行为**：
  1. 当 `metrics/usage.tsv` **不存在**、或只有表头无数据行时：`scripts/metrics.py` 的 `check`、`build`、`export-json` 均**正常返回 0**；`metrics.db` 中 `quota_usage` 表保持空表；`site/activity/data.json` 输出 `"quota": {"status": "not_configured", "source_path": "metrics/usage.tsv", "series": [], "latest": []}`。
  2. 前端 `Quota & Workload` 面板正常绘制“7 日团队活动负载曲线”，在配额曲线图层展示中性状态条：`"Quota curve not configured yet — awaiting metrics/usage.tsv from Maya"`，页面零报错、零布局坍塌。
  3. 当 `metrics/usage.tsv` 文件出现且格式合法时：`scripts/metrics.py check` 会自动校验其表头与排序，`build` 与 `export-json` 自动加载并点亮前端配额折线图，无需改代码。

---

## 5. GitHub Action 工作流设计（Workflows & Pages Integration）

### 5.1 每日定时采集工作流：`.github/workflows/activity-metrics.yml`

```yaml
name: activity-metrics
on:
  schedule:
    - cron: '35 0 * * *'   # 00:35 UTC daily (~09:35 JST); 15 min after progress-map.yml
  workflow_dispatch:
    inputs:
      backfill_days:
        description: 'Lookback days to sync (default 7; use 30 for initial bootstrap)'
        required: false
        default: '7'

permissions:
  contents: write
  actions: write   # to trigger pages.yml via workflow_dispatch after committing metrics

concurrency:
  group: activity-metrics
  cancel-in-progress: false

jobs:
  collect:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - name: Checkout tracker (full history for WIP snapshot backfill)
        uses: actions/checkout@v4
        with:
          fetch-depth: 0

      - name: Bare-clone sibling public repos for fast merge LOC counting
        run: |
          mkdir -p .cache-repos
          git clone --bare --filter=blob:none https://github.com/dulao5/tidb-rs.git .cache-repos/tidb-rs.git
          git clone --bare --filter=blob:none https://github.com/dulao5/client-rust.git .cache-repos/client-rust.git

      - name: Collect GitHub activity, merge LOC, and WIP snapshots
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          METRICS_GH_TOKEN: ${{ secrets.METRICS_GH_TOKEN }}
          BACKFILL_DAYS: ${{ github.event.inputs.backfill_days || '7' }}
        run: |
          set -euo pipefail
          python3 scripts/metrics.py collect \
            --backfill-days "$BACKFILL_DAYS" \
            --repo-cache "dulao5/tidb-rs=.cache-repos/tidb-rs.git" \
            --repo-cache "dulao5/tidb-rs-tracker=." \
            --repo-cache "dulao5/client-rust=.cache-repos/client-rust.git"
          python3 scripts/metrics.py check
          python3 scripts/metrics.py build -o work/metrics.db
          # export-json defaults as_of_utc = MAX(sync_state.last_run_at) written by collect
          python3 scripts/metrics.py export-json -d work/metrics.db -o site/activity/data.json

      - name: Upload metrics.db artifact
        uses: actions/upload-artifact@v4
        with:
          name: metrics-db
          path: work/metrics.db
          retention-days: 30

      - name: Commit updated metrics and trigger Pages if changed
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          if [ -n "$(git status --porcelain metrics site/activity/data.json)" ]; then
            git config user.name  "github-actions[bot]"
            git config user.email "github-actions[bot]@users.noreply.github.com"
            git add metrics site/activity/data.json
            git commit -m "activity-metrics: daily sync $(date -u +%F)"
            git pull --rebase origin main
            git push
            # Commits pushed with GITHUB_TOKEN do not trigger pages.yml's `on: push`.
            gh workflow run pages.yml --ref main
          else
            echo "No changes to commit."
          fi
```

**调度与竞态防护说明：**
- **为什么选择 `00:35 UTC`**：现有 `.github/workflows/progress-map.yml` 在 `00:20 UTC` 触发并通常在 1–2 分钟内完成提交；将 `activity-metrics.yml` 错开 15 分钟定于 `00:35 UTC`（09:35 JST），既让两套日更数据在每天早晨 JST 上班前一起就绪，又大幅降低两者同时向 `main` push 或高频重触发 `pages.yml` 的概率。
- **就算偶发并行 rebase 也安全**：`progress-map.yml` 仅改动 `site/progress/`，`activity-metrics.yml` 仅改动 `metrics/` 与 `site/activity/data.json`，改动路径完全正交，且 `pages.yml` 已配置 `concurrency: group: pages, cancel-in-progress: true`，后一次触发会自动平滑接管并发布合集。
- **Token 策略**：脚本中优先读取 `METRICS_GH_TOKEN`（如配置了仅跨三公开仓只读的 PAT）；若未配置则使用 `GH_TOKEN`。需区分接口要求：GraphQL 查询必须使用有效 Token，而公开仓库的 REST `/actions/runs` 既可使用 `GITHUB_TOKEN` 也可匿名只读；因此若对 `dulao5/tidb-rs` 和 `dulao5/client-rust` 遇到内置 `GITHUB_TOKEN` 跨仓访问 Actions API 返回 `403`，脚本记录清晰 warning 并尝试不带 token 的匿名只读 REST `/actions/runs`（以及在无 GraphQL 权限时降级为 `--rest-only`）而非崩溃丢失本仓数据（见 §7.1）。

### 5.2 `.github/workflows/pages.yml` 与 `.github/workflows/ci.yml` 集成

1. **在 `.github/workflows/pages.yml` 的 `Build site` 步骤中追加（于 PR 3 与页面入口同批合入，确保零 404）：**
   ```bash
   cp -r site/activity _site/activity
   python3 scripts/metrics.py build -o _site/metrics.db
   python3 scripts/metrics.py export-json -d _site/metrics.db -o _site/activity/data.json
   cp datasette/metrics_metadata.json _site/metrics_metadata.json
   ```
   这样无论是 `activity-metrics.yml` 每日推送，还是后续合并其他任意 PR、Maya 手动提交 `metrics/usage.tsv` 或修改 `metrics/agents.tsv` 合入 `main`，`pages.yml` 均能在**不运行 `collect`**的前提下重新建库并确定性地刷新 `_site/activity/data.json`（不污染 checkout 工作区）。由于 `export-json` 默认将窗口与尾边界锚定于 `as_of_utc = MAX(sync_state.last_run_at)` 而非构建时刻墙钟时间，即使其他 PR 在 `00:35 UTC` 采集 12 小时后合入触发 Pages 重建，也不会凭空制造 `12.0h` 的假全局空转窗口或平移 7 天滑窗边界。同时将 `site/activity/data.json` 保留为仓库本地/静态预览的每日最新快照。
2. **在 `.github/workflows/ci.yml` 的 `check` job 中追加（在 `Validate data and check reports are up to date` 步骤）：**
   ```bash
   python3 scripts/test_metrics.py
   python3 scripts/metrics.py check
   ```
   全离线校验 `metrics/*.tsv` 合法性、排序单调性、`usage.tsv`（若存在）结构及 `site/activity/data.json` JSON 有效性；不访问网络，不增加明显 CI 耗时。

---

## 6. 前端页面与交互设计（`site/activity/` + 共享导航栏）

### 6.1 共享顶部导航栏与首页入口

- **共享样式与导航条**：在 `site/progress/index.html` 与 `site/activity/index.html` 顶部统一使用极简导航栏，保留现有深色主题色板（页面背景 `#1b1e24`、卡片背景 `#22262e`、边框 `#2b2f36` / `#3a3f47`、文本 `#e6e6e6`、次要文本 `#9aa4b2`、强调绿 `#3fb950`、警示黄 `#d29922`、告警红 `#f85149`、信息蓝 `#58a6ff`）：
  - 左侧标题与页签：`tidb-rs tracker`（回首页 `../`） ｜ **`Progress Map`**（`../progress/`） ｜ **`Activity (7d)`**（`../activity/`）
  - 右侧工具入口：`Query metrics.db (SQL)`（打开 `../lite/?url=...metrics.db&metadata=...metrics_metadata.json`） ｜ `Download metrics.db`（`../metrics.db`）
- **`site/index.html` 更新**：在 `Browse the data` 列表中追加 Activity 页面入口与 `metrics.db` 下载/Datasette Lite 入口（保持 `index.html` 原有简洁清单风格）。
- **零外部依赖承诺**：全部图表使用原生 JS + 内联 `<svg>`（`viewBox` 自适应）与原生 CSS Grid/Flexbox 绘制，**不引入 ECharts / Chart.js CDN、不加载 WASM**，确保离线本地打开或 GitHub Pages 首次加载耗时 **< 100 ms**。

### 6.2 `site/activity/data.json` 紧凑载荷 Schema（7 日窗口，目标 < 50 KB）

`scripts/metrics.py export-json` 仅抽取过去 **7 天**（`[as_of_utc - 7d, as_of_utc]`，约 168 小时；另附最近 14–30 次 `nightly_runs` 与 14–30 天 `daily_snapshots` 供连续红绿及 WIP 趋势展示），避免将历史数月数据塞入前端 JSON。其中 `data_as_of_utc`（等于 `window.end_utc`，默认取 `MAX(sync_state.last_run_at)`，仅 `sync_state` 为空时回退当前 UTC，亦可由 `--now <ISO-8601>` 显式覆盖）与记录导出时刻的 `generated_at` 明确分离，保证任意时刻重跑 `pages.yml` 时窗口、空转间隙与 `age_hours` 完全确定：

```json
{
  "schema_version": 1,
  "data_as_of_utc": "2026-12-03T00:37:12Z",
  "generated_at": "2026-12-03T12:15:00Z",
  "window": {
    "start_utc": "2026-11-26T00:37:12Z",
    "end_utc": "2026-12-03T00:37:12Z",
    "days": 7,
    "idle_threshold_hours": 4.0
  },
  "repos": ["dulao5/tidb-rs", "dulao5/tidb-rs-tracker", "dulao5/client-rust"],
  "agents": [
    {"name": "Diana", "role": "agent"},
    {"name": "Nora", "role": "agent"},
    {"name": "Lydia", "role": "agent"},
    {"name": "Lucky", "role": "agent"},
    {"name": "Maya", "role": "maintainer"},
    {"name": "Owner (dulao5)", "role": "maintainer_or_owner"}
  ],
  "wip_current": {
    "date_utc": "2026-12-03",
    "in_progress_blocks": 40,
    "planned_only_blocks": 3,
    "between_parts_blocks": 1,
    "open_blocks": 43,
    "done_blocks": 29,
    "deferred_blocks": 0,
    "part_rows": 109,
    "stub_count": 301,
    "cap": 15
  },
  "wip_history": [
    {"date_utc": "2026-11-27", "in_progress_blocks": 38, "planned_only_blocks": 4, "between_parts_blocks": 1, "open_blocks": 42, "done_blocks": 28, "deferred_blocks": 0, "cap": 15}
  ],
  "activity_events": [
    {"ts": "2026-12-02T14:22:10Z", "repo": "dulao5/tidb-rs", "agent": "Maya", "kind": "pr_merged", "ref": 691},
    {"ts": "2026-12-02T11:15:00Z", "repo": "dulao5/tidb-rs", "agent": "Lydia", "kind": "review", "ref": 691}
  ],
  "idle_windows": [
    {
      "start_utc": "2026-11-30T04:10:00Z",
      "end_utc": "2026-11-30T10:25:00Z",
      "duration_hours": 6.25,
      "prev_event": {"ts": "2026-11-30T04:10:00Z", "repo": "dulao5/tidb-rs", "agent": "Maya", "kind": "pr_merged", "ref": 679},
      "next_event": {"ts": "2026-11-30T10:25:00Z", "repo": "dulao5/tidb-rs", "agent": "Lydia", "kind": "review", "ref": 681}
    }
  ],
  "pull_requests_7d": [
    {
      "repo": "dulao5/tidb-rs",
      "number": 684,
      "title": "D07.1: ...",
      "agent": "Diana",
      "state": "closed",
      "is_draft": false,
      "created_at": "2026-12-01T08:10:00Z",
      "merged_at": "2026-12-02T11:45:00Z",
      "open_to_merge_hours": 27.58,
      "review_count": 4,
      "review_rounds": 2,
      "additions": 412,
      "deletions": 85,
      "changed_files": 9,
      "first_party_loc": 148230,
      "poc_loc": 28400,
      "new_stack_loc": 119830,
      "url": "https://github.com/dulao5/tidb-rs/pull/684"
    }
  ],
  "open_prs_snapshot": [
    {
      "repo": "dulao5/tidb-rs",
      "number": 692,
      "title": "...",
      "agent": "Nora",
      "is_draft": false,
      "created_at": "2026-12-01T10:00:00Z",
      "updated_at": "2026-12-02T20:00:00Z",
      "age_hours": 38.6,
      "review_count": 2,
      "review_rounds": 1,
      "latest_review_state": "CHANGES_REQUESTED",
      "url": "https://github.com/dulao5/tidb-rs/pull/692"
    }
  ],
  "reviews_by_agent_7d": [
    {"repo": "dulao5/tidb-rs", "agent": "Lucky", "approved": 18, "changes_requested": 6, "commented": 4, "comments_total": 31}
  ],
  "ci_workflows_7d": [
    {"repo": "dulao5/tidb-rs", "workflow_name": "CI", "workflow_path": ".github/workflows/ci.yml", "total": 96, "success": 82, "failed": 10, "other": 4, "failure_rate_pct": 10.9}
  ],
  "ci_failed_runs_7d": [
    {"repo": "dulao5/tidb-rs", "run_id": 123456, "workflow_name": "CI", "head_branch": "main", "conclusion": "failure", "created_at": "2026-12-02T16:10:00Z", "duration_sec": 840, "url": "https://github.com/dulao5/tidb-rs/actions/runs/123456"}
  ],
  "nightly_runs": [
    {"run_id": 234567, "run_number": 42, "date_utc": "2026-12-02", "created_at": "2026-12-02T18:00:00Z", "kind": "nightly", "verdict": "green", "duration_sec": 1920, "url": "https://github.com/dulao5/tidb-rs/actions/runs/234567"}
  ],
  "quota": {
    "status": "not_configured",
    "source_path": "metrics/usage.tsv",
    "latest": [],
    "series": []
  }
}
```

> **设计亮点（归属清晰、确定性锚点与前端纯内存动态切片）**：
> - **`pr_merged` 归属隔离**：`activity_events` 中的 `pr_merged` 归属为 `COALESCE(merged_by, author_login)`（例如 `Maya` 执行批量合入时记在 `Maya` 泳道），而 `pull_requests_7d[].agent` 保留 PR 原作者（例如 `Diana`），使 Row 2 并发热力图与 Row 3 作者合入吞吐各有准确语义。
> - **纯内存即时重算**：通过把近 7 天最核心的 `activity_events`（约 150–400 条极简点位）与 `pull_requests_7d`（约 40–100 条）直接随 `data.json` 传给浏览器（仅 ~25 KB），默认状态下页面可直接展示 `idle_windows`（4.0h 阈值、锚定 `[window.start_utc, window.end_utc]`）；当用户在页面上点击切换 **`All Repos` / 单仓**、切换 **`UTC` / `JST`** 或切换 Row 2 的 **`2h / 4h / 6h` 空转阈值** 时，前端 JS 在内存中对 `activity_events` 与 `[window.start_utc, window.end_utc]` 毫秒级重算：
>   - 任意过滤条件下的并行 2h 泳道热力图；
>   - 任意 Repo / 阈值下的空转窗口（`idle_windows`）与 `max_idle_gap_hours`；
>   - `p50` / `p90` Open→Merge 时长与按日柱状图；
>   全程零冗余、无须多份预生成静态切片！

### 6.3 看板界面布局与面板规范（English UI Labels）

页面顶部为统一导航栏，紧接着为 **Filter Toolbar**（`Repo: All | tidb-rs | tidb-rs-tracker | client-rust`、`TZ: UTC | JST`、`Data as of: YYYY-MM-DD HH:MM UTC` 取自 `data_as_of_utc`）：

1. **Row 1 — KPI Summary Strip（6 张紧凑指标卡）**：
   - `PRs Merged / Opened (7d)`：合并数 / 新开数及净增减；
   - `Parallel Activity`：`≥2 agents active` 时槽占比（%）与平均每日活跃角色数；
   - `Max Idle Window`：最长静默空窗小时数（≥ 8h 标黄、≥ 16h 标红）与空转窗口总次数（随 Row 2 空转阈值切换实时更新）；
   - `Merge Latency (p50 / p90)`：中位数与 p90 小时数，附平均 `Review Rounds`；
   - `CI Health & Nightly`：7 日 CI 失败率（%），以及 `weekly.yml` 当前状态与连红/连绿天数（如 `Nightly: GREEN 4d` 或 `RED 2d`）；
   - `WIP Blocks vs Cap`：`43 / 15`（细分 `40 in-progress + 3 planned`，附注 `1 between-parts`），超出上限 15 时显示红色警告胶囊 `+28 over cap`。

2. **Row 2 — Parallelism & Idle Windows（7-Day 2h Swimlane Heatmap + Idle Gaps）**：
   - **热力泳道图（SVG）**：横轴为过去 7 天 × 12 格（每格 2 小时，总 84 列，随 `UTC`/`JST` 切换标注日期线），纵轴为 `Diana`、`Nora`、`Lydia`、`Lucky`、`Maya`、`Owner (dulao5)` 六条泳道。方格颜色强度映射该 2h 窗口内动作总次数（PR open / merge / review / comment），其中 `pr_merged` 归属于合并操作执行者 `COALESCE(merged_by, author_login)`，悬浮 Tooltip 展示分动作明细。
   - **面板右上角客户端阈值选择器**：`Idle threshold: 2h | 4h (default) | 6h`，切换时直接基于 `activity_events` 与 `[window.start_utc, window.end_utc]` 在浏览器内存中重算静默空窗，不请求后端。
   - **底部并发/空转状态带（Global Strip）**：与 84 列严格对齐，绿色标出“并发时段（≥2 active roles）”，深红虚线区块标出当前阈值下（默认 `≥4h`）的“全局静默空窗”。
   - **Top Idle Windows 列表**：按时长降序列出过去 7 天内满足当前阈值（默认 `>= 4h`）的空转窗口（Start, End, Duration, Preceding Event → Resuming Event）。

3. **Row 3 — Throughput & Review Workload（分日 PR 与评审分布）**：
   - **左卡 `PRs Opened & Merged per Day`**：支持切换 `Opened` / `Merged` 或双排堆叠柱状图，按作者身份着色（固定调色板区分 6 个角色：`Diana`、`Nora`、`Lydia`、`Lucky`、`Maya`、`Owner (dulao5)`；此处 `Merged` 统计按 PR 作者 `pr.author_login` 归属），Tooltip 显示当日各仓拆分。
   - **右卡 `Reviews & Comments by Agent`**：水平分组条形图 + 精简数据表，展示每位成员提交的 `Approved` / `Changes Requested` / `Commented` 数量、Review Comments 总数，以及其所提交 PR 平均经历的 `Avg Review Rounds`，一眼识别“谁在大量产出、谁承担主要把关、评审是否形成单点瓶颈”。

4. **Row 4 — Blockages: Open → Merge Latency & Review Rounds**：
   - **左卡 `Merge Duration & Review Rounds (7d)`（SVG 散点/气泡图）**：X 轴为合入时间，Y 轴为 `Open → Merge (hours)`（含 `p50` 虚线与 `p90` 警戒虚线），点颜色按 `Review Rounds` 编码（`1 round` 绿、`2 rounds` 黄、`>=3 rounds` 红、`0 round` 灰），点大小可微弱映射 `changed_files` 或统一清晰圆点，点击直达 GitHub PR。
   - **右卡 `Blocked / Slow PRs` 明细表**：分两个 tab 或分区展示：
     - `Open & Waiting`（**默认排除 `is_draft == 1` 的 Draft PR**，仅筛选非 Draft 且相对 `data_as_of_utc` 等待 > 24h 或处于 `CHANGES_REQUESTED` / 多轮次的 Open PR，列 `PR`, `Author`, `Age`, `Rounds`, `Status`）；
     - `Slowest Merged (7d)`（最近 7 天耗时 ≥ p90 或 `review_rounds >= 2` 的已合入 PR）。

5. **Row 5 — CI Failures & Nightly Red/Green Timeline**：
   - **上卡 `Nightly & Weekly Build Timeline (tidb-rs weekly.yml)`**：横向展示最近 14–30 次 `weekly.yml` 运行方块（高对比色：`#3fb950` Green / `#d29922` Yellow `INCOMPLETE|REGRESSED` / `#f85149` Red / `#6e7681` Cancelled），上方标记 `W`（周五全量 weekly）与 `N`（每日 nightly），右侧明确显示当前 `Streak` 与最近一次运行详情链接。
   - **左下卡 `CI Failure Rate by Workflow (7d)`**：按 `(repo, workflow)` 展示总运行数、失败数与失败率进度条。
   - **右下卡 `Recent Failed CI Runs (7d)`**：按时间倒序列出最近失败的 CI 运行（`Time`, `Repo`, `Workflow`, `Branch`, `Duration`, 跳转链接）。

6. **Row 6 — WIP Cap, Code Growth & Quota Curve**：
   - **左卡 `WIP Blocks vs Cap (15) & Merge Code Lines`**：
     - 上半 SVG 折线图：14 天 `Open Blocks`（实线）与 `In-Progress Blocks`（次线）对照红色水平虚线 `Rule 15 Cap = 15`（Tooltip 附注 `between_parts_blocks`）；
     - 下半 SVG 组合图：7 天每次合并的 PR `+additions / -deletions` 双向小柱与代码规模累积曲线——对 `dulao5/tidb-rs` 区分展示 **`New-Stack LOC`（`first_party_loc - poc_loc`）** 与 **`PoC LOC`（`crates/poc/`）**，让 Rule 13 下线冻结 PoC 代码的清理过程呈现为 PoC 曲线收敛，不混淆新栈净增量。
   - **右卡 `Quota Curve vs Activity`（`usage.tsv` 接入位）**：
     - 状态为 `"ok"` 时：双轴/叠合 SVG 图展示 `quota_used_pct`（或 `used / limit`）趋势线 + 团队活动脉冲；
     - 状态为 `"not_configured"` 时：清晰虚线框占位卡片，说明预期文件 `metrics/usage.tsv` 与状态 `[Pending Maya review & feed]`，同时仍可在底部展示本仓活动负荷曲线作为参考。

---

## 7. 安全性、边界情况与容错（Edge Cases & Resilience）

### 7.1 API 限流、认证降级与瞬态故障
- **重试与退避**：对 HTTP `429`、`500`、`502`、`503`、`504` 与速率耗尽的 `403`，读取 `Retry-After` 或 `X-RateLimit-Reset`，执行指数退避重试（最多 4 次：`2s → 4s → 8s → 16s`）。
- **单仓容错（Partial-Failure Resilience）**：三仓逐个采集；若某仓某条流发生不可恢复错误，保留该仓原有 `metrics/*.tsv` 行不覆盖、记录 warning 到日志与 GitHub Step Summary，并允许其余成功仓库的数据正常写入与提交（仅当核心本仓采集完全失败或全部仓库失败时非零退出）。
- **跨仓 Token 降级**：若 `GITHUB_TOKEN` 在未配置 `METRICS_GH_TOKEN` 时对其他公开仓 `/actions/runs` 返回 `403`，脚本可自动对该公开只读端点尝试匿名请求（利用 runner 公网 IP 60 req/hr 配额作为应急兜底，日常仅需 1–3 次请求）并在 Step Summary 提示配置只读 `METRICS_GH_TOKEN`。

### 7.2 GitHub 数据边界场景
1. **Rebase / Force-push 后的 Review Rounds**：GitHub `PullRequestReview` 对象持久保留历史评审时的 `commit_id`（即使该 commit 已被 force-push 从分支摘除），`review_rounds` 依然能准确统计历史打回次数。若历史极早期数据出现 `commit_id == null`，启用 2 小时时间聚类 + 状态跳变兜底，避免崩溃或全部折叠为 1。
2. **Closed 未合入 vs Reopened**：仅 `merged_at IS NOT NULL` 计入 `merged` 与 `merge_loc`；若某 PR 先被 close 后又被 reopen，7 天回看窗口重扫与全量 Open 状态刷新会覆盖更新其最新 `state='open'`、`closed_at=NULL`。
3. **Draft PR 与 Auto-merge（已按 §9 Q3 确认）**：保留 `is_draft` 字段；Draft 期间的 `created_at` 与评审/评论事件正常进入 `activity_events`（在并发热力图中真实反映工作活跃度），但 `Blocked / Slow PRs` 的 `Open & Waiting` 默认**排除 `is_draft == 1`**，表格中仍以 `[Draft]` 标签区分，避免将尚未请求评审的草稿误判为合入阻塞。
4. **合入提交本地 git 不可达（Squash / Fork / Shallow）**：`--filter=blob:none --bare` 完整包含所有主干历史提交。若极个别 merge commit SHA 找不到（如刚发生强推重写历史），记录 `first_party_loc = NULL` 并继续完成其余流水线，不在单条 commit 失败时中断整天构建。
5. **TSV 注入与前端 XSS 防护**：所有外部自由文本（PR/Issue title、分支名、label）在写入 TSV 时统一清洗 `\t`、`\r`、`\n` 及控制字符；前端渲染任何来自 `data.json` 的文本严格使用 DOM `textContent` 与安全属性赋值（校验 URL 仅允许 `https://github.com/` 前缀），禁止未转义拼接 `innerHTML`。
6. **密钥与隐私保护**：所有采集对象均为公开仓库的公开开发事件；`GH_TOKEN` / `METRICS_GH_TOKEN` 仅存在于进程环境变量，严禁落盘至 `metrics/`、`work/`、`data.json` 或日志输出。

---

## 8. 测试与验收计划（Verification & Implementation Plan）

### 8.1 离线单元测试（`scripts/test_metrics.py`，接入 `ci.yml`）

完全使用 Python 标准库 `unittest` 与本地合成 fixture（零网络请求、零外部包依赖），验证以下 9 类核心逻辑：
1. **Agent 身份映射与 GraphQL/REST `[bot]` 归一化**：验证 GraphQL `{"__typename": "Bot", "login": "du-linda"}` 与 REST `"du-linda[bot]"` 均规范化为 `"du-linda[bot]"` → `Lydia`，`{"__typename": "Bot", "login": "du-maya"}` 与 `"du-maya[bot]"` → `Maya`，`dulao5` → `Owner (dulao5)`；验证裸登录名别名韧性（如 `du-lucky-agent` / `du-lucky-agent[bot]` 等不会将同一 Agent 拆分成两行）、`github-actions[bot]` 剔除出编码统计、以及未知账号保留原名。
2. **Review Rounds 计算**：精准复现 `dulao5/tidb-rs#684`（4 reviews / 2 commits → `2`）、`#691`（2 reviews / 1 commit → `1`）、`#690`（1 review / 1 commit → `1`），以及 `COMMENTED`-only、作者自评过滤、`DISMISSED` 和 `commit_id=None` 兜底。
3. **Nightly / Weekly 判定**：构造对应 `weekly.yml` 三种退出语义的 mock `/jobs` JSON，验证 `green`、`yellow`（`Incomplete or regressed` step failure + run success）、`red`（run failure）、`cancelled` 与连续 streak 计算。
4. **并发与空转窗口检测、`pr_merged` 归属隔离与确定性 `as_of` 锚定**：
   - 覆盖跨天/跨窗口边界的事件流合并、`2h / 4h / 6h` 阈值提取、过滤 `CI Bot`、空数据窗口处理；
   - **Maya 批量合入归属用例**：模拟 Maya（`du-maya` / `du-maya[bot]`）在 5 分钟内连续合入来自三位已空闲作者（`Diana`、`Nora`、`Lucky`）的 PR，验证 `activity_events` 将 3 条 `pr_merged` 事件均归属于 `Maya`（该 2h 槽仅 `1` 个活跃角色而非 `3` 个），同时 `v_daily_agent_activity` / `PRs Merged per Day` 仍把合入数计入各自 PR 作者名下；
   - **确定性 `export-json` 用例**：在同一份 `metrics.db` 上于两个相隔数小时的不同墙钟时间各执行一次 `export-json`，验证输出的 `data_as_of_utc`、`window.end_utc`、`idle_windows` 与 `open_prs_snapshot[].age_hours` 完全一致（字节级等价），并验证 `--now <ISO-8601>` 显式覆盖行为。
5. **WIP Block 统计**：基于合成 `block_parts.tsv` + `blocks_done.tsv` 验证 `in-progress`、`planned`-only、`between-parts`（`statuses == {'done'}` 且 `block not in done_blocks`，对应 `main` 上 `D06.2` 计入 `wip_between_parts_blocks` 而非孤儿报错）、`done` 排除及 `wip_open_blocks = wip_in_progress_blocks + wip_planned_only_blocks` 超限计数；并对当前仓库真实 `data/` 做快照一致性校验。
6. **First-party LOC、`crates/poc/` 拆分与 Blob 缓存**：在临时目录初始化真实 `git` 仓库并创建连续提交（包含 `crates/`、`crates/poc/`、`crates/spike/`、`third_party/`、`vectors/`），验证 `metrics.py` 主动过滤 `crates/spike/`（区别于 `first-party.sh`）、精确计算 `first_party_loc` 与 `poc_loc` / `tidb_rs_poc_loc`（删减 `crates/poc/` 文件时 `new_stack_loc = first_party_loc - poc_loc` 保持稳定）、以及增量缓存命中行为。
7. **增量 Upsert 与幂等性**：乱序/重复注入同一批次记录，输出 `metrics/*.tsv` 必须严格按主键排序且两次导出字节完全一致。
8. **`usage.tsv` 优雅降级**：验证 `usage.tsv` 缺失、仅表头、合法数据三种场景下的 `check`、`build` 与 `export-json` 行为。
9. **SQLite 建库与视图查询**：用 `sql/metrics.sql` 构建临时 `metrics.db` 并执行所有 `v_*` 视图（含 `v_activity_events`、`v_daily_agent_activity`、`v_wip_vs_cap`），确保零 SQL 语法错误与除零保护生效。

### 8.2 上线前 Dry-Run 与验收清单（Acceptance Criteria）

正式合入启用定时任务前，需完成一次针对真实三仓的本地或手动 workflow_dispatch dry-run（`backfill_days=14`），并逐项满足以下验收标准：
- [ ] `python3 scripts/test_metrics.py` 全部用例通过，且 `ci.yml` 运行时间增量 < 2 秒；
- [ ] `tracker.db`、`data/*.tsv`、`sql/tracker.sql`、`scripts/tracker.py` 零改动；
- [ ] 实测 `metrics.db` 中 `dulao5/tidb-rs#684`、`#690`、`#691` 的 `review_rounds` 分别为 `2`、`1`、`1`；
- [ ] 实测 `daily_snapshots` 中最新 WIP 记录准确反映当前 `40 in-progress + 3 planned-only = 43`（以及 `1 between-parts`，对照 cap `15`）；
- [ ] 实测 `site/activity/data.json` 体积 `< 50 KB`，且包含最近 7 天三仓完整指标及确定性 `data_as_of_utc`；
- [ ] 本地启动静态服务器（并可配合无头浏览器）检查 `site/activity/`、`site/progress/` 与 `site/index.html`：顶部导航栏切换流畅、无控制台 JS 错误、无外部网络请求（仅请求同源 `data.json` / `dates.json` / `.svg`）、`Repo` 过滤、`UTC / JST` 切换与 Row 2 `2h / 4h / 6h` 空转阈值切换实时生效；
- [ ] `metrics/usage.tsv` 不存在时，页面正常展示配额占位提示，不出现报错或空白块；
- [ ] `pages.yml` 成功构建 `_site/metrics.db` 与 `_site/activity/`，可通过 Datasette Lite 正常打开查询 `metrics.db`。

### 8.3 分期实施里程碑（PR Breakdown）

1. **PR 1（当前阶段 — 规范定稿）**：合入 `specs/activity-dashboard-v1.md`，收集 Owner 与 Maya 对指标口径及 `metrics/usage.tsv` 契约的确认意见。
2. **PR 2（采集内核 + Schema + 单测 + 初始数据回溯）**：提交 `sql/metrics.sql`、`metrics/repos.tsv`、`metrics/agents.tsv`、`scripts/metrics.py`、`scripts/test_metrics.py`、`datasette/metrics_metadata.json`，接入 `ci.yml` 测试；跑通 `backfill_days=30` 生成首批 `metrics/*.tsv` 与初始 `site/activity/data.json`。
3. **PR 3（前端看板 + 共享顶栏导航 + Pages 构建部署集成，零 404 分期）**：提交 `site/activity/index.html`，更新 `site/progress/index.html` 共享顶部 Tab 栏与 `site/index.html` 中指向 `../activity/` 和 `../metrics.db` 的入口链接，**并在同一 PR 更新 `.github/workflows/pages.yml`**（加入 `cp -r site/activity _site/activity`、`python3 scripts/metrics.py build -o _site/metrics.db`、`python3 scripts/metrics.py export-json -d _site/metrics.db -o _site/activity/data.json` 与 `cp datasette/metrics_metadata.json _site/metrics_metadata.json`），确保 PR 3 合入时 GitHub Pages 上所有新增链接立即有效、绝不出现 404 断链。
4. **PR 4（每日定时采集工作流 + 端到端验证）**：**仅**提交 `.github/workflows/activity-metrics.yml`（每日定时采集与自动提交工作流），并通过 `workflow_dispatch` 手动触发完成一次端到端自动采集、commit 并触发 `pages.yml` 部署的闭环验证。

---

## 9. 待评审确认事项（Open Questions for Spec Review）

1. **`[待 Maya 评审确认]` `metrics/usage.tsv` 接入契约**：§4.3 (9) 拟定的文件路径（`metrics/usage.tsv`）及列名（`ts_utc`, `account`, `metric`, `window`, `used`, `limit`, `unit`, `note`）是否符合 Maya 侧现有统计输出结构？若 Maya 偏好单账户多行或多维度列，可在定稿时直接调整 Schema。
2. **`[待 Owner 评审确认]` 跨仓读取 `METRICS_GH_TOKEN`**：GraphQL 查询必须携带有效 Token，而公开仓 REST `/actions/runs` 既可使用 `GITHUB_TOKEN` 也支持匿名只读。如果内置 `GITHUB_TOKEN` 在 `dulao5/tidb-rs-tracker` runner 内访问 `dulao5/tidb-rs` 的 GraphQL 或 `/actions/runs` 遇到跨仓权限限制，Owner 是否同意为 `dulao5/tidb-rs-tracker` 配置一个仅具备三公开仓只读权限的可选 Fine-grained PAT（`METRICS_GH_TOKEN`）？
3. **`[已确认（Lydia 评审确认）]` Draft PR 并发与滞留统计口径**：保留 `is_draft` 标识，Draft PR 的创建/评审/评论事件计入 `activity_events` 与热力图（反映代理真实活动），同时 `Blocked / Slow PRs` 的 `Open & Waiting` 默认**排除 `is_draft == 1`**。
4. **`[已确认（Lydia 评审确认）]` 空转窗口阈值**：后端默认空转阈值为 `idle_threshold_hours = 4.0`（`>= 4h`），并在前端 Row 2 提供 `2h / 4h / 6h` 客户端下拉/按钮选择器，基于 `activity_events` 与 `[window.start_utc, window.end_utc]` 在浏览器内存中即时重算。

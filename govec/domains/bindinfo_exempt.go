// The D13.2 functions the bindinfo domain does not cover directly in govec records
// (data/func_blocks.tsv). Every exempted function is either a stateful / I/O / wall-clock
// control-plane entry point covered by Rust unit, session, and mixed-cluster E2E tests, or a
// Go-only logging / restricted-SQL helper replaced by Rust equivalents (D13.2 spec §1.4).

package domains

var bindinfoExempt = map[string]string{
	// Wall-clock duration helper: reads time.Since(updateTime); covered by Rust unit tests
	// in crates/domain/tests/bind_info.rs.
	"Binding.SinceUpdateTime": "reads wall-clock time.Since; covered by tidb-rs unit tests in crates/domain/tests/bind_info.rs",

	// Eviction storage reload: writes wall-clock duration warnings and runs async KV load
	// under singleflight + load_binding_timeout (D13.2 spec §1.3 Decision 4A); covered by
	// Rust tests in crates/domain/tests/bind_info.rs and crates/session/src/tests.rs.
	"fuzzyBindingCache.loadFromStore":                        "async KV reload with wall-clock timing warning (D13.2 spec §1.3); covered by tidb-rs singleflight/timeout tests",
	"globalBindingHandle.LoadBindingsFromStorage":            "async KV reload with singleflight and load_binding_timeout (D13.2 spec §1.3); covered by tidb-rs tests",
	"globalBindingHandle.loadBindingsFromStorageInternal":    "direct-KV lookup by sql_digest (D13.2 spec §1.3); covered by tidb-rs tests in crates/domain/tests/bind_info.rs",

	// Go internal restricted-SQL wrappers & logger: tidb-rs uses direct-KV BindInfoStore
	// (D13.2 spec §1.4) and tracing rather than Go's sysSessionPool SQL wrappers / zap logger.
	"BindLogger":                       "Go zap logger helper; tidb-rs uses tracing (D13.2 spec §5.1)",
	"exec":                             "Go restricted-SQL wrapper replaced by direct-KV BindInfoStore (D13.2 spec §1.4)",
	"execRows":                         "Go restricted-SQL wrapper replaced by direct-KV BindInfoStore (D13.2 spec §1.4)",
	"globalBindingHandle.callWithSCtx": "Go sysSessionPool transaction wrapper replaced by BindInfoStore::run_pessimistic_bind_txn (D13.2 spec §1.4)",

	// Stateful global write / GC / invalid-queue / hint-explain control-plane operations:
	// KV record, sql_index and time_index byte encoding is pinned by the kv_write op, while
	// pessimistic locking, concurrent serialization, 10-lease GC, invalidation queue and
	// EXPLAIN FORMAT='hint' validation are covered by tidb-rs unit/session/mixed-cluster tests.
	"getHintsForSQL":                                "runs EXPLAIN FORMAT='hint' against a live session optimizer; covered by tidb-rs binding DDL tests",
	"globalBindingHandle.AddInvalidGlobalBinding":   "in-memory invalid-binding queue (D13.2 spec §3.3); covered by tidb-rs unit tests in crates/domain/tests/bind_info_write.rs",
	"globalBindingHandle.CreateGlobalBinding":       "pessimistic KV write txn using wall-clock TIMESTAMP(3); KV encoding pinned by kv_write op, txn/concurrency covered by tidb-rs & mixed-cluster E2E tests",
	"globalBindingHandle.DropGlobalBinding":         "pessimistic KV soft-delete txn using wall-clock TIMESTAMP(3); KV encoding pinned by kv_write op, txn covered by tidb-rs & mixed-cluster E2E tests",
	"globalBindingHandle.DropInvalidGlobalBinding":  "background invalid-binding soft-delete loop; covered by tidb-rs unit tests in crates/domain/tests/bind_info_write.rs",
	"globalBindingHandle.FlushGlobalBindings":       "flushes invalid queue and triggers incremental reload; covered by tidb-rs tests in crates/domain/tests/bind_info_write.rs and crates/session/src/tests.rs",
	"globalBindingHandle.GCGlobalBinding":           "owner-gated physical DELETE of soft-deleted rows older than 10 leases (wall-clock); KV delete pinned by kv_write op, rs owner/non-owner gate covered by crates/domain/tests/bind_info_write.rs, mixed-cluster Go-owner GC and rs non-owner guard covered by scripts/bindinfo-mixed.sh stage 4",
	"globalBindingHandle.SetGlobalBindingStatus":    "pessimistic KV status UPDATE txn (go-bug-kept always-warn); KV encoding pinned by kv_write op, behavior covered by tidb-rs tests",
	"globalBindingHandle.dropGlobalBinding":         "internal pessimistic soft-delete helper of DropGlobalBinding; covered by tidb-rs tests in crates/domain/tests/bind_info_write.rs",
	"invalidBindingCache.add":                       "in-memory invalid-binding queue helper; covered by tidb-rs tests in crates/domain/tests/bind_info_write.rs",
	"invalidBindingCache.getAll":                    "in-memory invalid-binding queue helper; covered by tidb-rs tests in crates/domain/tests/bind_info_write.rs",
	"invalidBindingCache.reset":                     "in-memory invalid-binding queue helper; covered by tidb-rs tests in crates/domain/tests/bind_info_write.rs",
	"lockBindInfoTable":                             "pessimistic lock on builtin_pseudo_sql_for_bind_lock row; covered by tidb-rs concurrent txn & mixed-cluster E2E tests",
	"newInvalidBindingCache":                        "constructor for in-memory invalid-binding queue; covered by tidb-rs tests in crates/domain/tests/bind_info_write.rs",

	// Auto-capture loop & blacklist storage scan: ParseCaptureTableFilter and GenerateBindingSQL
	// are covered by capture_filter and generate_sql ops; the stateful capture loop and
	// statements-summary scans are covered by tidb-observe, tidb-domain, and tidb-session tests.
	"captureFilter.Enter":                                      "AST table-name visitor for capture blacklist; filter semantics pinned by capture_filter op, shared tidb_parser::collect_table_names walker pinned by norm op and tidb-domain tests",
	"captureFilter.Leave":                                      "AST visitor Leave no-op; covered by tidb-domain capture blacklist tests",
	"captureFilter.isEmpty":                                    "capture filter emptiness predicate; covered by tidb-domain capture blacklist tests",
	"globalBindingHandle.CaptureBaselines":                     "stateful auto-capture loop reading StmtSummaryByDigestMap and writing mysql.bind_info; covered by tidb-session & mixed-cluster E2E tests",
	"globalBindingHandle.extractCaptureFilterFromStorage":      "direct-KV scan of mysql.capture_plan_baselines_blacklist; covered by tidb-domain tests in crates/domain/tests/bind_info_write.rs",
	"GetBindableStmtFromCluster":                               "cluster_statements_summary coprocessor scan for CREATE BINDING FROM HISTORY; covered by tidb-observe & tidb-session E2E tests",
	"stmtSummaryByDigestMap.GetMoreThanCntBindableStmt":        "in-memory statement summary scan for auto-capture; covered by tidb-observe unit tests",

	// DDL / ADMIN statement executor (pkg/executor/bind.go): requires live session, privilege
	// checks, Domain, and TiKV storage; covered by tidb-session and mixed-cluster E2E tests.
	"SQLBindExec.Next":                     "stateful SQL binding DDL/ADMIN executor dispatcher; covered by tidb-session & mixed-cluster E2E tests",
	"SQLBindExec.captureBindings":          "ADMIN CAPTURE BINDINGS executor; covered by tidb-session E2E tests",
	"SQLBindExec.createSQLBind":            "CREATE [GLOBAL|SESSION] BINDING executor; covered by tidb-session & mixed-cluster E2E tests",
	"SQLBindExec.dropSQLBind":              "DROP [GLOBAL|SESSION] BINDING FOR <stmt> executor; covered by tidb-session & mixed-cluster E2E tests",
	"SQLBindExec.dropSQLBindByDigest":      "DROP [GLOBAL|SESSION] BINDING FOR SQL DIGEST executor; covered by tidb-session & mixed-cluster E2E tests",
	"SQLBindExec.flushBindings":            "ADMIN FLUSH BINDINGS executor; covered by tidb-session E2E tests",
	"SQLBindExec.reloadBindings":           "ADMIN RELOAD BINDINGS executor; covered by tidb-session & mixed-cluster E2E tests",
	"SQLBindExec.setBindingStatus":         "SET BINDING [ENABLED|DISABLED] FOR <stmt> executor; covered by tidb-session E2E tests",
	"SQLBindExec.setBindingStatusByDigest": "SET BINDING [ENABLED|DISABLED] FOR SQL DIGEST executor; covered by tidb-session E2E tests",
}

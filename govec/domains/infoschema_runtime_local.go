package domains

// Domain "infoschema_runtime_local": D12.13 RL1 (PROCESSLIST, MEMORY_USAGE,
// MEMORY_USAGE_OPS_HISTORY, CLIENT_ERRORS_SUMMARY_{GLOBAL,BY_USER,BY_HOST}).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/errno"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/auth"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/privilege"
	"github.com/pingcap/tidb/pkg/session/txninfo"
	"github.com/pingcap/tidb/pkg/sessionctx/stmtctx"
	"github.com/pingcap/tidb/pkg/tablecodec"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/codec"
	"github.com/pingcap/tidb/pkg/util/deadlockhistory"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/memory"
	"github.com/pingcap/tidb/pkg/util/ppcpuusage"
	"github.com/pingcap/tidb/pkg/util/servermemorylimit"
)

const infoschemaRuntimeLocalSeed = 20261226

var infoschemaRuntimeLocalMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "infoschema_runtime_local",
		Seed:     infoschemaRuntimeLocalSeed,
		Coverage: infoschemaRuntimeLocalCoverage,
		Files: []string{
			"pkg/executor/infoschema_reader.go",
		},
		Exempt:   infoschemaRuntimeLocalExempt,
		Gzip:     true,
		Generate: infoschemaRuntimeLocalGenerate,
		Exec:     infoschemaRuntimeLocalExec,
	})
}

var infoschemaRuntimeLocalCoverage = map[string]vec.Coverage{
	"query": {Min: 30, GoFuncs: []string{
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataForProcessList",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataForClientErrorsSummary",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataForMemoryUsage",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataForMemoryUsageOpsHistory",
		"pkg/executor/infoschema_reader.go:tidbTrxTableRetriever.retrieve",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataForTrxSummary",
		"pkg/executor/infoschema_reader.go:deadlocksTableRetriever.nextIndexPair",
		"pkg/executor/infoschema_reader.go:deadlocksTableRetriever.retrieve",
	}},
}

var infoschemaRuntimeLocalExempt = func() map[string]string {
	m := map[string]string{}
	const otherDomains = "covered by infoschema_reader, infoschema_columns, infoschema_static, infoschema_meta, infoschema_privs, or stats_table_row_cache domains (D12.13)"
	for _, fn := range []string{
		"adjustColumns",
		"calcCharOctLength",
		"getAutoIncrementID",
		"hugeMemTableRetriever.dataForColumnsInTable",
		"hugeMemTableRetriever.retrieve",
		"hugeMemTableRetriever.setDataForColumns",
		"hugeMemTableRetriever.setDataForColumnsWithOneTable",
		"memtableRetriever.dataForCollationCharacterSetApplicability",
		"memtableRetriever.keyColumnUsageInTable",
		"memtableRetriever.recordMemoryConsume",
		"memtableRetriever.retrieve",
		"memtableRetriever.setDataForPseudoProfiling",
		"memtableRetriever.setDataForStatistics",
		"memtableRetriever.setDataForStatisticsInTable",
		"memtableRetriever.setDataForUserAttributes",
		"memtableRetriever.setDataForVariablesInfo",
		"memtableRetriever.setDataFromCharacterSets",
		"memtableRetriever.setDataFromCheckConstraints",
		"memtableRetriever.setDataFromCollations",
		"memtableRetriever.setDataFromColumnPrivileges",
		"memtableRetriever.setDataFromEngines",
		"memtableRetriever.setDataFromIndex",
		"memtableRetriever.setDataFromIndexes",
		"memtableRetriever.setDataFromKeyColumnUsage",
		"memtableRetriever.setDataFromOneTable",
		"memtableRetriever.setDataFromPartitions",
		"memtableRetriever.setDataFromPlacementPolicies",
		"memtableRetriever.setDataFromReferConst",
		"memtableRetriever.setDataFromSchemaPrivileges",
		"memtableRetriever.setDataFromSchemata",
		"memtableRetriever.setDataFromSequences",
		"memtableRetriever.setDataFromTableConstraints",
		"memtableRetriever.setDataFromTablePrivileges",
		"memtableRetriever.setDataFromTables",
		"memtableRetriever.setDataFromTiDBCheckConstraints",
		"memtableRetriever.setDataFromUserPrivileges",
		"memtableRetriever.setDataFromViews",
		"memtableRetriever.updateStatsCacheIfNeed",
		"onlySchemaOrTableColPredicates",
		"onlySchemaOrTableColumns",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = otherDomains
	}
	const laterSlices = "covered by RL2-RL6 or cluster-storage-diag slices (runtime-local-diag-spec.md)"
	for _, fn := range []string{
		"DDLJobsReaderExec.Close",
		"DDLJobsReaderExec.Next",
		"DDLJobsReaderExec.Open",
		"TiFlashSystemTableRetriever.dataForTiFlashSystemTables",
		"TiFlashSystemTableRetriever.initialize",
		"TiFlashSystemTableRetriever.retrieve",
		"calRemainInfoForAnalyzeStatus",
		"checkRule",
		"dataForAnalyzeStatusHelper",
		"dataLockWaitsTableRetriever.retrieve",
		"decodeTableIDFromRule",
		"getRemainDurationForAnalyzeStatusHelper",
		"hasPriv",
		"memtableRetriever.dataForTableTiFlashReplica",
		"memtableRetriever.dataForTiDBClusterInfo",
		"memtableRetriever.dataForTiKVStoreStatus",
		"memtableRetriever.getRegionsInfoForSingleTable",
		"memtableRetriever.getRegionsInfoForTable",
		"memtableRetriever.setDataForAnalyzeStatus",
		"memtableRetriever.setDataForAttributes",
		"memtableRetriever.setDataForClusterMemoryUsage",
		"memtableRetriever.setDataForClusterMemoryUsageOpsHistory",
		"memtableRetriever.setDataForClusterProcessList",
		"memtableRetriever.setDataForClusterTrxSummary",
		"memtableRetriever.setDataForHotRegionByMetrics",
		"memtableRetriever.setDataForMetricTables",
		"memtableRetriever.setDataForServersInfo",
		"memtableRetriever.setDataForTiDBHotRegions",
		"memtableRetriever.setDataForTiKVRegionStatus",
		"memtableRetriever.setDataFromClusterIndexUsage",
		"memtableRetriever.setDataFromIndexUsage",
		"memtableRetriever.setDataFromKeywords",
		"memtableRetriever.setDataFromResourceGroups",
		"memtableRetriever.setDataFromRunawayWatches",
		"memtableRetriever.setNewTiKVRegionStatusCol",
		"tableOrPartitionNotExist",
		"tableStorageStatsRetriever.initialize",
		"tableStorageStatsRetriever.retrieve",
		"tableStorageStatsRetriever.setDataForTableStorageStats",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = laterSlices
	}
	return m
}()

type rl1PrivMgr struct {
	privilege.Manager
	hasProcess bool
}

func (p *rl1PrivMgr) RequestVerification(_ []*auth.RoleIdentity, db, _, _ string, priv mysql.PrivilegeType) bool {
	if strings.EqualFold(db, "information_schema") {
		return true
	}
	if priv == mysql.ProcessPriv {
		return p.hasProcess
	}
	return p.hasProcess
}

type rl1SessionMgr struct {
	util.SessionManager
	procs map[uint64]*util.ProcessInfo
	txns  []*txninfo.TxnInfo
}

func (m *rl1SessionMgr) ShowProcessList() map[uint64]*util.ProcessInfo {
	return m.procs
}

func (m *rl1SessionMgr) ShowTxnList() []*txninfo.TxnInfo {
	return m.txns
}

func rl3BuildTxnList() []*txninfo.TxnInfo {
	fixedTS1 := (uint64(1781526645123) << 18) | 7
	fixedTS2 := (uint64(1781526700456) << 18) | 3
	return []*txninfo.TxnInfo{
		{
			ProcessInfo: &txninfo.ProcessInfo{
				ConnectionID:    101,
				Username:        "alice",
				CurrentDB:       "app_db",
				RelatedTableIDs: map[int64]struct{}{101: {}},
			},
			StartTS:          fixedTS1,
			CurrentSQLDigest: "d1a2b3c4",
			AllSQLDigests:    []string{"begin_dig", "d1a2b3c4"},
			State:            txninfo.TxnRunning,
			EntriesCount:     4,
		},
		{
			ProcessInfo: &txninfo.ProcessInfo{
				ConnectionID:    102,
				Username:        "bob",
				CurrentDB:       "",
				RelatedTableIDs: map[int64]struct{}{},
			},
			StartTS:          fixedTS2,
			CurrentSQLDigest: "",
			AllSQLDigests:    []string{"sel_dig"},
			State:            txninfo.TxnIdle,
			EntriesCount:     0,
		},
	}
}

type rl1QueryCase struct {
	SQL      string `json:"sql"`
	User     string `json:"user,omitempty"`
	Host     string `json:"host,omitempty"`
	PrivMode string `json:"priv_mode,omitempty"` // "process", "no_process", "nil_pm"
	TZ       string `json:"tz,omitempty"`        // "UTC", "Asia/Shanghai"
	Fixture  string `json:"fixture,omitempty"`   // "processlist", "mem_default", "mem_shrink", "ops_empty", "client_errors"
}

func rl4BuildDeadlockIS() infoschema.InfoSchema {
	colID := &model.ColumnInfo{
		ID:        1,
		Name:      pmodel.NewCIStr("id"),
		Offset:    0,
		FieldType: *types.NewFieldType(mysql.TypeLonglong),
		State:     model.StatePublic,
	}
	colID.AddFlag(mysql.PriKeyFlag | mysql.NotNullFlag)
	colName := &model.ColumnInfo{
		ID:        2,
		Name:      pmodel.NewCIStr("name"),
		Offset:    1,
		FieldType: *types.NewFieldType(mysql.TypeVarchar),
		State:     model.StatePublic,
	}
	idxName := &model.IndexInfo{
		ID:     1,
		Name:   pmodel.NewCIStr("idx_name"),
		Table:  pmodel.NewCIStr("t_dl"),
		Unique: true,
		State:  model.StatePublic,
		Columns: []*model.IndexColumn{
			{Name: pmodel.NewCIStr("name"), Offset: 1, Length: types.UnspecifiedLength},
		},
	}
	tbl := &model.TableInfo{
		ID:         101,
		DBID:       10,
		Name:       pmodel.NewCIStr("t_dl"),
		Columns:    []*model.ColumnInfo{colID, colName},
		Indices:    []*model.IndexInfo{idxName},
		PKIsHandle: true,
		State:      model.StatePublic,
	}
	db := &model.DBInfo{
		ID:    10,
		Name:  pmodel.NewCIStr("db_dl"),
		State: model.StatePublic,
	}
	db.Deprecated.Tables = []*model.TableInfo{tbl}
	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), false)
	if err := b.InitWithDBInfos([]*model.DBInfo{db}, nil, nil, 1); err != nil {
		panic(fmt.Sprintf("rl4BuildDeadlockIS InitWithDBInfos: %v", err))
	}
	return b.Build(math.MaxUint64)
}

func rl1BuildProcessList() map[uint64]*util.ProcessInfo {
	// Session 1: alice active Query with TxnStart, MemTracker, DiskTracker, StmtCtx(AffectedRows=5), CPU usage.
	sc1 := stmtctx.NewStmtCtx()
	sc1.SetAffectedRows(5)
	rc1 := new(stmtctx.ReferenceCount)
	mem1 := memory.NewTracker(-1, -1)
	mem1.Consume(4096)
	disk1 := memory.NewTracker(-1, -1)
	disk1.Consume(1024)
	cpu1 := &ppcpuusage.SQLCPUUsages{}
	cpu1.SetCPUUsages(ppcpuusage.CPUUsages{
		TidbCPUTime: 1500 * time.Microsecond,
		TikvCPUTime: 2500 * time.Microsecond,
	})
	// Fixed StartTS: 2026-06-15 12:30:45.123 UTC -> ms = 1781526645123 -> ts = ms << 18 | 7
	fixedTS := (uint64(1781526645123) << 18) | 7
	pi1 := &util.ProcessInfo{
		ID:                101,
		User:              "alice",
		Host:              "127.0.0.1",
		Port:              "40001",
		DB:                "app_db",
		Command:           mysql.ComQuery,
		Time:              time.Now(),
		State:             mysql.ServerStatusAutocommit | mysql.ServerStatusInTrans,
		Info:              "SELECT * FROM orders WHERE id = 1",
		Digest:            "abcdef0123456789",
		MemTracker:        mem1,
		DiskTracker:       disk1,
		StmtCtx:           sc1,
		RefCountOfStmtCtx: rc1,
		CurTxnStartTS:     fixedTS,
		ResourceGroupName: "rg1",
		SessionAlias:      "alias_a",
		SQLCPUUsage:       cpu1,
	}

	// Session 2: bob idle Sleep with StmtCtx != nil -> ROWS_AFFECTED = 0, DB = NULL, INFO = NULL.
	sc2 := stmtctx.NewStmtCtx()
	rc2 := new(stmtctx.ReferenceCount)
	pi2 := &util.ProcessInfo{
		ID:                102,
		User:              "bob",
		Host:              "::1",
		Port:              "40002",
		DB:                "",
		Command:           mysql.ComSleep,
		Time:              time.Now(),
		State:             mysql.ServerStatusAutocommit,
		Info:              "",
		Digest:            "",
		StmtCtx:           sc2,
		RefCountOfStmtCtx: rc2,
		ResourceGroupName: "default",
		SessionAlias:      "",
	}

	// Session 3: root with StmtCtx == nil (synthetic) -> ROWS_AFFECTED = NULL, no Port.
	pi3 := &util.ProcessInfo{
		ID:                103,
		User:              "root",
		Host:              "10.0.0.5",
		Port:              "",
		DB:                "mysql",
		Command:           mysql.ComQuery,
		Time:              time.Now(),
		State:             0,
		Info:              "SELECT 1",
		Digest:            "11112222",
		ResourceGroupName: "default",
	}

	return map[uint64]*util.ProcessInfo{
		101: pi1,
		102: pi2,
		103: pi3,
	}
}

func infoschemaRuntimeLocalGenerate(g *vec.Gen, _ *rand.Rand) {
	plSQL := "SELECT ID, USER, HOST, DB, COMMAND, TIME >= 0 AS time_ok, STATE, INFO, DIGEST, MEM, DISK, TxnStart, RESOURCE_GROUP, SESSION_ALIAS, ROWS_AFFECTED, TIDB_CPU, TIKV_CPU FROM information_schema.processlist ORDER BY ID"
	memSQL := "SELECT MEMORY_TOTAL > 0 AS mem_total_ok, MEMORY_LIMIT, MEMORY_CURRENT > 0 AS mem_cur_ok, MEMORY_MAX_USED, CURRENT_OPS, SESSION_KILL_LAST, SESSION_KILL_TOTAL, GC_LAST, GC_TOTAL, DISK_USAGE, QUERY_FORCE_DISK FROM information_schema.memory_usage"
	opsSQL := "SELECT TIME, OPS, MEMORY_LIMIT, MEMORY_CURRENT, PROCESSID, MEM, DISK, CLIENT, DB, USER, SQL_DIGEST, SQL_TEXT FROM information_schema.memory_usage_ops_history"
	errGlobalSQL := "SELECT ERROR_NUMBER, ERROR_MESSAGE, ERROR_COUNT, WARNING_COUNT, FIRST_SEEN IS NOT NULL AS first_ok, LAST_SEEN IS NOT NULL AS last_ok FROM information_schema.client_errors_summary_global ORDER BY ERROR_NUMBER"
	errUserSQL := "SELECT USER, ERROR_NUMBER, ERROR_MESSAGE, ERROR_COUNT, WARNING_COUNT, FIRST_SEEN IS NOT NULL AS first_ok, LAST_SEEN IS NOT NULL AS last_ok FROM information_schema.client_errors_summary_by_user ORDER BY USER, ERROR_NUMBER"
	errHostSQL := "SELECT HOST, ERROR_NUMBER, ERROR_MESSAGE, ERROR_COUNT, WARNING_COUNT, FIRST_SEEN IS NOT NULL AS first_ok, LAST_SEEN IS NOT NULL AS last_ok FROM information_schema.client_errors_summary_by_host ORDER BY HOST, ERROR_NUMBER"
	trxSQL := "SELECT ID, START_TIME, CURRENT_SQL_DIGEST, STATE, WAITING_START_TIME, MEM_BUFFER_KEYS, MEM_BUFFER_BYTES, SESSION_ID, USER, DB, ALL_SQL_DIGESTS, RELATED_TABLE_IDS, WAITING_TIME FROM information_schema.tidb_trx ORDER BY ID"
	trxPrunedSQL := "SELECT ID, STATE, USER, DB FROM information_schema.tidb_trx ORDER BY ID"
	trxSumSQL := "SELECT DIGEST, ALL_SQL_DIGESTS FROM information_schema.trx_summary"
	dlSQL := "SELECT DEADLOCK_ID > 0 AS id_ok, OCCUR_TIME, RETRYABLE, TRY_LOCK_TRX_ID, CURRENT_SQL_DIGEST, `KEY`, KEY_INFO, TRX_HOLDING_LOCK FROM information_schema.deadlocks"
	dlPrunedSQL := "SELECT DEADLOCK_ID > 0 AS id_ok, RETRYABLE, TRY_LOCK_TRX_ID, TRX_HOLDING_LOCK FROM information_schema.deadlocks"
	dlLimit0SQL := "SELECT DEADLOCK_ID > 0 AS id_ok, RETRYABLE FROM information_schema.deadlocks LIMIT 0"

	for _, c := range []rl1QueryCase{
		// PROCESSLIST
		{SQL: plSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "processlist"},
		{SQL: plSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "Asia/Shanghai", Fixture: "processlist"},
		{SQL: plSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "processlist"},
		{SQL: plSQL, User: "bob", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "processlist"},
		{SQL: plSQL, User: "", Host: "", PrivMode: "nil_pm", TZ: "UTC", Fixture: "processlist"},
		{SQL: "SELECT ID, USER, DB, ROWS_AFFECTED FROM information_schema.processlist WHERE DB IS NOT NULL ORDER BY ID", User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "processlist"},
		// MEMORY_USAGE
		{SQL: memSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "mem_default"},
		{SQL: memSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "mem_default"},
		{SQL: memSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "mem_shrink"},
		// MEMORY_USAGE_OPS_HISTORY
		{SQL: opsSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "ops_empty"},
		{SQL: opsSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "ops_empty"},
		// CLIENT_ERRORS_SUMMARY_*
		{SQL: errGlobalSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "client_errors"},
		{SQL: errGlobalSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "client_errors"},
		{SQL: errGlobalSQL, User: "", Host: "", PrivMode: "nil_pm", TZ: "UTC", Fixture: "client_errors"},
		{SQL: errUserSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "client_errors"},
		{SQL: errUserSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "client_errors"},
		{SQL: errUserSQL, User: "bob", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "client_errors"},
		{SQL: errHostSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "client_errors"},
		{SQL: errHostSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "client_errors"},
		// RL3: TIDB_TRX
		{SQL: trxSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "tidb_trx"},
		{SQL: trxPrunedSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "tidb_trx"},
		{SQL: trxSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "tidb_trx"},
		{SQL: trxSQL, User: "", Host: "", PrivMode: "nil_pm", TZ: "UTC", Fixture: "tidb_trx"},
		// RL3: TRX_SUMMARY
		{SQL: trxSumSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "trx_summary"},
		{SQL: trxSumSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "trx_summary"},
		{SQL: trxSumSQL, User: "", Host: "", PrivMode: "nil_pm", TZ: "UTC", Fixture: "trx_summary"},
		// RL4: DEADLOCKS
		{SQL: dlSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "deadlocks"},
		{SQL: dlSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "Asia/Shanghai", Fixture: "deadlocks"},
		{SQL: dlPrunedSQL, User: "root", Host: "127.0.0.1", PrivMode: "process", TZ: "UTC", Fixture: "deadlocks"},
		{SQL: dlSQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "deadlocks"},
		{SQL: dlLimit0SQL, User: "alice", Host: "127.0.0.1", PrivMode: "no_process", TZ: "UTC", Fixture: "deadlocks"},
		{SQL: dlSQL, User: "", Host: "", PrivMode: "nil_pm", TZ: "UTC", Fixture: "deadlocks"},
	} {
		g.Add("rl1/query", "query", c)
	}
}

func infoschemaRuntimeLocalExec(op string, args []json.RawMessage) (any, error) {
	if op != "query" {
		return nil, fmt.Errorf("unknown infoschema_runtime_local op %q", op)
	}
	infoschemaRuntimeLocalMu.Lock()
	defer infoschemaRuntimeLocalMu.Unlock()

	var c rl1QueryCase
	mustUnmarshal(args[0], &c)

	origLimit := memory.ServerMemoryLimit.Load()
	origMaxUsed := servermemorylimit.MemoryMaxUsed.Load()
	origKillLast := servermemorylimit.SessionKillLast.Load()
	origKillTotal := servermemorylimit.SessionKillTotal.Load()
	origIsKilling := servermemorylimit.IsKilling.Load()
	origForceDisk := memory.QueryForceDisk.Load()
	origTriggerGC := memory.TriggerMemoryLimitGC.Load()
	origGCLast := memory.MemoryLimitGCLast.Load()
	origGCTotal := memory.MemoryLimitGCTotal.Load()
	defer func() {
		memory.ServerMemoryLimit.Store(origLimit)
		servermemorylimit.MemoryMaxUsed.Store(origMaxUsed)
		servermemorylimit.SessionKillLast.Store(origKillLast)
		servermemorylimit.SessionKillTotal.Store(origKillTotal)
		servermemorylimit.IsKilling.Store(origIsKilling)
		memory.QueryForceDisk.Store(origForceDisk)
		memory.TriggerMemoryLimitGC.Store(origTriggerGC)
		memory.MemoryLimitGCLast.Store(origGCLast)
		memory.MemoryLimitGCTotal.Store(origGCTotal)
		errno.FlushStats()
		txninfo.Recorder.ResizeSummaries(0)
		txninfo.Recorder.Clean()
		txninfo.Recorder.SetMinDuration(time.Second)
		deadlockhistory.GlobalDeadlockHistory.Clear()
		deadlockhistory.GlobalDeadlockHistory.Resize(10)
	}()

	memory.ServerMemoryLimit.Store(0)
	servermemorylimit.MemoryMaxUsed.Store(0)
	servermemorylimit.SessionKillLast.Store(time.Time{})
	servermemorylimit.SessionKillTotal.Store(0)
	servermemorylimit.IsKilling.Store(false)
	memory.QueryForceDisk.Store(0)
	memory.TriggerMemoryLimitGC.Store(false)
	memory.MemoryLimitGCLast.Store(time.Time{})
	memory.MemoryLimitGCTotal.Store(0)
	errno.FlushStats()

	switch c.Fixture {
	case "mem_default":
		memory.ServerMemoryLimit.Store(1 << 30)
	case "mem_shrink":
		memory.ServerMemoryLimit.Store(2 << 30)
		servermemorylimit.MemoryMaxUsed.Store(512 << 20)
		servermemorylimit.SessionKillLast.Store(time.Unix(1781526645, 0))
		servermemorylimit.SessionKillTotal.Store(3)
		servermemorylimit.IsKilling.Store(true)
		memory.QueryForceDisk.Store(2)
	case "ops_empty":
		// Keep empty history.
	case "client_errors":
		errno.IncrementError(1054, "alice", "127.0.0.1")
		errno.IncrementError(1054, "alice", "127.0.0.1")
		errno.IncrementWarning(1054, "alice", "127.0.0.1")
		errno.IncrementError(1146, "bob", "10.0.0.2")
	case "trx_summary":
		txninfo.Recorder.Clean()
		txninfo.Recorder.ResizeSummaries(4)
		txninfo.Recorder.SetMinDuration(0)
		oldTS := (uint64(1700000000000) << 18) | 1
		txninfo.Recorder.OnTrxEnd(&txninfo.TxnInfo{StartTS: oldTS, AllSQLDigests: []string{"dig_a", "dig_b"}})
		txninfo.Recorder.OnTrxEnd(&txninfo.TxnInfo{StartTS: oldTS, AllSQLDigests: []string{"dig_c"}})
	case "deadlocks":
		deadlockhistory.GlobalDeadlockHistory.Clear()
		deadlockhistory.GlobalDeadlockHistory.Resize(4)
		rowKey := tablecodec.EncodeRowKeyWithHandle(101, kv.IntHandle(42))
		deadlockhistory.GlobalDeadlockHistory.Push(&deadlockhistory.DeadlockRecord{
			OccurTime:   time.Unix(1781526645, 123456000).UTC(),
			IsRetryable: false,
			WaitChain: []deadlockhistory.WaitChainItem{
				{
					SQLDigest:      "a1b2c3d4",
					Key:            rowKey,
					TryLockTxn:     1001,
					TxnHoldingLock: 1002,
				},
				{
					SQLDigest:      "",
					Key:            nil,
					TryLockTxn:     1002,
					TxnHoldingLock: 1001,
				},
			},
		})
		encodedIdxVals, err := codec.EncodeKey(
			time.UTC,
			nil,
			types.NewBytesDatum([]byte{0x4e, 0x8c}),
			types.NewBytesDatum([]byte{0x04, 0x08, 0x0c}),
			types.NewBytesDatum([]byte{0xf0, 0x9f, 0x98}),
		)
		if err != nil {
			return nil, err
		}
		idxKey := tablecodec.EncodeIndexSeekKey(101, 1, encodedIdxVals)
		deadlockhistory.GlobalDeadlockHistory.Push(&deadlockhistory.DeadlockRecord{
			OccurTime:   time.Unix(1781526700, 500000000).UTC(),
			IsRetryable: true,
			WaitChain: []deadlockhistory.WaitChainItem{
				{
					SQLDigest:      "deadbeef",
					Key:            []byte{0x01, 0x02},
					TryLockTxn:     2001,
					TxnHoldingLock: 2002,
				},
				{
					SQLDigest:      "c0ffee01",
					Key:            idxKey,
					TryLockTxn:     2002,
					TxnHoldingLock: 2001,
				},
			},
		})
	}

	sctx := showNewCtx("", 0, math.MaxUint64)
	tzLoc := time.UTC
	if c.TZ != "" && c.TZ != "UTC" {
		var err error
		tzLoc, err = time.LoadLocation(c.TZ)
		if err != nil {
			return nil, err
		}
	}
	sctx.GetSessionVars().TimeZone = tzLoc
	sctx.GetSessionVars().StmtCtx.SetTimeZone(tzLoc)

	is := sm4BuildFixtureIS()
	if c.Fixture == "deadlocks" {
		is = rl4BuildDeadlockIS()
	}
	sctx.SetInfoSchema(is)
	sctx.GetSessionVars().SnapshotInfoschema = is

	if c.User != "" {
		sctx.GetSessionVars().User = &auth.UserIdentity{
			Username:     c.User,
			Hostname:     c.Host,
			AuthUsername: c.User,
			AuthHostname: c.Host,
		}
	}
	if c.Fixture == "processlist" {
		sctx.SetSessionManager(&rl1SessionMgr{procs: rl1BuildProcessList()})
	} else if c.Fixture == "tidb_trx" {
		sctx.SetSessionManager(&rl1SessionMgr{txns: rl3BuildTxnList()})
	}
	switch c.PrivMode {
	case "process":
		privilege.BindPrivilegeManager(sctx, &rl1PrivMgr{hasProcess: true})
	case "no_process":
		privilege.BindPrivilegeManager(sctx, &rl1PrivMgr{hasProcess: false})
	case "nil_pm":
		privilege.BindPrivilegeManager(sctx, nil)
	}

	stmt, err := parser.New().ParseOneStmt(c.SQL, "", "")
	if err != nil {
		return showErrOut(err), nil
	}
	nodeW := resolve.NewNodeW(stmt)
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: is})); err != nil {
		return showErrOut(err), nil
	}
	hp := utilhint.NewQBHintHandler(sctx.GetSessionVars().StmtCtx)
	nodeW.Node.Accept(hp)
	builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, hp)
	plan, err := builder.Build(context.Background(), nodeW)
	if err != nil {
		return showErrOut(err), nil
	}
	lp := plan.(base.LogicalPlan)
	outNames := lp.OutputNames()
	flag := builder.GetOptFlag() & ^(rule.FlagCollectPredicateColumnsPoint | rule.FlagSyncWaitStatsLoadPoint)
	phys, _, err := core.DoOptimize(context.Background(), sctx.GetPlanCtx(), flag, lp)
	if err != nil {
		return showErrOut(err), nil
	}

	eb := executor.NewMockExecutorBuilderForTest(sctx, is, nil)
	e := eb.Build(phys)
	if e == nil {
		if bErr := beBuilderErr(eb); bErr != nil {
			return showErrOut(bErr), nil
		}
		return nil, fmt.Errorf("infoschema_runtime_local: nil executor without error for %s", c.SQL)
	}

	ctx := context.Background()
	if err := e.Open(ctx); err != nil {
		return showErrOut(err), nil
	}
	chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 64)
	rows := [][]any{}
	for {
		if err := e.Next(ctx, chk); err != nil {
			_ = e.Close()
			return showErrOut(err), nil
		}
		if chk.NumRows() == 0 {
			break
		}
		for i := 0; i < chk.NumRows(); i++ {
			r := chk.GetRow(i)
			vals := make([]any, 0, e.Schema().Len())
			for colIdx, col := range e.Schema().Columns {
				if r.IsNull(colIdx) {
					vals = append(vals, nil)
				} else {
					vals = append(vals, r.GetDatum(colIdx, col.RetType).String())
				}
			}
			rows = append(rows, vals)
		}
	}
	if err := e.Close(); err != nil {
		return showErrOut(err), nil
	}
	colNames := make([]string, len(e.Schema().Columns))
	for i := range e.Schema().Columns {
		if i < len(outNames) {
			colNames[i] = outNames[i].ColName.O
		}
	}
	return map[string]any{
		"cols": colNames,
		"rows": rows,
	}, nil
}

package domains

// Domain "infoschema_static": D12.13 SM1 (static & session-local INFORMATION_SCHEMA tables:
// ENGINES, CHARACTER_SETS, COLLATIONS, COLLATION_CHARACTER_SET_APPLICABILITY, PROFILING,
// VARIABLES_INFO, recordMemoryConsume, and GlobalSystemVariableInitialValue).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/config"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/util/chunk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
)

const infoschemaStaticSeed = 20261222

var infoschemaStaticMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "infoschema_static",
		Seed:     infoschemaStaticSeed,
		Coverage: infoschemaStaticCoverage,
		Files:    []string{"pkg/executor/infoschema_reader.go"},
		Exempt:   infoschemaStaticExempt,
		Gzip:     true,
		Generate: infoschemaStaticGenerate,
		Exec:     infoschemaStaticExec,
	})
}

var infoschemaStaticExempt = func() map[string]string {
	m := map[string]string{}
	const otherDomains = "covered by infoschema_reader, infoschema_columns, infoschema_meta, infoschema_privs, infoschema_runtime_local, or stats_table_row_cache domains"
	for _, fn := range []string{
		"adjustColumns",
		"calcCharOctLength",
		"getAutoIncrementID",
		"hugeMemTableRetriever.dataForColumnsInTable",
		"hugeMemTableRetriever.retrieve",
		"hugeMemTableRetriever.setDataForColumns",
		"hugeMemTableRetriever.setDataForColumnsWithOneTable",
		"memtableRetriever.keyColumnUsageInTable",
		"memtableRetriever.retrieve",
		"memtableRetriever.setDataForStatistics",
		"memtableRetriever.setDataForStatisticsInTable",
		"memtableRetriever.setDataFromCheckConstraints",
		"memtableRetriever.setDataFromIndex",
		"memtableRetriever.setDataFromIndexes",
		"memtableRetriever.setDataFromKeyColumnUsage",
		"memtableRetriever.setDataFromOneTable",
		"memtableRetriever.setDataFromPartitions",
		"memtableRetriever.setDataFromPlacementPolicies",
		"memtableRetriever.setDataFromReferConst",
		"memtableRetriever.setDataFromSchemata",
		"memtableRetriever.setDataFromSequences",
		"memtableRetriever.setDataFromTableConstraints",
		"memtableRetriever.setDataFromTables",
		"memtableRetriever.setDataFromTiDBCheckConstraints",
		"memtableRetriever.setDataFromViews",
		"memtableRetriever.updateStatsCacheIfNeed",
		"onlySchemaOrTableColPredicates",
		"onlySchemaOrTableColumns",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = otherDomains
	}
	const laterSlices = "covered by infoschema_meta, infoschema_privs, infoschema_runtime_local, or D12.13 spec cluster-storage-diag unit and live E2E tests"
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
		"deadlocksTableRetriever.nextIndexPair",
		"deadlocksTableRetriever.retrieve",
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
		"memtableRetriever.setDataForClientErrorsSummary",
		"memtableRetriever.setDataForClusterMemoryUsage",
		"memtableRetriever.setDataForClusterMemoryUsageOpsHistory",
		"memtableRetriever.setDataForClusterProcessList",
		"memtableRetriever.setDataForClusterTrxSummary",
		"memtableRetriever.setDataForHotRegionByMetrics",
		"memtableRetriever.setDataForMemoryUsage",
		"memtableRetriever.setDataForMemoryUsageOpsHistory",
		"memtableRetriever.setDataForMetricTables",
		"memtableRetriever.setDataForProcessList",
		"memtableRetriever.setDataForServersInfo",
		"memtableRetriever.setDataForTiDBHotRegions",
		"memtableRetriever.setDataForTiKVRegionStatus",
		"memtableRetriever.setDataForTrxSummary",
		"memtableRetriever.setDataForUserAttributes",
		"memtableRetriever.setDataFromClusterIndexUsage",
		"memtableRetriever.setDataFromColumnPrivileges",
		"memtableRetriever.setDataFromIndexUsage",
		"memtableRetriever.setDataFromKeywords",
		"memtableRetriever.setDataFromResourceGroups",
		"memtableRetriever.setDataFromRunawayWatches",
		"memtableRetriever.setDataFromSchemaPrivileges",
		"memtableRetriever.setDataFromTablePrivileges",
		"memtableRetriever.setDataFromUserPrivileges",
		"memtableRetriever.setNewTiKVRegionStatusCol",
		"tableOrPartitionNotExist",
		"tableStorageStatsRetriever.initialize",
		"tableStorageStatsRetriever.retrieve",
		"tableStorageStatsRetriever.setDataForTableStorageStats",
		"tidbTrxTableRetriever.retrieve",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = laterSlices
	}
	return m
}()

var infoschemaStaticCoverage = map[string]vec.Coverage{
	"query": {Min: 18, GoFuncs: []string{
		"pkg/executor/infoschema_reader.go:memtableRetriever.recordMemoryConsume",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromEngines",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromCharacterSets",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromCollations",
		"pkg/executor/infoschema_reader.go:memtableRetriever.dataForCollationCharacterSetApplicability",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataForPseudoProfiling",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataForVariablesInfo",
	}},
	"initial_val": {Min: 16},
}

type sm1QueryCase struct {
	SQL       string            `json:"sql"`
	Store     string            `json:"store,omitempty"`
	SysVars   map[string]string `json:"sys_vars,omitempty"`
}

type sm1InitialValCase struct {
	Store   string `json:"store"`
	VarName string `json:"var_name"`
	VarVal  string `json:"var_val"`
}

func infoschemaStaticGenerate(g *vec.Gen, _ *rand.Rand) {
	// 1. GlobalSystemVariableInitialValue cases (tikv vs unistore).
	for _, store := range []string{"unistore", "tikv"} {
		for _, tc := range []struct{ name, val string }{
			{"tidb_enable_async_commit", "OFF"},
			{"tidb_enable_1pc", "OFF"},
			{"tidb_row_format_version", "1"},
			{"tidb_txn_assertion_level", "OFF"},
			{"tidb_enable_mutation_checker", "OFF"},
			{"tidb_pessimistic_txn_fair_locking", "OFF"},
			{"sql_mode", "STRICT_TRANS_TABLES"},
			{"profiling", "OFF"},
		} {
			g.Add("sm1/initial_val", "initial_val", sm1InitialValCase{
				Store:   store,
				VarName: tc.name,
				VarVal:  tc.val,
			})
		}
	}

	// 2. Full SQL query cases covering all 6 SM1 tables.
	const viWhere = "WHERE variable_name IN (" +
		"'tidb_row_format_version','tidb_txn_assertion_level','tidb_enable_async_commit'," +
		"'tidb_enable_1pc','tidb_enable_mutation_checker','tidb_pessimistic_txn_fair_locking'," +
		"'tidb_opt_correlation_threshold','profiling','sql_mode','max_allowed_packet'" +
		") ORDER BY variable_name"

	for _, c := range []sm1QueryCase{
		// ENGINES
		{SQL: "SELECT * FROM information_schema.engines"},
		{SQL: "SELECT engine, support, transactions FROM information_schema.engines WHERE engine = 'InnoDB'"},
		{SQL: "SELECT engine FROM information_schema.engines WHERE engine = 'MyISAM'"},
		// CHARACTER_SETS
		{SQL: "SELECT * FROM information_schema.character_sets ORDER BY character_set_name"},
		{SQL: "SELECT character_set_name, default_collate_name, maxlen FROM information_schema.character_sets WHERE maxlen = 4 ORDER BY character_set_name"},
		// COLLATIONS
		{SQL: "SELECT * FROM information_schema.collations ORDER BY collation_name"},
		{SQL: "SELECT collation_name, character_set_name, id, is_default, is_compiled FROM information_schema.collations WHERE is_default = 'Yes' ORDER BY collation_name"},
		{SQL: "SELECT collation_name, sortlen, pad_attribute FROM information_schema.collations WHERE character_set_name = 'utf8mb4' ORDER BY collation_name"},
		// COLLATION_CHARACTER_SET_APPLICABILITY
		{SQL: "SELECT * FROM information_schema.collation_character_set_applicability ORDER BY collation_name"},
		{SQL: "SELECT collation_name, character_set_name FROM information_schema.collation_character_set_applicability WHERE character_set_name = 'latin1' ORDER BY collation_name"},
		// PROFILING
		{SQL: "SELECT * FROM information_schema.profiling"},
		{SQL: "SELECT * FROM information_schema.profiling", SysVars: map[string]string{"profiling": "ON"}},
		{SQL: "SELECT * FROM information_schema.profiling", SysVars: map[string]string{"profiling": "1"}},
		{SQL: "SELECT query_id, seq, state, duration, cpu_user, cpu_system, source_line FROM information_schema.profiling", SysVars: map[string]string{"profiling": "ON"}},
		// VARIABLES_INFO
		{SQL: "SELECT * FROM information_schema.variables_info " + viWhere, Store: "unistore"},
		{SQL: "SELECT * FROM information_schema.variables_info " + viWhere, Store: "tikv"},
		{
			SQL:   "SELECT variable_name, variable_scope, default_value, current_value, min_value, max_value, possible_values, is_noop FROM information_schema.variables_info " + viWhere,
			Store: "tikv",
			SysVars: map[string]string{
				"profiling":               "ON",
				"tidb_row_format_version": "1",
			},
		},
		{
			SQL:   "SELECT variable_name, min_value, max_value, possible_values, is_noop FROM information_schema.variables_info WHERE variable_name IN ('tidb_row_format_version','tidb_txn_assertion_level','tidb_opt_correlation_threshold','profiling','max_allowed_packet') ORDER BY variable_name",
			Store: "unistore",
		},
	} {
		g.Add("sm1/query", "query", c)
	}
}

type sm1GlobalAccessor struct{}

func (sm1GlobalAccessor) GetGlobalSysVar(name string) (string, error) {
	if sv := variable.GetSysVar(name); sv != nil {
		return sv.Value, nil
	}
	return "", nil
}
func (sm1GlobalAccessor) SetGlobalSysVar(context.Context, string, string) error { return nil }
func (sm1GlobalAccessor) SetGlobalSysVarOnly(context.Context, string, string, bool) error {
	return nil
}
func (sm1GlobalAccessor) GetTiDBTableValue(string) (string, error)        { return "", nil }
func (sm1GlobalAccessor) SetTiDBTableValue(string, string, string) error { return nil }

func infoschemaStaticExec(op string, args []json.RawMessage) (any, error) {
	infoschemaStaticMu.Lock()
	defer infoschemaStaticMu.Unlock()

	switch op {
	case "initial_val":
		var c sm1InitialValCase
		mustUnmarshal(args[0], &c)
		prev := config.GetGlobalConfig().Store
		cfg := *config.GetGlobalConfig()
		cfg.Store = c.Store
		config.StoreGlobalConfig(&cfg)
		got := variable.GlobalSystemVariableInitialValue(c.VarName, c.VarVal)
		cfg.Store = prev
		config.StoreGlobalConfig(&cfg)
		return got, nil

	case "query":
		var c sm1QueryCase
		mustUnmarshal(args[0], &c)

		prevStore := config.GetGlobalConfig().Store
		if c.Store != "" {
			cfg := *config.GetGlobalConfig()
			cfg.Store = c.Store
			config.StoreGlobalConfig(&cfg)
			defer func() {
				cfg.Store = prevStore
				config.StoreGlobalConfig(&cfg)
			}()
		}

		sctx := showNewCtx("", 0, math.MaxUint64)
		sctx.GetSessionVars().GlobalVarsAccessor = sm1GlobalAccessor{}
		sctx.GetSessionVars().TimeZone = time.UTC
		sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)
		prevExtTS := variable.GetExternalTimestamp
		variable.GetExternalTimestamp = func(context.Context) (uint64, error) { return 0, nil }
		defer func() { variable.GetExternalTimestamp = prevExtTS }()
		for k, v := range c.SysVars {
			if err := sctx.GetSessionVars().SetSystemVar(k, v); err != nil {
				return nil, fmt.Errorf("SetSystemVar(%q, %q): %w", k, v, err)
			}
		}

		b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), false)
		if err := b.InitWithDBInfos(nil, nil, nil, 1); err != nil {
			return nil, fmt.Errorf("InitWithDBInfos: %w", err)
		}
		is := b.Build(math.MaxUint64)
		sctx.GetSessionVars().SnapshotInfoschema = is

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
			return nil, fmt.Errorf("infoschema_static: nil executor without error for %s", c.SQL)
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

	default:
		return nil, fmt.Errorf("unknown infoschema_static op: %s", op)
	}
}

package domains

// Domain "infoschema_meta": D12.13 SM3 (6 schema-metadata INFORMATION_SCHEMA tables + 5
// predicate extractors: VIEWS, SEQUENCES, TABLE_CONSTRAINTS, CHECK_CONSTRAINTS,
// TIDB_CHECK_CONSTRAINTS, PLACEMENT_POLICIES).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/infoschema"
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
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
)

const infoschemaMetaSeed = 20261224

var infoschemaMetaMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "infoschema_meta",
		Seed:     infoschemaMetaSeed,
		Coverage: infoschemaMetaCoverage,
		Files:    []string{"pkg/executor/infoschema_reader.go"},
		Exempt:   infoschemaMetaExempt,
		Gzip:     true,
		Generate: infoschemaMetaGenerate,
		Exec:     infoschemaMetaExec,
	})
}

var infoschemaMetaCoverage = map[string]vec.Coverage{
	"query": {Min: 24, GoFuncs: []string{
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromViews",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromSequences",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromTableConstraints",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromCheckConstraints",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromTiDBCheckConstraints",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromPlacementPolicies",
	}},
}

var infoschemaMetaExempt = func() map[string]string {
	m := map[string]string{}
	const otherDomains = "covered by infoschema_reader, infoschema_columns, infoschema_static, infoschema_privs, infoschema_runtime_local, or stats_table_row_cache domains"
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
		"memtableRetriever.setDataForVariablesInfo",
		"memtableRetriever.setDataFromCharacterSets",
		"memtableRetriever.setDataFromCollations",
		"memtableRetriever.setDataFromEngines",
		"memtableRetriever.setDataFromIndex",
		"memtableRetriever.setDataFromIndexes",
		"memtableRetriever.setDataFromKeyColumnUsage",
		"memtableRetriever.setDataFromOneTable",
		"memtableRetriever.setDataFromPartitions",
		"memtableRetriever.setDataFromReferConst",
		"memtableRetriever.setDataFromSchemata",
		"memtableRetriever.setDataFromTables",
		"memtableRetriever.updateStatsCacheIfNeed",
		"onlySchemaOrTableColPredicates",
		"onlySchemaOrTableColumns",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = otherDomains
	}
	const laterSlices = "covered by infoschema_privs, infoschema_runtime_local, or D12.13 spec cluster-storage-diag unit and live E2E tests"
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

type sm3QueryCase struct {
	SQL      string `json:"sql"`
	PrivMode string `json:"priv_mode,omitempty"`
}

func sm3BuildFixtureIS() infoschema.InfoSchema {
	mkCol := func(id int64, offset int, name string, tp byte) *model.ColumnInfo {
		ft := types.NewFieldType(tp)
		ft.SetFlen(11)
		return &model.ColumnInfo{
			ID:        id,
			Name:      pmodel.NewCIStr(name),
			Offset:    offset,
			FieldType: *ft,
			State:     model.StatePublic,
		}
	}

	tBase := &model.TableInfo{
		ID:         601,
		DBID:       600,
		Name:       pmodel.NewCIStr("t_base"),
		Charset:    mysql.DefaultCharset,
		Collate:    mysql.DefaultCollationName,
		State:      model.StatePublic,
		PKIsHandle: true,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLong),
			mkCol(2, 1, "a", mysql.TypeLong),
			mkCol(3, 2, "b", mysql.TypeLong),
		},
		Indices: []*model.IndexInfo{
			{
				ID:      1,
				Name:    pmodel.NewCIStr("u_a"),
				Unique:  true,
				State:   model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("a"), Offset: 1, Length: -1}},
			},
			{
				ID:      2,
				Name:    pmodel.NewCIStr("idx_b"),
				Unique:  false,
				State:   model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("b"), Offset: 2, Length: -1}},
			},
		},
		ForeignKeys: []*model.FKInfo{
			{
				ID:       1,
				Name:     pmodel.NewCIStr("fk_b"),
				RefTable: pmodel.NewCIStr("t_parent"),
				Cols:     []pmodel.CIStr{pmodel.NewCIStr("b")},
				RefCols:  []pmodel.CIStr{pmodel.NewCIStr("id")},
				State:    model.StatePublic,
			},
		},
		Constraints: []*model.ConstraintInfo{
			{
				ID:         1,
				Name:       pmodel.NewCIStr("t_base_chk_1"),
				Table:      pmodel.NewCIStr("t_base"),
				ExprString: "`a` > 0",
				Enforced:   true,
				State:      model.StatePublic,
			},
			{
				ID:         2,
				Name:       pmodel.NewCIStr("t_base_chk_hidden"),
				Table:      pmodel.NewCIStr("t_base"),
				ExprString: "`b` > 0",
				Enforced:   true,
				State:      model.StateDeleteOnly,
			},
		},
	}

	tCommon := &model.TableInfo{
		ID:              602,
		DBID:            600,
		Name:            pmodel.NewCIStr("t_common"),
		Charset:         mysql.DefaultCharset,
		Collate:         mysql.DefaultCollationName,
		State:           model.StatePublic,
		IsCommonHandle: true,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "k", mysql.TypeVarchar),
			mkCol(2, 1, "v", mysql.TypeLong),
		},
		Indices: []*model.IndexInfo{
			{
				ID:      1,
				Name:    pmodel.NewCIStr("PRIMARY"),
				Primary: true,
				Unique:  true,
				State:   model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("k"), Offset: 0, Length: -1}},
			},
		},
		Constraints: []*model.ConstraintInfo{
			{
				ID:         3,
				Name:       pmodel.NewCIStr("t_common_chk_v"),
				Table:      pmodel.NewCIStr("t_common"),
				ExprString: "`v` >= 10",
				Enforced:   true,
				State:      model.StatePublic,
			},
		},
	}

	vDefault := &model.TableInfo{
		ID:      603,
		DBID:    600,
		Name:    pmodel.NewCIStr("v_default"),
		Charset: "",
		Collate: "",
		State:   model.StatePublic,
		View: &model.ViewInfo{
			Algorithm:   pmodel.AlgorithmUndefined,
			Definer:     &auth.UserIdentity{Username: "root", Hostname: "%"},
			Security:    pmodel.SecurityDefiner,
			SelectStmt:  "SELECT `id` FROM `db_sm3`.`t_base`",
			CheckOption: pmodel.CheckOptionCascaded,
			Cols:        []pmodel.CIStr{pmodel.NewCIStr("id")},
		},
		Columns: []*model.ColumnInfo{mkCol(1, 0, "id", mysql.TypeLong)},
	}

	vInvoker := &model.TableInfo{
		ID:      604,
		DBID:    600,
		Name:    pmodel.NewCIStr("v_invoker"),
		Charset: "latin1",
		Collate: "latin1_bin",
		State:   model.StatePublic,
		View: &model.ViewInfo{
			Algorithm:   pmodel.AlgorithmMerge,
			Definer:     nil,
			Security:    pmodel.SecurityInvoker,
			SelectStmt:  "SELECT `a` FROM `db_sm3`.`t_base`",
			CheckOption: pmodel.CheckOptionLocal,
			Cols:        []pmodel.CIStr{pmodel.NewCIStr("a")},
		},
		Columns: []*model.ColumnInfo{mkCol(1, 0, "a", mysql.TypeLong)},
	}

	sOne := &model.TableInfo{
		ID:      605,
		DBID:    600,
		Name:    pmodel.NewCIStr("seq_one"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
		Sequence: &model.SequenceInfo{
			Start:      1,
			Cache:      true,
			Cycle:      false,
			MinValue:   1,
			MaxValue:   9223372036854775806,
			Increment:  1,
			CacheValue: 1000,
			Comment:    "first seq",
		},
	}

	sCycle := &model.TableInfo{
		ID:      606,
		DBID:    600,
		Name:    pmodel.NewCIStr("seq_cycle"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
		Sequence: &model.SequenceInfo{
			Start:      10,
			Cache:      false,
			Cycle:      true,
			MinValue:   -100,
			MaxValue:   100,
			Increment:  -5,
			CacheValue: 0,
			Comment:    "",
		},
	}

	db := &model.DBInfo{
		ID:      600,
		Name:    pmodel.NewCIStr("db_sm3"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
	}
	db.Deprecated.Tables = []*model.TableInfo{tBase, tCommon, vDefault, vInvoker, sOne, sCycle}

	policies := []*model.PolicyInfo{
		{
			ID:    701,
			Name:  pmodel.NewCIStr("p_default_followers"),
			State: model.StatePublic,
			PlacementSettings: &model.PlacementSettings{
				PrimaryRegion:       "us-east-1",
				Regions:             "us-east-1,us-west-2",
				Constraints:         "[+region=us-east-1]",
				LeaderConstraints:   "[+zone=z1]",
				FollowerConstraints: "[+zone=z2]",
				LearnerConstraints:  "[+zone=z3]",
				Schedule:            "EVEN",
				Followers:           0,
				Learners:            1,
			},
		},
		{
			ID:    702,
			Name:  pmodel.NewCIStr("p_explicit"),
			State: model.StatePublic,
			PlacementSettings: &model.PlacementSettings{
				PrimaryRegion: "eu-central-1",
				Followers:     4,
				Learners:      2,
			},
		},
	}

	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), false)
	if err := b.InitWithDBInfos([]*model.DBInfo{db}, policies, nil, 1); err != nil {
		panic(fmt.Sprintf("sm3BuildFixtureIS InitWithDBInfos: %v", err))
	}
	return b.Build(math.MaxUint64)
}

func infoschemaMetaGenerate(g *vec.Gen, _ *rand.Rand) {
	for _, c := range []sm3QueryCase{
		// VIEWS
		{SQL: "SELECT * FROM information_schema.views WHERE table_schema = 'db_sm3' ORDER BY table_name"},
		{SQL: "SELECT table_name, check_option, security_type, definer, character_set_client, collation_connection FROM information_schema.views WHERE table_schema = 'db_sm3' AND table_name LIKE 'v_def%' ORDER BY table_name"},
		{SQL: "SELECT * FROM information_schema.views WHERE table_schema = 'db_sm3' AND table_schema = 'other'"},
		{SQL: "SELECT table_name FROM information_schema.views WHERE table_schema = 'db_sm3' ORDER BY table_name", PrivMode: "insert_t_base"},
		{SQL: "SELECT table_name FROM information_schema.views WHERE table_schema = 'db_sm3' ORDER BY table_name", PrivMode: "select_v_default"},
		// SEQUENCES
		{SQL: "SELECT * FROM information_schema.sequences WHERE sequence_schema = 'db_sm3' ORDER BY sequence_name"},
		{SQL: "SELECT sequence_name, cache, cache_value, cycle, increment, min_value, max_value, start, comment FROM information_schema.sequences WHERE sequence_schema = 'db_sm3' AND sequence_name LIKE 'seq_c%' ORDER BY sequence_name"},
		{SQL: "SELECT sequence_name FROM information_schema.sequences WHERE sequence_schema = 'db_sm3' ORDER BY sequence_name", PrivMode: "select_seq_one"},
		// TABLE_CONSTRAINTS
		{SQL: "SELECT * FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' ORDER BY table_name, constraint_name"},
		{SQL: "SELECT constraint_name, table_name, constraint_type FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' AND constraint_name = 'PRIMARY' ORDER BY table_name, constraint_name"},
		{SQL: "SELECT constraint_name, table_name, constraint_type FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' AND constraint_name = 'fk_b' ORDER BY table_name, constraint_name"},
		{SQL: "SELECT constraint_name, table_name, constraint_type FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' AND constraint_schema = 'other'"},
		{SQL: "SELECT constraint_name, table_name, constraint_type FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' AND constraint_name LIKE 'u_%' ORDER BY table_name, constraint_name"},
		{SQL: "SELECT constraint_name, table_name FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' ORDER BY table_name, constraint_name", PrivMode: "insert_t_base"},
		// CHECK_CONSTRAINTS
		{SQL: "SELECT * FROM information_schema.check_constraints WHERE constraint_schema = 'db_sm3' ORDER BY constraint_name"},
		{SQL: "SELECT constraint_name, check_clause FROM information_schema.check_constraints WHERE constraint_schema = 'db_sm3' AND constraint_name = 't_base_chk_1'"},
		{SQL: "SELECT constraint_name, check_clause FROM information_schema.check_constraints WHERE constraint_schema = 'db_sm3' AND constraint_name LIKE '%chk%' ORDER BY constraint_name"},
		{SQL: "SELECT constraint_name FROM information_schema.check_constraints WHERE constraint_schema = 'db_sm3' ORDER BY constraint_name", PrivMode: "insert_t_base"},
		{SQL: "SELECT constraint_name FROM information_schema.check_constraints WHERE constraint_schema = 'db_sm3' ORDER BY constraint_name", PrivMode: "select_t_base"},
		// TIDB_CHECK_CONSTRAINTS
		{SQL: "SELECT * FROM information_schema.tidb_check_constraints WHERE constraint_schema = 'db_sm3' ORDER BY table_id, constraint_name"},
		{SQL: "SELECT constraint_name, check_clause, table_name, table_id FROM information_schema.tidb_check_constraints WHERE constraint_schema = 'db_sm3' AND table_id = 602"},
		{SQL: "SELECT constraint_name, table_name FROM information_schema.tidb_check_constraints WHERE constraint_schema = 'db_sm3' AND table_name = 't_base' AND constraint_name = 't_base_chk_1'"},
		{SQL: "SELECT constraint_name FROM information_schema.tidb_check_constraints WHERE constraint_schema = 'db_sm3' ORDER BY table_id, constraint_name", PrivMode: "insert_t_base"},
		{SQL: "SELECT constraint_name FROM information_schema.tidb_check_constraints WHERE constraint_schema = 'db_sm3' ORDER BY table_id, constraint_name", PrivMode: "select_t_base"},
		// PLACEMENT_POLICIES
		{SQL: "SELECT * FROM information_schema.placement_policies ORDER BY policy_id"},
		{SQL: "SELECT policy_id, policy_name, primary_region, followers, learners FROM information_schema.placement_policies WHERE followers = 2 ORDER BY policy_id"},
	} {
		g.Add("sm3/query", "query", c)
	}
}

func infoschemaMetaExec(op string, args []json.RawMessage) (any, error) {
	infoschemaMetaMu.Lock()
	defer infoschemaMetaMu.Unlock()

	if op != "query" {
		return nil, fmt.Errorf("unknown infoschema_meta op: %s", op)
	}
	var c sm3QueryCase
	mustUnmarshal(args[0], &c)

	sctx := showNewCtx("", 0, math.MaxUint64)
	sctx.GetSessionVars().TimeZone = time.UTC
	sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)

	is := sm3BuildFixtureIS()
	sctx.SetInfoSchema(is)
	sctx.GetSessionVars().SnapshotInfoschema = is

	switch c.PrivMode {
	case "", "none":
	case "insert_t_base":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{"db_sm3.t_base": mysql.InsertPriv},
		})
	case "select_t_base":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{"db_sm3.t_base": mysql.SelectPriv},
		})
	case "select_v_default":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{"db_sm3.v_default": mysql.SelectPriv},
		})
	case "select_seq_one":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{"db_sm3.seq_one": mysql.SelectPriv},
		})
	default:
		return nil, fmt.Errorf("unknown priv_mode %q", c.PrivMode)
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
		return nil, fmt.Errorf("infoschema_meta: nil executor without error for %s", c.SQL)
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

package domains

// Domain "show": SHOW statement planning, predicate extraction, schema construction,
// dynamic VARCHAR column widening, and SHOW CREATE {VIEW, SEQUENCE, DATABASE} execution
// (tidb-rs SHOW1A, specs/D12.12-show/spec.md):
//   - Files covered 100% (zero exemptions):
//     * pkg/planner/core/show_predicate_extractor.go
//     * pkg/planner/core/operator/logicalop/logical_show.go
//   - Also pins D02.1 ShowStmt.NeedLimitRSRow, D09.0 preprocessor.resolveShowStmt /
//     PhysicalShow.Init, D09.16 PlanBuilder.buildShow / buildShowSchema / buildColumnWithName /
//     newColumnsWithNames / columnsWithNames.{Append,col2Schema} / buildShow*Schema /
//     convert2OutputSchemasAndNames / extractPatternLikeOrIlikeName, D10.1 PhysicalShow.MemoryUsage,
//     D10.2 findBestTask4LogicalShow / LogicalShow.FindBestTask, D10.6 LogicalShow.DeriveStats,
//     and D12.12 executorBuilder.buildShow / ShowExec.{Next,fetchAll,fetchShowCreateView,
//     fetchShowCreateSequence,fetchShowCreateDatabase,getTable,appendRow} /
//     ConstructResultOfShowCreate{Database,Sequence} / fetchShowCreateTable4View.
//
// Ops:
//   - "plan_schema": args [sql, currentDB, selectLimit] -> parses `sql`, checks NeedLimitRSRow,
//     applies TryAddExtraLimit when selectLimit > 0, runs Preprocess + PlanBuilder.Build +
//     DoOptimize on a mock InfoSchema containing base table `tbl_base`, view `v_alg`, and
//     sequence `seq_1` in `test` (plus `other_db`), and returns:
//       {"needLimit", "hasLimit", "resolvedDB", "resolvedSchema", "cols": [...],
//        "topTp", "extractor", "patternMatches", "memPhys"}
//     or {"code", "err"}.
//   - "create_db": args [sqlMode, dbName, charset, collate, policyName, ifNotExists] ->
//     ConstructResultOfShowCreateDatabase result {"ddl"} or {"err"}.
//   - "exec_create": args [sql, currentDB, sqlMode] -> plans and runs ShowExec.Open / Next /
//     Close against the mock InfoSchema, returning {"cols": [[name, tp, flen]], "rows": [[...]]}
//     (including post-Next widened VARCHAR Flen!) or {"code", "err"}.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/auth"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/parser/terror"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/disk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/memory"
	"github.com/pingcap/tidb/pkg/util/mock"
)

const showSeed = 20261208

var showMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "show",
		Seed:     showSeed,
		Coverage: showCoverage,
		Files: []string{
			"pkg/planner/core/show_predicate_extractor.go",
			"pkg/planner/core/operator/logicalop/logical_show.go",
		},
		Gzip:     true,
		Generate: showGenerate,
		Exec:     showExec,
	})
}

var showCoverage = map[string]vec.Coverage{
	"plan_schema": {Min: 40, GoFuncs: []string{
		"pkg/planner/core/show_predicate_extractor.go:newShowBaseExtractor",
		"pkg/planner/core/show_predicate_extractor.go:ShowBaseExtractor.Extract",
		"pkg/planner/core/show_predicate_extractor.go:ShowBaseExtractor.ExplainInfo",
		"pkg/planner/core/show_predicate_extractor.go:ShowBaseExtractor.Field",
		"pkg/planner/core/show_predicate_extractor.go:ShowBaseExtractor.FieldPatternLike",
		"pkg/planner/core/operator/logicalop/logical_show.go:ShowContents.MemoryUsage",
		"pkg/planner/core/operator/logicalop/logical_show.go:LogicalShow.Init",
		"pkg/planner/core/operator/logicalop/logical_show.go:LogicalShow.FindBestTask",
		"pkg/planner/core/operator/logicalop/logical_show.go:LogicalShow.DeriveStats",
		"pkg/planner/core/operator/logicalop/logical_show.go:getFakeStats",
	}},
	"create_db":   {Min: 15},
	"exec_create": {Min: 20},
}

func showErrOut(err error) map[string]any {
	var code uint16
	if te, ok := errors.Cause(err).(*terror.Error); ok {
		code = uint16(terror.ToSQLError(te).Code)
	}
	return map[string]any{"code": code, "err": vec.GoString(err.Error())}
}

func showMockIS() infoschema.InfoSchema {
	colID := &model.ColumnInfo{
		ID:        1,
		Name:      pmodel.NewCIStr("id"),
		Offset:    0,
		State:     model.StatePublic,
		FieldType: *types.NewFieldType(mysql.TypeLong),
	}
	colName := &model.ColumnInfo{
		ID:        2,
		Name:      pmodel.NewCIStr("val`col"),
		Offset:    1,
		State:     model.StatePublic,
		FieldType: *types.NewFieldType(mysql.TypeVarchar),
	}
	baseTbl := &model.TableInfo{
		ID:      101,
		Name:    pmodel.NewCIStr("tbl_base"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_bin",
		State:   model.StatePublic,
		Columns: []*model.ColumnInfo{colID, colName},
	}
	view1 := &model.TableInfo{
		ID:      102,
		Name:    pmodel.NewCIStr("v_alg"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_general_ci",
		State:   model.StatePublic,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("c1"), Offset: 0, State: model.StatePublic, FieldType: *types.NewFieldType(mysql.TypeLong)},
			{ID: 2, Name: pmodel.NewCIStr("c`2"), Offset: 1, State: model.StatePublic, FieldType: *types.NewFieldType(mysql.TypeVarchar)},
		},
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmMerge,
			Definer:    &auth.UserIdentity{Username: "alice", Hostname: "127.0.0.1", AuthUsername: "alice_auth", AuthHostname: "%"},
			Security:   pmodel.SecurityInvoker,
			SelectStmt: "SELECT `id` AS `c1`, `val``col` AS `c``2` FROM `test`.`tbl_base` WHERE `id` > 0",
		},
	}
	view2 := &model.TableInfo{
		ID:      103,
		Name:    pmodel.NewCIStr("v_noauth"),
		Charset: "latin1",
		Collate: "latin1_bin",
		State:   model.StatePublic,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("x"), Offset: 0, State: model.StatePublic, FieldType: *types.NewFieldType(mysql.TypeLong)},
		},
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			Definer:    &auth.UserIdentity{Username: "root", Hostname: "localhost"},
			Security:   pmodel.SecurityDefiner,
			SelectStmt: "SELECT 1 AS `x`",
		},
	}
	seq1 := &model.TableInfo{
		ID:      104,
		Name:    pmodel.NewCIStr("seq_1"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_bin",
		State:   model.StatePublic,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("next_not_cached_value"), Offset: 0, State: model.StatePublic, FieldType: *types.NewFieldType(mysql.TypeLonglong)},
		},
		Sequence: &model.SequenceInfo{
			Start:      10,
			Increment:  5,
			MinValue:   1,
			MaxValue:   999999,
			Cache:      true,
			CacheValue: 100,
			Cycle:      true,
			Comment:    "it's a\nseq\rwith\x00escapes",
		},
	}
	seqNoCache := &model.TableInfo{
		ID:      105,
		Name:    pmodel.NewCIStr("seq`nocache"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_bin",
		State:   model.StatePublic,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("next_not_cached_value"), Offset: 0, State: model.StatePublic, FieldType: *types.NewFieldType(mysql.TypeLonglong)},
		},
		Sequence: &model.SequenceInfo{
			Start:      -100,
			Increment:  -2,
			MinValue:   -10000,
			MaxValue:   -1,
			Cache:      false,
			CacheValue: 1000,
			Cycle:      false,
			Comment:    "",
		},
	}
	is := infoschema.MockInfoSchemaWithSchemaVer([]*model.TableInfo{baseTbl, view1, view2, seq1, seqNoCache}, 1)
	if db, ok := is.SchemaByName(pmodel.NewCIStr("test")); ok {
		db.Charset = "utf8mb4"
		db.Collate = "utf8mb4_bin"
	}
	return is
}

func showNewCtx(currentDB string, sqlMode mysql.SQLMode, selectLimit uint64) *mock.Context {
	collate.SetNewCollationEnabledForTest(true)
	sctx := mock.NewContext()
	vars := sctx.GetSessionVars()
	vars.CurrentDB = currentDB
	vars.SQLMode = sqlMode
	vars.SelectLimit = selectLimit
	vars.InitChunkSize = variable.DefInitChunkSize
	vars.MaxChunkSize = variable.DefMaxChunkSize
	vars.StmtCtx.MemTracker = memory.NewTracker(-1, vars.MemQuotaQuery)
	vars.StmtCtx.DiskTracker = disk.NewTracker(-1, -1)
	sctx.BindDomain(domain.NewMockDomain())
	return sctx
}

func findPhysicalShow(p base.PhysicalPlan) *core.PhysicalShow {
	if ps, ok := p.(*core.PhysicalShow); ok {
		return ps
	}
	for _, c := range p.Children() {
		if ps := findPhysicalShow(c); ps != nil {
			return ps
		}
	}
	return nil
}

func showExec(op string, args []json.RawMessage) (any, error) {
	showMu.Lock()
	defer showMu.Unlock()
	switch op {
	case "plan_schema":
		var sql, currentDB string
		var selectLimit uint64
		mustUnmarshal(args[0], &sql)
		mustUnmarshal(args[1], &currentDB)
		mustUnmarshal(args[2], &selectLimit)
		limitVal := uint64(math.MaxUint64)
		if selectLimit > 0 {
			limitVal = selectLimit
		}
		sctx := showNewCtx(currentDB, 0, limitVal)
		stmt, err := parser.New().ParseOneStmt(sql, "", "")
		if err != nil {
			return showErrOut(err), nil
		}
		needLimit := false
		if sh, ok := stmt.(*ast.ShowStmt); ok {
			needLimit = sh.NeedLimitRSRow()
		}
		stmt = core.TryAddExtraLimit(sctx, stmt)
		hasLimit := false
		if sh, ok := stmt.(*ast.ShowStmt); ok {
			hasLimit = sh.Limit != nil
		}
		is := showMockIS()
		nodeW := resolve.NewNodeW(stmt)
		if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: is})); err != nil {
			return showErrOut(err), nil
		}
		resolvedDB, resolvedSchema := "", ""
		if sh, ok := stmt.(*ast.ShowStmt); ok {
			resolvedDB = sh.DBName
			if sh.Table != nil {
				resolvedSchema = sh.Table.Schema.O
			}
		}
		hp := utilhint.NewQBHintHandler(sctx.GetSessionVars().StmtCtx)
		nodeW.Node.Accept(hp)
		builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, hp)
		plan, err := builder.Build(context.Background(), nodeW)
		if err != nil {
			return showErrOut(err), nil
		}
		lp, ok := plan.(base.LogicalPlan)
		if !ok {
			return map[string]any{"nonLogical": fmt.Sprintf("%T", plan)}, nil
		}
		flag := builder.GetOptFlag() & ^(rule.FlagCollectPredicateColumnsPoint | rule.FlagSyncWaitStatsLoadPoint)
		phys, _, err := core.DoOptimize(context.Background(), sctx.GetPlanCtx(), flag, lp)
		if err != nil {
			return showErrOut(err), nil
		}
		names := lp.OutputNames()
		cols := make([]any, 0, phys.Schema().Len())
		for i, col := range phys.Schema().Columns {
			ft := col.RetType
			fn := names[i]
			cols = append(cols, map[string]any{
				"col":     fn.ColName.O,
				"tbl":     fn.TblName.O,
				"db":      fn.DBName.O,
				"tp":      int(ft.GetType()),
				"flag":    uint32(ft.GetFlag()),
				"flen":    ft.GetFlen(),
				"decimal": ft.GetDecimal(),
				"charset": ft.GetCharset(),
				"collate": ft.GetCollate(),
			})
		}
		ps := findPhysicalShow(phys)
		var extOut any
		var patMatches []bool
		var memPhys int64
		if ps != nil {
			memPhys = ps.MemoryUsage()
			if ps.Extractor != nil {
				extOut = map[string]any{
					"explain": ps.Extractor.ExplainInfo(),
					"field":   ps.Extractor.Field(),
				}
				if wp := ps.Extractor.FieldPatternLike(); wp != nil {
					for _, probe := range []string{"tbl_base", "v_alg", "seq_1", "tidb_mem_quota_query", "utf8mb4_bin", "test"} {
						patMatches = append(patMatches, wp.DoMatch(probe))
					}
				}
			}
		}
		return map[string]any{
			"needLimit":      needLimit,
			"hasLimit":       hasLimit,
			"resolvedDB":     resolvedDB,
			"resolvedSchema": resolvedSchema,
			"cols":           cols,
			"topTp":          phys.TP(),
			"extractor":      extOut,
			"patternMatches": patMatches,
			"memPhys":        memPhys,
		}, nil

	case "create_db":
		var mode uint64
		var dbName, chs, coll, policy string
		var ifNotExists bool
		mustUnmarshal(args[0], &mode)
		mustUnmarshal(args[1], &dbName)
		mustUnmarshal(args[2], &chs)
		mustUnmarshal(args[3], &coll)
		mustUnmarshal(args[4], &policy)
		mustUnmarshal(args[5], &ifNotExists)
		sctx := showNewCtx("test", mysql.SQLMode(mode), math.MaxUint64)
		dbInfo := &model.DBInfo{
			ID:      10,
			Name:    pmodel.NewCIStr(dbName),
			Charset: chs,
			Collate: coll,
			State:   model.StatePublic,
		}
		if policy != "" {
			dbInfo.PlacementPolicyRef = &model.PolicyRefInfo{ID: 7, Name: pmodel.NewCIStr(policy)}
		}
		var buf bytes.Buffer
		if err := executor.ConstructResultOfShowCreateDatabase(sctx, dbInfo, ifNotExists, &buf); err != nil {
			return showErrOut(err), nil
		}
		return map[string]any{"ddl": vec.GoString(buf.String())}, nil

	case "exec_create":
		var sql, currentDB string
		var mode uint64
		mustUnmarshal(args[0], &sql)
		mustUnmarshal(args[1], &currentDB)
		mustUnmarshal(args[2], &mode)
		sctx := showNewCtx(currentDB, mysql.SQLMode(mode), math.MaxUint64)
		stmt, err := parser.New().ParseOneStmt(sql, "", "")
		if err != nil {
			return showErrOut(err), nil
		}
		is := showMockIS()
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
		flag := builder.GetOptFlag() & ^(rule.FlagCollectPredicateColumnsPoint | rule.FlagSyncWaitStatsLoadPoint)
		phys, _, err := core.DoOptimize(context.Background(), sctx.GetPlanCtx(), flag, lp)
		if err != nil {
			return showErrOut(err), nil
		}
		eb := executor.NewMockExecutorBuilderForTest(sctx, is, nil)
		e := eb.Build(phys)
		if e == nil {
			return nil, beBuilderErr(eb)
		}
		ctx := context.Background()
		if err := e.Open(ctx); err != nil {
			return showErrOut(err), nil
		}
		chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 32)
		rows := []any{}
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
				for c := 0; c < e.Schema().Len(); c++ {
					if r.IsNull(c) {
						vals = append(vals, nil)
					} else {
						vals = append(vals, vec.GoString(r.GetString(c)))
					}
				}
				rows = append(rows, vals)
			}
		}
		if err := e.Close(); err != nil {
			return showErrOut(err), nil
		}
		names := lp.OutputNames()
		cols := make([]any, 0, e.Schema().Len())
		for i, col := range e.Schema().Columns {
			cols = append(cols, []any{names[i].ColName.O, int(col.RetType.GetType()), col.RetType.GetFlen()})
		}
		return map[string]any{"cols": cols, "rows": rows}, nil
	}
	return nil, fmt.Errorf("show: unknown op %s", op)
}

func showGenerate(g *vec.Gen, _ *rand.Rand) {
	// 1. All SHOW schema shapes, ShowBaseExtractor patterns, NeedLimitRSRow + TryAddExtraLimit, and errors.
	for _, c := range []struct {
		sql   string
		db    string
		limit uint64
	}{
		{"SHOW ENGINES", "test", 0},
		{"SHOW ENGINES", "test", 5},
		{"SHOW DATABASES", "test", 0},
		{"SHOW DATABASES LIKE 'test'", "test", 0},
		{"SHOW DATABASES LIKE 'te%'", "test", 10},
		{"SHOW DATABASES LIKE col_err", "test", 0},
		{"SHOW TABLES", "", 0},
		{"SHOW TABLES", "test", 0},
		{"SHOW FULL TABLES", "test", 3},
		{"SHOW TABLES FROM test LIKE 'tbl\\_base'", "", 0},
		{"SHOW FULL TABLES LIKE 'v%'", "test", 0},
		{"SHOW TABLE STATUS", "test", 0},
		{"SHOW TABLE STATUS LIKE 'tbl%'", "test", 0},
		{"SHOW OPEN TABLES", "test", 0},
		{"SHOW COLUMNS FROM tbl_base", "test", 0},
		{"SHOW FULL COLUMNS FROM tbl_base LIKE 'id'", "test", 0},
		{"SHOW EXTENDED FULL COLUMNS FROM tbl_base LIKE 'val%'", "test", 2},
		{"SHOW INDEX FROM tbl_base", "test", 4},
		{"SHOW INDEX FROM tbl_base LIKE 'idx%'", "test", 0},
		{"SHOW CHARACTER SET", "test", 0},
		{"SHOW COLLATION", "test", 0},
		{"SHOW COLLATION LIKE 'utf8mb4_bin'", "test", 0},
		{"SHOW COLLATION LIKE 'utf8mb4%'", "test", 5},
		{"SHOW VARIABLES LIKE 'tidb_mem%'", "test", 0},
		{"SHOW GLOBAL STATUS", "test", 0},
		{"SHOW WARNINGS", "test", 5},
		{"SHOW COUNT(*) WARNINGS", "test", 5},
		{"SHOW ERRORS", "test", 0},
		{"SHOW COUNT(*) ERRORS", "test", 0},
		{"SHOW CREATE TABLE tbl_base", "test", 5},
		{"SHOW CREATE TABLE v_alg", "test", 0},
		{"SHOW CREATE TABLE seq_1", "test", 0},
		{"SHOW CREATE VIEW v_alg", "test", 5},
		{"SHOW CREATE SEQUENCE seq_1", "test", 0},
		{"SHOW CREATE DATABASE test", "", 0},
		{"SHOW CREATE DATABASE IF NOT EXISTS test", "test", 0},
		{"SHOW CREATE PLACEMENT POLICY p1", "test", 0},
		{"SHOW CREATE RESOURCE GROUP rg1", "test", 0},
		{"SHOW GRANTS", "test", 0},
		{"SHOW TRIGGERS", "test", 0},
		{"SHOW PROCEDURE STATUS", "test", 0},
		{"SHOW FUNCTION STATUS", "test", 0},
		{"SHOW EVENTS", "test", 0},
		{"SHOW PLUGINS", "test", 0},
		{"SHOW PROCESSLIST", "test", 0},
		{"SHOW FULL PROCESSLIST", "test", 0},
		{"SHOW PROFILES", "test", 0},
		{"SHOW MASTER STATUS", "test", 0},
		{"SHOW BINARY LOG STATUS", "test", 0},
		{"SHOW REPLICA STATUS", "test", 0},
		{"SHOW PRIVILEGES", "test", 0},
		{"SHOW BUILTINS", "test", 0},
		{"SHOW BINDINGS", "test", 0},
		{"SHOW GLOBAL BINDINGS", "test", 0},
		{"SHOW BINDING_CACHE STATUS", "test", 0},
		{"SHOW ANALYZE STATUS", "test", 0},
		{"SHOW STATS_EXTENDED", "test", 0},
		{"SHOW STATS_META", "test", 0},
		{"SHOW STATS_META LIKE 'tbl%'", "test", 0},
		{"SHOW STATS_HISTOGRAMS", "test", 0},
		{"SHOW STATS_TOPN", "test", 0},
		{"SHOW STATS_BUCKETS", "test", 0},
		{"SHOW STATS_LOCKED", "test", 0},
		{"SHOW STATS_HEALTHY", "test", 0},
		{"SHOW STATS_HEALTHY LIKE 'test'", "test", 0},
		{"SHOW STATS_HEALTHY LIKE 'te%'", "test", 0},
		{"SHOW HISTOGRAMS_IN_FLIGHT", "test", 0},
		{"SHOW COLUMN_STATS_USAGE", "test", 0},
		{"SHOW CONFIG", "test", 0},
		{"SHOW BACKUPS", "test", 0},
		{"SHOW RESTORES", "test", 0},
		{"SHOW PLACEMENT", "test", 0},
		{"SHOW PLACEMENT LABELS", "test", 0},
		{"SHOW SESSION_STATES", "test", 0},
		{"SHOW IMPORT JOBS", "test", 0},
		{"SHOW DISTRIBUTION JOBS", "test", 0},
		{"SHOW AFFINITY", "test", 0},
		{"SHOW AFFINITY LIKE 'tb%'", "test", 0},
	} {
		g.Add("sys/schema", "plan_schema", c.sql, c.db, c.limit)
	}

	// 2. ConstructResultOfShowCreateDatabase across sql_modes, charsets, collations, policies, IF NOT EXISTS.
	for _, mode := range []mysql.SQLMode{0, mysql.ModeANSIQuotes} {
		for _, c := range []struct {
			db, chs, coll, policy string
			ine                   bool
		}{
			{"test", "utf8mb4", "utf8mb4_bin", "", false},
			{"test", "utf8mb4", "utf8mb4_bin", "", true},
			{"db`quote\"x", "utf8mb4", "utf8mb4_general_ci", "", false},
			{"db_uni", "utf8mb4", "utf8mb4_0900_ai_ci", "pol`1", true},
			{"db_latin1", "latin1", "latin1_bin", "", false},
			{"db_ascii", "ascii", "ascii_bin", "p_default", false},
			{"db_gbk", "gbk", "gbk_chinese_ci", "", false},
			{"db_gbk_bin", "gbk", "gbk_bin", "", false},
			{"db_coll_only_def", "", "utf8mb4_bin", "", false},
			{"db_coll_only_nondef", "", "utf8mb4_unicode_ci", "pol2", true},
			{"db_empty_chs", "", "", "", false},
			{"db_bad_chs", "nosuchcharset", "", "", false},
			{"db_bad_coll", "", "nosuchcollation", "", false},
		} {
			g.Add("sys/create_db", "create_db", uint64(mode), c.db, c.chs, c.coll, c.policy, c.ine)
		}
	}

	// 3. End-to-end ShowExec execution (SHOW CREATE {VIEW, SEQUENCE, DATABASE}, dynamic Flen widening, 1049/1146/1347 errors).
	for _, mode := range []mysql.SQLMode{0, mysql.ModeANSIQuotes} {
		for _, c := range []struct {
			sql string
			db  string
		}{
			{"SHOW CREATE VIEW v_alg", "test"},
			{"SHOW CREATE VIEW test.v_noauth", ""},
			{"SHOW CREATE VIEW tbl_base", "test"},
			{"SHOW CREATE VIEW nosuchdb.v_alg", "test"},
			{"SHOW CREATE VIEW nosuchview", "test"},
			{"SHOW CREATE SEQUENCE seq_1", "test"},
			{"SHOW CREATE SEQUENCE test.`seq``nocache`", ""},
			{"SHOW CREATE SEQUENCE tbl_base", "test"},
			{"SHOW CREATE SEQUENCE v_alg", "test"},
			{"SHOW CREATE SEQUENCE nosuchseq", "test"},
			{"SHOW CREATE DATABASE test", ""},
			{"SHOW CREATE DATABASE IF NOT EXISTS test", "test"},
			{"SHOW CREATE DATABASE nosuchdb", "test"},
		} {
			g.Add("sys/exec", "exec_create", c.sql, c.db, uint64(mode))
		}
	}
}

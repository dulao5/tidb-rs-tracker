package domains

// Domain "show": SHOW statement planning, predicate extraction, schema construction,
// dynamic VARCHAR column widening, SHOW CREATE {TABLE, VIEW, SEQUENCE, DATABASE}, and
// SHOW TABLE ... NEXT_ROW_ID execution (tidb-rs SHOW1A + SHOW1B, specs/D12.12-show/spec.md):
//   - Files covered 100% (zero exemptions):
//     * pkg/planner/core/show_predicate_extractor.go
//     * pkg/planner/core/operator/logicalop/logical_show.go
//     * pkg/executor/show_next_row_id.go
//   - Also pins D02.1 ShowStmt.NeedLimitRSRow, D09.0 preprocessor.resolveShowStmt /
//     PhysicalShow.Init, D09.16 PlanBuilder.buildShow / buildShowSchema / buildShowNextRowID /
//     buildColumnWithName / newColumnsWithNames / columnsWithNames.{Append,col2Schema} /
//     buildShow*Schema / convert2OutputSchemasAndNames / extractPatternLikeOrIlikeName,
//     D10.1 PhysicalShow.MemoryUsage, D10.2 findBestTask4LogicalShow / LogicalShow.FindBestTask,
//     D10.6 LogicalShow.DeriveStats, D06.2 Allocators / inMemoryAllocator, and D12.12
//     executorBuilder.{buildShow,buildShowNextRowID} / ShowExec.{Next,fetchAll,
//     fetchShowCreateTable,fetchShowCreateView,fetchShowCreateSequence,fetchShowCreateDatabase,
//     getTable,appendRow} / ConstructResultOfShowCreate{Table,Database,Sequence} /
//     fetchShowCreateTable4View / getDefaultCollate / IsAutoRandomColumnID /
//     AppendPartitionInfo / AppendPartitionDefs / writeColumnListToBuffer / hexIfNonPrint /
//     ShowNextRowIDExec.Next.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/bindinfo"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/infoschema/perfschema"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/meta/autoid"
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
	"github.com/pingcap/tidb/pkg/privilege"
	"github.com/pingcap/tidb/pkg/privilege/privileges"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/statistics"
	statshandle "github.com/pingcap/tidb/pkg/statistics/handle"
	statscache "github.com/pingcap/tidb/pkg/statistics/handle/cache"
	statstypes "github.com/pingcap/tidb/pkg/statistics/handle/types"
	"github.com/pingcap/tidb/pkg/table"
	"github.com/pingcap/tidb/pkg/table/tables"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/codec"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/disk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/memory"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/pingcap/tidb/pkg/util/set"
	"github.com/pingcap/tidb/pkg/util/sqlexec"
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
			"pkg/executor/show_next_row_id.go",
			"pkg/infoschema/metrics_schema.go",
			"pkg/infoschema/perfschema/init.go",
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
	"create_db":    {Min: 15},
	"create_table": {Min: 20},
	"exec_create":  {Min: 24},
	"exec_catalog": {Min: 24, GoFuncs: []string{
		"pkg/infoschema/metrics_schema.go:init",
		"pkg/infoschema/metrics_schema.go:MetricTableDef.genColumnInfos",
		"pkg/infoschema/metrics_schema.go:tableFromMetaForMetricsTable",
		"pkg/infoschema/perfschema/init.go:Init",
	}},
	"metrics_def": {Min: 20, GoFuncs: []string{
		"pkg/infoschema/metrics_schema.go:IsMetricTable",
		"pkg/infoschema/metrics_schema.go:GetMetricTableDef",
		"pkg/infoschema/metrics_schema.go:MetricTableDef.GenPromQL",
		"pkg/infoschema/metrics_schema.go:MetricTableDef.genLabelCondition",
		"pkg/infoschema/metrics_schema.go:GenLabelConditionValues",
	}},
	"next_row_id": {Min: 8, GoFuncs: []string{
		"pkg/executor/show_next_row_id.go:ShowNextRowIDExec.Next",
	}},
	"exec_bindings": {Min: 20},
	"exec_stats":    {Min: 20},
	"exec_grants":   {Min: 24},
}

// fixedNextAlloc is a deterministic autoid.Allocator for ConstructResultOfShowCreateTable /
// ShowNextRowIDExec tests without spinning up a mockstore.
type fixedNextAlloc struct {
	tp   autoid.AllocatorType
	next int64
}

func (a *fixedNextAlloc) Alloc(_ context.Context, _ uint64, _, _ int64) (int64, int64, error) {
	return 0, 0, nil
}
func (a *fixedNextAlloc) AllocSeqCache() (int64, int64, int64, error) { return 0, 0, 0, nil }
func (a *fixedNextAlloc) Rebase(_ context.Context, _ int64, _ bool) error {
	return nil
}
func (a *fixedNextAlloc) ForceRebase(_ int64) error              { return nil }
func (a *fixedNextAlloc) Base() int64                            { return a.next - 1 }
func (a *fixedNextAlloc) End() int64                             { return a.next - 1 }
func (a *fixedNextAlloc) NextGlobalAutoID() (int64, error)       { return a.next, nil }
func (a *fixedNextAlloc) RebaseSeq(_ int64) (int64, bool, error) { return 0, false, nil }
func (a *fixedNextAlloc) GetType() autoid.AllocatorType          { return a.tp }
func (a *fixedNextAlloc) Transfer(_, _ int64) error              { return nil }

var _ autoid.Allocator = (*fixedNextAlloc)(nil)

func showErrOut(err error) map[string]any {
	var code uint16
	if te, ok := errors.Cause(err).(*terror.Error); ok {
		code = uint16(terror.ToSQLError(te).Code)
	}
	return map[string]any{"code": code, "err": vec.GoString(err.Error())}
}

func showMockIS() infoschema.InfoSchema {
	ftID := *types.NewFieldType(mysql.TypeLong)
	ftID.SetFlen(11)
	ftID.SetFlag(mysql.NotNullFlag | mysql.PriKeyFlag)
	colID := &model.ColumnInfo{
		ID:        1,
		Name:      pmodel.NewCIStr("id"),
		Offset:    0,
		State:     model.StatePublic,
		FieldType: ftID,
	}
	ftName := *types.NewFieldType(mysql.TypeVarchar)
	ftName.SetFlen(64)
	ftName.SetCharset("utf8mb4")
	ftName.SetCollate("utf8mb4_bin")
	colName := &model.ColumnInfo{
		ID:        2,
		Name:      pmodel.NewCIStr("val`col"),
		Offset:    1,
		State:     model.StatePublic,
		FieldType: ftName,
	}
	baseTbl := &model.TableInfo{
		ID:         101,
		Name:       pmodel.NewCIStr("tbl_base"),
		Charset:    "utf8mb4",
		Collate:    "utf8mb4_bin",
		PKIsHandle: true,
		State:      model.StatePublic,
		Version:    model.CurrLatestTableInfoVersion,
		Columns:    []*model.ColumnInfo{colID, colName},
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

func innerShow(stmt ast.StmtNode) *ast.ShowStmt {
	switch s := stmt.(type) {
	case *ast.ShowStmt:
		return s
	case *ast.ExplainStmt:
		sh, _ := s.Stmt.(*ast.ShowStmt)
		return sh
	default:
		return nil
	}
}

type catalogMockIS struct {
	infoschema.InfoSchema
	nonSpecial map[string][]*model.TableInfo
}

func (c *catalogMockIS) SchemaTableInfos(ctx context.Context, schema pmodel.CIStr) ([]*model.TableInfo, error) {
	if !infoschema.IsSpecialDB(schema.L) {
		return c.nonSpecial[schema.L], nil
	}
	return c.InfoSchema.SchemaTableInfos(ctx, schema)
}

func showCatalogMockIS() infoschema.InfoSchema {
	perfschema.Init()
	mkFT := func(tp byte, flen, dec int, flag uint, chs, coll string) types.FieldType {
		ft := *types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetDecimal(dec)
		ft.SetFlag(flag)
		ft.SetCharset(chs)
		ft.SetCollate(coll)
		return ft
	}

	// 1. "A_DB" sorts ASCII-before "INFORMATION_SCHEMA" so moveInfoSchemaToFront must rotate INFORMATION_SCHEMA to index 0.
	tUpper := &model.TableInfo{
		ID: 501, Name: pmodel.NewCIStr("t_upper"), Charset: "utf8mb4", Collate: "utf8mb4_bin",
		PKIsHandle: true, State: model.StatePublic, Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic, FieldType: mkFT(mysql.TypeLong, 11, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "binary", "binary")},
		},
	}
	dbAUpper := &model.DBInfo{
		ID: 10, Name: pmodel.NewCIStr("A_DB"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbAUpper.Deprecated.Tables = []*model.TableInfo{tUpper}

	// 2. "empty_db" empty database.
	dbEmpty := &model.DBInfo{
		ID: 11, Name: pmodel.NewCIStr("empty_db"), Charset: "latin1", Collate: "latin1_bin", State: model.StatePublic,
	}

	// 3. "test" with rich columns/indexes, common-handle clustered PK, non-clustered PK, view, and sequence.
	cBit := &model.ColumnInfo{
		ID: 4, Name: pmodel.NewCIStr("b_raw"), Offset: 3, State: model.StatePublic,
		FieldType: mkFT(mysql.TypeBit, 8, 0, 0, "binary", "binary"),
	}
	_ = cBit.SetDefaultValue("\x81")
	tCols := &model.TableInfo{
		ID: 510, Name: pmodel.NewCIStr("t_cols"), Charset: "utf8mb4", Collate: "utf8mb4_bin",
		PKIsHandle: true, State: model.StatePublic, Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeLonglong, 20, 0, mysql.PriKeyFlag|mysql.AutoIncrementFlag|mysql.NotNullFlag|mysql.UnsignedFlag, "binary", "binary"),
				Comment:   "pk cmt",
			},
			{
				ID: 2, Name: pmodel.NewCIStr("u_code"), Offset: 1, State: model.StatePublic,
				FieldType:    mkFT(mysql.TypeVarchar, 32, 0, mysql.NotNullFlag|mysql.UniqueKeyFlag, "utf8mb4", "utf8mb4_bin"),
				DefaultValue: "abc",
			},
			{
				ID: 3, Name: pmodel.NewCIStr("m_tag"), Offset: 2, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeVarchar, 24, 0, mysql.MultipleKeyFlag, "utf8mb4", "utf8mb4_general_ci"),
			},
			cBit,
			{
				ID: 5, Name: pmodel.NewCIStr("ts_now3"), Offset: 4, State: model.StatePublic,
				FieldType:    mkFT(mysql.TypeTimestamp, 23, 3, mysql.NotNullFlag|mysql.OnUpdateNowFlag, "binary", "binary"),
				DefaultValue: "CURRENT_TIMESTAMP",
			},
			{
				ID: 6, Name: pmodel.NewCIStr("ts_fixed"), Offset: 5, State: model.StatePublic,
				Version:      model.ColumnInfoVersion1,
				FieldType:    mkFT(mysql.TypeTimestamp, 19, 0, 0, "binary", "binary"),
				DefaultValue: "2024-06-01 00:00:00",
			},
			{
				ID: 7, Name: pmodel.NewCIStr("v_expr"), Offset: 6, State: model.StatePublic,
				FieldType:     mkFT(mysql.TypeVarchar, 32, 0, 0, "utf8mb4", "utf8mb4_bin"),
				DefaultValue:  "concat(_utf8mb4'a', _utf8mb4'b')",
				DefaultIsExpr: true,
			},
			{
				ID: 8, Name: pmodel.NewCIStr("g_virt"), Offset: 7, State: model.StatePublic,
				FieldType:           mkFT(mysql.TypeLong, 11, 0, 0, "binary", "binary"),
				GeneratedExprString: "`id` + 1",
				GeneratedStored:     false,
			},
			{
				ID: 9, Name: pmodel.NewCIStr("g_stor"), Offset: 8, State: model.StatePublic,
				FieldType:           mkFT(mysql.TypeLong, 11, 0, mysql.NotNullFlag, "binary", "binary"),
				GeneratedExprString: "`id` * 2",
				GeneratedStored:     true,
			},
			{
				ID: 10, Name: pmodel.NewCIStr("_V$_idx_expr_0"), Offset: 9, State: model.StatePublic,
				Hidden:              true,
				FieldType:           mkFT(mysql.TypeLonglong, 20, 0, 0, "binary", "binary"),
				GeneratedExprString: "`id` + 10",
			},
		},
		Indices: []*model.IndexInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("uk_code"), Table: pmodel.NewCIStr("t_cols"),
				Unique: true, Tp: pmodel.IndexTypeBtree, Comment: "uk cmt", State: model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("u_code"), Offset: 1, Length: types.UnspecifiedLength}},
			},
			{
				ID: 2, Name: pmodel.NewCIStr("idx_multi_inv"), Table: pmodel.NewCIStr("t_cols"),
				Unique: false, Invisible: true, Global: true, Tp: pmodel.IndexTypeHash, State: model.StatePublic,
				Columns: []*model.IndexColumn{
					{Name: pmodel.NewCIStr("m_tag"), Offset: 2, Length: 8},
					{Name: pmodel.NewCIStr("u_code"), Offset: 1, Length: types.UnspecifiedLength},
				},
			},
			{
				ID: 3, Name: pmodel.NewCIStr("idx_expr"), Table: pmodel.NewCIStr("t_cols"),
				Unique: false, Tp: pmodel.IndexTypeBtree, State: model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("_V$_idx_expr_0"), Offset: 9, Length: types.UnspecifiedLength}},
			},
			{
				ID: 4, Name: pmodel.NewCIStr("idx_writeonly"), Table: pmodel.NewCIStr("t_cols"),
				Unique: false, Tp: pmodel.IndexTypeBtree, State: model.StateWriteOnly,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("m_tag"), Offset: 2, Length: types.UnspecifiedLength}},
			},
		},
	}

	tCommon := &model.TableInfo{
		ID: 511, Name: pmodel.NewCIStr("t_common"), Charset: "utf8mb4", Collate: "utf8mb4_bin",
		IsCommonHandle: true, CommonHandleVersion: 1, State: model.StatePublic, Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("k1"), Offset: 0, State: model.StatePublic, FieldType: mkFT(mysql.TypeVarchar, 16, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "utf8mb4", "utf8mb4_bin")},
			{ID: 2, Name: pmodel.NewCIStr("k2"), Offset: 1, State: model.StatePublic, FieldType: mkFT(mysql.TypeVarchar, 32, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "utf8mb4", "utf8mb4_bin")},
		},
		Indices: []*model.IndexInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("PRIMARY"), Table: pmodel.NewCIStr("t_common"),
				Primary: true, Unique: true, Tp: pmodel.IndexTypeBtree, State: model.StatePublic,
				Columns: []*model.IndexColumn{
					{Name: pmodel.NewCIStr("k1"), Offset: 0, Length: types.UnspecifiedLength},
					{Name: pmodel.NewCIStr("k2"), Offset: 1, Length: 10},
				},
			},
		},
	}

	tNonClust := &model.TableInfo{
		ID: 512, Name: pmodel.NewCIStr("t_nonclust"), Charset: "utf8mb4", Collate: "utf8mb4_bin",
		PKIsHandle: false, IsCommonHandle: false, State: model.StatePublic, Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic, FieldType: mkFT(mysql.TypeLong, 11, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "binary", "binary")},
		},
		Indices: []*model.IndexInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("PRIMARY"), Table: pmodel.NewCIStr("t_nonclust"),
				Primary: true, Unique: true, Tp: pmodel.IndexTypeBtree, State: model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("id"), Offset: 0, Length: types.UnspecifiedLength}},
			},
		},
	}

	vCat := &model.TableInfo{
		ID: 513, Name: pmodel.NewCIStr("v_cat"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("c1"), Offset: 0, State: model.StatePublic, FieldType: mkFT(mysql.TypeLong, 11, 0, 0, "binary", "binary")},
		},
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			Definer:    &auth.UserIdentity{Username: "root", Hostname: "localhost"},
			Security:   pmodel.SecurityDefiner,
			SelectStmt: "SELECT 1 AS `c1`",
		},
	}

	seqCat := &model.TableInfo{
		ID: 514, Name: pmodel.NewCIStr("seq_cat"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("next_not_cached_value"), Offset: 0, State: model.StatePublic, FieldType: mkFT(mysql.TypeLonglong, 20, 0, 0, "binary", "binary")},
		},
		Sequence: &model.SequenceInfo{Start: 1, Increment: 1, MinValue: 1, MaxValue: 1000, Cache: true, CacheValue: 10},
	}

	testTables := []*model.TableInfo{tCols, tCommon, tNonClust, vCat, seqCat}
	dbTest := &model.DBInfo{
		ID: 1, Name: pmodel.NewCIStr("test"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbTest.Deprecated.Tables = testTables

	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), true)
	if err := b.InitWithDBInfos([]*model.DBInfo{dbAUpper, dbEmpty, dbTest}, nil, nil, 1); err != nil {
		panic(err)
	}
	return &catalogMockIS{
		InfoSchema: b.Build(1),
		nonSpecial: map[string][]*model.TableInfo{
			"a_db":     {tUpper},
			"empty_db": {},
			"test":     testTables,
		},
	}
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

func showNextRowIDMockIS() infoschema.InfoSchema {
	// Build custom table.Table entries with deterministic allocators for ShowNextRowIDExec.Next.
	mkCol := func(id int64, name string, tp byte, flag uint) *model.ColumnInfo {
		ft := *types.NewFieldType(tp)
		ft.SetFlag(flag)
		return &model.ColumnInfo{ID: id, Name: pmodel.NewCIStr(name), Offset: int(id - 1), State: model.StatePublic, FieldType: ft}
	}
	// 1. PKIsHandle + AUTO_INCREMENT (2 allocators: _TIDB_ROWID=30001, AUTO_INCREMENT=1)
	tPkAuto := &model.TableInfo{
		ID: 201, Name: pmodel.NewCIStr("t_pk_auto"), PKIsHandle: true, State: model.StatePublic,
		Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{mkCol(1, "id", mysql.TypeLong, mysql.PriKeyFlag|mysql.AutoIncrementFlag|mysql.NotNullFlag)},
	}
	// 2. Non-PKIsHandle + AUTO_INCREMENT (2 allocators: _TIDB_ROWID=5001, AUTO_INCREMENT=42)
	tNonPkAuto := &model.TableInfo{
		ID: 202, Name: pmodel.NewCIStr("t_nonpk_auto"), PKIsHandle: false, State: model.StatePublic,
		Version:     model.CurrLatestTableInfoVersion,
		AutoIDCache: 2,
		Columns: []*model.ColumnInfo{
			mkCol(1, "a", mysql.TypeLong, mysql.AutoIncrementFlag|mysql.NotNullFlag),
		},
	}
	// 3. PKIsHandle + AUTO_RANDOM
	tAutoRand := &model.TableInfo{
		ID: 203, Name: pmodel.NewCIStr("t_autorand"), PKIsHandle: true, State: model.StatePublic,
		AutoRandomBits: 5, Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{mkCol(1, "rid", mysql.TypeLonglong, mysql.PriKeyFlag|mysql.NotNullFlag)},
	}
	// 4. Sequence
	tSeq := &model.TableInfo{
		ID: 204, Name: pmodel.NewCIStr("t_seq"), State: model.StatePublic,
		Columns:  []*model.ColumnInfo{mkCol(1, "next_not_cached_value", mysql.TypeLonglong, 0)},
		Sequence: &model.SequenceInfo{Start: 1, Increment: 1, MinValue: 1, MaxValue: 1000, Cache: true, CacheValue: 10},
	}
	// 5. TempTableGlobal with AutoIncID=100
	tGlobalTemp := &model.TableInfo{
		ID: 205, Name: pmodel.NewCIStr("t_gtemp"), PKIsHandle: true, State: model.StatePublic,
		TempTableType: model.TempTableGlobal, AutoIncID: 100, Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{mkCol(1, "gid", mysql.TypeLong, mysql.PriKeyFlag|mysql.AutoIncrementFlag|mysql.NotNullFlag)},
	}
	// 6. Table with unknown allocator type (exercises default ErrInvalidAllocatorType branch)
	tBadAlloc := &model.TableInfo{
		ID: 206, Name: pmodel.NewCIStr("t_bad_alloc"), PKIsHandle: false, State: model.StatePublic,
		Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{mkCol(1, "v", mysql.TypeLong, 0)},
	}

	custom := map[int64]table.Table{
		201: mustTableWithAllocs(tPkAuto, autoid.NewAllocators(false,
			&fixedNextAlloc{tp: autoid.RowIDAllocType, next: 30001},
			&fixedNextAlloc{tp: autoid.AutoIncrementType, next: 1},
		)),
		202: mustTableWithAllocs(tNonPkAuto, autoid.NewAllocators(true,
			&fixedNextAlloc{tp: autoid.RowIDAllocType, next: 5001},
			&fixedNextAlloc{tp: autoid.AutoIncrementType, next: 42},
		)),
		203: mustTableWithAllocs(tAutoRand, autoid.NewAllocators(false,
			&fixedNextAlloc{tp: autoid.AutoRandomType, next: 9001},
		)),
		204: mustTableWithAllocs(tSeq, autoid.NewAllocators(false,
			&fixedNextAlloc{tp: autoid.SequenceType, next: 11},
		)),
		205: mustTableWithAllocs(tGlobalTemp, autoid.NewAllocators(false,
			&fixedNextAlloc{tp: autoid.RowIDAllocType, next: 1},
			&fixedNextAlloc{tp: autoid.AutoIncrementType, next: 1},
		)),
		206: mustTableWithAllocs(tBadAlloc, autoid.NewAllocators(false,
			&fixedNextAlloc{tp: autoid.AllocatorType(99), next: 7},
		)),
	}
	base := infoschema.MockInfoSchemaWithSchemaVer([]*model.TableInfo{tPkAuto, tNonPkAuto, tAutoRand, tSeq, tGlobalTemp, tBadAlloc}, 1)
	return &overrideTableIS{InfoSchema: base, byName: map[string]table.Table{
		"t_pk_auto":    custom[201],
		"t_nonpk_auto": custom[202],
		"t_autorand":   custom[203],
		"t_seq":        custom[204],
		"t_gtemp":      custom[205],
		"t_bad_alloc":  custom[206],
	}}
}

func mustTableWithAllocs(ti *model.TableInfo, allocs autoid.Allocators) table.Table {
	tb, err := tables.TableFromMeta(allocs, ti)
	if err != nil {
		panic(err)
	}
	return tb
}

type overrideTableIS struct {
	infoschema.InfoSchema
	byName map[string]table.Table
}

func (o *overrideTableIS) TableByName(ctx context.Context, schema, tbl pmodel.CIStr) (table.Table, error) {
	if schema.L == "test" {
		if t, ok := o.byName[tbl.L]; ok {
			return t, nil
		}
	}
	return o.InfoSchema.TableByName(ctx, schema, tbl)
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
		if sh := innerShow(stmt); sh != nil {
			needLimit = sh.NeedLimitRSRow()
		}
		stmt = core.TryAddExtraLimit(sctx, stmt)
		hasLimit := false
		if sh := innerShow(stmt); sh != nil {
			hasLimit = sh.Limit != nil
		}
		is := showMockIS()
		nodeW := resolve.NewNodeW(stmt)
		if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: is})); err != nil {
			return showErrOut(err), nil
		}
		resolvedDB, resolvedSchema := "", ""
		if sh := innerShow(stmt); sh != nil {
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
		var schemaCols []*core.ShowNextRowID
		_ = schemaCols
		if snr, ok := plan.(*core.ShowNextRowID); ok {
			names := snr.OutputNames()
			cols := make([]any, 0, snr.Schema().Len())
			for i, col := range snr.Schema().Columns {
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
			return map[string]any{
				"needLimit":      needLimit,
				"hasLimit":       hasLimit,
				"resolvedDB":     resolvedDB,
				"resolvedSchema": resolvedSchema,
				"cols":           cols,
				"topTp":          snr.TP(),
				"extractor":      nil,
				"patternMatches": nil,
				"memPhys":        int64(0),
			}, nil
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

	case "create_table":
		var tblJSON, dbName, tzName string
		var mode uint64
		var autoIncNext, autoRandNext int64
		mustUnmarshal(args[0], &tblJSON)
		mustUnmarshal(args[1], &dbName)
		mustUnmarshal(args[2], &mode)
		mustUnmarshal(args[3], &tzName)
		mustUnmarshal(args[4], &autoIncNext)
		mustUnmarshal(args[5], &autoRandNext)

		var tblInfo model.TableInfo
		if err := json.Unmarshal([]byte(tblJSON), &tblInfo); err != nil {
			return nil, err
		}
		sctx := showNewCtx("test", mysql.SQLMode(mode), math.MaxUint64)
		if tzName != "" {
			loc, err := time.LoadLocation(tzName)
			if err != nil {
				return nil, err
			}
			sctx.GetSessionVars().TimeZone = loc
			sctx.GetSessionVars().StmtCtx.SetTimeZone(loc)
		} else {
			sctx.GetSessionVars().TimeZone = time.UTC
			sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)
		}

		var allocs []autoid.Allocator
		if autoIncNext > 0 {
			allocs = append(allocs, &fixedNextAlloc{tp: autoid.AutoIncrementType, next: autoIncNext})
		}
		if autoRandNext > 0 {
			allocs = append(allocs, &fixedNextAlloc{tp: autoid.AutoRandomType, next: autoRandNext})
		}
		allocSet := autoid.NewAllocators(true, allocs...)

		// When dbName is empty, test ConstructResultOfShowCreateTable directly (dbName == nil);
		// when dbName is non-empty, run via ShowExec on a single-table mock InfoSchema so
		// cross-schema ForeignKey qualification against &e.DBName is exercised!
		if dbName == "" {
			var buf bytes.Buffer
			if err := executor.ConstructResultOfShowCreateTable(sctx, &tblInfo, allocSet, &buf); err != nil {
				return showErrOut(err), nil
			}
			return map[string]any{"ddl": vec.GoString(buf.String())}, nil
		}

		tb := mustTableWithAllocs(&tblInfo, allocSet)
		baseIS := infoschema.MockInfoSchemaWithSchemaVer([]*model.TableInfo{&tblInfo}, 1)
		is := &overrideTableIS{
			InfoSchema: baseIS,
			byName:     map[string]table.Table{tblInfo.Name.L: tb},
		}
		sql := fmt.Sprintf("SHOW CREATE TABLE `%s`", tblInfo.Name.O)
		stmt, err := parser.New().ParseOneStmt(sql, "", "")
		if err != nil {
			return nil, err
		}
		sctx.GetSessionVars().CurrentDB = "test"
		nodeW := resolve.NewNodeW(stmt)
		if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: is})); err != nil {
			return showErrOut(err), nil
		}
		// Override resolved DBName to dbName so cross-schema FK check compares against dbName.
		if sh, ok := stmt.(*ast.ShowStmt); ok {
			sh.DBName = dbName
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
		// Override ShowExec's table lookup by ID too
		idIS := &overrideByIDIS{InfoSchema: is, byID: map[int64]table.Table{tblInfo.ID: tb}}
		eb := executor.NewMockExecutorBuilderForTest(sctx, idIS, nil)
		e := eb.Build(phys)
		if e == nil {
			return nil, beBuilderErr(eb)
		}
		ctx := context.Background()
		if err := e.Open(ctx); err != nil {
			return showErrOut(err), nil
		}
		chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 4)
		if err := e.Next(ctx, chk); err != nil {
			_ = e.Close()
			return showErrOut(err), nil
		}
		_ = e.Close()
		return map[string]any{"ddl": vec.GoString(chk.GetRow(0).GetString(1))}, nil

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

	case "next_row_id":
		var sql, currentDB string
		var dropAfterPlan bool
		mustUnmarshal(args[0], &sql)
		mustUnmarshal(args[1], &currentDB)
		mustUnmarshal(args[2], &dropAfterPlan)
		sctx := showNewCtx(currentDB, 0, math.MaxUint64)
		is := showNextRowIDMockIS()
		dom := domain.GetDomain(sctx)
		dom.MockInfoCacheAndLoadInfoSchema(is)

		stmt, err := parser.New().ParseOneStmt(sql, "", "")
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
		if dropAfterPlan {
			// Replace domain's InfoSchema with empty one to exercise TableByName error return in ShowNextRowIDExec.Next.
			dom.MockInfoCacheAndLoadInfoSchema(infoschema.MockInfoSchemaWithSchemaVer(nil, 2))
		}
		eb := executor.NewMockExecutorBuilderForTest(sctx, is, nil)
		e := eb.Build(plan)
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
				rows = append(rows, []any{
					r.GetString(0),
					r.GetString(1),
					r.GetString(2),
					r.GetInt64(3),
					r.GetString(4),
				})
			}
		}
		if err := e.Close(); err != nil {
			return showErrOut(err), nil
		}
		names := plan.OutputNames()
		cols := make([]any, 0, e.Schema().Len())
		for i, col := range e.Schema().Columns {
			cols = append(cols, []any{names[i].ColName.O, int(col.RetType.GetType()), col.RetType.GetFlen()})
		}
		return map[string]any{"cols": cols, "rows": rows}, nil

	case "exec_catalog":
		var sql, currentDB, tzName string
		var mode uint64
		mustUnmarshal(args[0], &sql)
		mustUnmarshal(args[1], &currentDB)
		mustUnmarshal(args[2], &mode)
		mustUnmarshal(args[3], &tzName)

		sctx := showNewCtx(currentDB, mysql.SQLMode(mode), math.MaxUint64)
		if tzName != "" {
			loc, err := time.LoadLocation(tzName)
			if err != nil {
				return nil, err
			}
			sctx.GetSessionVars().TimeZone = loc
			sctx.GetSessionVars().StmtCtx.SetTimeZone(loc)
		} else {
			sctx.GetSessionVars().TimeZone = time.UTC
			sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)
		}
		sctx.GetSessionVars().TxnCtx.StartTS = 445566778899

		stmt, err := parser.New().ParseOneStmt(sql, "", "")
		if err != nil {
			return showErrOut(err), nil
		}
		is := showCatalogMockIS()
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
			if bErr := beBuilderErr(eb); bErr != nil {
				return showErrOut(bErr), nil
			}
			return nil, fmt.Errorf("exec_catalog: nil executor without error for %s", sql)
		}
		ctx := context.Background()
		if err := e.Open(ctx); err != nil {
			return showErrOut(err), nil
		}
		chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 64)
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
				for c, col := range e.Schema().Columns {
					if r.IsNull(c) {
						vals = append(vals, nil)
						continue
					}
					switch col.RetType.GetType() {
					case mysql.TypeLong, mysql.TypeLonglong:
						if mysql.HasUnsignedFlag(col.RetType.GetFlag()) {
							vals = append(vals, r.GetUint64(c))
						} else {
							vals = append(vals, r.GetInt64(c))
						}
					default:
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

	case "metrics_def":
		var name string
		var rangeDur int64
		var rawLabels map[string][]string
		var quantile float64
		mustUnmarshal(args[0], &name)
		mustUnmarshal(args[1], &rangeDur)
		mustUnmarshal(args[2], &rawLabels)
		mustUnmarshal(args[3], &quantile)

		perfschema.Init()
		isPerf := perfschema.IsPredefinedTable(name)
		isMetric := infoschema.IsMetricTable(name)
		def, err := infoschema.GetMetricTableDef(name)
		if err != nil {
			return map[string]any{
				"isPerf":   isPerf,
				"isMetric": isMetric,
				"err":      err.Error(),
			}, nil
		}
		labels := make(map[string]set.StringSet, len(rawLabels))
		for k, vs := range rawLabels {
			labels[k] = set.NewStringSet(vs...)
		}
		q := quantile
		if q <= 0 && def.Quantile > 0 {
			q = def.Quantile
		}
		return map[string]any{
			"isPerf":   isPerf,
			"isMetric": isMetric,
			"labels":   def.Labels,
			"quantile": def.Quantile,
			"comment":  def.Comment,
			"promql":   def.GenPromQL(rangeDur, labels, q),
		}, nil

	case "exec_bindings":
		var sql, currentDB, privMode string
		var limit uint64
		mustUnmarshal(args[0], &sql)
		mustUnmarshal(args[1], &currentDB)
		mustUnmarshal(args[2], &privMode)
		mustUnmarshal(args[3], &limit)
		return showExecBindings(sql, currentDB, privMode, limit)

	case "exec_stats":
		var sql, pruneMode, tz, privMode string
		mustUnmarshal(args[0], &sql)
		mustUnmarshal(args[1], &pruneMode)
		mustUnmarshal(args[2], &tz)
		mustUnmarshal(args[3], &privMode)
		return showExecStats(sql, pruneMode, tz, privMode)

	case "exec_grants":
		var sql, loginUser, loginHost, authUser, authHost, activeRolesCSV string
		var ansiQuotes bool
		mustUnmarshal(args[0], &sql)
		mustUnmarshal(args[1], &loginUser)
		mustUnmarshal(args[2], &loginHost)
		mustUnmarshal(args[3], &authUser)
		mustUnmarshal(args[4], &authHost)
		mustUnmarshal(args[5], &activeRolesCSV)
		mustUnmarshal(args[6], &ansiQuotes)
		return showExecGrants(sql, loginUser, loginHost, authUser, authHost, activeRolesCSV, ansiQuotes)
	}
	return nil, fmt.Errorf("show: unknown op %s", op)
}

type mockGlobalBindHandle struct {
	bindinfo.GlobalBindingHandle
	bindings bindinfo.Bindings
}

func (m *mockGlobalBindHandle) GetAllGlobalBindings() bindinfo.Bindings {
	out := make(bindinfo.Bindings, len(m.bindings))
	copy(out, m.bindings)
	return out
}

type mockSessionBindHandle struct {
	bindinfo.SessionBindingHandle
	bindings bindinfo.Bindings
}

func (m *mockSessionBindHandle) GetAllSessionBindings() bindinfo.Bindings {
	out := make(bindinfo.Bindings, len(m.bindings))
	copy(out, m.bindings)
	return out
}

type mockBindPrivMgr struct {
	privilege.Manager
	allowed map[string]bool
}

func (m *mockBindPrivMgr) RequestVerification(_ []*auth.RoleIdentity, db, tbl, _ string, priv mysql.PrivilegeType) bool {
	if priv != mysql.SelectPriv {
		return false
	}
	return m.allowed[strings.ToLower(db)+"."+strings.ToLower(tbl)]
}

func setMockDomainBindHandle(do *domain.Domain, h bindinfo.GlobalBindingHandle) {
	f := reflect.ValueOf(do).Elem().FieldByName("bindHandle")
	av := (*atomic.Value)(unsafe.Pointer(f.UnsafeAddr()))
	av.Store(h)
}

func mustBindTime(s string) types.Time {
	t, err := types.ParseTime(types.DefaultStmtNoWarningContext, s, mysql.TypeTimestamp, 3)
	if err != nil {
		panic(err)
	}
	return t
}

func showBindingsMockIS() infoschema.InfoSchema {
	mkSimpleTbl := func(id int64, name string) *model.TableInfo {
		ftID := *types.NewFieldType(mysql.TypeLong)
		ftID.SetFlen(11)
		ftV := *types.NewFieldType(mysql.TypeVarchar)
		ftV.SetFlen(32)
		ftV.SetCharset("utf8mb4")
		ftV.SetCollate("utf8mb4_bin")
		return &model.TableInfo{
			ID:      id,
			Name:    pmodel.NewCIStr(name),
			Charset: "utf8mb4",
			Collate: "utf8mb4_bin",
			State:   model.StatePublic,
			Version: model.CurrLatestTableInfoVersion,
			Columns: []*model.ColumnInfo{
				{ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic, FieldType: ftID},
				{ID: 2, Name: pmodel.NewCIStr("v"), Offset: 1, State: model.StatePublic, FieldType: ftV},
			},
		}
	}
	dbTest := &model.DBInfo{
		ID: 1, Name: pmodel.NewCIStr("test"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbTest.Deprecated.Tables = []*model.TableInfo{
		mkSimpleTbl(601, "t_pub"),
		mkSimpleTbl(602, "t_secret"),
		mkSimpleTbl(603, "t_join"),
	}
	dbOther := &model.DBInfo{
		ID: 2, Name: pmodel.NewCIStr("other_db"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbOther.Deprecated.Tables = []*model.TableInfo{
		mkSimpleTbl(604, "t_shared"),
	}
	dbSecret := &model.DBInfo{
		ID: 3, Name: pmodel.NewCIStr("secret_db"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbSecret.Deprecated.Tables = []*model.TableInfo{
		mkSimpleTbl(605, "t_priv"),
	}
	dbs := []*model.DBInfo{dbTest, dbOther, dbSecret}
	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), true)
	if err := b.InitWithDBInfos(dbs, nil, nil, 1); err != nil {
		panic(err)
	}
	return b.Build(1)
}

func showGlobalBindingsFixture(privMode string) bindinfo.Bindings {
	if privMode == "empty" {
		return nil
	}
	if privMode == "bad_sql" {
		return bindinfo.Bindings{
			{
				OriginalSQL: "select * from `test` . `t_pub`",
				BindSQL:     "SELECT FROM WHERE {{{",
				Db:          "test",
				Status:      bindinfo.Enabled,
				CreateTime:  mustBindTime("2026-03-04 05:00:01.000"),
				UpdateTime:  mustBindTime("2026-03-04 05:10:00.000"),
				Charset:     "utf8mb4",
				Collation:   "utf8mb4_bin",
				Source:      bindinfo.Manual,
				SQLDigest:   "bad00000",
				PlanDigest:  "",
			},
		}
	}
	if privMode == "multi_sql" {
		return bindinfo.Bindings{
			{
				OriginalSQL: "select * from `test` . `t_pub`",
				BindSQL:     "SELECT 1; SELECT 2",
				Db:          "test",
				Status:      bindinfo.Enabled,
				CreateTime:  mustBindTime("2026-03-04 05:00:01.000"),
				UpdateTime:  mustBindTime("2026-03-04 05:10:00.000"),
				Charset:     "utf8mb4",
				Collation:   "utf8mb4_bin",
				Source:      bindinfo.Manual,
				SQLDigest:   "multi000",
				PlanDigest:  "",
			},
		}
	}
	// Deliberately unsorted input to pin ShowExec.fetchShowBind's descending
	// `(UpdateTime, CreateTime)` sort + tie-breaking on CreateTime.
	return bindinfo.Bindings{
		{
			OriginalSQL: "select * from `test` . `t_pub` where `id` = ?",
			BindSQL:     "SELECT /*+ USE_INDEX(`t_pub`) */ * FROM `test`.`t_pub` WHERE `id` = 1",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:00:01.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:10:00.250"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_general_ci",
			Source:      bindinfo.Manual,
			SQLDigest:   "1111aaaa",
			PlanDigest:  "plan_1111",
		},
		{
			OriginalSQL: "select * from `test` . `t_secret`",
			BindSQL:     "SELECT * FROM `t_secret`",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:03:00.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:12:00.000"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.Capture,
			SQLDigest:   "3333cccc",
			PlanDigest:  "plan_3333",
		},
		{
			// Same UpdateTime as 1111aaaa, newer CreateTime -> must sort ahead of 1111aaaa.
			OriginalSQL: "select * from `test` . `t_pub` where `v` = ?",
			BindSQL:     "SELECT * FROM `t_pub` WHERE `v` = 'abc'",
			Db:          "test",
			Status:      bindinfo.Disabled,
			CreateTime:  mustBindTime("2026-03-04 05:02:00.500"),
			UpdateTime:  mustBindTime("2026-03-04 05:10:00.250"),
			Charset:     "latin1",
			Collation:   "latin1_bin",
			Source:      bindinfo.Manual,
			SQLDigest:   "2222bbbb",
			PlanDigest:  "",
		},
		{
			OriginalSQL: "select * from `test` . `t_pub` join `secret_db` . `t_priv` on `t_pub` . `id` = `t_priv` . `id`",
			BindSQL:     "SELECT * FROM `test`.`t_pub` JOIN `secret_db`.`t_priv` ON `t_pub`.`id` = `t_priv`.`id`",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:05:00.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:16:00.000"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.Manual,
			SQLDigest:   "5555eeee",
			PlanDigest:  "",
		},
		{
			OriginalSQL: "select * from `test` . `t_pub` join `other_db` . `t_shared` on `t_pub` . `id` = `t_shared` . `id`",
			BindSQL:     "SELECT /*+ HASH_JOIN(`t_pub`, `t_shared`) */ * FROM `t_pub` JOIN `other_db`.`t_shared` ON `t_pub`.`id` = `t_shared`.`id`",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:04:00.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:15:00.750"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.Manual,
			SQLDigest:   "4444dddd",
			PlanDigest:  "plan_4444",
		},
		{
			// Subquery referencing secret table + empty raw SQLDigest.
			OriginalSQL: "select * from `test` . `t_pub` where `id` in ( select `id` from `test` . `t_secret` )",
			BindSQL:     "SELECT * FROM `t_pub` WHERE `id` IN (SELECT `id` FROM `test`.`t_secret`)",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:06:00.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:18:00.000"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.History,
			SQLDigest:   "",
			PlanDigest:  "plan_6666",
		},
		{
			// CTE over allowed table (`cte_1` is not in InfoSchema, `t_pub` is).
			OriginalSQL: "with `cte_1` as ( select `id` from `test` . `t_pub` ) select * from `cte_1`",
			BindSQL:     "WITH `cte_1` AS (SELECT `id` FROM `t_pub`) SELECT * FROM `cte_1`",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:07:00.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:20:00.125"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.Manual,
			SQLDigest:   "7777ffff",
			PlanDigest:  "",
		},
		{
			// CTE over secret table (`t_secret` lacks SelectPriv).
			OriginalSQL: "with `cte_1` as ( select `id` from `test` . `t_secret` ) select * from `cte_1`",
			BindSQL:     "WITH `cte_1` AS (SELECT `id` FROM `t_secret`) SELECT * FROM `cte_1`",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:08:00.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:21:00.000"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.Manual,
			SQLDigest:   "88880000",
			PlanDigest:  "",
		},
		{
			// Dropped table (`!is.TableExists`): visible even without privileges.
			OriginalSQL: "select * from `test` . `t_dropped`",
			BindSQL:     "SELECT * FROM `t_dropped`",
			Db:          "test",
			Status:      bindinfo.Disabled,
			CreateTime:  mustBindTime("2026-03-04 05:09:00.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:25:00.999"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_0900_ai_ci",
			Source:      bindinfo.Manual,
			SQLDigest:   "99991111",
			PlanDigest:  "",
		},
		{
			// AS OF TIMESTAMP subquery (`visibleChecker.Enter` returns skipChildren=true on TableName).
			OriginalSQL: "select * from `other_db` . `t_shared` as of timestamp ( select ? from `secret_db` . `t_priv` )",
			BindSQL:     "SELECT * FROM `t_shared` AS OF TIMESTAMP (SELECT '2026-03-04 00:00:00' FROM `secret_db`.`t_priv`)",
			Db:          "other_db",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:09:30.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:26:00.000"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.Manual,
			SQLDigest:   "aaaa2222",
			PlanDigest:  "plan_asof",
		},
		{
			// SetOpr (UNION) across test.t_pub and other_db.t_shared.
			OriginalSQL: "select `id` from `test` . `t_pub` union select `id` from `other_db` . `t_shared`",
			BindSQL:     "SELECT `id` FROM `t_pub` UNION SELECT `id` FROM `other_db`.`t_shared`",
			Db:          "test",
			Status:      bindinfo.Enabled,
			CreateTime:  mustBindTime("2026-03-04 05:09:45.000"),
			UpdateTime:  mustBindTime("2026-03-04 05:27:00.000"),
			Charset:     "utf8mb4",
			Collation:   "utf8mb4_bin",
			Source:      bindinfo.Manual,
			SQLDigest:   "bbbb3333",
			PlanDigest:  "",
		},
	}
}

func showExecBindings(sql, currentDB, privMode string, limit uint64) (any, error) {
	selLimit := uint64(math.MaxUint64)
	if limit > 0 {
		selLimit = limit
	}
	sctx := showNewCtx(currentDB, 0, selLimit)
	sctx.GetSessionVars().TimeZone = time.UTC
	sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)

	do := domain.NewMockDomain()
	setMockDomainBindHandle(do, &mockGlobalBindHandle{bindings: showGlobalBindingsFixture(privMode)})
	sctx.BindDomain(do)
	sctx.SetValue(bindinfo.SessionBindInfoKeyType, &mockSessionBindHandle{bindings: nil})

	switch privMode {
	case "root", "empty", "bad_sql", "multi_sql":
		// nil privilege manager (superuser / skip-grant-tables).
	case "limited":
		privilege.BindPrivilegeManager(sctx, &mockBindPrivMgr{
			allowed: map[string]bool{
				"test.t_pub":        true,
				"other_db.t_shared": true,
			},
		})
	case "none":
		privilege.BindPrivilegeManager(sctx, &mockBindPrivMgr{
			allowed: map[string]bool{},
		})
	default:
		return nil, fmt.Errorf("unknown privMode %q", privMode)
	}

	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return showErrOut(err), nil
	}
	stmt = core.TryAddExtraLimit(sctx, stmt)
	is := showBindingsMockIS()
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
		if bErr := beBuilderErr(eb); bErr != nil {
			return showErrOut(bErr), nil
		}
		return nil, fmt.Errorf("exec_bindings: nil executor without error for %s", sql)
	}
	ctx := context.Background()
	if err := e.Open(ctx); err != nil {
		return showErrOut(err), nil
	}
	chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 64)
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
			for c, col := range e.Schema().Columns {
				if r.IsNull(c) {
					vals = append(vals, nil)
					continue
				}
				switch col.RetType.GetType() {
				case mysql.TypeLong, mysql.TypeLonglong:
					if mysql.HasUnsignedFlag(col.RetType.GetFlag()) {
						vals = append(vals, r.GetUint64(c))
					} else {
						vals = append(vals, r.GetInt64(c))
					}
				case mysql.TypeDatetime, mysql.TypeTimestamp, mysql.TypeDate:
					vals = append(vals, vec.GoString(r.GetTime(c).String()))
				default:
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

type overrideByIDIS struct {
	infoschema.InfoSchema
	byID map[int64]table.Table
}

func (o *overrideByIDIS) TableByID(_ context.Context, id int64) (table.Table, bool) {
	if t, ok := o.byID[id]; ok {
		return t, true
	}
	return o.InfoSchema.TableByID(context.Background(), id)
}

var _ kv.Storage = (kv.Storage)(nil)

func mustMarshalTable(ti *model.TableInfo) string {
	b, err := json.Marshal(ti)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func showTableFixtures() []struct {
	ti       *model.TableInfo
	db       string
	mode     mysql.SQLMode
	tz       string
	autoInc  int64
	autoRand int64
} {
	mkFT := func(tp byte, flen, dec int, flag uint, chs, coll string) types.FieldType {
		ft := *types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetDecimal(dec)
		ft.SetFlag(flag)
		ft.SetCharset(chs)
		ft.SetCollate(coll)
		return ft
	}

	// 1. Rich column defaults, charsets/collations, generated VIRTUAL/STORED, BIT non-UTF8 DefaultValueBit,
	//    TIMESTAMP timezone conversion + ZeroDatetime + CURRENT_TIMESTAMP(3) + ON UPDATE + CURRENT_DATE + expr default,
	//    AUTO_INCREMENT > 1, comments, clustered PK.
	cBit := &model.ColumnInfo{
		ID: 5, Name: pmodel.NewCIStr("b_flag"), Offset: 4, State: model.StatePublic,
		FieldType: mkFT(mysql.TypeBit, 16, 0, 0, "binary", "binary"),
	}
	_ = cBit.SetDefaultValue("\x80\x01")
	tCols := &model.TableInfo{
		ID: 301, Name: pmodel.NewCIStr("t`cols"), Charset: "utf8mb4", Collate: "utf8mb4_bin",
		PKIsHandle: true, State: model.StatePublic, Version: model.CurrLatestTableInfoVersion,
		Compression: "lz4", AutoIDCache: 500, ShardRowIDBits: 4, PreSplitRegions: 2,
		Comment: "tbl 'comment'\nline2",
		Columns: []*model.ColumnInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeLonglong, 20, 0, mysql.PriKeyFlag|mysql.AutoIncrementFlag|mysql.NotNullFlag|mysql.UnsignedFlag, "binary", "binary"),
				Comment:   "pk'col",
			},
			{
				ID: 2, Name: pmodel.NewCIStr("s_lat"), Offset: 1, State: model.StatePublic,
				FieldType:    mkFT(mysql.TypeVarchar, 32, 0, mysql.NotNullFlag, "latin1", "latin1_swedish_ci"),
				DefaultValue: "ab'c",
			},
			{
				ID: 3, Name: pmodel.NewCIStr("s_gen_ci"), Offset: 2, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeVarchar, 16, 0, 0, "utf8mb4", "utf8mb4_general_ci"),
			},
			{
				ID: 4, Name: pmodel.NewCIStr("s_same_chs_nondef"), Offset: 3, State: model.StatePublic,
				// Matches table collate when table collate is utf8mb4_general_ci (tested below too)
				FieldType: mkFT(mysql.TypeVarchar, 16, 0, mysql.NoDefaultValueFlag, "utf8mb4", "utf8mb4_bin"),
			},
			cBit,
			{
				ID: 6, Name: pmodel.NewCIStr("ts_null"), Offset: 5, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeTimestamp, 19, 0, 0, "binary", "binary"),
			},
			{
				ID: 7, Name: pmodel.NewCIStr("ts_now3"), Offset: 6, State: model.StatePublic,
				FieldType:    mkFT(mysql.TypeTimestamp, 23, 3, mysql.NotNullFlag|mysql.OnUpdateNowFlag, "binary", "binary"),
				DefaultValue: "CURRENT_TIMESTAMP",
			},
			{
				ID: 8, Name: pmodel.NewCIStr("ts_zero"), Offset: 7, State: model.StatePublic,
				FieldType:    mkFT(mysql.TypeTimestamp, 19, 0, mysql.NotNullFlag, "binary", "binary"),
				DefaultValue: "0000-00-00 00:00:00",
			},
			{
				ID: 9, Name: pmodel.NewCIStr("ts_lit"), Offset: 8, State: model.StatePublic,
				Version:      model.ColumnInfoVersion1,
				FieldType:    mkFT(mysql.TypeTimestamp, 19, 0, mysql.NotNullFlag, "binary", "binary"),
				DefaultValue: "2024-06-01 00:00:00",
			},
			{
				ID: 10, Name: pmodel.NewCIStr("d_cur"), Offset: 9, State: model.StatePublic,
				FieldType:    mkFT(mysql.TypeDate, 10, 0, 0, "binary", "binary"),
				DefaultValue: "CURRENT_DATE",
			},
			{
				ID: 11, Name: pmodel.NewCIStr("v_expr"), Offset: 10, State: model.StatePublic,
				FieldType:     mkFT(mysql.TypeVarchar, 64, 0, 0, "utf8mb4", "utf8mb4_bin"),
				DefaultValue:  "concat(_utf8mb4'a', _utf8mb4'b')",
				DefaultIsExpr: true,
			},
			{
				ID: 12, Name: pmodel.NewCIStr("g_virt"), Offset: 11, State: model.StatePublic,
				FieldType:           mkFT(mysql.TypeLong, 11, 0, 0, "binary", "binary"),
				GeneratedExprString: "`id` + 1",
				GeneratedStored:     false,
			},
			{
				ID: 13, Name: pmodel.NewCIStr("g_stored"), Offset: 12, State: model.StatePublic,
				FieldType:           mkFT(mysql.TypeLong, 11, 0, mysql.NotNullFlag, "binary", "binary"),
				GeneratedExprString: "`id` * 2",
				GeneratedStored:     true,
			},
		},
	}

	// 2. Common-handle clustered PK + AUTO_RANDOM(3, 48) + PreSplitRegions, expression index (hidden column),
	//    prefix/unique/invisible/comment/condition/global/vector indexes, foreign keys (same-db, cross-db, invalid v0),
	//    CHECK constraints (enforced & NOT ENFORCED), PlacementPolicy, Cached ON, TTL, Affinity.
	tIdx := &model.TableInfo{
		ID: 302, Name: pmodel.NewCIStr("t_idx_fk"), Charset: "utf8mb4", Collate: "utf8mb4_general_ci",
		IsCommonHandle: true, CommonHandleVersion: 1,
		AutoRandomBits: 3, AutoRandomRangeBits: 48, PreSplitRegions: 4,
		State:                model.StatePublic,
		PlacementPolicyRef:   &model.PolicyRefInfo{ID: 3, Name: pmodel.NewCIStr("pol`tbl")},
		TableCacheStatusType: model.TableCacheStatusEnable,
		TTLInfo: &model.TTLInfo{
			ColumnName:       pmodel.NewCIStr("created`at"),
			IntervalExprStr:  "30",
			IntervalTimeUnit: int(ast.TimeUnitDay),
			Enable:           true,
			JobInterval:      "",
		},
		Affinity: &model.TableAffinityInfo{Level: "table"},
		Columns: []*model.ColumnInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("k1"), Offset: 0, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeLonglong, 20, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "binary", "binary"),
			},
			{
				ID: 2, Name: pmodel.NewCIStr("k2"), Offset: 1, State: model.StatePublic,
				// Same collate as table (utf8mb4_general_ci), which is NOT utf8mb4's default (utf8mb4_bin) -> must print COLLATE!
				FieldType: mkFT(mysql.TypeVarchar, 50, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "utf8mb4", "utf8mb4_general_ci"),
			},
			{
				ID: 3, Name: pmodel.NewCIStr("emb"), Offset: 2, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeTiDBVectorFloat32, 3, 0, 0, "binary", "binary"),
			},
			{
				ID: 4, Name: pmodel.NewCIStr("_V$_idx_expr_0"), Offset: 3, State: model.StatePublic,
				Hidden:              true,
				FieldType:           mkFT(mysql.TypeLonglong, 20, 0, 0, "binary", "binary"),
				GeneratedExprString: "lower(`k2`)",
			},
			{
				ID: 5, Name: pmodel.NewCIStr("created`at"), Offset: 4, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeDatetime, 19, 0, mysql.NotNullFlag, "binary", "binary"),
			},
		},
		Indices: []*model.IndexInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("PRIMARY"), Primary: true, Unique: true, State: model.StatePublic,
				Columns: []*model.IndexColumn{
					{Name: pmodel.NewCIStr("k1"), Offset: 0, Length: types.UnspecifiedLength},
					{Name: pmodel.NewCIStr("k2"), Offset: 1, Length: 16},
				},
			},
			{
				ID: 2, Name: pmodel.NewCIStr("uk_inv"), Unique: true, Invisible: true, Global: true,
				Comment: "idx'cmt", State: model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("k2"), Offset: 1, Length: 10}},
			},
			{
				ID: 3, Name: pmodel.NewCIStr("idx_expr"), State: model.StatePublic,
				ConditionExprString: "`k1` > 0",
				Columns:             []*model.IndexColumn{{Name: pmodel.NewCIStr("_V$_idx_expr_0"), Offset: 3, Length: types.UnspecifiedLength}},
			},
			{
				ID: 4, Name: pmodel.NewCIStr("idx_vec"), State: model.StatePublic,
				VectorInfo: &model.VectorIndexInfo{Dimension: 3, DistanceMetric: model.DistanceMetricCosine},
				Columns:    []*model.IndexColumn{{Name: pmodel.NewCIStr("emb"), Offset: 2, Length: types.UnspecifiedLength}},
			},
			{
				ID: 5, Name: pmodel.NewCIStr("idx_nonpublic"), State: model.StateWriteOnly,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("k1"), Offset: 0, Length: types.UnspecifiedLength}},
			},
		},
		ForeignKeys: []*model.FKInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("fk_same"), RefSchema: pmodel.NewCIStr("test"),
				RefTable: pmodel.NewCIStr("parent_same"),
				Cols:     []pmodel.CIStr{pmodel.NewCIStr("k1")},
				RefCols:  []pmodel.CIStr{pmodel.NewCIStr("pid")},
				OnDelete: int(pmodel.ReferOptionCascade),
				OnUpdate: int(pmodel.ReferOptionSetNull),
				Version:  model.FKVersion1,
				State:    model.StatePublic,
			},
			{
				ID: 2, Name: pmodel.NewCIStr("fk_cross"), RefSchema: pmodel.NewCIStr("other_db"),
				RefTable: pmodel.NewCIStr("parent_other"),
				Cols:     []pmodel.CIStr{pmodel.NewCIStr("k1"), pmodel.NewCIStr("k2")},
				RefCols:  []pmodel.CIStr{pmodel.NewCIStr("p1"), pmodel.NewCIStr("p2")},
				Version:  0, // FK invalid comment
				State:    model.StatePublic,
			},
		},
		Constraints: []*model.ConstraintInfo{
			{ID: 1, Name: pmodel.NewCIStr("chk_ok"), ExprString: "`k1` > 0", Enforced: true, State: model.StatePublic},
			{ID: 2, Name: pmodel.NewCIStr("chk_no"), ExprString: "`k1` < 1000", Enforced: false, State: model.StatePublic},
			{ID: 3, Name: pmodel.NewCIStr("chk_draft"), ExprString: "`k1` != 5", Enforced: true, State: model.StateNone},
		},
	}

	// 3. Binary charset table (omits COLLATE=binary), NONCLUSTERED PK, Global Temp Table, AUTO_RANDOM(5) default range, TTL OFF + custom interval.
	tBin := &model.TableInfo{
		ID: 303, Name: pmodel.NewCIStr("t_bin_gtemp"), Charset: "binary", Collate: "binary",
		TempTableType: model.TempTableGlobal, State: model.StatePublic,
		TTLInfo: &model.TTLInfo{
			ColumnName:       pmodel.NewCIStr("ts"),
			IntervalExprStr:  "12",
			IntervalTimeUnit: int(ast.TimeUnitHour),
			Enable:           false,
			JobInterval:      "2h",
		},
		Columns: []*model.ColumnInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeLong, 11, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "binary", "binary"),
			},
			{
				ID: 2, Name: pmodel.NewCIStr("ts"), Offset: 1, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeTimestamp, 19, 0, mysql.NotNullFlag, "binary", "binary"),
			},
		},
		Indices: []*model.IndexInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("PRIMARY"), Primary: true, Unique: true, State: model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("id"), Offset: 0, Length: types.UnspecifiedLength}},
			},
		},
	}

	// 4. Local temporary table + PKIsHandle AUTO_RANDOM(5) (default range bits = 64).
	tLocalAr := &model.TableInfo{
		ID: 304, Name: pmodel.NewCIStr("t_ltemp_ar"),
		PKIsHandle: true, AutoRandomBits: 5, AutoRandomRangeBits: 64,
		TempTableType: model.TempTableLocal, State: model.StatePublic,
		Columns: []*model.ColumnInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic,
				FieldType: mkFT(mysql.TypeLonglong, 20, 0, mysql.PriKeyFlag|mysql.NotNullFlag, "binary", "binary"),
			},
		},
	}

	// 5. Partition variants:
	mkBasePartTbl := func(id int64, name string, pi *model.PartitionInfo) *model.TableInfo {
		return &model.TableInfo{
			ID: id, Name: pmodel.NewCIStr(name), Charset: "utf8mb4", Collate: "utf8mb4_bin",
			State: model.StatePublic, Partition: pi,
			Columns: []*model.ColumnInfo{
				{ID: 1, Name: pmodel.NewCIStr("a"), Offset: 0, State: model.StatePublic, FieldType: mkFT(mysql.TypeLong, 11, 0, 0, "binary", "binary")},
				{ID: 2, Name: pmodel.NewCIStr("b"), Offset: 1, State: model.StatePublic, FieldType: mkFT(mysql.TypeVarchar, 32, 0, 0, "utf8mb4", "utf8mb4_bin")},
			},
		}
	}
	// 5a. Default HASH partitions
	tPartHashDef := mkBasePartTbl(305, "t_phash_def", &model.PartitionInfo{
		Type: pmodel.PartitionTypeHash, Expr: "`a`", Num: 2, Enable: true,
		Definitions: []model.PartitionDefinition{
			{ID: 401, Name: pmodel.NewCIStr("p0")},
			{ID: 402, Name: pmodel.NewCIStr("p1")},
		},
	})
	// 5b. Non-default HASH partitions (custom name / comment / policy)
	tPartHashCustom := mkBasePartTbl(306, "t_phash_cus", &model.PartitionInfo{
		Type: pmodel.PartitionTypeHash, Expr: "`a` + 1", Num: 2, Enable: true,
		Definitions: []model.PartitionDefinition{
			{ID: 403, Name: pmodel.NewCIStr("p_first"), Comment: "c'0"},
			{ID: 404, Name: pmodel.NewCIStr("p1"), PlacementPolicyRef: &model.PolicyRefInfo{ID: 9, Name: pmodel.NewCIStr("pol_p1")}},
		},
	})
	// 5c. Default KEY partitions + IsEmptyColumns KEY()
	tPartKeyDef := mkBasePartTbl(307, "t_pkey_def", &model.PartitionInfo{
		Type: pmodel.PartitionTypeKey, Num: 2, Enable: true,
		Columns:     []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
		Definitions: []model.PartitionDefinition{{ID: 405, Name: pmodel.NewCIStr("p0")}, {ID: 406, Name: pmodel.NewCIStr("p1")}},
	})
	tPartKeyEmpty := mkBasePartTbl(308, "t_pkey_empty", &model.PartitionInfo{
		Type: pmodel.PartitionTypeKey, Num: 1, Enable: true, IsEmptyColumns: true,
		Columns:     []pmodel.CIStr{pmodel.NewCIStr("a")},
		Definitions: []model.PartitionDefinition{{ID: 407, Name: pmodel.NewCIStr("custom_p0")}},
	})
	// 5d. RANGE COLUMNS with printable, simple MySQL escape (\0\a\t\n\r\x1a), and non-printable hexIfNonPrint ('\x01\x02')
	tPartRangeCols := mkBasePartTbl(309, "t_prange_cols", &model.PartitionInfo{
		Type: pmodel.PartitionTypeRange, Enable: true,
		Columns: []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
		Definitions: []model.PartitionDefinition{
			{ID: 408, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10", "'hello'"}},
			{ID: 409, Name: pmodel.NewCIStr("p_esc"), LessThan: []string{"20", "'x\x00\x07\t\n\r\x1ay'"}},
			{ID: 410, Name: pmodel.NewCIStr("p_hex"), LessThan: []string{"30", "'a''b\\\\c\x01\x7f'"}},
			{ID: 411, Name: pmodel.NewCIStr("p_max"), LessThan: []string{"MAXVALUE", "MAXVALUE"}},
		},
	})
	// 5e. LIST expression + LIST COLUMNS (multi-column tuples + DEFAULT)
	tPartListExpr := mkBasePartTbl(310, "t_plist_expr", &model.PartitionInfo{
		Type: pmodel.PartitionTypeList, Expr: "`a`", Enable: true,
		Definitions: []model.PartitionDefinition{
			{ID: 412, Name: pmodel.NewCIStr("p_odd"), InValues: [][]string{{"1"}, {"3"}}},
			{ID: 413, Name: pmodel.NewCIStr("p_def_str"), InValues: [][]string{{"DEFAULT"}}},
		},
	})
	tPartListCols := mkBasePartTbl(311, "t_plist_cols", &model.PartitionInfo{
		Type: pmodel.PartitionTypeList, Enable: true,
		Columns: []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
		Definitions: []model.PartitionDefinition{
			{ID: 414, Name: pmodel.NewCIStr("p_tup"), InValues: [][]string{{"1", "'one'"}, {"2", "'\x02bin'"}}},
			{ID: 415, Name: pmodel.NewCIStr("p_def_empty"), InValues: nil},
		},
	})

	return []struct {
		ti       *model.TableInfo
		db       string
		mode     mysql.SQLMode
		tz       string
		autoInc  int64
		autoRand int64
	}{
		{tCols, "", 0, "Asia/Shanghai", 42, 0},
		{tCols, "", mysql.ModeANSIQuotes, "UTC", 1, 0},
		{tIdx, "test", 0, "UTC", 0, 999},
		{tIdx, "other_db", mysql.ModeANSIQuotes, "UTC", 0, 1},
		{tBin, "", 0, "UTC", 0, 0},
		{tLocalAr, "", 0, "UTC", 0, 500},
		{tPartHashDef, "", 0, "UTC", 0, 0},
		{tPartHashCustom, "", mysql.ModeANSIQuotes, "UTC", 0, 0},
		{tPartKeyDef, "", 0, "UTC", 0, 0},
		{tPartKeyEmpty, "", 0, "UTC", 0, 0},
		{tPartRangeCols, "", 0, "UTC", 0, 0},
		{tPartListExpr, "", 0, "UTC", 0, 0},
		{tPartListCols, "", 0, "UTC", 0, 0},
	}
}

func showGenerate(g *vec.Gen, _ *rand.Rand) {
	// 1. All SHOW schema shapes, ShowBaseExtractor patterns, NeedLimitRSRow + TryAddExtraLimit, ShowNextRowID, and errors.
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
		{"SHOW TABLE tbl_base NEXT_ROW_ID", "test", 5},
		{"SHOW TABLE test.tbl_base NEXT_ROW_ID", "", 0},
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
		{"DESC tbl_base", "test", 0},
		{"DESCRIBE test.tbl_base", "", 5},
		{"DESC tbl_base id", "test", 0},
		{"DESCRIBE tbl_base `val``col`", "test", 0},
		{"EXPLAIN tbl_base", "test", 3},
		{"EXPLAIN tbl_base id", "test", 0},
		{"SHOW GRANTS FOR 'u1'@'%'", "test", 0},
		{"SHOW GRANTS FOR u1@'LOCALHOST' USING 'r1'@'%', r2", "test", 0},
		{"SHOW GRANTS FOR CURRENT_USER()", "test", 0},
		{"SHOW CREATE USER 'u1'@'LOCALHOST'", "test", 0},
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

	// 3. ConstructResultOfShowCreateTable / constructResultOfShowCreateTable across all table options, columns, indexes, FKs, checks, and partitions.
	for _, f := range showTableFixtures() {
		g.Add("sys/create_table", "create_table", mustMarshalTable(f.ti), f.db, uint64(f.mode), f.tz, f.autoInc, f.autoRand)
	}
	// Also test view & sequence fallback inside ConstructResultOfShowCreateTable.
	is := showMockIS()
	for _, name := range []string{"v_alg", "seq_1"} {
		tb, _ := is.TableByName(context.Background(), pmodel.NewCIStr("test"), pmodel.NewCIStr(name))
		g.Add("sys/create_table", "create_table", mustMarshalTable(tb.Meta()), "", uint64(0), "UTC", int64(0), int64(0))
		g.Add("sys/create_table", "create_table", mustMarshalTable(tb.Meta()), "test", uint64(mysql.ModeANSIQuotes), "UTC", int64(0), int64(0))
	}
	// Invalid TIMESTAMP default value error path in ConstructResultOfShowCreateTable.
	badTS := &model.TableInfo{
		ID: 399, Name: pmodel.NewCIStr("t_bad_ts"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
		Columns: []*model.ColumnInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("ts"), Offset: 0, State: model.StatePublic,
				FieldType:    *types.NewFieldType(mysql.TypeTimestamp),
				DefaultValue: "not-a-timestamp",
			},
		},
	}
	g.Add("sys/create_table", "create_table", mustMarshalTable(badTS), "", uint64(0), "UTC", int64(0), int64(0))
	// Backslash & quote escaping in column DEFAULT and column/index/partition/table COMMENTs (pkg/util/format.OutputFormat).
	vcFT := *types.NewFieldType(mysql.TypeVarchar)
	vcFT.SetFlen(20)
	vcFT.SetCharset("utf8mb4")
	vcFT.SetCollate("utf8mb4_bin")
	backslashTbl := &model.TableInfo{
		ID: 400, Name: pmodel.NewCIStr("t_backslash"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
		Comment: `tbl\comment'1`,
		Columns: []*model.ColumnInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("b"), Offset: 0, State: model.StatePublic,
				FieldType:    vcFT,
				DefaultValue: `\`,
				Comment:      `col\comment'2`,
			},
		},
		Indices: []*model.IndexInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("idx_b"), Table: pmodel.NewCIStr("t_backslash"), State: model.StatePublic,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("b"), Offset: 0, Length: types.UnspecifiedLength}},
				Comment: `idx\comment'3`,
			},
		},
		Partition: &model.PartitionInfo{
			Type:   pmodel.PartitionTypeHash,
			Expr:   "`b`",
			Enable: true,
			Num:    1,
			Definitions: []model.PartitionDefinition{
				{ID: 401, Name: pmodel.NewCIStr("p0"), Comment: `part\comment'4`},
			},
		},
	}
	g.Add("sys/create_table", "create_table", mustMarshalTable(backslashTbl), "", uint64(0), "UTC", int64(0), int64(0))
	g.Add("sys/create_table", "create_table", mustMarshalTable(backslashTbl), "test", uint64(mysql.ModeANSIQuotes|mysql.ModeNoBackslashEscapes), "UTC", int64(0), int64(0))

	// Global temporary table with ON COMMIT DELETE ROWS + PlacementPolicyRef.
	gttIDFT := *types.NewFieldType(mysql.TypeLong)
	gttIDFT.AddFlag(mysql.PriKeyFlag | mysql.NotNullFlag | mysql.AutoIncrementFlag)
	gttTbl := &model.TableInfo{
		ID: 402, Name: pmodel.NewCIStr("t_gtt_create"), Charset: "utf8mb4", Collate: "utf8mb4_general_ci", State: model.StatePublic,
		PKIsHandle:    true,
		TempTableType: model.TempTableGlobal,
		AutoIncID:     42,
		PlacementPolicyRef: &model.PolicyRefInfo{
			ID:   9,
			Name: pmodel.NewCIStr("pol_gtt"),
		},
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("id"), Offset: 0, State: model.StatePublic, FieldType: gttIDFT},
			{ID: 2, Name: pmodel.NewCIStr("v"), Offset: 1, State: model.StatePublic, FieldType: vcFT, DefaultValue: "abc"},
		},
	}
	g.Add("sys/create_table", "create_table", mustMarshalTable(gttTbl), "test", uint64(0), "UTC", int64(42), int64(0))

	// Clustered composite primary key (`IsCommonHandle`) with custom `AUTO_RANDOM(5, 32)` + `PRE_SPLIT_REGIONS`.
	arBigFT := *types.NewFieldType(mysql.TypeLonglong)
	arBigFT.AddFlag(mysql.PriKeyFlag | mysql.NotNullFlag)
	arCommonTbl := &model.TableInfo{
		ID: 403, Name: pmodel.NewCIStr("t_autorand_common"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
		IsCommonHandle:      true,
		CommonHandleVersion: 1,
		AutoRandomBits:      5,
		AutoRandomRangeBits: 32,
		PreSplitRegions:     2,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("k1"), Offset: 0, State: model.StatePublic, FieldType: arBigFT},
			{ID: 2, Name: pmodel.NewCIStr("k2"), Offset: 1, State: model.StatePublic, FieldType: vcFT},
		},
		Indices: []*model.IndexInfo{
			{
				ID: 1, Name: pmodel.NewCIStr("PRIMARY"), Table: pmodel.NewCIStr("t_autorand_common"),
				State: model.StatePublic, Primary: true, Unique: true, Tp: pmodel.IndexTypeBtree,
				Columns: []*model.IndexColumn{
					{Name: pmodel.NewCIStr("k1"), Offset: 0, Length: types.UnspecifiedLength},
					{Name: pmodel.NewCIStr("k2"), Offset: 1, Length: types.UnspecifiedLength},
				},
			},
		},
	}
	g.Add("sys/create_table", "create_table", mustMarshalTable(arCommonTbl), "", uint64(0), "UTC", int64(0), int64(777))

	// 4. End-to-end ShowExec execution (SHOW CREATE {TABLE, VIEW, SEQUENCE, DATABASE}, dynamic Flen widening, 1049/1146/1347 errors).
	for _, mode := range []mysql.SQLMode{0, mysql.ModeANSIQuotes} {
		for _, c := range []struct {
			sql string
			db  string
		}{
			{"SHOW CREATE TABLE tbl_base", "test"},
			{"SHOW CREATE TABLE test.tbl_base", ""},
			{"SHOW CREATE TABLE v_alg", "test"},
			{"SHOW CREATE TABLE seq_1", "test"},
			{"SHOW CREATE TABLE nosuchtbl", "test"},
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

	// 5. ShowNextRowIDExec end-to-end execution across all allocator kinds + TempTableGlobal + error paths.
	for _, c := range []struct {
		sql  string
		db   string
		drop bool
	}{
		{"SHOW TABLE t_pk_auto NEXT_ROW_ID", "test", false},
		{"SHOW TABLE test.t_nonpk_auto NEXT_ROW_ID", "", false},
		{"SHOW TABLE t_autorand NEXT_ROW_ID", "test", false},
		{"SHOW TABLE t_seq NEXT_ROW_ID", "test", false},
		{"SHOW TABLE t_gtemp NEXT_ROW_ID", "test", false},
		{"SHOW TABLE t_bad_alloc NEXT_ROW_ID", "test", false},
		{"SHOW TABLE t_pk_auto NEXT_ROW_ID", "test", true},
		{"SHOW TABLE nosuch NEXT_ROW_ID", "test", false},
	} {
		g.Add("sys/next_row_id", "next_row_id", c.sql, c.db, c.drop)
	}

	// 6. SHOW2 catalog & metadata SHOW variants + DESC/DESCRIBE/EXPLAIN <tbl> + PERFORMANCE_SCHEMA & METRICS_SCHEMA.
	for _, c := range []struct {
		sql  string
		db   string
		mode mysql.SQLMode
		tz   string
	}{
		{"SHOW DATABASES", "test", 0, "UTC"},
		{"SHOW SCHEMAS LIKE 'performance_schema'", "", 0, "UTC"},
		{"SHOW DATABASES LIKE '%\\_schema'", "test", 0, "UTC"},
		{"SHOW DATABASES WHERE `Database` IN ('A_DB', 'test')", "test", 0, "UTC"},
		{"SHOW TABLES", "test", 0, "UTC"},
		{"SHOW TABLES", "", 0, "UTC"},
		{"SHOW TABLES FROM nosuchdb", "test", 0, "UTC"},
		{"SHOW TABLES FROM empty_db", "test", 0, "UTC"},
		{"SHOW TABLES FROM A_DB", "", 0, "UTC"},
		{"SHOW FULL TABLES", "test", 0, "UTC"},
		{"SHOW FULL TABLES FROM information_schema LIKE 'STATEMENTS\\_SUMMARY'", "", 0, "UTC"},
		{"SHOW FULL TABLES FROM performance_schema LIKE 'events_statements_summary_by_digest'", "", 0, "UTC"},
		{"SHOW FULL TABLES FROM metrics_schema LIKE 'tidb_query_duration'", "", 0, "UTC"},
		{"SHOW TABLES LIKE 't\\_%'", "test", 0, "UTC"},
		{"SHOW FULL TABLES WHERE Table_type = 'VIEW'", "test", 0, "UTC"},
		{"SHOW COLUMNS FROM t_cols", "test", 0, "UTC"},
		{"SHOW COLUMNS FROM t_cols", "test", 0, "Asia/Shanghai"},
		{"SHOW FULL COLUMNS FROM t_cols", "test", 0, "UTC"},
		{"SHOW EXTENDED COLUMNS FROM t_cols", "test", 0, "UTC"},
		{"SHOW EXTENDED FULL COLUMNS FROM t_cols LIKE '%\\_%'", "test", 0, "UTC"},
		{"SHOW FIELDS FROM t_cols WHERE `Key` IN ('PRI', 'UNI', 'MUL')", "test", 0, "UTC"},
		{"SHOW COLUMNS FROM performance_schema.setup_actors", "", 0, "UTC"},
		{"SHOW FULL COLUMNS FROM metrics_schema.tidb_query_duration", "", 0, "UTC"},
		{"SHOW COLUMNS FROM nosuchtbl", "test", 0, "UTC"},
		{"DESC t_cols", "test", 0, "UTC"},
		{"DESCRIBE test.t_cols u_code", "", 0, "UTC"},
		{"EXPLAIN t_cols ts_now3", "test", 0, "UTC"},
		{"DESC performance_schema.events_statements_summary_by_digest", "", 0, "UTC"},
		{"DESCRIBE metrics_schema.up", "", 0, "UTC"},
		{"SHOW INDEX FROM t_cols", "test", 0, "UTC"},
		{"SHOW KEYS FROM t_common", "test", 0, "UTC"},
		{"SHOW INDEXES FROM t_nonclust", "test", 0, "UTC"},
		{"SHOW INDEX FROM v_cat", "test", 0, "UTC"},
		{"SHOW INDEX FROM performance_schema.events_statements_summary_by_digest", "", 0, "UTC"},
		{"SHOW INDEX FROM t_cols WHERE Non_unique = 0", "test", 0, "UTC"},
		{"SHOW COLLATION", "test", 0, "UTC"},
		{"SHOW COLLATION LIKE 'utf8mb4%'", "test", 0, "UTC"},
		{"SHOW CHARACTER SET", "test", 0, "UTC"},
		{"SHOW CHARSET LIKE 'utf8%'", "test", 0, "UTC"},
		{"SHOW OPEN TABLES", "test", 0, "UTC"},
		{"SHOW OPEN TABLES FROM test LIKE 't%'", "", 0, "UTC"},
		{"SHOW MASTER STATUS", "test", 0, "UTC"},
		{"SHOW BINARY LOG STATUS", "test", 0, "UTC"},
		{"SHOW PRIVILEGES", "test", 0, "UTC"},
		{"SHOW BUILTINS", "test", 0, "UTC"},
	} {
		g.Add("sys/exec_catalog", "exec_catalog", c.sql, c.db, uint64(c.mode), c.tz)
	}

	// 7. D06.6 METRICS_SCHEMA & PERFORMANCE_SCHEMA table registry + MetricTableDef.GenPromQL / GenLabelConditionValues.
	for _, c := range []struct {
		name     string
		dur      int64
		labels   map[string][]string
		quantile float64
	}{
		{"tidb_query_duration", 60, nil, 0},
		{"tidb_query_duration", 120, map[string][]string{"instance": {"127.0.0.1:10080"}}, 0.99},
		{"tidb_query_duration", 30, map[string][]string{"instance": {"10.0.0.2:10080", "10.0.0.1:10080"}, "sql_type": {"Select", "Insert"}}, 0.95},
		{"tidb_query_duration", 60, map[string][]string{"sql_type": {}, "unknown_lbl": {"x"}}, 0.5},
		{"up", 15, map[string][]string{"instance": {"127.0.0.1:4000"}, "job": {"tidb"}}, 0},
		{"up", 60, map[string][]string{"job": {"tikv", "tidb", "pd"}}, 0},
		{"tidb_qps", 60, map[string][]string{"type": {"Query"}, "result": {"OK", "Error"}}, 0},
		{"tidb_ops_statement", 300, map[string][]string{"instance": {"n1"}}, 0},
		{"tidb_failed_query_opm", 60, nil, 0},
		{"tidb_slow_query_duration", 60, map[string][]string{"instance": {"n1", "n2"}}, 0.999},
		{"tidb_connection_count", 60, nil, 0},
		{"tidb_heap_size", 60, map[string][]string{"instance": {"n1"}}, 0},
		{"tidb_goroutines_count", 60, nil, 0},
		{"tikv_grpc_msg_duration", 60, map[string][]string{"type": {"kv_get", "kv_scan"}}, 0.99},
		{"tikv_cop_request_durations", 90, map[string][]string{"req": {"select"}}, 0.9},
		{"tikv_engine_size", 60, map[string][]string{"db": {"kv", "raft"}, "type": {"default"}}, 0},
		{"tikv_thread_cpu", 60, map[string][]string{"name": {"cop_normal0", "cop_high0"}}, 0},
		{"pd_scheduler_store_status", 60, map[string][]string{"address": {"127.0.0.1:20160"}, "type": {"leader_count"}}, 0},
		{"pd_tso_wait_duration", 60, nil, 0.99},
		{"pd_region_health", 60, map[string][]string{"type": {"extra-peer-region-count", "miss-peer-region-count"}}, 0},
		{"node_cpu_usage", 60, map[string][]string{"mode": {"user", "system"}}, 0},
		{"node_memory_usage", 60, nil, 0},
		{"events_statements_summary_by_digest", 60, nil, 0},
		{"setup_actors", 60, nil, 0},
		{"TIDB_QUERY_DURATION", 60, nil, 0},
		{"no_such_metric_table", 60, nil, 0},
	} {
		g.Add("sys/metrics_def", "metrics_def", c.name, c.dur, c.labels, c.quantile)
	}

	// 8. SHOW3 SHOW [GLOBAL|SESSION] BINDINGS + visibleChecker privilege & table-existence filtering + LIKE/WHERE + sql_select_limit.
	for _, c := range []struct {
		sql      string
		db       string
		privMode string
		limit    uint64
	}{
		{"SHOW GLOBAL BINDINGS", "test", "root", 0},
		{"SHOW GLOBAL BINDINGS", "", "root", 0},
		{"SHOW GLOBAL BINDINGS", "test", "limited", 0},
		{"SHOW GLOBAL BINDINGS", "", "limited", 0},
		{"SHOW GLOBAL BINDINGS", "test", "none", 0},
		{"SHOW GLOBAL BINDINGS", "test", "empty", 0},
		{"SHOW GLOBAL BINDINGS", "test", "bad_sql", 0},
		{"SHOW GLOBAL BINDINGS", "test", "multi_sql", 0},
		{"SHOW GLOBAL BINDINGS LIKE '%t_pub%'", "test", "root", 0},
		{"SHOW GLOBAL BINDINGS LIKE '%t_secret%'", "test", "root", 0},
		{"SHOW GLOBAL BINDINGS LIKE '%t_secret%'", "test", "limited", 0},
		{"SHOW GLOBAL BINDINGS WHERE Status = 'disabled'", "test", "root", 0},
		{"SHOW GLOBAL BINDINGS WHERE Status = 'disabled'", "test", "limited", 0},
		{"SHOW GLOBAL BINDINGS WHERE Default_db = 'other_db'", "test", "limited", 0},
		{"SHOW GLOBAL BINDINGS WHERE Source = 'capture'", "test", "root", 0},
		{"SHOW GLOBAL BINDINGS WHERE Source = 'capture'", "test", "limited", 0},
		{"SHOW GLOBAL BINDINGS WHERE Sql_digest = ''", "test", "root", 0},
		{"SHOW GLOBAL BINDINGS WHERE Sql_digest = ''", "test", "limited", 0},
		{"SHOW GLOBAL BINDINGS WHERE Charset = 'latin1'", "test", "limited", 0},
		{"SHOW GLOBAL BINDINGS", "test", "root", 3},
		{"SHOW GLOBAL BINDINGS", "test", "limited", 2},
		{"SHOW BINDINGS", "test", "root", 0},
		{"SHOW SESSION BINDINGS", "test", "limited", 0},
		{"SHOW BINDINGS WHERE Default_db = 'test'", "test", "root", 0},
		{"SHOW SESSION BINDINGS LIKE 'select%'", "", "limited", 0},
	} {
		g.Add("sys/exec_bindings", "exec_bindings", c.sql, c.db, c.privMode, c.limit)
	}

	// 9. SHOW4 SHOW STATS_{LOCKED, HISTOGRAMS, BUCKETS, TOPN} across dynamic/static partition prune, timezones, WHERE/LIKE, and privileges.
	for _, c := range []struct {
		sql       string
		pruneMode string
		tz        string
		privMode  string
	}{
		{"SHOW STATS_LOCKED", "dynamic", "UTC", "root"},
		{"SHOW STATS_LOCKED", "static", "UTC", "root"},
		{"SHOW STATS_LOCKED WHERE Db_name = 'stats_db'", "dynamic", "UTC", "root"},
		{"SHOW STATS_LOCKED WHERE Partition_name = 'global'", "dynamic", "UTC", "root"},
		{"SHOW STATS_LOCKED WHERE Partition_name = 'global'", "static", "UTC", "root"},
		{"SHOW STATS_LOCKED LIKE 'stats\\_%'", "dynamic", "UTC", "root"},
		{"SHOW STATS_LOCKED", "dynamic", "UTC", "denied"},
		{"SHOW STATS_HISTOGRAMS", "dynamic", "UTC", "root"},
		{"SHOW STATS_HISTOGRAMS", "static", "UTC", "root"},
		{"SHOW STATS_HISTOGRAMS WHERE Db_name = 'stats_db' AND Table_name = 't_plain'", "dynamic", "UTC", "root"},
		{"SHOW STATS_HISTOGRAMS WHERE Load_status = 'allEvicted'", "dynamic", "UTC", "root"},
		{"SHOW STATS_HISTOGRAMS WHERE Is_index = 1", "dynamic", "UTC", "root"},
		{"SHOW STATS_HISTOGRAMS LIKE 'other\\_%'", "dynamic", "UTC", "root"},
		{"SHOW STATS_HISTOGRAMS", "dynamic", "UTC", "denied"},
		{"SHOW STATS_BUCKETS", "dynamic", "UTC", "root"},
		{"SHOW STATS_BUCKETS", "dynamic", "Asia/Shanghai", "root"},
		{"SHOW STATS_BUCKETS", "static", "UTC", "root"},
		{"SHOW STATS_BUCKETS WHERE Table_name = 't_plain' AND Is_index = 1", "dynamic", "Asia/Shanghai", "root"},
		{"SHOW STATS_BUCKETS WHERE Db_name = 'other_stats_db'", "dynamic", "UTC", "root"},
		{"SHOW STATS_BUCKETS", "dynamic", "UTC", "denied"},
		{"SHOW STATS_TOPN", "dynamic", "UTC", "root"},
		{"SHOW STATS_TOPN", "dynamic", "Asia/Shanghai", "root"},
		{"SHOW STATS_TOPN", "static", "UTC", "root"},
		{"SHOW STATS_TOPN WHERE Table_name = 't_plain' AND Column_name = 'idx_b_dt'", "dynamic", "Asia/Shanghai", "root"},
		{"SHOW STATS_TOPN WHERE Db_name = 'other_stats_db'", "dynamic", "UTC", "root"},
		{"SHOW STATS_TOPN", "dynamic", "UTC", "denied"},
	} {
		g.Add("sys/exec_stats", "exec_stats", c.sql, c.pruneMode, c.tz, c.privMode)
	}

	// 10. SHOW5 SHOW GRANTS [FOR user [USING role, ...]] across global/db/table/column/role/dynamic grants,
	// CURRENT_USER(), ANSI_QUOTES, LIKE/WHERE/LIMIT, and 1044/1141/3530 errors.
	for _, c := range []struct {
		sql, loginUser, loginHost, authUser, authHost, activeRoles string
		ansi                                                       bool
	}{
		// Root / ALL PRIVILEGES user.
		{"SHOW GRANTS", "root", "127.0.0.1", "root", "%", "", false},
		{"SHOW GRANTS FOR CURRENT_USER", "root", "127.0.0.1", "root", "%", "", false},
		{"SHOW GRANTS FOR CURRENT_USER()", "root", "127.0.0.1", "root", "%", "", false},
		// Partial user u1@localhost with/without active roles and ANSI_QUOTES.
		{"SHOW GRANTS", "u1", "localhost", "u1", "localhost", "", false},
		{"SHOW GRANTS", "u1", "localhost", "u1", "localhost", "r1@%", false},
		{"SHOW GRANTS", "u1", "localhost", "u1", "localhost", "r1@%", true},
		{"SHOW GRANTS FOR CURRENT_USER()", "u1", "localhost", "u1", "localhost", "r1@%", false},
		{"SHOW GRANTS FOR CURRENT_USER() USING r2@localhost", "u1", "localhost", "u1", "localhost", "r1@%", false},
		{"SHOW GRANTS FOR 'u1'@'localhost'", "root", "%", "root", "%", "", false},
		{"SHOW GRANTS FOR u1@'LOCALHOST' USING 'r1'@'%'", "root", "%", "root", "%", "", false},
		{"SHOW GRANTS FOR u1@'LOCALHOST' USING 'r1'@'%', 'r2'@'localhost'", "root", "%", "root", "%", "", true},
		// LIKE / WHERE / LIMIT filters on SHOW GRANTS output column.
		{"SHOW GRANTS LIKE '%db`1%'", "u1", "localhost", "u1", "localhost", "r1@%", false},
		{"SHOW GRANTS WHERE `Grants for User` LIKE '%WITH GRANT OPTION'", "u1", "localhost", "u1", "localhost", "r1@%", false},
		{"SHOW GRANTS FOR 'u1'@'localhost' WHERE `Grants for u1@localhost` LIKE '%SELECT%' LIMIT 2", "root", "%", "root", "%", "", false},
		// Login host != matched auth host (`127.0.0.1` vs `%`) -> column name uses auth identity (`u_usage@%`).
		{"SHOW GRANTS", "u_usage", "127.0.0.1", "u_usage", "%", "", false},
		{"SHOW GRANTS FOR CURRENT_USER()", "u_usage", "127.0.0.1", "u_usage", "%", "", false},
		{"SHOW GRANTS FOR u_usage", "root", "%", "root", "%", "", false},
		{"SHOW GRANTS FOR u_usage_go", "root", "%", "root", "%", "", false},
		// Special username containing `@` (`'aa@bb'@'%'`) and ALL-privileges user `u_all`.
		{"SHOW GRANTS FOR 'aa@bb'", "root", "%", "root", "%", "", false},
		{"SHOW GRANTS FOR u_all", "root", "%", "root", "%", "", false},
		// User absent from `mysql.user` (`u_db_only`) vs user in `mysql.user` with different host (`u1`@`%`) vs completely absent (`nobody`).
		{"SHOW GRANTS FOR u_db_only", "root", "%", "root", "%", "", false},
		{"SHOW GRANTS FOR 'u1'@'%'", "root", "%", "root", "%", "", false},
		{"SHOW GRANTS FOR nobody", "root", "%", "root", "%", "", false},
		// Privilege check on inspecting another user (1044 unless self or SELECT on mysql.* via user/active role).
		{"SHOW GRANTS FOR 'u_usage'@'%'", "u_usage", "127.0.0.1", "u_usage", "%", "", false},
		{"SHOW GRANTS FOR 'root'@'%'", "u_usage", "127.0.0.1", "u_usage", "%", "", false},
		{"SHOW GRANTS FOR 'root'@'%'", "u_usage", "127.0.0.1", "u_usage", "%", "r_mysql_sel@%", false},
		// USING role validation: ungranted role -> 3530; transitive-only role (`r_sub`) -> 3530.
		{"SHOW GRANTS FOR 'u1'@'localhost' USING notgranted", "root", "%", "root", "%", "", false},
		{"SHOW GRANTS FOR 'u1'@'localhost' USING r_sub", "root", "%", "root", "%", "", false},
	} {
		g.Add("sys/exec_grants", "exec_grants", c.sql, c.loginUser, c.loginHost, c.authUser, c.authHost, c.activeRoles, c.ansi)
	}
}

type mockStatsLock struct {
	statstypes.StatsLock
	locked map[int64]struct{}
}

func (m *mockStatsLock) GetLockedTables(tableIDs ...int64) (map[int64]struct{}, error) {
	out := make(map[int64]struct{}, len(m.locked))
	for _, tid := range tableIDs {
		if _, ok := m.locked[tid]; ok {
			out[tid] = struct{}{}
		}
	}
	return out, nil
}

func setMockDomainStatsHandle(do *domain.Domain, h *statshandle.Handle) {
	f := reflect.ValueOf(do).Elem().FieldByName("statsHandle")
	ap := (*atomic.Pointer[statshandle.Handle])(unsafe.Pointer(f.UnsafeAddr()))
	ap.Store(h)
}

func showEncodeStatsKey(datums ...types.Datum) []byte {
	sc := types.DefaultStmtNoWarningContext
	enc, err := codec.EncodeKey(time.UTC, nil, datums...)
	if err != nil {
		panic(err)
	}
	_ = sc
	return slices.Clip(enc)
}

func showMustStatsDec(s string) *types.MyDecimal {
	d := new(types.MyDecimal)
	if err := d.FromString([]byte(s)); err != nil {
		panic(err)
	}
	return d
}

func showMustStatsTime(s string, tp byte) types.Time {
	t, err := types.ParseTime(types.DefaultStmtNoWarningContext, s, tp, 0)
	if err != nil {
		panic(err)
	}
	return t
}

func showStatsFixture() (infoschema.InfoSchema, *statshandle.Handle) {
	ftInt := *types.NewFieldType(mysql.TypeLong)
	ftInt.SetFlen(11)
	ftInt.SetCharset("binary")
	ftInt.SetCollate("binary")

	ftVc := *types.NewFieldType(mysql.TypeVarchar)
	ftVc.SetFlen(32)
	ftVc.SetCharset("utf8mb4")
	ftVc.SetCollate("utf8mb4_bin")

	ftTs := *types.NewFieldType(mysql.TypeTimestamp)
	ftTs.SetFlen(19)
	ftTs.SetDecimal(0)
	ftTs.SetCharset("binary")
	ftTs.SetCollate("binary")

	ftDec := *types.NewFieldType(mysql.TypeNewDecimal)
	ftDec.SetFlen(10)
	ftDec.SetDecimal(2)
	ftDec.SetCharset("binary")
	ftDec.SetCollate("binary")

	ftBlob := *types.NewFieldType(mysql.TypeBlob)

	colA := &model.ColumnInfo{ID: 1, Name: pmodel.NewCIStr("a"), Offset: 0, State: model.StatePublic, FieldType: ftInt}
	colB := &model.ColumnInfo{ID: 2, Name: pmodel.NewCIStr("b"), Offset: 1, State: model.StatePublic, FieldType: ftVc}
	colDt := &model.ColumnInfo{ID: 3, Name: pmodel.NewCIStr("dt"), Offset: 2, State: model.StatePublic, FieldType: ftTs}
	colEv := &model.ColumnInfo{ID: 4, Name: pmodel.NewCIStr("ev_col"), Offset: 3, State: model.StatePublic, FieldType: ftInt}
	colUninit := &model.ColumnInfo{ID: 5, Name: pmodel.NewCIStr("uninit_col"), Offset: 4, State: model.StatePublic, FieldType: ftInt}

	idxA := &model.IndexInfo{
		ID:    1,
		Name:  pmodel.NewCIStr("idx_a"),
		Table: pmodel.NewCIStr("t_plain"),
		State: model.StatePublic,
		Tp:    pmodel.IndexTypeBtree,
		Columns: []*model.IndexColumn{
			{Name: pmodel.NewCIStr("a"), Offset: 0, Length: types.UnspecifiedLength},
		},
	}
	idxBDt := &model.IndexInfo{
		ID:    2,
		Name:  pmodel.NewCIStr("idx_b_dt"),
		Table: pmodel.NewCIStr("t_plain"),
		State: model.StatePublic,
		Tp:    pmodel.IndexTypeBtree,
		Columns: []*model.IndexColumn{
			{Name: pmodel.NewCIStr("b"), Offset: 1, Length: types.UnspecifiedLength},
			{Name: pmodel.NewCIStr("dt"), Offset: 2, Length: types.UnspecifiedLength},
		},
	}

	tPlain := &model.TableInfo{
		ID:      801,
		Name:    pmodel.NewCIStr("t_plain"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_bin",
		State:   model.StatePublic,
		Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{colA, colB, colDt, colEv, colUninit},
		Indices: []*model.IndexInfo{idxA, idxBDt},
	}

	colP := &model.ColumnInfo{ID: 1, Name: pmodel.NewCIStr("p"), Offset: 0, State: model.StatePublic, FieldType: ftInt}
	tPart := &model.TableInfo{
		ID:      802,
		Name:    pmodel.NewCIStr("t_part"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_bin",
		State:   model.StatePublic,
		Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{colP},
		Partition: &model.PartitionInfo{
			Type:   pmodel.PartitionTypeHash,
			Expr:   "`p`",
			Enable: true,
			Num:    2,
			Definitions: []model.PartitionDefinition{
				{ID: 803, Name: pmodel.NewCIStr("p0")},
				{ID: 804, Name: pmodel.NewCIStr("p1")},
			},
		},
	}

	tUnanal := &model.TableInfo{
		ID:      805,
		Name:    pmodel.NewCIStr("t_unanal"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_bin",
		State:   model.StatePublic,
		Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("x"), Offset: 0, State: model.StatePublic, FieldType: ftInt},
		},
	}

	colD := &model.ColumnInfo{ID: 1, Name: pmodel.NewCIStr("d"), Offset: 0, State: model.StatePublic, FieldType: ftDec}
	idxD := &model.IndexInfo{
		ID:    1,
		Name:  pmodel.NewCIStr("idx_d"),
		Table: pmodel.NewCIStr("t_dec"),
		State: model.StatePublic,
		Tp:    pmodel.IndexTypeBtree,
		Columns: []*model.IndexColumn{
			{Name: pmodel.NewCIStr("d"), Offset: 0, Length: types.UnspecifiedLength},
		},
	}
	tDec := &model.TableInfo{
		ID:      806,
		Name:    pmodel.NewCIStr("t_dec"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_bin",
		State:   model.StatePublic,
		Version: model.CurrLatestTableInfoVersion,
		Columns: []*model.ColumnInfo{colD},
		Indices: []*model.IndexInfo{idxD},
	}

	dbStats := &model.DBInfo{
		ID: 1, Name: pmodel.NewCIStr("stats_db"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbStats.Deprecated.Tables = []*model.TableInfo{tPlain, tPart, tUnanal}

	dbOther := &model.DBInfo{
		ID: 2, Name: pmodel.NewCIStr("other_stats_db"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbOther.Deprecated.Tables = []*model.TableInfo{tDec}

	mkMysqlSysTbl := func(id int64, name string) *model.TableInfo {
		return &model.TableInfo{
			ID:      id,
			Name:    pmodel.NewCIStr(name),
			Charset: "utf8mb4",
			Collate: "utf8mb4_bin",
			State:   model.StatePublic,
			Version: model.CurrLatestTableInfoVersion,
			Columns: []*model.ColumnInfo{
				{ID: 1, Name: pmodel.NewCIStr("table_id"), Offset: 0, State: model.StatePublic, FieldType: ftInt},
			},
		}
	}
	mysqlTables := []*model.TableInfo{
		mkMysqlSysTbl(807, "stats_table_locked"),
		mkMysqlSysTbl(808, "stats_histograms"),
		mkMysqlSysTbl(809, "stats_buckets"),
	}
	dbMysql := &model.DBInfo{
		ID: 3, Name: pmodel.NewCIStr("mysql"), Charset: "utf8mb4", Collate: "utf8mb4_bin", State: model.StatePublic,
	}
	dbMysql.Deprecated.Tables = mysqlTables

	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), false)
	if err := b.InitWithDBInfos([]*model.DBInfo{dbStats, dbOther, dbMysql}, nil, nil, 1); err != nil {
		panic(err)
	}
	is := b.Build(1)

	// Fixed non-DST timestamps: 2026-03-04 05:10:00Z = 1772601000s; 05:11:00Z = 1772601060s.
	const ver1 = uint64(1772601000_000) << 18
	const ver2 = uint64(1772601060_000) << 18

	// --- Build stats for t_plain (801) ---
	stPlain := &statistics.Table{
		HistColl: *statistics.NewHistColl(801, false, 10, 2, 5, 2),
		Version:  ver2,
	}
	stPlain.StatsVer = statistics.Version2

	hgA := statistics.NewHistogram(1, 5, 1, ver1, &ftInt, 2, 40)
	hgA.Correlation = 0.75
	d10, d20 := types.NewIntDatum(10), types.NewIntDatum(20)
	d30, d50 := types.NewIntDatum(30), types.NewIntDatum(50)
	hgA.AppendBucketWithNDV(&d10, &d20, 3, 1, 2)
	hgA.AppendBucketWithNDV(&d30, &d50, 6, 2, 3)
	topNA := statistics.NewTopN(2)
	topNA.AppendTopN(showEncodeStatsKey(types.NewIntDatum(1)), 5)
	topNA.AppendTopN(showEncodeStatsKey(types.NewIntDatum(2)), 4)
	cmsA := statistics.NewCMSketch(2, 8)
	stPlain.SetCol(1, &statistics.Column{
		PhysicalID:        801,
		Histogram:         *hgA,
		Info:              colA,
		CMSketch:          cmsA,
		TopN:              topNA,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
	})

	hgB := statistics.NewHistogram(2, 4, 0, ver2, &ftVc, 2, 28)
	hgB.Correlation = -0.25
	dAlpha, dDelta := types.NewBytesDatum([]byte("alpha")), types.NewBytesDatum([]byte("delta"))
	dEcho, dOmega := types.NewBytesDatum([]byte("echo")), types.NewBytesDatum([]byte("omega"))
	hgB.AppendBucketWithNDV(&dAlpha, &dDelta, 2, 1, 2)
	hgB.AppendBucketWithNDV(&dEcho, &dOmega, 4, 1, 2)
	topNB := statistics.NewTopN(2)
	topNB.AppendTopN(showEncodeStatsKey(types.NewStringDatum("beta")), 7)
	topNB.AppendTopN(showEncodeStatsKey(types.NewStringDatum("gamma")), 3)
	stPlain.SetCol(2, &statistics.Column{
		PhysicalID:        801,
		Histogram:         *hgB,
		Info:              colB,
		TopN:              topNB,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
	})

	ts05 := showMustStatsTime("2026-03-04 05:00:00", mysql.TypeTimestamp)
	ts0530 := showMustStatsTime("2026-03-04 05:30:00", mysql.TypeTimestamp)
	ts06 := showMustStatsTime("2026-03-04 06:00:00", mysql.TypeTimestamp)
	hgDt := statistics.NewHistogram(3, 2, 0, ver1, &ftTs, 1, 16)
	hgDt.Correlation = 1.0
	dTs05, dTs06 := types.NewTimeDatum(ts05), types.NewTimeDatum(ts06)
	hgDt.AppendBucketWithNDV(&dTs05, &dTs06, 2, 1, 2)
	topNDt := statistics.NewTopN(1)
	topNDt.AppendTopN(showEncodeStatsKey(types.NewTimeDatum(ts0530)), 8)
	stPlain.SetCol(3, &statistics.Column{
		PhysicalID:        801,
		Histogram:         *hgDt,
		Info:              colDt,
		TopN:              topNDt,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
	})

	hgEv := statistics.NewHistogram(4, 9, 2, ver1, &ftInt, 0, 72)
	stPlain.SetCol(4, &statistics.Column{
		PhysicalID:        801,
		Histogram:         *hgEv,
		Info:              colEv,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsAllEvictedStatus(),
	})

	hgUninit := statistics.NewHistogram(5, 0, 0, 0, &ftInt, 0, 0)
	stPlain.SetCol(5, &statistics.Column{
		PhysicalID: 801,
		Histogram:  *hgUninit,
		Info:       colUninit,
	})

	hgIdxA := statistics.NewHistogram(1, 5, 1, ver1, &ftBlob, 1, 0)
	dEnc10 := types.NewBytesDatum(showEncodeStatsKey(types.NewIntDatum(10)))
	dEnc50 := types.NewBytesDatum(showEncodeStatsKey(types.NewIntDatum(50)))
	hgIdxA.AppendBucketWithNDV(&dEnc10, &dEnc50, 6, 2, 4)
	topNIdxA := statistics.NewTopN(2)
	topNIdxA.AppendTopN(showEncodeStatsKey(types.NewIntDatum(1)), 5)
	topNIdxA.AppendTopN(showEncodeStatsKey(types.NewIntDatum(2)), 4)
	stPlain.SetIdx(1, &statistics.Index{
		PhysicalID:        801,
		Histogram:         *hgIdxA,
		Info:              idxA,
		CMSketch:          statistics.NewCMSketch(2, 4),
		TopN:              topNIdxA,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
	})

	hgIdxBDt := statistics.NewHistogram(2, 3, 0, ver2, &ftBlob, 1, 0)
	dEncLo := types.NewBytesDatum(showEncodeStatsKey(types.NewStringDatum("alpha"), types.NewTimeDatum(ts05)))
	dEncHi := types.NewBytesDatum(showEncodeStatsKey(types.NewStringDatum("omega"), types.NewTimeDatum(ts06)))
	hgIdxBDt.AppendBucketWithNDV(&dEncLo, &dEncHi, 4, 1, 3)
	topNIdxBDt := statistics.NewTopN(1)
	topNIdxBDt.AppendTopN(showEncodeStatsKey(types.NewStringDatum("beta"), types.NewTimeDatum(ts0530)), 7)
	stPlain.SetIdx(2, &statistics.Index{
		PhysicalID:        801,
		Histogram:         *hgIdxBDt,
		Info:              idxBDt,
		TopN:              topNIdxBDt,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
	})

	// --- Build stats for t_part: global (802), p0 (803), p1 pseudo (804) ---
	mkPartStats := func(pid, count, ndv, hiVal int64, topCnt uint64) *statistics.Table {
		st := &statistics.Table{
			HistColl: *statistics.NewHistColl(pid, false, count, 0, 1, 0),
			Version:  ver1,
		}
		st.StatsVer = statistics.Version2
		hg := statistics.NewHistogram(1, ndv, 0, ver1, &ftInt, 1, count*8)
		hg.Correlation = 0.5
		dLo, dHi := types.NewIntDatum(1), types.NewIntDatum(hiVal)
		hg.AppendBucketWithNDV(&dLo, &dHi, count-int64(topCnt), 1, ndv-1)
		tn := statistics.NewTopN(1)
		tn.AppendTopN(showEncodeStatsKey(types.NewIntDatum(1)), topCnt)
		st.SetCol(1, &statistics.Column{
			PhysicalID:        pid,
			Histogram:         *hg,
			Info:              colP,
			TopN:              tn,
			StatsVer:          statistics.Version2,
			StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
		})
		return st
	}
	stPartGlobal := mkPartStats(802, 8, 4, 4, 3)
	stPartP0 := mkPartStats(803, 5, 2, 2, 2)
	stPartP1Pseudo := statistics.PseudoTable(tPart, false, true)
	stPartP1Pseudo.PhysicalID = 804

	stUnanalPseudo := statistics.PseudoTable(tUnanal, false, true)
	stUnanalPseudo.PhysicalID = 805

	// --- Build stats for other_stats_db.t_dec (806) ---
	stDec := &statistics.Table{
		HistColl: *statistics.NewHistColl(806, false, 6, 0, 1, 1),
		Version:  ver2,
	}
	stDec.StatsVer = statistics.Version2
	decLo := types.NewDecimalDatum(showMustStatsDec("12.34"))
	decHi := types.NewDecimalDatum(showMustStatsDec("56.78"))
	decTop := types.NewDecimalDatum(showMustStatsDec("99.95"))
	hgDec := statistics.NewHistogram(1, 3, 0, ver2, &ftDec, 1, 36)
	hgDec.Correlation = 0.125
	hgDec.AppendBucketWithNDV(&decLo, &decHi, 2, 1, 2)
	tnDec := statistics.NewTopN(1)
	tnDec.AppendTopN(showEncodeStatsKey(decTop), 4)
	stDec.SetCol(1, &statistics.Column{
		PhysicalID:        806,
		Histogram:         *hgDec,
		Info:              colD,
		TopN:              tnDec,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
	})
	hgIdxDec := statistics.NewHistogram(1, 3, 0, ver2, &ftBlob, 1, 0)
	dEncDecLo := types.NewBytesDatum(showEncodeStatsKey(decLo))
	dEncDecHi := types.NewBytesDatum(showEncodeStatsKey(decHi))
	hgIdxDec.AppendBucketWithNDV(&dEncDecLo, &dEncDecHi, 2, 1, 2)
	tnIdxDec := statistics.NewTopN(1)
	tnIdxDec.AppendTopN(showEncodeStatsKey(decTop), 4)
	stDec.SetIdx(1, &statistics.Index{
		PhysicalID:        806,
		Histogram:         *hgIdxDec,
		Info:              idxD,
		TopN:              tnIdxDec,
		StatsVer:          statistics.Version2,
		StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
	})

	updatedTables := []*statistics.Table{stPlain, stPartGlobal, stPartP0, stPartP1Pseudo, stUnanalPseudo, stDec}
	for _, sysTbl := range mysqlTables {
		ps := statistics.PseudoTable(sysTbl, false, true)
		ps.PhysicalID = sysTbl.ID
		updatedTables = append(updatedTables, ps)
	}
	sc, err := statscache.NewStatsCacheImplForTest()
	if err != nil {
		panic(err)
	}
	sc.UpdateStatsCache(statstypes.CacheUpdate{
		Updated: updatedTables,
	})
	h := &statshandle.Handle{
		StatsCache: sc,
		StatsLock: &mockStatsLock{
			locked: map[int64]struct{}{
				801:    {},
				802:    {},
				803:    {},
				805:    {},
				999999: {},
			},
		},
	}
	return is, h
}

func showExecStats(sql, pruneMode, tz, privMode string) (any, error) {
	sctx := showNewCtx("stats_db", 0, math.MaxUint64)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, err
	}
	sctx.GetSessionVars().TimeZone = loc
	sctx.GetSessionVars().StmtCtx.SetTimeZone(loc)
	sctx.GetSessionVars().PartitionPruneMode.Store(pruneMode)

	is, h := showStatsFixture()
	do := domain.NewMockDomain()
	do.InfoCache().Reset(1)
	do.InfoCache().Insert(is, 1)
	setMockDomainStatsHandle(do, h)
	sctx.BindDomain(do)

	var privMgr privilege.Manager
	if privMode == "denied" {
		sctx.GetSessionVars().User = &auth.UserIdentity{
			Username:     "u1",
			Hostname:     "%",
			AuthUsername: "u1",
			AuthHostname: "%",
		}
		privMgr = &mockBindPrivMgr{allowed: map[string]bool{}}
		privilege.BindPrivilegeManager(sctx, privMgr)
	}

	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return showErrOut(err), nil
	}
	stmt = core.TryAddExtraLimit(sctx, stmt)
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
	if privMgr != nil {
		if pErr := core.CheckPrivilege(sctx.GetSessionVars().ActiveRoles, privMgr, builder.GetVisitInfo()); pErr != nil {
			return showErrOut(pErr), nil
		}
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
		if bErr := beBuilderErr(eb); bErr != nil {
			return showErrOut(bErr), nil
		}
		return nil, fmt.Errorf("exec_stats: nil executor without error for %s", sql)
	}
	ctx := context.Background()
	if err := e.Open(ctx); err != nil {
		return showErrOut(err), nil
	}
	chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 64)
	type rowWithKey struct {
		key  string
		vals []any
	}
	var collected []rowWithKey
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
			for c, col := range e.Schema().Columns {
				if r.IsNull(c) {
					vals = append(vals, nil)
					continue
				}
				switch col.RetType.GetType() {
				case mysql.TypeTiny, mysql.TypeShort, mysql.TypeInt24, mysql.TypeLong, mysql.TypeLonglong:
					if mysql.HasUnsignedFlag(col.RetType.GetFlag()) {
						vals = append(vals, r.GetUint64(c))
					} else {
						vals = append(vals, r.GetInt64(c))
					}
				case mysql.TypeDouble:
					vals = append(vals, r.GetFloat64(c))
				case mysql.TypeFloat:
					vals = append(vals, float64(r.GetFloat32(c)))
				case mysql.TypeDatetime, mysql.TypeTimestamp, mysql.TypeDate:
					// Normalize process-local Update_time (`versionToTime` uses `time.Local`)
					// back to UTC so vectors replay deterministically on hosts in any TZ.
					gt, gErr := r.GetTime(c).GoTime(time.Local)
					if gErr != nil {
						_ = e.Close()
						return nil, gErr
					}
					vals = append(vals, vec.GoString(gt.UTC().Format("2006-01-02 15:04:05")))
				default:
					vals = append(vals, vec.GoString(r.GetString(c)))
				}
			}
			kb, _ := json.Marshal(vals)
			collected = append(collected, rowWithKey{key: string(kb), vals: vals})
		}
	}
	if err := e.Close(); err != nil {
		return showErrOut(err), nil
	}
	sort.Slice(collected, func(i, j int) bool {
		return collected[i].key < collected[j].key
	})
	rows := make([]any, 0, len(collected))
	for _, item := range collected {
		rows = append(rows, item.vals)
	}
	names := lp.OutputNames()
	cols := make([]any, 0, e.Schema().Len())
	for i, col := range e.Schema().Columns {
		cols = append(cols, []any{names[i].ColName.O, int(col.RetType.GetType()), col.RetType.GetFlen()})
	}
	return map[string]any{"cols": cols, "rows": rows}, nil
}

type showPrivMockRS struct {
	fields []*resolve.ResultField
	fts    []*types.FieldType
	chk    *chunk.Chunk
	done   bool
}

func (r *showPrivMockRS) Fields() []*resolve.ResultField { return r.fields }
func (r *showPrivMockRS) NewChunk(chunk.Allocator) *chunk.Chunk {
	return chunk.NewChunkWithCapacity(r.fts, 32)
}
func (r *showPrivMockRS) Next(_ context.Context, req *chunk.Chunk) error {
	req.Reset()
	if r.done || r.chk == nil || r.chk.NumRows() == 0 {
		return nil
	}
	r.done = true
	req.Append(r.chk, 0, r.chk.NumRows())
	return nil
}
func (r *showPrivMockRS) Close() error { return nil }

type showPrivMockSQLExec struct {
	tables map[string]*showPrivMockRS
}

func (m *showPrivMockSQLExec) Execute(context.Context, string) ([]sqlexec.RecordSet, error) {
	return nil, errors.New("unused")
}
func (m *showPrivMockSQLExec) ExecuteStmt(context.Context, ast.StmtNode) (sqlexec.RecordSet, error) {
	return nil, errors.New("unused")
}
func (m *showPrivMockSQLExec) ExecuteInternal(_ context.Context, sql string, _ ...any) (sqlexec.RecordSet, error) {
	for tbl, rs := range m.tables {
		if strings.Contains(sql, "FROM "+tbl) {
			cp := *rs
			cp.done = false
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("unexpected privilege load sql: %s", sql)
}

func showPrivRF(colName string, tp byte) (*resolve.ResultField, *types.FieldType) {
	ft := types.NewFieldType(tp)
	col := &model.ColumnInfo{
		Name:      pmodel.NewCIStr(colName),
		FieldType: *ft,
	}
	rf := &resolve.ResultField{
		Column:       col,
		ColumnAsName: pmodel.NewCIStr(colName),
	}
	return rf, ft
}

func showPrivSetStr(priv mysql.PrivilegeType, list []mysql.PrivilegeType) string {
	var parts []string
	for _, p := range list {
		if priv&p > 0 {
			parts = append(parts, mysql.Priv2SetStr[p])
		}
	}
	if priv&mysql.GrantPriv > 0 && !slices.Contains(list, mysql.GrantPriv) {
		parts = append(parts, mysql.Priv2SetStr[mysql.GrantPriv])
	}
	return strings.Join(parts, ",")
}

func showBuildGrantsPrivHandle() (*privileges.Handle, error) {
	// 1) mysql.user
	userPrivList := append(slices.Clone(mysql.AllGlobalPrivs), mysql.GrantPriv)
	userFields := make([]*resolve.ResultField, 0, 2+len(userPrivList))
	userFTs := make([]*types.FieldType, 0, 2+len(userPrivList))
	for _, n := range []string{"Host", "User"} {
		rf, ft := showPrivRF(n, mysql.TypeVarchar)
		userFields, userFTs = append(userFields, rf), append(userFTs, ft)
	}
	for _, p := range userPrivList {
		rf, ft := showPrivRF(mysql.Priv2UserCol[p], mysql.TypeEnum)
		userFields, userFTs = append(userFields, rf), append(userFTs, ft)
	}
	userChk := chunk.NewChunkWithCapacity(userFTs, 16)
	addUserRow := func(host, user string, priv mysql.PrivilegeType) {
		userChk.AppendString(0, host)
		userChk.AppendString(1, user)
		for i, p := range userPrivList {
			if priv&p > 0 {
				userChk.AppendEnum(2+i, types.Enum{Name: "Y", Value: 2})
			} else {
				userChk.AppendEnum(2+i, types.Enum{Name: "N", Value: 1})
			}
		}
	}
	var allGlobal mysql.PrivilegeType
	for _, p := range mysql.AllGlobalPrivs {
		allGlobal |= p
	}
	var allDB mysql.PrivilegeType
	for _, p := range mysql.AllDBPrivs {
		allDB |= p
	}
	var allTbl mysql.PrivilegeType
	for _, p := range mysql.AllTablePrivs {
		allTbl |= p
	}
	var allCol mysql.PrivilegeType
	for _, p := range mysql.AllColumnPrivs {
		allCol |= p
	}

	addUserRow("%", "root", allGlobal|mysql.GrantPriv)
	addUserRow("localhost", "u1", mysql.SelectPriv|mysql.GrantPriv)
	addUserRow("%", "u_usage", 0)
	addUserRow("%", "u_usage_go", mysql.GrantPriv)
	addUserRow("%", "aa@bb", 0)
	addUserRow("%", "u_all", allGlobal|mysql.GrantPriv)
	addUserRow("%", "r1", mysql.ProcessPriv)
	addUserRow("%", "r_sub", 0)
	addUserRow("localhost", "r2", 0)
	addUserRow("%", "r_mysql_sel", 0)
	addUserRow("%", "r_aa", 0)

	// 2) mysql.db
	dbPrivList := append(slices.Clone(mysql.AllDBPrivs), mysql.GrantPriv)
	dbFields := make([]*resolve.ResultField, 0, 3+len(dbPrivList))
	dbFTs := make([]*types.FieldType, 0, 3+len(dbPrivList))
	for _, n := range []string{"Host", "DB", "User"} {
		rf, ft := showPrivRF(n, mysql.TypeVarchar)
		dbFields, dbFTs = append(dbFields, rf), append(dbFTs, ft)
	}
	for _, p := range dbPrivList {
		rf, ft := showPrivRF(mysql.Priv2UserCol[p], mysql.TypeEnum)
		dbFields, dbFTs = append(dbFields, rf), append(dbFTs, ft)
	}
	dbChk := chunk.NewChunkWithCapacity(dbFTs, 16)
	addDBRow := func(host, db, user string, priv mysql.PrivilegeType) {
		dbChk.AppendString(0, host)
		dbChk.AppendString(1, db)
		dbChk.AppendString(2, user)
		for i, p := range dbPrivList {
			if priv&p > 0 {
				dbChk.AppendEnum(3+i, types.Enum{Name: "Y", Value: 2})
			} else {
				dbChk.AppendEnum(3+i, types.Enum{Name: "N", Value: 1})
			}
		}
	}
	addDBRow("localhost", "db`1", "u1", mysql.CreatePriv|mysql.CreateRoutinePriv|mysql.CreateTMPTablePriv)
	addDBRow("%", "role_db", "r_sub", mysql.DeletePriv|mysql.LockTablesPriv)
	addDBRow("localhost", "r2_db", "r2", mysql.InsertPriv|mysql.GrantPriv)
	addDBRow("%", "mysql", "r_mysql_sel", mysql.SelectPriv)
	addDBRow("%", "d_all", "u_all", allDB)
	addDBRow("%", "d_usage_go", "u_all", mysql.GrantPriv)
	addDBRow("%", "only_db", "u_db_only", mysql.SelectPriv)

	// 3) mysql.tables_priv
	tpFields := make([]*resolve.ResultField, 0, 6)
	tpFTs := make([]*types.FieldType, 0, 6)
	for _, c := range []struct {
		n  string
		tp byte
	}{
		{"Host", mysql.TypeVarchar},
		{"DB", mysql.TypeVarchar},
		{"User", mysql.TypeVarchar},
		{"Table_name", mysql.TypeVarchar},
		{"Table_priv", mysql.TypeSet},
		{"Column_priv", mysql.TypeSet},
	} {
		rf, ft := showPrivRF(c.n, c.tp)
		tpFields, tpFTs = append(tpFields, rf), append(tpFTs, ft)
	}
	tpChk := chunk.NewChunkWithCapacity(tpFTs, 16)
	addTablePrivRow := func(host, db, user, tbl string, tPriv, cPriv mysql.PrivilegeType) {
		tpChk.AppendString(0, host)
		tpChk.AppendString(1, db)
		tpChk.AppendString(2, user)
		tpChk.AppendString(3, tbl)
		tpChk.AppendSet(4, types.Set{Name: showPrivSetStr(tPriv, mysql.AllTablePrivs), Value: 1})
		tpChk.AppendSet(5, types.Set{Name: showPrivSetStr(cPriv, mysql.AllColumnPrivs), Value: 1})
	}
	addTablePrivRow("localhost", "db`1", "u1", "t\"1", mysql.UpdatePriv|mysql.GrantPriv, mysql.SelectPriv|mysql.InsertPriv|mysql.UpdatePriv)
	addTablePrivRow("%", "role_db", "r_sub", "rt1", mysql.SelectPriv|mysql.IndexPriv, 0)
	addTablePrivRow("%", "d_all", "u_all", "t_all", allTbl, allCol)
	addTablePrivRow("%", "d_all", "u_all", "t_usage_go", mysql.GrantPriv, 0)

	// 4) mysql.columns_priv
	cpFields := make([]*resolve.ResultField, 0, 5)
	cpFTs := make([]*types.FieldType, 0, 5)
	for _, c := range []struct {
		n  string
		tp byte
	}{
		{"Host", mysql.TypeVarchar},
		{"DB", mysql.TypeVarchar},
		{"User", mysql.TypeVarchar},
		{"Table_name", mysql.TypeVarchar},
		{"Column_name", mysql.TypeVarchar},
		{"Column_priv", mysql.TypeSet},
	} {
		rf, ft := showPrivRF(c.n, c.tp)
		cpFields, cpFTs = append(cpFields, rf), append(cpFTs, ft)
	}
	cpChk := chunk.NewChunkWithCapacity(cpFTs, 16)
	addColPrivRow := func(host, db, user, tbl, col string, cPriv mysql.PrivilegeType) {
		cpChk.AppendString(0, host)
		cpChk.AppendString(1, db)
		cpChk.AppendString(2, user)
		cpChk.AppendString(3, tbl)
		cpChk.AppendString(4, col)
		cpChk.AppendSet(5, types.Set{Name: showPrivSetStr(cPriv, mysql.AllColumnPrivs), Value: 1})
	}
	addColPrivRow("localhost", "db`1", "u1", "t\"1", "c2", mysql.SelectPriv|mysql.UpdatePriv)
	addColPrivRow("localhost", "db`1", "u1", "t\"1", "c1", mysql.SelectPriv)
	addColPrivRow("localhost", "db`1", "u1", "t\"1", "c`3", mysql.InsertPriv)
	addColPrivRow("%", "role_db", "r_sub", "rt1", "rc1", mysql.ReferencesPriv)
	addColPrivRow("%", "d_all", "u_all", "t_all", "col_all", allCol)

	// 5) mysql.global_grants
	ggFields := make([]*resolve.ResultField, 0, 4)
	ggFTs := make([]*types.FieldType, 0, 4)
	for _, c := range []struct {
		n  string
		tp byte
	}{
		{"Host", mysql.TypeVarchar},
		{"User", mysql.TypeVarchar},
		{"Priv", mysql.TypeVarchar},
		{"With_Grant_Option", mysql.TypeEnum},
	} {
		rf, ft := showPrivRF(c.n, c.tp)
		ggFields, ggFTs = append(ggFields, rf), append(ggFTs, ft)
	}
	ggChk := chunk.NewChunkWithCapacity(ggFTs, 16)
	addDynRow := func(host, user, privName string, grantOpt bool) {
		ggChk.AppendString(0, host)
		ggChk.AppendString(1, user)
		ggChk.AppendString(2, privName)
		if grantOpt {
			ggChk.AppendEnum(3, types.Enum{Name: "Y", Value: 2})
		} else {
			ggChk.AppendEnum(3, types.Enum{Name: "N", Value: 1})
		}
	}
	addDynRow("localhost", "u1", "CONNECTION_ADMIN", true)
	addDynRow("localhost", "u1", "ROLE_ADMIN", false)
	addDynRow("%", "r1", "CONNECTION_ADMIN", false)
	addDynRow("%", "r1", "ROLE_ADMIN", true)
	addDynRow("%", "r1", "SYSTEM_VARIABLES_ADMIN", false)

	// 6) mysql.role_edges
	reFields := make([]*resolve.ResultField, 0, 4)
	reFTs := make([]*types.FieldType, 0, 4)
	for _, n := range []string{"FROM_USER", "FROM_HOST", "TO_USER", "TO_HOST"} {
		rf, ft := showPrivRF(n, mysql.TypeVarchar)
		reFields, reFTs = append(reFields, rf), append(reFTs, ft)
	}
	reChk := chunk.NewChunkWithCapacity(reFTs, 16)
	addEdgeRow := func(fromU, fromH, toU, toH string) {
		reChk.AppendString(0, fromU)
		reChk.AppendString(1, fromH)
		reChk.AppendString(2, toU)
		reChk.AppendString(3, toH)
	}
	addEdgeRow("r1", "%", "u1", "localhost")
	addEdgeRow("r_sub", "%", "r1", "%")
	addEdgeRow("r2", "localhost", "u1", "localhost")
	addEdgeRow("r_mysql_sel", "%", "u_usage", "%")
	addEdgeRow("r_aa", "%", "aa@bb", "%")

	emptyFields, emptyFTs := []*resolve.ResultField{}, []*types.FieldType{}
	emptyChk := chunk.NewChunkWithCapacity(emptyFTs, 0)

	mockExec := &showPrivMockSQLExec{
		tables: map[string]*showPrivMockRS{
			"mysql.user":          {fields: userFields, fts: userFTs, chk: userChk},
			"mysql.db":            {fields: dbFields, fts: dbFTs, chk: dbChk},
			"mysql.tables_priv":   {fields: tpFields, fts: tpFTs, chk: tpChk},
			"mysql.columns_priv":  {fields: cpFields, fts: cpFTs, chk: cpChk},
			"mysql.global_grants": {fields: ggFields, fts: ggFTs, chk: ggChk},
			"mysql.role_edges":    {fields: reFields, fts: reFTs, chk: reChk},
			"mysql.global_priv":   {fields: emptyFields, fts: emptyFTs, chk: emptyChk},
			"mysql.default_roles": {fields: emptyFields, fts: emptyFTs, chk: emptyChk},
		},
	}

	h := privileges.NewHandle(nil)
	if err := h.Get().LoadAll(mockExec); err != nil {
		return nil, err
	}
	return h, nil
}

func showExecGrants(sql, loginUser, loginHost, authUser, authHost, activeRolesCSV string, ansiQuotes bool) (any, error) {
	mode := mysql.SQLMode(0)
	if ansiQuotes {
		mode = mysql.ModeANSIQuotes
	}
	sctx := showNewCtx("test", mode, math.MaxUint64)
	vars := sctx.GetSessionVars()
	vars.User = &auth.UserIdentity{
		Username:     loginUser,
		Hostname:     loginHost,
		AuthUsername: authUser,
		AuthHostname: authHost,
	}
	if activeRolesCSV != "" {
		for _, item := range strings.Split(activeRolesCSV, ",") {
			parts := strings.SplitN(item, "@", 2)
			h := "%"
			if len(parts) == 2 {
				h = parts[1]
			}
			vars.ActiveRoles = append(vars.ActiveRoles, &auth.RoleIdentity{
				Username: parts[0],
				Hostname: h,
			})
		}
	}

	h, err := showBuildGrantsPrivHandle()
	if err != nil {
		return nil, err
	}
	up := privileges.NewUserPrivileges(h, nil)
	if !up.GetAuthWithoutVerification(authUser, authHost) {
		return nil, fmt.Errorf("GetAuthWithoutVerification failed for %s@%s", authUser, authHost)
	}
	privilege.BindPrivilegeManager(sctx, up)

	is := showMockIS()
	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return showErrOut(err), nil
	}
	stmt = core.TryAddExtraLimit(sctx, stmt)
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
	if pErr := core.CheckPrivilege(sctx.GetSessionVars().ActiveRoles, up, builder.GetVisitInfo()); pErr != nil {
		return showErrOut(pErr), nil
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
		if bErr := beBuilderErr(eb); bErr != nil {
			return showErrOut(bErr), nil
		}
		return nil, fmt.Errorf("exec_grants: nil executor without error for %s", sql)
	}
	ctx := context.Background()
	if err := e.Open(ctx); err != nil {
		return showErrOut(err), nil
	}
	chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 64)
	var rows []any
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
			for c := range e.Schema().Columns {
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

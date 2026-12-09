package domains

// Domain "explain": non-ANALYZE EXPLAIN formatting and rendering (tidb-rs VS2-07):
//   - D08.11: ExplainAggFunc
//   - D08.12: pkg/expression/explain.go (all 20 functions: Column / Constant / ScalarFunction
//     ExplainInfo, ExplainNormalizedInfo, ExplainNormalizedInfo4InList, ExplainExpressionList,
//     SortedExplainExpressionList*, ExplainColumnList)
//   - D09.4: LogicalAggregation.ExplainInfo
//   - D10.1: Explain plan schema & rendering (GetExplainRowsForPlan, prepareSchema, RenderResult,
//     explainFlatPlanInRowFormat, explainFlatPlanInJSONFormat, explainOpRecursivelyInJSONFormat,
//     explainFlatOpInRowFormat, prepareOperatorInfo, prepareOperatorInfoForJSONFormat,
//     getOperatorInfo, prepareDotInfo, prepareTaskDot, JSONToString)
//   - D10.9: FlattenPhysicalPlan / FlatPlanTree.GetSelectPlan / OperatorLabel.String and
//     VS1+VS2 physical operator ExplainInfo / ExplainNormalizedInfo / OperatorInfo; the
//     physical joins' ExplainInfo / ExplainNormalizedInfo / explainInfo (hash join, index
//     join, index merge join, merge join) and BatchPointGetPlan.AccessObject (tidb-rs VSJ-07)
//   - D10.8: BatchPointGetPlan.ExplainInfo / ExplainNormalizedInfo / OperatorInfo (VSJ-07)
//   - D09.3: LogicalJoin.ExplainInfo (VSJ-07)
//
// Records:
//   - "tables": [ddls] or [ddls, tables with a TiFlash replica] -> table definitions (same
//     format as findbest/selectbuild; tiflash_opts.go).
//   - "expr": [kind, redact, spec] -> tests expression explain helpers (Column, Constant,
//     ScalarFunction, ExplainExpressionList, SortedExplainExpressionList*, ExplainColumnList).
//   - "agg": [spec] -> tests ExplainAggFunc (normalized=false/true) and LogicalAggregation.ExplainInfo.
//   - "plan": [ddls, sql, opts] -> parses EXPLAIN [FORMAT=...] <SELECT>, sets StmtCtx explain
//     flags (matching ResetContextOfStmt), preprocesses, runs planner.Optimize, renders EXPLAIN
//     rows and inspects ExplainNormalizedInfo / GetExplainRowsForPlan / FlatPlanTree.GetSelectPlan.
//     opts {"redact", "ignore_inlist", "join": {"inl_multi", "index_merge_join"}, "tiflash",
//     "engines", "stream_count"}: "join" sets tidb_enable_inl_join_inner_multi_pattern and
//     tidb_enable_index_merge_join for the record (the context is shared with domains that
//     change them); the last three are the TiFlash replica option (tiflash_opts.go).
//   - "analyze": [ddls, sql, opts, stats] -> as "plan" for EXPLAIN ANALYZE [FORMAT=...] <SELECT>
//     (tidb-rs D12.12, the statement and its output): after planning, the statement context
//     gets a new RuntimeStatsColl and memory / disk trackers, and each entry of stats
//     ([exOpStats]) records deterministic runtime stats for the operator at position "pos" of
//     FlattenPhysicalPlan(TargetPlan).Main (missing positions are skipped); then RenderResult
//     renders with Analyze=true (getRuntimeInfoStr / getRuntimeInfo, the ANALYZE branches of
//     prepareOperatorInfo / prepareOperatorInfoForJSONFormat / RenderResult / prepareSchema).
//   - "ljoin": [ddls, sql] -> builds the logical plan of a SELECT (PlanBuilder.Build, as
//     findbest's fbBuild) and returns LogicalJoin.ExplainInfo of every join in pre-order:
//     {"joins": [text]}, or {"err", "code"}.

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/aggregation"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	plannerutil "github.com/pingcap/tidb/pkg/planner/util"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/execdetails"
	"github.com/pingcap/tidb/pkg/util/memory"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/pingcap/tipb/go-tipb"
	clientutil "github.com/tikv/client-go/v2/util"
)

const explainSeed = 20261202

var exMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "explain",
		Seed:     explainSeed,
		Coverage: explainCoverage,
		Blocks:   []string{"D08.11", "D08.12", "D09.3", "D09.4", "D10.1", "D10.8", "D10.9", "D13.3"},
		Files:    append(append([]string{}, explainDigestFiles...), explainStmtSummaryFiles...),
		Exempt:   mergeExempt(explainDigestExempt(), stmtSummaryExempt()),
		Gzip:     true,
		Generate: explainGenerate,
		Exec:     explainExec,
	})
}

var explainCoverage = mergeCoverage(map[string]vec.Coverage{
	"tables": {Min: 1},
	"expr": {Min: 80, GoFuncs: []string{
		"Column.ColumnExplainInfo",
		"Column.ColumnExplainInfoNormalized",
		"Column.ExplainInfo",
		"Column.ExplainNormalizedInfo",
		"Column.ExplainNormalizedInfo4InList",
		"Constant.ExplainInfo",
		"Constant.ExplainNormalizedInfo",
		"Constant.ExplainNormalizedInfo4InList",
		"Constant.format",
		"ExplainColumnList",
		"ExplainExpressionList",
		"ScalarFunction.ExplainInfo",
		"ScalarFunction.ExplainNormalizedInfo",
		"ScalarFunction.ExplainNormalizedInfo4InList",
		"ScalarFunction.explainInfo",
		"SortedExplainExpressionList",
		"SortedExplainExpressionListIgnoreInlist",
		"SortedExplainNormalizedExpressionList",
		"SortedExplainNormalizedScalarFuncList",
		"sortedExplainExpressionList",
	}},
	"agg": {Min: 30, GoFuncs: []string{
		"ExplainAggFunc",
		"pkg/planner/core/operator/logicalop/logical_aggregation.go:LogicalAggregation.ExplainInfo",
	}},
	"plan": {Min: 200, GoFuncs: []string{
		// D10.1: Explain plan rendering & JSON encoding.
		"pkg/planner/core/common_plans.go:GetExplainRowsForPlan",
		"pkg/planner/core/common_plans.go:Explain.prepareSchema",
		"pkg/planner/core/common_plans.go:Explain.RenderResult",
		"pkg/planner/core/common_plans.go:Explain.explainFlatPlanInRowFormat",
		"pkg/planner/core/common_plans.go:Explain.explainFlatPlanInJSONFormat",
		"pkg/planner/core/common_plans.go:Explain.explainOpRecursivelyInJSONFormat",
		"pkg/planner/core/common_plans.go:Explain.explainFlatOpInRowFormat",
		"pkg/planner/core/common_plans.go:Explain.prepareOperatorInfo",
		"pkg/planner/core/common_plans.go:Explain.prepareOperatorInfoForJSONFormat",
		"pkg/planner/core/common_plans.go:Explain.getOperatorInfo",
		"pkg/planner/core/common_plans.go:Explain.prepareDotInfo",
		"pkg/planner/core/common_plans.go:Explain.prepareTaskDot",
		"pkg/planner/core/common_plans.go:JSONToString",
		// D10.9: flat_plan.go
		"OperatorLabel.String",
		"FlattenPhysicalPlan",
		"FlatPhysicalPlan.flattenSingle",
		"FlatPhysicalPlan.flattenRecursively",
		"FlatPlanTree.GetSelectPlan",
		// D10.9: explain.go (VS1+VS2 operators)
		"PhysicalIndexScan.ExplainInfo",
		"PhysicalIndexScan.ExplainNormalizedInfo",
		"PhysicalIndexScan.OperatorInfo",
		"PhysicalTableScan.TP",
		"PhysicalTableScan.haveCorCol",
		"PhysicalTableScan.isFullScan",
		"PhysicalTableScan.ExplainInfo",
		"PhysicalTableScan.ExplainNormalizedInfo",
		"PhysicalTableScan.OperatorInfo",
		"PhysicalTableReader.ExplainInfo",
		"PhysicalTableReader.ExplainNormalizedInfo",
		"PhysicalTableReader.OperatorInfo",
		"PhysicalIndexReader.ExplainInfo",
		"PhysicalIndexReader.ExplainNormalizedInfo",
		"PhysicalIndexLookUpReader.ExplainInfo",
		"PhysicalIndexMergeReader.ExplainInfo",
		"PhysicalSelection.ExplainInfo",
		"PhysicalSelection.ExplainNormalizedInfo",
		"PhysicalProjection.ExplainInfo",
		"PhysicalProjection.ExplainNormalizedInfo",
		"PhysicalTableDual.ExplainInfo",
		"PhysicalSort.ExplainInfo",
		"PhysicalLimit.ExplainInfo",
		"basePhysicalAgg.ExplainInfo",
		"basePhysicalAgg.explainInfo",
		"basePhysicalAgg.ExplainNormalizedInfo",
		"PhysicalTopN.ExplainInfo",
		"PhysicalTopN.ExplainNormalizedInfo",
		"explainNormalizedByItems",
		// D10.9: explain.go and access_object.go (VSJ-07: joins and the batch point get)
		"PhysicalHashJoin.ExplainInfo",
		"PhysicalHashJoin.ExplainNormalizedInfo",
		"PhysicalHashJoin.explainInfo",
		"PhysicalIndexJoin.ExplainInfo",
		"PhysicalIndexJoin.ExplainNormalizedInfo",
		"PhysicalIndexJoin.explainInfo",
		"PhysicalIndexMergeJoin.ExplainInfo",
		"PhysicalIndexMergeJoin.ExplainNormalizedInfo",
		"PhysicalMergeJoin.ExplainInfo",
		"PhysicalMergeJoin.ExplainNormalizedInfo",
		"PhysicalMergeJoin.explainInfo",
		"BatchPointGetPlan.AccessObject",
		// D10.8: point_get_plan.go (VSJ-07)
		"pkg/planner/core/point_get_plan.go:BatchPointGetPlan.ExplainInfo",
		"pkg/planner/core/point_get_plan.go:BatchPointGetPlan.ExplainNormalizedInfo",
		"pkg/planner/core/point_get_plan.go:BatchPointGetPlan.OperatorInfo",
	}},
	"analyze": {Min: 60, GoFuncs: []string{
		"pkg/planner/core/common_plans.go:getRuntimeInfoStr",
		"pkg/planner/core/common_plans.go:getRuntimeInfo",
	}},
	"ljoin": {Min: 10, GoFuncs: []string{
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.ExplainInfo",
	}},
}, mergeCoverage(mergeCoverage(mergeCoverage(mergeCoverage(explainDigestCoverage, stmtSummaryCoverage), explainEncodeCoverage), explainBinaryCoverage), explainHintCoverage))

// mergeCoverage returns a with the ops of b added (an op in both is a bug).
func mergeExempt(a, b map[string]string) map[string]string {
	for f, why := range b {
		if _, dup := a[f]; dup {
			panic("explain: exempt " + f + " defined twice")
		}
		a[f] = why
	}
	return a
}

func mergeCoverage(a, b map[string]vec.Coverage) map[string]vec.Coverage {
	for op, c := range b {
		if _, dup := a[op]; dup {
			panic("explain: op " + op + " defined twice")
		}
		a[op] = c
	}
	return a
}

var exDDLs = []string{
	"CREATE TABLE sbtest1 (id INT NOT NULL PRIMARY KEY, k INT NOT NULL DEFAULT 0, c CHAR(120) NOT NULL DEFAULT '', pad CHAR(60) NOT NULL DEFAULT '', KEY k_1 (k))",
	"CREATE TABLE t (id INT PRIMARY KEY, a INT NOT NULL, b INT, c VARCHAR(64), d DECIMAL(10, 2), UNIQUE KEY uk_a (a), KEY idx_b (b), KEY idx_bc (b, c))",
	"CREATE TABLE tu (id BIGINT UNSIGNED PRIMARY KEY, v INT NOT NULL, s VARCHAR(32), KEY idx_v (v))",
	"CREATE TABLE tc (k1 INT NOT NULL, k2 VARCHAR(32) NOT NULL, v INT, PRIMARY KEY (k1, k2) CLUSTERED, KEY idx_v (v))",
}

// ---------------------------------------------------------------- expr op

type exExprSpec struct {
	Kind string `json:"kind"` // "col", "const", "sf", "list", "sorted", "cols"
	// Column fields
	OrigName string `json:"orig_name,omitempty"`
	UID      int64  `json:"uid,omitempty"`
	// Constant fields
	ConstKind string `json:"const_kind,omitempty"` // "null","int","uint","float","dec","str","bytes","enum","set","json","bit","binlit"
	ConstVal  string `json:"const_val,omitempty"`
	// ScalarFunction fields
	Fn   string       `json:"fn,omitempty"`
	Args []exExprSpec `json:"args,omitempty"`
	// List fields
	Items    []exExprSpec `json:"items,omitempty"`
	OutNames []string     `json:"out_names,omitempty"`
	OutUIDs  []int64      `json:"out_uids,omitempty"`
}

func exBuildDatum(kind, val string) (types.Datum, *types.FieldType) {
	switch kind {
	case "null":
		return types.NewDatum(nil), types.NewFieldType(mysql.TypeNull)
	case "int":
		var v int64
		fmt.Sscanf(val, "%d", &v)
		return types.NewIntDatum(v), types.NewFieldType(mysql.TypeLonglong)
	case "uint":
		var v uint64
		fmt.Sscanf(val, "%d", &v)
		ft := types.NewFieldType(mysql.TypeLonglong)
		ft.AddFlag(mysql.UnsignedFlag)
		return types.NewUintDatum(v), ft
	case "float":
		var v float64
		fmt.Sscanf(val, "%g", &v)
		return types.NewFloat64Datum(v), types.NewFieldType(mysql.TypeDouble)
	case "dec":
		dec := new(types.MyDecimal)
		_ = dec.FromString([]byte(val))
		ft := types.NewFieldType(mysql.TypeNewDecimal)
		ft.SetFlen(10)
		ft.SetDecimal(2)
		return types.NewDecimalDatum(dec), ft
	case "str":
		return types.NewStringDatum(val), types.NewFieldType(mysql.TypeVarchar)
	case "bytes":
		return types.NewBytesDatum([]byte(val)), types.NewFieldType(mysql.TypeBlob)
	case "enum":
		e := types.Enum{Name: val, Value: 1}
		return types.NewMysqlEnumDatum(e), types.NewFieldType(mysql.TypeEnum)
	case "set":
		s := types.Set{Name: val, Value: 1}
		return types.NewMysqlSetDatum(s, mysql.DefaultCollationName), types.NewFieldType(mysql.TypeSet)
	case "json":
		bj, _ := types.ParseBinaryJSONFromString(val)
		return types.NewJSONDatum(bj), types.NewFieldType(mysql.TypeJSON)
	case "bit":
		bl, _ := types.NewBitLiteral(val)
		return types.NewMysqlBitDatum(types.BinaryLiteral(bl)), types.NewFieldType(mysql.TypeBit)
	case "binlit":
		bl := types.BinaryLiteral([]byte(val))
		return types.NewBinaryLiteralDatum(bl), types.NewFieldType(mysql.TypeBit)
	default:
		panic("unknown const_kind: " + kind)
	}
}

func exBuildExpr(sctx *mock.Context, sp exExprSpec) expression.Expression {
	switch sp.Kind {
	case "col":
		return &expression.Column{
			UniqueID: sp.UID,
			OrigName: sp.OrigName,
			RetType:  types.NewFieldType(mysql.TypeLonglong),
		}
	case "corcol":
		return &expression.CorrelatedColumn{
			Column: expression.Column{
				UniqueID: sp.UID,
				OrigName: sp.OrigName,
				RetType:  types.NewFieldType(mysql.TypeLonglong),
			},
		}
	case "const":
		d, ft := exBuildDatum(sp.ConstKind, sp.ConstVal)
		return &expression.Constant{Value: d, RetType: ft}
	case "sf":
		args := make([]expression.Expression, len(sp.Args))
		for i, a := range sp.Args {
			args[i] = exBuildExpr(sctx, a)
		}
		if sp.Fn == ast.Cast {
			ft := types.NewFieldType(mysql.TypeVarchar)
			ft.SetFlen(64)
			return expression.BuildCastFunction(sctx.GetExprCtx(), args[0], ft)
		}
		sf, err := expression.NewFunction(sctx.GetExprCtx(), sp.Fn, types.NewFieldType(mysql.TypeLonglong), args...)
		if err != nil {
			panic(fmt.Sprintf("NewFunction(%s): %v", sp.Fn, err))
		}
		return sf
	default:
		panic("unknown expr kind: " + sp.Kind)
	}
}

func exExecExpr(p []json.RawMessage) (any, error) {
	redact := arg[string](p, 0)
	sp := arg[exExprSpec](p, 1)
	sctx := mock.NewContext()
	sctx.GetSessionVars().EnableRedactLog = redact
	ectx := sctx.GetExprCtx().GetEvalCtx()

	switch sp.Kind {
	case "col", "corcol", "const", "sf":
		e := exBuildExpr(sctx, sp)
		return map[string]any{
			"info":  vec.GoString(e.ExplainInfo(ectx)),
			"norm":  vec.GoString(e.ExplainNormalizedInfo()),
			"norm4": vec.GoString(e.ExplainNormalizedInfo4InList()),
		}, nil
	case "list":
		exprs := make([]expression.Expression, len(sp.Items))
		cols := make([]*expression.Column, len(sp.Items))
		for i, it := range sp.Items {
			exprs[i] = exBuildExpr(sctx, it)
			cols[i] = &expression.Column{
				UniqueID: sp.OutUIDs[i],
				OrigName: sp.OutNames[i],
				RetType:  types.NewFieldType(mysql.TypeLonglong),
			}
		}
		schema := expression.NewSchema(cols...)
		return map[string]any{
			"list": vec.GoString(expression.ExplainExpressionList(ectx, exprs, schema, redact)),
		}, nil
	case "sorted":
		exprs := make([]expression.Expression, len(sp.Items))
		var sfs []*expression.ScalarFunction
		allSF := true
		for i, it := range sp.Items {
			e := exBuildExpr(sctx, it)
			exprs[i] = e
			if sf, ok := e.(*expression.ScalarFunction); ok {
				sfs = append(sfs, sf)
			} else {
				allSF = false
			}
		}
		res := map[string]any{
			"sorted":        vec.GoString(string(expression.SortedExplainExpressionList(ectx, exprs))),
			"sorted_norm":   vec.GoString(string(expression.SortedExplainNormalizedExpressionList(exprs))),
			"sorted_ignore": vec.GoString(string(expression.SortedExplainExpressionListIgnoreInlist(exprs))),
		}
		if allSF {
			res["sorted_sf"] = vec.GoString(string(expression.SortedExplainNormalizedScalarFuncList(sfs)))
		}
		return res, nil
	case "cols":
		cols := make([]*expression.Column, len(sp.Items))
		for i, it := range sp.Items {
			cols[i] = &expression.Column{
				UniqueID: it.UID,
				OrigName: it.OrigName,
				RetType:  types.NewFieldType(mysql.TypeLonglong),
			}
		}
		return map[string]any{
			"cols": vec.GoString(string(expression.ExplainColumnList(ectx, cols))),
		}, nil
	default:
		return nil, fmt.Errorf("explain expr: unknown kind %s", sp.Kind)
	}
}

// ---------------------------------------------------------------- agg op

type exOrderSpec struct {
	Expr exExprSpec `json:"expr"`
	Desc bool       `json:"desc"`
}

type exAggItemSpec struct {
	Name     string        `json:"name"`
	Args     []exExprSpec  `json:"args"`
	Distinct bool          `json:"distinct,omitempty"`
	OrderBy  []exOrderSpec `json:"order_by,omitempty"`
}

type exAggSpec struct {
	Redact  string          `json:"redact"`
	GroupBy []exExprSpec    `json:"group_by,omitempty"`
	Funcs   []exAggItemSpec `json:"funcs"`
}

func exExecAgg(p []json.RawMessage) (any, error) {
	sp := arg[exAggSpec](p, 0)
	sctx := mock.NewContext()
	sctx.GetSessionVars().EnableRedactLog = sp.Redact
	ectx := sctx.GetExprCtx().GetEvalCtx()

	gby := make([]expression.Expression, len(sp.GroupBy))
	for i, g := range sp.GroupBy {
		gby[i] = exBuildExpr(sctx, g)
	}
	aggDescs := make([]*aggregation.AggFuncDesc, len(sp.Funcs))
	funcExplain := make([]any, len(sp.Funcs))
	funcExplainNorm := make([]any, len(sp.Funcs))
	for i, f := range sp.Funcs {
		args := make([]expression.Expression, len(f.Args))
		for j, a := range f.Args {
			args[j] = exBuildExpr(sctx, a)
		}
		desc, err := aggregation.NewAggFuncDesc(sctx.GetExprCtx(), f.Name, args, f.Distinct)
		if err != nil {
			return nil, fmt.Errorf("NewAggFuncDesc(%s): %w", f.Name, err)
		}
		for _, ob := range f.OrderBy {
			desc.OrderByItems = append(desc.OrderByItems, &plannerutil.ByItems{
				Expr: exBuildExpr(sctx, ob.Expr),
				Desc: ob.Desc,
			})
		}
		aggDescs[i] = desc
		funcExplain[i] = vec.GoString(aggregation.ExplainAggFunc(ectx, desc, false))
		funcExplainNorm[i] = vec.GoString(aggregation.ExplainAggFunc(ectx, desc, true))
	}
	la := logicalop.LogicalAggregation{
		AggFuncs:     aggDescs,
		GroupByItems: gby,
	}.Init(sctx.GetPlanCtx(), 0)
	return map[string]any{
		"funcs":      funcExplain,
		"funcs_norm": funcExplainNorm,
		"logical":    vec.GoString(la.ExplainInfo()),
	}, nil
}

// ---------------------------------------------------------------- plan op

type exPlanOpts struct {
	Redact       string      `json:"redact,omitempty"`
	IgnoreInlist *bool       `json:"ignore_inlist,omitempty"`
	Join         *exJoinVars `json:"join,omitempty"`
	// TiFlash replicas, tidb_isolation_read_engines and the pinned fine-grained shuffle
	// stream count (tiflash_opts.go).
	tfOpts
}

// exJoinVars: the session variables of the join candidates, set for one record.
type exJoinVars struct {
	InlMulti       bool `json:"inl_multi"`
	IndexMergeJoin bool `json:"index_merge_join"`
}

// exOpStats: the runtime stats recorded for one operator of an "analyze" record. Durations
// are nanoseconds.
type exOpStats struct {
	Pos int `json:"pos"`
	// Basic: [duration, rows, calls]: GetBasicRuntimeStats(id).Record(duration, rows), calls
	// times.
	Basic []int64 `json:"basic,omitempty"`
	// Cop: one RecordCopStats(id, kv.TiKV, scan, time, summary) per task.
	Cop *exCopStats `json:"cop,omitempty"`
	// Conc: RegisterStats(id, RuntimeStatsWithConcurrencyInfo{name: num}).
	Conc *exConc `json:"conc,omitempty"`
	// RU: RegisterStats(id, RURuntimeStats{NewRUDetailsWith(rru, wru, 0)}).
	RU []float64 `json:"ru,omitempty"`
	// Mem / Disk: a tracker labelled with the id under the statement's tracker, consuming
	// this many bytes.
	Mem  *int64 `json:"mem,omitempty"`
	Disk *int64 `json:"disk,omitempty"`
}

type exConc struct {
	Name string `json:"name"`
	Num  int    `json:"num"`
}

// exCopStats: the cop tasks of an operator (each [process ns, rows, iterations]) and the scan
// and time details merged for each task.
type exCopStats struct {
	Tasks [][3]int64 `json:"tasks"`
	// Scan: [total keys, processed keys, processed size, key skipped, block cache hits,
	// block reads, block read bytes, get snapshot ns].
	Scan []int64 `json:"scan,omitempty"`
	// Time: [process ns, wait ns, kv read ns, total rpc ns].
	Time []int64 `json:"time,omitempty"`
}

// exApplyStats records stats into coll / the trackers for the operators of flat.
func exApplyStats(flat *core.FlatPhysicalPlan, stats []exOpStats, coll *execdetails.RuntimeStatsColl,
	memT, diskT *memory.Tracker) {
	if flat == nil {
		return
	}
	for _, st := range stats {
		if st.Pos >= len(flat.Main) {
			continue
		}
		id := flat.Main[st.Pos].Origin.ID()
		if len(st.Basic) == 3 {
			b := coll.GetBasicRuntimeStats(id)
			for i := int64(0); i < st.Basic[2]; i++ {
				b.Record(time.Duration(st.Basic[0]), int(st.Basic[1]))
			}
		}
		if st.Cop != nil {
			for _, t := range st.Cop.Tasks {
				var scan *clientutil.ScanDetail
				if len(st.Cop.Scan) == 8 {
					sc := st.Cop.Scan
					scan = &clientutil.ScanDetail{TotalKeys: sc[0], ProcessedKeys: sc[1], ProcessedKeysSize: sc[2],
						RocksdbKeySkippedCount: uint64(sc[3]), RocksdbBlockCacheHitCount: uint64(sc[4]),
						RocksdbBlockReadCount: uint64(sc[5]), RocksdbBlockReadByte: uint64(sc[6]),
						GetSnapshotDuration: time.Duration(sc[7])}
				}
				var td clientutil.TimeDetail
				if len(st.Cop.Time) == 4 {
					tt := st.Cop.Time
					td = clientutil.TimeDetail{ProcessTime: time.Duration(tt[0]), WaitTime: time.Duration(tt[1]),
						KvReadWallTime: time.Duration(tt[2]), TotalRPCWallTime: time.Duration(tt[3])}
				}
				procNs, rows, iters := uint64(t[0]), uint64(t[1]), uint64(t[2])
				summary := &tipb.ExecutorExecutionSummary{TimeProcessedNs: &procNs, NumProducedRows: &rows,
					NumIterations: &iters}
				coll.RecordCopStats(id, kv.TiKV, scan, td, summary)
			}
		}
		if st.Conc != nil {
			rs := &execdetails.RuntimeStatsWithConcurrencyInfo{}
			rs.SetConcurrencyInfo(execdetails.NewConcurrencyInfo(st.Conc.Name, st.Conc.Num))
			coll.RegisterStats(id, rs)
		}
		if len(st.RU) == 2 {
			coll.RegisterStats(id, &execdetails.RURuntimeStats{RUDetails: clientutil.NewRUDetailsWith(st.RU[0], st.RU[1], 0)})
		}
		if st.Mem != nil {
			t := memory.NewTracker(id, -1)
			t.AttachTo(memT)
			t.Consume(*st.Mem)
		}
		if st.Disk != nil {
			t := memory.NewTracker(id, -1)
			t.AttachTo(diskT)
			t.Consume(*st.Disk)
		}
	}
}

func exExecPlan(p []json.RawMessage) (any, error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)

	ddls := arg[[]string](p, 0)
	sql := arg[string](p, 1)
	opts := arg[exPlanOpts](p, 2)

	is, err := rbISWith(ddls, opts.TiFlash)
	if err != nil {
		return sbErr(err), nil
	}
	sctx, restore := fbSession()
	defer restore()
	restoreTF, err := tfApply(sctx, opts.tfOpts)
	if err != nil {
		return nil, err
	}
	defer restoreTF()
	vars := sctx.GetSessionVars()
	if opts.Redact != "" {
		prevRedact := vars.EnableRedactLog
		vars.EnableRedactLog = opts.Redact
		defer func() { vars.EnableRedactLog = prevRedact }()
	}
	if opts.IgnoreInlist != nil {
		prev := variable.IgnoreInlistPlanDigest.Swap(*opts.IgnoreInlist)
		defer func() { variable.IgnoreInlistPlanDigest.Store(prev) }()
	}
	if opts.Join != nil {
		prevMulti, prevIMJ := vars.EnableINLJoinInnerMultiPattern, vars.EnableIndexMergeJoin
		vars.EnableINLJoinInnerMultiPattern = opts.Join.InlMulti
		vars.EnableIndexMergeJoin = opts.Join.IndexMergeJoin
		defer func() {
			vars.EnableINLJoinInnerMultiPattern, vars.EnableIndexMergeJoin = prevMulti, prevIMJ
		}()
	}

	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return sbErr(err), nil
	}
	explainStmt, ok := stmt.(*ast.ExplainStmt)
	if !ok {
		return nil, fmt.Errorf("explain plan: expected ExplainStmt, got %T", stmt)
	}

	// Set StmtCtx flags identically to ResetContextOfStmt.
	prevInExplain := vars.StmtCtx.InExplainStmt
	prevFmt := vars.StmtCtx.ExplainFormat
	prevAnalyze := vars.StmtCtx.InExplainAnalyzeStmt
	prevIgnoreSuffix := vars.StmtCtx.IgnoreExplainIDSuffix
	prevVerbose := vars.StmtCtx.InVerboseExplain
	defer func() {
		vars.StmtCtx.InExplainStmt = prevInExplain
		vars.StmtCtx.ExplainFormat = prevFmt
		vars.StmtCtx.InExplainAnalyzeStmt = prevAnalyze
		vars.StmtCtx.IgnoreExplainIDSuffix = prevIgnoreSuffix
		vars.StmtCtx.InVerboseExplain = prevVerbose
	}()
	vars.StmtCtx.InExplainStmt = true
	vars.StmtCtx.ExplainFormat = explainStmt.Format
	vars.StmtCtx.InExplainAnalyzeStmt = explainStmt.Analyze
	fmtLower := strings.ToLower(explainStmt.Format)
	vars.StmtCtx.IgnoreExplainIDSuffix = fmtLower == types.ExplainFormatBrief
	vars.StmtCtx.InVerboseExplain = fmtLower == types.ExplainFormatVerbose

	nodeW := resolve.NewNodeW(stmt)
	ret := &core.PreprocessorReturn{InfoSchema: is}
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(ret)); err != nil {
		return sbErr(err), nil
	}

	plan, names, err := planner.Optimize(context.Background(), sctx, nodeW, is)
	if err != nil {
		return sbErr(err), nil
	}
	exPlan, ok := plan.(*core.Explain)
	if !ok {
		return nil, fmt.Errorf("explain plan: expected *core.Explain, got %T", plan)
	}
	if len(p) > 3 {
		// "analyze": runtime stats of the target plan's operators.
		stats := arg[[]exOpStats](p, 3)
		sc := vars.StmtCtx
		prevColl, prevMem, prevDisk := sc.RuntimeStatsColl, sc.MemTracker, sc.DiskTracker
		defer func() { sc.RuntimeStatsColl, sc.MemTracker, sc.DiskTracker = prevColl, prevMem, prevDisk }()
		sc.RuntimeStatsColl = execdetails.NewRuntimeStatsColl(nil)
		sc.MemTracker = memory.NewTracker(memory.LabelForSQLText, -1)
		sc.DiskTracker = memory.NewTracker(memory.LabelForSQLText, -1)
		if exPlan.TargetPlan != nil {
			exApplyStats(core.FlattenPhysicalPlan(exPlan.TargetPlan, true), stats, sc.RuntimeStatsColl,
				sc.MemTracker, sc.DiskTracker)
		}
	}
	if err := exPlan.RenderResult(); err != nil {
		return sbErr(err), nil
	}

	schemaOut := make([]any, len(exPlan.Schema().Columns))
	for i, col := range exPlan.Schema().Columns {
		ft := col.RetType
		schemaOut[i] = map[string]any{
			"name":    names[i].ColName.O,
			"db":      names[i].DBName.O,
			"tp":      ft.GetType(),
			"flen":    ft.GetFlen(),
			"flag":    ft.GetFlag(),
			"charset": ft.GetCharset(),
			"collate": ft.GetCollate(),
		}
	}
	rowsOut := make([][]any, len(exPlan.Rows))
	for i, r := range exPlan.Rows {
		row := make([]any, len(r))
		for j, cell := range r {
			row[j] = vec.GoString(cell)
		}
		rowsOut[i] = row
	}

	out := map[string]any{
		"schema": schemaOut,
		"rows":   rowsOut,
	}

	// Also record ExplainNormalizedInfo, TableReader.OperatorInfo, and FlatPlanTree.GetSelectPlan.
	if exPlan.TargetPlan != nil {
		flat := core.FlattenPhysicalPlan(exPlan.TargetPlan, true)
		if flat != nil {
			selTree, offset := flat.Main.GetSelectPlan()
			out["select_plan_len"] = len(selTree)
			out["select_plan_off"] = offset
			normOps := make([]any, 0, len(flat.Main))
			for _, fop := range flat.Main {
				entry := map[string]any{
					"id":   vec.GoString(fop.Origin.ExplainID().String() + fop.Label.String()),
					"info": vec.GoString(fop.Origin.ExplainInfo()),
				}
				if pp, ok := fop.Origin.(base.PhysicalPlan); ok {
					entry["norm"] = vec.GoString(pp.ExplainNormalizedInfo())
				}
				if tr, ok := fop.Origin.(*core.PhysicalTableReader); ok {
					entry["tr_op_info"] = vec.GoString(tr.OperatorInfo(false))
				}
				normOps = append(normOps, entry)
			}
			out["ops"] = normOps
		}
		if fmtLower == types.ExplainFormatROW {
			gr := core.GetExplainRowsForPlan(exPlan.TargetPlan)
			grOut := make([][]any, len(gr))
			for i, r := range gr {
				row := make([]any, len(r))
				for j, cell := range r {
					row[j] = vec.GoString(cell)
				}
				grOut[i] = row
			}
			out["get_rows"] = grOut
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- ljoin op

// exExecLJoin builds the logical plan of a SELECT and returns the ExplainInfo of its joins.
func exExecLJoin(p []json.RawMessage) (any, error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	sctx, restore := fbSession()
	defer restore()
	_, lp, early := fbBuild(sctx, p, odOpts{Mode: mysql.ModeOnlyFullGroupBy})
	if early != nil {
		return early, nil
	}
	joins := []any{}
	var walk func(base.LogicalPlan)
	walk = func(n base.LogicalPlan) {
		if j, ok := n.(*logicalop.LogicalJoin); ok {
			joins = append(joins, vec.GoString(j.ExplainInfo()))
		}
		for _, c := range n.Children() {
			walk(c)
		}
	}
	walk(lp)
	return map[string]any{"joins": joins}, nil
}

// ---------------------------------------------------------------- dispatch

func explainExec(op string, p []json.RawMessage) (any, error) {
	exMu.Lock()
	defer exMu.Unlock()
	switch op {
	case "tables":
		return odOptimize(op, p)
	case "expr":
		return exExecExpr(p)
	case "agg":
		return exExecAgg(p)
	case "plan", "analyze":
		return exExecPlan(p)
	case "ljoin":
		return exExecLJoin(p)
	case "plan_digest":
		return exExecPlanDigest(p, false)
	case "plan_digest_execute":
		return exExecPlanDigest(p, true)
	case "sql_digest":
		return exExecSQLDigest(p)
	case "normalize_keep_hint":
		return exExecNormalizeKeepHint(p)
	case "plancodec":
		return exExecPlancodec(p)
	case "plan_encode":
		return exExecPlanEncode(p, false)
	case "plan_encode_execute":
		return exExecPlanEncode(p, true)
	case "binary_plan":
		return exExecBinaryPlan(p, false)
	case "binary_plan_execute":
		return exExecBinaryPlan(p, true)
	case "binary_plan_discarded":
		return exExecBinaryPlanDiscarded()
	case "plan_hint":
		return exExecPlanHint(p, false)
	case "plan_hint_execute":
		return exExecPlanHint(p, true)
	case "snappy":
		return exExecSnappy(p)
	case "snappy_decode":
		return exExecSnappyDecode(p)
	case "stmtsummary_format_sql", "stmtsummary_format_backoff_types", "stmtsummary_avg_int",
		"stmtsummary_avg_float", "stmtsummary_convert_empty_to_nil", "stmtsummary_digest_key":
		return stmtSummaryExec(op, p)
	}
	return nil, fmt.Errorf("explain: unknown op %s", op)
}

// ---------------------------------------------------------------- generate

func explainGenerate(g *vec.Gen, r *rand.Rand) {
	emit := func(op string, args ...any) {
		g.Add("sys/"+op, op, args...)
	}
	emit("tables", exDDLs)

	// 1. Expression EXPLAIN cases (D08.12).
	colA := exExprSpec{Kind: "col", OrigName: "test.t.a", UID: 1}
	colB := exExprSpec{Kind: "col", OrigName: "test.t.b", UID: 2}
	colNoOrig := exExprSpec{Kind: "col", OrigName: "", UID: 3}
	colPhysTid := exExprSpec{Kind: "col", OrigName: "test.t." + model.ExtraPhysTblIDName.L, UID: 4}
	corCol := exExprSpec{Kind: "corcol", OrigName: "test.t.c", UID: 5}

	constCases := []exExprSpec{
		{Kind: "const", ConstKind: "null"},
		{Kind: "const", ConstKind: "int", ConstVal: "42"},
		{Kind: "const", ConstKind: "int", ConstVal: "-1"},
		{Kind: "const", ConstKind: "uint", ConstVal: "18446744073709551615"},
		{Kind: "const", ConstKind: "float", ConstVal: "3.14"},
		{Kind: "const", ConstKind: "dec", ConstVal: "123.45"},
		{Kind: "const", ConstKind: "str", ConstVal: "hello"},
		{Kind: "const", ConstKind: "str", ConstVal: strings.Repeat("x", 100)},
		{Kind: "const", ConstKind: "bytes", ConstVal: "rawbytes"},
		{Kind: "const", ConstKind: "enum", ConstVal: "red"},
		{Kind: "const", ConstKind: "set", ConstVal: "a,b"},
		{Kind: "const", ConstKind: "json", ConstVal: `{"k": 1}`},
		{Kind: "const", ConstKind: "bit", ConstVal: "0b101"},
		{Kind: "const", ConstKind: "binlit", ConstVal: "ab"},
	}

	sfCases := []exExprSpec{
		{Kind: "sf", Fn: ast.EQ, Args: []exExprSpec{colA, {Kind: "const", ConstKind: "int", ConstVal: "10"}}},
		{Kind: "sf", Fn: ast.Plus, Args: []exExprSpec{colA, colB}},
		{Kind: "sf", Fn: ast.Cast, Args: []exExprSpec{colA}},
		{Kind: "sf", Fn: ast.In, Args: []exExprSpec{colA, {Kind: "const", ConstKind: "int", ConstVal: "1"}, {Kind: "const", ConstKind: "int", ConstVal: "2"}}},
		{Kind: "sf", Fn: ast.In, Args: []exExprSpec{colPhysTid, {Kind: "const", ConstKind: "int", ConstVal: "-1"}}},
		{Kind: "sf", Fn: ast.LogicAnd, Args: []exExprSpec{
			{Kind: "sf", Fn: ast.GT, Args: []exExprSpec{colB, {Kind: "const", ConstKind: "int", ConstVal: "5"}}},
			{Kind: "sf", Fn: ast.LT, Args: []exExprSpec{colA, {Kind: "const", ConstKind: "int", ConstVal: "100"}}},
		}},
		{Kind: "sf", Fn: ast.Cast, Args: []exExprSpec{colNoOrig}},
	}

	for _, redact := range []string{errors.RedactLogDisable, errors.RedactLogEnable, errors.RedactLogMarker} {
		for _, c := range []exExprSpec{colA, colNoOrig, corCol} {
			emit("expr", redact, c)
		}
		for _, c := range constCases {
			emit("expr", redact, c)
		}
		for _, sf := range sfCases {
			emit("expr", redact, sf)
		}
		// ExplainExpressionList: same col, renamed col, corcol, const, sf
		emit("expr", redact, exExprSpec{
			Kind:     "list",
			Items:    []exExprSpec{colA, colB, corCol, constCases[1], sfCases[1]},
			OutNames: []string{"test.t.a", "", "test.t.c", "", ""},
			OutUIDs:  []int64{1, 9, 5, 10, 11},
		})
		// SortedExplainExpressionList* (mixed + all scalar funcs)
		emit("expr", redact, exExprSpec{
			Kind:  "sorted",
			Items: []exExprSpec{sfCases[0], colB, constCases[6], sfCases[3], sfCases[2]},
		})
		emit("expr", redact, exExprSpec{
			Kind:  "sorted",
			Items: []exExprSpec{sfCases[3], sfCases[0], sfCases[2], sfCases[5]},
		})
		// ExplainColumnList
		emit("expr", redact, exExprSpec{
			Kind:  "cols",
			Items: []exExprSpec{colA, colB, colNoOrig},
		})
	}

	// 2. Aggregation EXPLAIN cases (D08.11 & D09.4).
	aggCases := []exAggSpec{
		{Redact: errors.RedactLogDisable, Funcs: []exAggItemSpec{
			{Name: ast.AggFuncSum, Args: []exExprSpec{colA}},
		}},
		{Redact: errors.RedactLogDisable, GroupBy: []exExprSpec{colB}, Funcs: []exAggItemSpec{
			{Name: ast.AggFuncCount, Args: []exExprSpec{colA}, Distinct: true},
			{Name: ast.AggFuncAvg, Args: []exExprSpec{colA}},
			{Name: ast.AggFuncMin, Args: []exExprSpec{colB}},
			{Name: ast.AggFuncMax, Args: []exExprSpec{colB}},
			{Name: ast.AggFuncFirstRow, Args: []exExprSpec{colNoOrig}},
		}},
		{Redact: errors.RedactLogDisable, GroupBy: []exExprSpec{colB, colA}, Funcs: []exAggItemSpec{
			{Name: ast.AggFuncBitOr, Args: []exExprSpec{colA}},
			{Name: ast.AggFuncBitAnd, Args: []exExprSpec{colA}},
			{Name: ast.AggFuncBitXor, Args: []exExprSpec{colA}},
		}},
		{Redact: errors.RedactLogDisable, Funcs: []exAggItemSpec{
			{
				Name:     ast.AggFuncGroupConcat,
				Args:     []exExprSpec{colA, colB, {Kind: "const", ConstKind: "str", ConstVal: ","}},
				Distinct: true,
				OrderBy: []exOrderSpec{
					{Expr: colA, Desc: true},
					{Expr: colB, Desc: false},
				},
			},
		}},
		{Redact: errors.RedactLogDisable, Funcs: []exAggItemSpec{
			{
				Name: ast.AggFuncGroupConcat,
				Args: []exExprSpec{colA, {Kind: "const", ConstKind: "str", ConstVal: "|"}},
			},
		}},
	}
	for _, redact := range []string{errors.RedactLogDisable, errors.RedactLogEnable, errors.RedactLogMarker} {
		for _, ac := range aggCases {
			ac.Redact = redact
			emit("agg", ac)
		}
		// Add a couple of extra combinations with constants inside agg args & group by.
		emit("agg", exAggSpec{
			Redact:  redact,
			GroupBy: []exExprSpec{sfCases[1], colA},
			Funcs: []exAggItemSpec{
				{Name: ast.AggFuncSum, Args: []exExprSpec{sfCases[2]}},
				{Name: ast.AggFuncCount, Args: []exExprSpec{constCases[1]}},
				{
					Name: ast.AggFuncGroupConcat,
					Args: []exExprSpec{colA, {Kind: "const", ConstKind: "str", ConstVal: ";"}},
					OrderBy: []exOrderSpec{
						{Expr: sfCases[1], Desc: false},
						{Expr: colB, Desc: true},
					},
				},
			},
		})
	}
	// Extra deterministic variations to satisfy Min: 30 easily.
	for i := 0; i < 15; i++ {
		c1 := exExprSpec{Kind: "col", OrigName: fmt.Sprintf("test.t.c%d", i), UID: int64(20 + i)}
		emit("agg", exAggSpec{
			Redact:  errors.RedactLogDisable,
			GroupBy: []exExprSpec{c1},
			Funcs: []exAggItemSpec{
				{Name: ast.AggFuncSum, Args: []exExprSpec{colA}, Distinct: i%2 == 1},
				{Name: ast.AggFuncFirstRow, Args: []exExprSpec{c1}},
			},
		})
	}

	// 3. Full EXPLAIN plan rendering cases (D10.1, D10.9, D09.16).
	baseQueries := []string{
		// Sysbench oltp_read_only SELECTs
		"SELECT c FROM sbtest1 WHERE id = 1",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 5 AND 5",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		"SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		// IndexReader (covering) & IndexLookUp (double read, with & without limit)
		"SELECT k FROM sbtest1 WHERE k BETWEEN 10 AND 50",
		"SELECT k FROM sbtest1 WHERE k BETWEEN 10 AND 50 ORDER BY k DESC",
		"SELECT k FROM sbtest1 ORDER BY k",
		"SELECT c FROM sbtest1 WHERE k = 5",
		"SELECT c FROM sbtest1 WHERE k BETWEEN 1 AND 10 LIMIT 5",
		"SELECT c FROM sbtest1 WHERE k = 5 ORDER BY id LIMIT 2, 3",
		// PointGet variants (PK, unique index, common handle)
		"SELECT a, b FROM t WHERE id = 7",
		"SELECT id, b FROM t WHERE a = 7",
		"SELECT v FROM tc WHERE k1 = 1 AND k2 = 'abc'",
		"SELECT v FROM tu WHERE id = 42",
		// TableFullScan, TableRangeScan, unsigned PK, multi-range
		"SELECT * FROM sbtest1",
		"SELECT * FROM sbtest1 ORDER BY id DESC",
		"SELECT * FROM tu WHERE id > 10 AND id < 100",
		"SELECT * FROM t WHERE id != 5",
		"SELECT * FROM t WHERE b > 10 AND c >= 'ab' AND c < 'ac'",
		"SELECT * FROM t WHERE b IS NULL",
		// Projection, Sort, TopN, Limit, TableDual
		"SELECT id + 1, k * 2, 'lit' FROM sbtest1 WHERE id < 50",
		"SELECT id, k FROM sbtest1 ORDER BY k DESC, id ASC",
		"SELECT id, k FROM sbtest1 ORDER BY k DESC LIMIT 5, 10",
		"SELECT id, k FROM sbtest1 LIMIT 10",
		"SELECT id, k FROM sbtest1 LIMIT 5, 10",
		"SELECT 1, 2 + 3",
		"SELECT c FROM sbtest1 WHERE 1 = 0",
		"SELECT c FROM sbtest1 WHERE id = 1 AND id = 2",
		// StreamAgg & HashAgg variants
		"SELECT COUNT(*), SUM(k), AVG(k), MIN(k), MAX(k) FROM sbtest1",
		"SELECT k, COUNT(*), SUM(id) FROM sbtest1 GROUP BY k",
		"SELECT id, SUM(k) FROM sbtest1 WHERE id < 100 GROUP BY id",
		"SELECT c, COUNT(DISTINCT k) FROM sbtest1 WHERE id < 50 GROUP BY c",
		"SELECT c, SUM(k) FROM sbtest1 WHERE id < 50 GROUP BY c HAVING SUM(k) > 10",
		"SELECT k1, SUM(v) FROM tc GROUP BY k1",
		"SELECT b, GROUP_CONCAT(c ORDER BY c DESC SEPARATOR '|') FROM t GROUP BY b",
	}

	formats := []string{"row", "brief", "verbose", "dot", "tidb_json"}
	for _, q := range baseQueries {
		for _, f := range formats {
			var sql string
			if f == "row" {
				sql = "EXPLAIN " + q
			} else {
				sql = fmt.Sprintf("EXPLAIN FORMAT = '%s' %s", f, q)
			}
			emit("plan", exDDLs, sql, exPlanOpts{})
		}
	}

	// Traditional format & redact modes & IgnoreInlistPlanDigest toggle.
	tTrue, tFalse := true, false
	for _, q := range []string{
		"SELECT c FROM sbtest1 WHERE id = 1",
		"SELECT id, k FROM sbtest1 WHERE id BETWEEN 1 AND 50 AND k > 10 ORDER BY k DESC LIMIT 2, 5",
		"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		"SELECT c FROM sbtest1 WHERE k = 5 LIMIT 3",
	} {
		emit("plan", exDDLs, "EXPLAIN FORMAT = 'traditional' "+q, exPlanOpts{})
		for _, redact := range []string{errors.RedactLogEnable, errors.RedactLogMarker} {
			emit("plan", exDDLs, "EXPLAIN "+q, exPlanOpts{Redact: redact})
		}
		emit("plan", exDDLs, "EXPLAIN "+q, exPlanOpts{IgnoreInlist: &tFalse})
		emit("plan", exDDLs, "EXPLAIN "+q, exPlanOpts{IgnoreInlist: &tTrue})
	}

	// Error cases (format validation & true_card_cost without analyze).
	emit("plan", exDDLs, "EXPLAIN FORMAT = 'true_card_cost' SELECT c FROM sbtest1 WHERE id = 1", exPlanOpts{})
	emit("plan", exDDLs, "EXPLAIN FORMAT = 'json' SELECT c FROM sbtest1 WHERE id = 1", exPlanOpts{})
	emit("plan", exDDLs, "EXPLAIN FORMAT = 'bogus' SELECT c FROM sbtest1 WHERE id = 1", exPlanOpts{})

	// 4. Joins and the batch point get (tidb-rs VSJ-07): the physical joins' and the batch
	// point get's EXPLAIN text, and LogicalJoin.ExplainInfo. The join variables are set on
	// every join record (Go's defaults: inner multi pattern ON, index merge join OFF).
	defJoin := &exJoinVars{InlMulti: true}
	imJoin := &exJoinVars{InlMulti: true, IndexMergeJoin: true}
	joinQueries := []string{
		// hash join: equal, CARTESIAN, other / left / right conditions, outer joins
		"SELECT t1.id, t2.id FROM t t1 JOIN t t2 ON t1.d = t2.d",
		"SELECT t1.id, t2.id FROM t t1 JOIN t t2",
		"SELECT t1.id, t2.id FROM t t1, t t2 WHERE t1.id = 1 AND t2.id = 2",
		"SELECT t1.id, t2.c FROM t t1 JOIN t t2 ON t1.d = t2.d AND t1.c > t2.c",
		"SELECT t1.id, t2.c FROM t t1 LEFT JOIN t t2 ON t1.d = t2.d AND t1.b > 5",
		"SELECT t1.id, t2.c FROM t t1 LEFT JOIN t t2 ON t1.d = t2.d AND t2.b > 5 AND t1.c < t2.c",
		"SELECT t1.id, t2.c FROM t t1 RIGHT JOIN t t2 ON t1.d = t2.d AND t2.b > 1",
		"SELECT t1.id, t2.c FROM t t1 RIGHT JOIN t t2 ON t1.d = t2.d AND t1.b > 1",
		"SELECT * FROM t t1 JOIN t t2 USING (d)",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.d = t2.d AND t1.c = t2.c",
		"SELECT t1.id FROM t t1 LEFT JOIN t t2 ON t1.d = t2.d WHERE t2.id IS NULL",
		// merge join on the handles
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.id = t2.id",
		"SELECT a.c, b.c FROM sbtest1 a LEFT JOIN sbtest1 b ON a.id = b.id",
		"SELECT a.c, b.c FROM sbtest1 a RIGHT JOIN sbtest1 b ON a.id = b.id AND a.k > 3",
		"SELECT a.c, b.c FROM sbtest1 a JOIN sbtest1 b ON a.id = b.id AND a.k < b.k",
		// index joins (outer side filtered, inner side by handle or index)
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.b = t2.id WHERE t1.c = 'x'",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.id = t2.b WHERE t1.c = 'x'",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.id = t2.b AND t1.d > t2.d WHERE t1.c = 'x'",
		"SELECT t1.c, t2.c FROM t t1 LEFT JOIN t t2 ON t1.b = t2.id WHERE t1.c = 'x'",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.id = t2.b AND t2.c > 'a' WHERE t1.c = 'x'",
		"SELECT a.c, b.c FROM sbtest1 a JOIN sbtest1 b ON a.k = b.id WHERE a.c = 'x'",
		"SELECT a.c, b.pad FROM sbtest1 a JOIN sbtest1 b ON a.id = b.k WHERE a.c = 'x'",
		"SELECT t1.c, tc.v FROM t t1 JOIN tc ON t1.id = tc.k1 AND t1.c = tc.k2 WHERE t1.b = 2",
		// three tables, TopN and aggregation over joins
		"SELECT t1.c, t2.c, s.pad FROM t t1 JOIN t t2 ON t1.b = t2.id JOIN sbtest1 s ON s.id = t2.a WHERE t1.c = 'x' ORDER BY t1.c LIMIT 10",
		"SELECT t1.d, COUNT(*) FROM t t1 JOIN t t2 ON t1.d = t2.d GROUP BY t1.d",
		"SELECT COUNT(DISTINCT t2.c) FROM t t1 JOIN t t2 ON t1.id = t2.b WHERE t1.c = 'x' AND t2.d < 10",
		// batch point get: int handle, unique index, clustered common handle, unsigned handle
		"SELECT * FROM t WHERE id IN (1, 2, 3)",
		"SELECT id, b FROM t WHERE a IN (3, 1, 2)",
		"SELECT * FROM tc WHERE (k1, k2) IN ((1, 'a'), (2, 'b'))",
		"SELECT * FROM tu WHERE id IN (1, 18446744073709551615)",
		"SELECT c FROM sbtest1 WHERE id IN (5, 3, 5)",
		"SELECT * FROM t WHERE id IN (1, 2) ORDER BY id DESC",
		"SELECT * FROM t WHERE a IN (1, 2) ORDER BY a",
	}
	for _, q := range joinQueries {
		for _, f := range formats {
			var sql string
			if f == "row" {
				sql = "EXPLAIN " + q
			} else {
				sql = fmt.Sprintf("EXPLAIN FORMAT = '%s' %s", f, q)
			}
			g.Add("sys/join_plan", "plan", exDDLs, sql, exPlanOpts{Join: defJoin})
		}
	}
	// Redaction of the join conditions and the batch point get, the normalized text with the
	// IN list digest flag, and the index merge join (tidb_enable_index_merge_join=ON).
	for _, q := range []string{
		"SELECT t1.id, t2.c FROM t t1 LEFT JOIN t t2 ON t1.d = t2.d AND t1.b > 5 AND t1.c < 'x'",
		"SELECT t1.id, t2.c FROM t t1 JOIN t t2 ON t1.d = t2.d AND t1.c > t2.c AND t2.b IN (1, 2)",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.id = t2.b AND t2.c > 'a' WHERE t1.c = 'x'",
		"SELECT a.c, b.c FROM sbtest1 a RIGHT JOIN sbtest1 b ON a.id = b.id AND a.k > 3",
		"SELECT * FROM t WHERE id IN (1, 2, 3)",
	} {
		for _, redact := range []string{errors.RedactLogEnable, errors.RedactLogMarker} {
			g.Add("sys/join_plan", "plan", exDDLs, "EXPLAIN "+q, exPlanOpts{Redact: redact, Join: defJoin})
		}
		g.Add("sys/join_plan", "plan", exDDLs, "EXPLAIN "+q, exPlanOpts{IgnoreInlist: &tTrue, Join: defJoin})
	}
	for _, q := range []string{
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.b = t2.id WHERE t1.c = 'x'",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.id = t2.b WHERE t1.c = 'x'",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.id = t2.b AND t1.d > t2.d WHERE t1.c = 'x'",
		"SELECT a.c, b.pad FROM sbtest1 a JOIN sbtest1 b ON a.id = b.k WHERE a.c = 'x'",
		"SELECT t1.c, tc.v FROM t t1 JOIN tc ON t1.id = tc.k1 AND t1.c = tc.k2 WHERE t1.b = 2",
		"SELECT t1.c, t2.c FROM t t1 LEFT JOIN t t2 ON t1.b = t2.id WHERE t1.c = 'x'",
	} {
		for _, f := range []string{"row", "brief", "verbose"} {
			sql := fmt.Sprintf("EXPLAIN FORMAT = '%s' %s", f, q)
			g.Add("sys/join_plan", "plan", exDDLs, sql, exPlanOpts{Join: imJoin})
		}
	}
	// LogicalJoin.ExplainInfo of the built plan (before the logical optimization).
	for _, q := range []string{
		"SELECT * FROM t t1 JOIN t t2 ON t1.d = t2.d",
		"SELECT * FROM t t1 JOIN t t2",
		"SELECT * FROM t t1, t t2 WHERE t1.id = t2.id",
		"SELECT * FROM t t1 JOIN t t2 ON t1.d = t2.d AND t1.c > t2.c",
		"SELECT * FROM t t1 LEFT JOIN t t2 ON t1.d = t2.d AND t1.b > 5",
		"SELECT * FROM t t1 LEFT JOIN t t2 ON t1.d = t2.d AND t2.b > 5 AND t1.c < t2.c",
		"SELECT * FROM t t1 RIGHT JOIN t t2 ON t1.d = t2.d AND t2.b > 1 AND t1.b < 3",
		"SELECT * FROM t t1 JOIN t t2 USING (d)",
		"SELECT * FROM t t1 NATURAL JOIN t t2",
		"SELECT * FROM t t1 JOIN t t2 ON t1.id = t2.b AND t1.a = t2.a AND t1.c = 'x'",
		"SELECT * FROM t t1 JOIN t t2 ON t1.id = t2.b JOIN sbtest1 s ON s.id = t2.a AND s.k > 1",
		"SELECT * FROM t t1 LEFT JOIN (t t2 JOIN tc ON t2.id = tc.k1) ON t1.b = t2.id",
		"SELECT * FROM t t1 JOIN t t2 ON t1.c = t2.c AND t1.id + 1 = t2.b",
		"SELECT * FROM tu JOIN t ON tu.id = t.id AND tu.s = t.c",
	} {
		g.Add("sys/ljoin", "ljoin", exDDLs, q)
	}

	// The schema of the tidb-rs session tests (crates/session/src/tests.rs, join_info_schema
	// with an index on t2.a): the EXPLAIN text the session-level join tests compare with.
	sessDDLs := []string{
		"CREATE TABLE sbtest1 (id BIGINT NOT NULL PRIMARY KEY, c CHAR(120))",
		"CREATE TABLE t2 (a INT, b INT, KEY idx_a (a))",
	}
	emit("tables", sessDDLs)
	for _, q := range []string{
		"SELECT s1.c, s2.c FROM sbtest1 s1 JOIN sbtest1 s2 ON s1.id = s2.id",
		"SELECT s1.c, s2.c FROM sbtest1 s1 LEFT JOIN sbtest1 s2 ON s1.id = s2.id",
		"SELECT x.a, y.b FROM t2 x JOIN t2 y ON x.b = y.b",
		"SELECT x.a, y.a FROM t2 x LEFT JOIN t2 y ON x.b = y.b AND y.a > 1",
		"SELECT x.a, y.a FROM t2 x RIGHT JOIN t2 y ON x.b = y.b",
		"SELECT s1.c, s2.c FROM sbtest1 s1 JOIN sbtest1 s2 WHERE s1.id = 1 AND s2.id = 2",
		"SELECT t2.a, sbtest1.c FROM t2 JOIN sbtest1 ON t2.b = sbtest1.id WHERE t2.a = 1",
		"SELECT t2.b, sbtest1.c FROM t2 LEFT JOIN sbtest1 ON t2.b = sbtest1.id WHERE t2.a = 1",
		"SELECT sbtest1.c, t2.b FROM sbtest1 JOIN t2 ON sbtest1.id = t2.a WHERE sbtest1.c = 'c03'",
		"SELECT id, c FROM sbtest1 WHERE id IN (3, 1, 9, 3)",
		"SELECT s1.c, s2.c FROM sbtest1 s1 JOIN sbtest1 s2 ON s1.id + 1 = s2.id WHERE s1.c = 'c03'",
		"SELECT s1.id, s1.c, s2.id, s2.c FROM sbtest1 s1 LEFT JOIN sbtest1 s2 ON s1.id = s2.id + 0",
	} {
		for _, f := range []string{"row", "brief"} {
			var sql string
			if f == "row" {
				sql = "EXPLAIN " + q
			} else {
				sql = fmt.Sprintf("EXPLAIN FORMAT = '%s' %s", f, q)
			}
			g.Add("sys/session_join_plan", "plan", sessDDLs, sql, exPlanOpts{Join: defJoin})
		}
	}
	emit("tables", exDDLs)

	// Random single-table queries across formats to strengthen coverage.
	randFormats := []string{"row", "brief", "verbose", "dot", "tidb_json"}
	randCols := []string{"id", "k", "c", "pad"}
	for i := 0; i < 40; i++ {
		f := randFormats[r.IntN(len(randFormats))]
		col := randCols[r.IntN(len(randCols))]
		lo := r.IntN(50) + 1
		hi := lo + r.IntN(200)
		var q string
		switch i % 4 {
		case 0:
			q = fmt.Sprintf("SELECT %s FROM sbtest1 WHERE id BETWEEN %d AND %d", col, lo, hi)
		case 1:
			q = fmt.Sprintf("SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN %d AND %d", lo, hi)
		case 2:
			q = fmt.Sprintf("SELECT %s FROM sbtest1 WHERE id >= %d ORDER BY k DESC LIMIT %d", col, lo, r.IntN(20)+1)
		case 3:
			q = fmt.Sprintf("SELECT DISTINCT %s FROM sbtest1 WHERE k BETWEEN %d AND %d ORDER BY %s", col, lo, hi, col)
		}
		g.Add("rand/plan", "plan", exDDLs, fmt.Sprintf("EXPLAIN FORMAT = '%s' %s", f, q), exPlanOpts{})
	}

	// 5. The plan and SQL digests (explain_digest.go), after the records above.
	explainDigestGenerate(g, baseQueries, joinQueries)

	// 6. The statements summary records (explain_stmtsummary.go), with their own random source.
	stmtSummaryGenerate(g)

	// 7. EXPLAIN ANALYZE (tidb-rs D12.12): the queries above in every format with runtime
	// stats drawn from the seed; some operators get none, some only cop stats.
	analyzeFormats := []string{"", "brief", "verbose", "tidb_json", "dot", "plan_cache"}
	analyzeQueries := []string{
		"SELECT c FROM sbtest1 WHERE id = 1",
		"SELECT c FROM sbtest1 WHERE id IN (1, 2, 3)",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT k, COUNT(*), SUM(id) FROM sbtest1 GROUP BY k",
		"SELECT c FROM sbtest1 WHERE k BETWEEN 1 AND 10 LIMIT 5",
		"SELECT id, k FROM sbtest1 ORDER BY k DESC LIMIT 5, 10",
		"SELECT id + 1, k * 2 FROM sbtest1 WHERE id < 50",
		"SELECT * FROM t WHERE b > 10 AND c >= 'ab' AND c < 'ac'",
		"SELECT 1, 2 + 3",
	}
	durations := []int64{0, 999, 1500, 123456, 2000000, 1500000000, 75000000000}
	pick := func(xs []int64) int64 { return xs[r.IntN(len(xs))] }
	// genStats draws the runtime stats of one record (8 positions of the flattened plan).
	genStats := func() []exOpStats {
		var stats []exOpStats
		for pos := 0; pos < 8; pos++ {
			st := exOpStats{Pos: pos}
			if r.IntN(10) < 7 {
				st.Basic = []int64{pick(durations), int64(r.IntN(2000)), int64(r.IntN(4) + 1)}
			}
			if r.IntN(10) < 5 {
				c := &exCopStats{}
				for n := r.IntN(4) + 1; n > 0; n-- {
					c.Tasks = append(c.Tasks, [3]int64{pick(durations), int64(r.IntN(5000)), int64(r.IntN(9) + 1)})
				}
				if r.IntN(2) == 0 {
					c.Scan = []int64{int64(r.IntN(10000)), int64(r.IntN(10000)), int64(r.IntN(1 << 20)),
						int64(r.IntN(100)), int64(r.IntN(100)), int64(r.IntN(3)), int64(r.IntN(4096)), pick(durations)}
				}
				if r.IntN(2) == 0 {
					c.Time = []int64{pick(durations), pick(durations), pick(durations), pick(durations)}
				}
				st.Cop = c
			}
			if r.IntN(10) < 3 {
				st.Conc = &exConc{Name: "Concurrency", Num: r.IntN(3)}
			}
			if pos == 0 && r.IntN(10) < 8 {
				st.RU = []float64{float64(r.IntN(1000)) / 7, float64(r.IntN(10)) / 3}
			}
			if r.IntN(2) == 0 {
				m := int64(r.IntN(1 << 22))
				st.Mem = &m
			}
			if r.IntN(5) == 0 {
				d := int64(r.IntN(1 << 12))
				st.Disk = &d
			}
			stats = append(stats, st)
		}
		return stats
	}
	for _, q := range analyzeQueries {
		for _, f := range analyzeFormats {
			sql := "EXPLAIN ANALYZE " + q
			if f != "" {
				sql = fmt.Sprintf("EXPLAIN ANALYZE FORMAT = '%s' %s", f, q)
			}
			stats := genStats()
			g.Add("sys/analyze", "analyze", exDDLs, sql, exPlanOpts{}, stats)
		}
	}
	// No stats at all, and an operator without stats among others.
	g.Add("sys/analyze", "analyze", exDDLs, "EXPLAIN ANALYZE SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c", exPlanOpts{}, []exOpStats{})
	g.Add("sys/analyze", "analyze", exDDLs, "EXPLAIN ANALYZE FORMAT = 'tidb_json' SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c", exPlanOpts{}, []exOpStats{})

	// 7. FORMAT = 'cost_trace': the only format whose ANALYZE row adds a column (estCost,
	// then costFormula, before actRows; common_plans.go:1151-1156). After the records above,
	// so they stay byte-identical.
	for _, q := range analyzeQueries {
		g.Add("sys/analyze", "analyze", exDDLs, "EXPLAIN ANALYZE FORMAT = 'cost_trace' "+q, exPlanOpts{}, genStats())
	}

	// 8. TiFlash replicas (tiflash_opts.go; tidb-rs specs/DEF.MPP-mpp-planner/spec.md §6.2,
	// part MP0): smoke records of the option, after all others, between a "tables" record
	// with the replica and one without it. Only TiFlash paths (tidb_isolation_read_engines =
	// 'tiflash', stream count 8), and the default engines with the fine-grained shuffle off.
	tf := []string{"sbtest1"}
	g.Add("sys/tables", "tables", exDDLs, tf)
	for _, q := range []string{
		"EXPLAIN SELECT c FROM sbtest1 WHERE id > 5",
		"EXPLAIN SELECT k, COUNT(*) FROM sbtest1 GROUP BY k",
	} {
		for _, o := range []tfOpts{
			{TiFlash: tf, Engines: "tiflash", StreamCount: 8},
			{TiFlash: tf, StreamCount: -1},
		} {
			g.Add("sys/tiflash", "plan", exDDLs, q, exPlanOpts{tfOpts: o})
		}
	}
	g.Add("sys/tables", "tables", exDDLs)

	// 9. The encoded plan and snappy (explain_encode.go), after the records above.
	explainEncodeGenerate(g, baseQueries, joinQueries, analyzeQueries, genStats)

	// 10. The binary plan (explain_binary.go), after the records above.
	explainBinaryGenerate(g, baseQueries, joinQueries, analyzeQueries, genStats)

	// 11. NormalizeKeepHint (explain_digest.go), after all records above so they stay byte-identical.
	explainNormalizeKeepHintGenerate(g, baseQueries, joinQueries)

	// 12. The plan hints (explain_hint.go), after the records above.
	explainHintGenerate(g, baseQueries, joinQueries)

	// 13. IndexMerge EXPLAIN records (tidb-rs D10.7 IM1b), after all records above.
	imQueries := []string{
		"SELECT * FROM sbtest1 WHERE id = 1 OR k = 2",
		"SELECT * FROM t WHERE a = 1 OR b = 2",
		"SELECT /*+ USE_INDEX_MERGE(t, uk_a, idx_b) */ * FROM t WHERE a = 1 AND b = 2",
		"SELECT * FROM sbtest1 WHERE id = 1 OR k = 2 ORDER BY id LIMIT 5",
		"SELECT * FROM t WHERE a = 1 OR b = 2 LIMIT 5",
		"SELECT * FROM t WHERE (a = 1 AND c = 'x') OR (b = 2 AND c = 'y')",
	}
	imFormats := []string{"", "brief", "verbose", "dot", "tidb_json"}
	for _, q := range imQueries {
		for _, f := range imFormats {
			sql := "EXPLAIN " + q
			if f != "" {
				sql = fmt.Sprintf("EXPLAIN FORMAT = '%s' %s", f, q)
			}
			g.Add("sys/index_merge", "plan", exDDLs, sql, exPlanOpts{})
		}
	}
}

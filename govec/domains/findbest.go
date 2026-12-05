package domains

// Domain "findbest": FindBestTask and the access paths of the first vertical slice (tidb-rs
// VS1-28, specs/D10.2-find-best-task): the final physical plan of a query after the whole
// DoOptimize (logical optimization, statistics derivation, FindBestTask, postOptimize), and
// the index pruning of the statistics loading point (PruneIndexesByWhereAndOrder).
//
// Records:
//   - "tables": as domain "selectbuild" (the same DDLs plus fbDDLs).
//   - "plan": args [ddls, sql, opts] (opts as optdriver's) -> the query is parsed,
//     preprocessed, walked by the query block hint handler, built, its flags adjusted and
//     run through core.DoOptimize with those flags minus the two statistics loading points
//     (CollectPredicateColumnsPoint, SyncWaitStatsLoadPoint: the mock context has no
//     statistics handle, see optdriver). The mock context gets a mock domain without a
//     statistics handle, so every table has pseudo statistics (as the new stack of tidb-rs).
//     Output {"plan": node, "plan_id", "w": [warnings]}, {"err", "code"}, {"unsupported": tp}
//     (an operator outside the slice in the logical plan) or {"panic": message}.
//     A node is {"tp", "id", "schema": [column strings]} plus, by type (no row counts and no
//     costs, as the plan columns of EXPLAIN without estRows / estCost):
//     TableReader {"store", "tbl": the table plan}, TableScan {"table", "ranges": [range
//     strings], "access", "filter", "keep", "desc"}, PointGet {"table", "handle", "index",
//     "values", "access"}, Selection {"conds"}, Projection {"exprs"}, Sort / TopN {"by"},
//     TopN / Limit {"offset", "count"}, TableDual {"rows"}, any other operator {"other": true}
//     (IndexReader, IndexLookUp, ...: the index paths of tidb-rs are a boundary).
//     HashJoin / MergeJoin (tidb-rs VSJ-03) {"joinType", "inner", "lConds", "rConds",
//     "oConds", "lKeys", "rKeys", "nullEQ"} plus HashJoin {"eq", "naEq", "outerBuild",
//     "conc"} and MergeJoin {"desc"}; they appear with opts.join_rules (fbSupported,
//     fbJoinMaskedRules, fbJoinQueries).
//     Expressions are their StringWithCtx (the text of EXPLAIN's operator info).
//   - "prune": args [ddls, sql, interesting columns (positions in the DataSource's schema),
//     threshold, fill] -> the query is built (no optimization); the DataSource's paths
//     (FullIdxCols filled by IndexInfo2Cols when fill is true, as after fillIndexPath; nil
//     otherwise, as at the statistics loading point) are pruned by
//     rule.PruneIndexesByWhereAndOrder. Output {"kept": [path names], "single": [IsSingleScan
//     of every path afterwards]} or {"err", "code"}.

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/aggregation"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/planner/property"
	plannerutil "github.com/pingcap/tidb/pkg/planner/util"
	"github.com/pingcap/tidb/pkg/planner/util/optimizetrace"
	"github.com/pingcap/tidb/pkg/util/collate"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/pingcap/tidb/pkg/util/ranger"
)

const findbestSeed = 20261123

var fbMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "findbest",
		Seed:     findbestSeed,
		Coverage: findbestCoverage,
		Blocks:   []string{"D10.2", "D09.13", "D10.6", "D09.0", "D13.1", "D09.7", "D09.14"},
		Exempt:   findbestExempt(),
		Gzip:     true,
		Generate: findbestGenerate,
		Exec:     findbestExec,
	})
}

var findbestCoverage = map[string]vec.Coverage{
	"tables": {Min: 1},
	"plan": {Min: 1500, GoFuncs: []string{
		// find_best_task.go
		"findBestTask", "enumeratePhysicalPlans4Task", "iteratePhysicalPlan4BaseLogical", "compareTaskCost",
		"getTaskPlanCost", "appendCandidate4PhysicalOptimizeOp", "findBestTask4LogicalTableDual",
		"findBestTask4LogicalDataSource", "tryToGetDualTask", "compareBool", "compareIndexBack", "compareGlobalIndex",
		"compareCandidates", "isCandidatesPseudo", "comparePseudo", "compareEqOrIn", "isFullIndexMatch", "matchProperty",
		"getTableCandidate", "getIndexCandidate", "skylinePruning", "candidatePath.hasOnlyEqualPredicatesInDNF",
		"candidatePath.equalPredicateCount", "getPruningInfo", "isPointGetConvertableSchema", "exploreEnforcedPlan",
		"indexCoveringColumn", "isIndexColsCoveringCol", "isIndexCoveringColumns", "isIndexCoveringCondition",
		"isSingleScan", "SplitSelCondsWithVirtualColumn", "splitIndexFilterConditions", "convertToTableScan",
		"convertToPointGet", "convertToIndexScan", "PhysicalTableScan.addPushedDownSelection", "getOriginalPhysicalTableScan",
		"PhysicalTableScan.appendExtraHandleCol",
		"GroupRangesByCols", "PhysicalIndexScan.initSchema", "PhysicalIndexScan.addSelectionConditionForGlobalIndex",
		"PhysicalIndexScan.addPushedDownSelection", "getOriginalPhysicalIndexScan",
		"appendCandidate", "pushDownNot",
		// stats.go
		"deriveStats4DataSource", "fillIndexPath", "deriveIndexPathStats", "deriveTablePathStats",
		"deriveCommonHandleTablePathStats", "detachCondAndBuildRangeForPath", "getGeneralAttributesFromPaths",
		"getGroupNDVs", "initStats", "deriveStatsByFilter", "derivePathStatsAndTryHeuristics",
		// logicalop
		"BaseLogicalPlan.FindBestTask", "BaseLogicalPlan.PreparePossibleProperties", "DataSource.FindBestTask",
		"DataSource.PreparePossibleProperties", "LogicalProjection.PreparePossibleProperties",
		"LogicalSelection.PreparePossibleProperties", "LogicalSort.PreparePossibleProperties",
		"LogicalTopN.PreparePossibleProperties", "LogicalTableDual.FindBestTask",
		"pkg/planner/core/property_cols_prune.go:preparePossibleProperties",
		// the statistics derivation of the slice's operators (D10.6)
		"BaseLogicalPlan.DeriveStats", "BaseLogicalPlan.ExtractColGroups", "BaseLogicalPlan.RecursiveDeriveStats",
		"DataSource.DeriveStats", "LogicalLimit.DeriveStats", "LogicalProjection.DeriveStats",
		"LogicalProjection.ExtractColGroups", "LogicalSelection.DeriveStats", "LogicalTableDual.DeriveStats",
		"LogicalTopN.DeriveStats", "LogicalProjection.getGroupNDVs",
		"AdjustRowCountForTableScanByLimit", "crossEstimateTableRowCount",
		"AdjustRowCountForIndexScanByLimit", "crossEstimateIndexRowCount",
		// D09.0 / D13.1 helpers of the table, index and point get tasks
		"PointGetPlan.Init", "PhysicalIndexScan.Init", "PhysicalIndexReader.Init", "PhysicalIndexLookUpReader.Init",
		"basePhysicalAgg.initForHash", "basePhysicalAgg.initForStream",
		"optimizeByShuffle", "isSafePointGetPath4PlanCache", "isSafePointGetPath4PlanCacheScenario1",
		// the index pruning's ShouldPreferIndexMerge (skyline pruning)
		"ShouldPreferIndexMerge",
		// the statistics loading point: the interesting columns and the index pruning
		"CollectColumnStatsUsage", "newColumnStatsUsageCollector",
		"columnStatsUsageCollector.addPredicateColumn", "columnStatsUsageCollector.addPredicateColumnsFromExpressions",
		"columnStatsUsageCollector.collectFromPlan", "columnStatsUsageCollector.collectInterestingColumnsForDataSource",
		"columnStatsUsageCollector.collectPredicateColumnsForDataSource", "columnStatsUsageCollector.updateColMap",
		"columnStatsUsageCollector.updateColMapFromExpressions",
		"CollectPredicateColumnsPoint.Optimize", "CollectPredicateColumnsPoint.Name",
		"CollectPredicateColumnsPoint.pruneIndexesForAllDataSources",
		"CollectPredicateColumnsPoint.collectAndPruneDataSources", "pruneIndexesForDataSource",
		// the index joins (tidb-rs VSJ-05a, the sys/index_join records): index_join_path.go and
		// the Init of the three joins (D09.0)
		"getIndexCandidateForIndexJoin", "getBestIndexJoinPathResult", "indexJoinPathBuild",
		"indexJoinPathBuildColManager", "indexJoinPathBuildTmpRange", "indexJoinPathCompare",
		"indexJoinPathConstructResult", "indexJoinPathFindUsefulEQIn", "indexJoinPathNewMutableRange",
		"indexJoinPathRangeInfo", "indexJoinPathRemoveUselessEQIn", "indexJoinPathTmpInit",
		"indexJoinPathUpdateTmpRange", "appendTailTemplateRange", "mutableIndexJoinRange.Range",
		"ColWithCmpFuncManager.String", "ColWithCmpFuncManager.appendNewExpr", "ColWithCmpFuncManager.resolveIndices",
		"PhysicalIndexJoin.Init", "PhysicalIndexHashJoin.Init", "PhysicalIndexMergeJoin.Init",
	}},
	"prune": {Min: 300, GoFuncs: []string{
		"PruneIndexesByWhereAndOrder", "buildColumnRequirements", "buildFinalResult", "buildOrderingKey",
		"calculateScoreFromCoverage", "findSingleInterestingColumn", "newIndexSelectionState",
		"recordConsecutiveColumns", "scoreAndSort", "scoreIndexPath", "selectIndexes", "shouldAddIndex",
		"shouldAddIndexWithConsecutive", "shouldAddIndexWithoutConsecutive",
	}},
}

// fbDDLs: the selectbuild tables plus a table with many secondary indexes (the index
// pruning keeps at most max(threshold, 10) of them).
var fbDDLs = append(append([]string{}, sbDDLs...),
	"CREATE TABLE tm (a INT, b INT, c INT, d INT, e INT, f VARCHAR(20), KEY ia(a), KEY ib(b), KEY iab(a, b), "+
		"KEY iba(b, a), KEY ic(c), KEY icd(c, d), KEY ide(d, e), KEY ie(e), KEY ifp(f(5)), KEY iaf(a, f), "+
		"KEY ibcd(b, c, d), UNIQUE KEY uae(a, e), KEY iff(f))",
)

// ---------------------------------------------------------------- dumps

func fbStr(sctx *mock.Context, e expression.Expression) any {
	return vec.GoString(e.StringWithCtx(sctx.GetExprCtx().GetEvalCtx(), errors.RedactLogDisable))
}

func fbStrs[T expression.Expression](sctx *mock.Context, es []T) []any {
	out := []any{}
	for _, e := range es {
		out = append(out, fbStr(sctx, e))
	}
	return out
}

func fbBy(sctx *mock.Context, by []*plannerutil.ByItems) []any {
	out := []any{}
	for _, b := range by {
		out = append(out, []any{fbStr(sctx, b.Expr), b.Desc})
	}
	return out
}

func fbAggFuncs(sctx *mock.Context, aggs []*aggregation.AggFuncDesc) []any {
	out := make([]any, 0, len(aggs))
	for _, a := range aggs {
		out = append(out, []any{a.Name, fbStrs(sctx, a.Args), a.HasDistinct, int(a.Mode), fbBy(sctx, a.OrderByItems)})
	}
	return out
}

// fbGroupedRanges normalizes GroupedRanges deterministically: Go's GroupRangesByCols
// iterates a map in random order, so groups are sorted lexicographically by their
// canonical range string list (M-MAPORDER).
func fbGroupedRanges(groups [][]*ranger.Range) []any {
	if len(groups) == 0 {
		return []any{}
	}
	type entry struct {
		key string
		val []any
	}
	entries := make([]entry, 0, len(groups))
	for _, g := range groups {
		strs := make([]string, 0, len(g))
		vals := make([]any, 0, len(g))
		for _, r := range g {
			s := r.String()
			strs = append(strs, s)
			vals = append(vals, vec.GoString(s))
		}
		entries = append(entries, entry{key: strings.Join(strs, "\x00"), val: vals})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = e.val
	}
	return out
}

func fbDump(sctx *mock.Context, p base.PhysicalPlan) map[string]any {
	o := map[string]any{"tp": p.TP(), "id": p.ID(), "schema": fbStrs(sctx, p.Schema().Columns)}
	switch x := p.(type) {
	case *core.PhysicalTableReader:
		o["store"] = x.StoreType.Name()
		o["tbl"] = fbDump(sctx, x.GetTablePlan())
	case *core.PhysicalTableScan:
		o["table"] = x.Table.Name.O
		ranges := []any{}
		for _, r := range x.Ranges {
			ranges = append(ranges, vec.GoString(r.String()))
		}
		o["ranges"] = ranges
		if len(x.GroupedRanges) > 0 || len(x.GroupByColIdxs) > 0 {
			o["groupedRanges"] = fbGroupedRanges(x.GroupedRanges)
			idxs := make([]any, 0, len(x.GroupByColIdxs))
			for _, idx := range x.GroupByColIdxs {
				idxs = append(idxs, idx)
			}
			o["groupByColIdxs"] = idxs
		}
		o["access"] = fbStrs(sctx, x.AccessCondition)
		o["keep"], o["desc"] = x.KeepOrder, x.Desc
	case *core.PhysicalIndexReader:
		idxPlans := make([]any, 0, len(x.IndexPlans))
		for _, ip := range x.IndexPlans {
			idxPlans = append(idxPlans, []any{ip.TP(), ip.ID()})
		}
		o["indexPlans"] = idxPlans
		if len(x.IndexPlans) > 0 {
			o["idx"] = fbDump(sctx, x.IndexPlans[len(x.IndexPlans)-1])
		}
		o["outputCols"] = fbStrs(sctx, x.OutputColumns)
	case *core.PhysicalIndexLookUpReader:
		idxPlans := make([]any, 0, len(x.IndexPlans))
		for _, ip := range x.IndexPlans {
			idxPlans = append(idxPlans, []any{ip.TP(), ip.ID()})
		}
		o["indexPlans"] = idxPlans
		tblPlans := make([]any, 0, len(x.TablePlans))
		for _, tp := range x.TablePlans {
			tblPlans = append(tblPlans, []any{tp.TP(), tp.ID()})
		}
		o["tablePlans"] = tblPlans
		if len(x.IndexPlans) > 0 {
			o["idx"] = fbDump(sctx, x.IndexPlans[len(x.IndexPlans)-1])
		}
		if len(x.TablePlans) > 0 {
			o["tbl"] = fbDump(sctx, x.TablePlans[len(x.TablePlans)-1])
		}
		o["indexLookUpPushDown"] = x.IndexLookUpPushDown
		unoKeys := make([]int, 0, len(x.IndexPlansUnNatureOrders))
		for k := range x.IndexPlansUnNatureOrders {
			unoKeys = append(unoKeys, k)
		}
		sort.Ints(unoKeys)
		uno := make([]any, 0, len(unoKeys))
		for _, k := range unoKeys {
			uno = append(uno, []any{k, x.IndexPlansUnNatureOrders[k]})
		}
		o["indexPlansUnNatureOrders"] = uno
		o["paging"] = x.Paging
		o["keepOrder"] = cvGetField(x, "keepOrder").Bool()
		if x.PushedLimit != nil {
			o["pushedLimit"] = map[string]any{"offset": x.PushedLimit.Offset, "count": x.PushedLimit.Count}
		}
		if x.ExtraHandleCol != nil {
			o["extraHandle"] = vec.GoString(x.ExtraHandleCol.StringWithCtx(sctx.GetExprCtx().GetEvalCtx(), errors.RedactLogDisable))
		}
		o["commonHandleCols"] = fbStrs(sctx, x.CommonHandleCols)
	case *core.PhysicalLocalIndexLookUp:
		offs := make([]any, 0, len(x.IndexHandleOffsets))
		for _, v := range x.IndexHandleOffsets {
			offs = append(offs, v)
		}
		o["indexHandleOffsets"] = offs
	case *core.PhysicalIndexScan:
		o["table"] = x.Table.Name.O
		o["index"] = x.Index.Name.O
		ranges := []any{}
		for _, r := range x.Ranges {
			ranges = append(ranges, vec.GoString(r.String()))
		}
		o["ranges"] = ranges
		o["groupedRanges"] = fbGroupedRanges(x.GroupedRanges)
		idxs := make([]any, 0, len(x.GroupByColIdxs))
		for _, idx := range x.GroupByColIdxs {
			idxs = append(idxs, idx)
		}
		o["groupByColIdxs"] = idxs
		o["access"] = fbStrs(sctx, x.AccessCondition)
		o["keep"], o["desc"] = x.KeepOrder, x.Desc
		o["doubleRead"] = x.DoubleRead
	case *core.PointGetPlan:
		o["table"] = x.TblInfo.Name.O
		if x.Handle != nil {
			o["handle"] = x.Handle.IntValue()
		}
		if x.IndexInfo != nil {
			o["index"] = x.IndexInfo.Name.O
		}
		vals := []any{}
		for _, d := range x.IndexValues {
			s, _ := d.ToString()
			vals = append(vals, vec.GoString(s))
		}
		o["values"] = vals
		o["access"] = fbStrs(sctx, x.AccessConditions)
	case *core.PhysicalSelection:
		o["conds"] = fbStrs(sctx, x.Conditions)
	case *core.PhysicalProjection:
		o["exprs"] = fbStrs(sctx, x.Exprs)
	case *core.PhysicalSort:
		o["by"] = fbBy(sctx, x.ByItems)
	case *core.PhysicalTopN:
		o["by"] = fbBy(sctx, x.ByItems)
		o["offset"], o["count"] = x.Offset, x.Count
	case *core.PhysicalLimit:
		o["offset"], o["count"] = x.Offset, x.Count
	case *core.PhysicalTableDual:
		o["rows"] = x.RowCount
	case *core.PhysicalHashAgg:
		o["funcs"] = fbAggFuncs(sctx, x.AggFuncs)
		o["gby"] = fbStrs(sctx, x.GroupByItems)
		o["isFinal"] = x.IsFinalAgg()
		o["mppMode"] = int(x.MppRunMode)
	case *core.PhysicalStreamAgg:
		o["funcs"] = fbAggFuncs(sctx, x.AggFuncs)
		o["gby"] = fbStrs(sctx, x.GroupByItems)
		o["isFinal"] = x.IsFinalAgg()
	case *core.PhysicalHashJoin:
		fbJoinDump(sctx, o, x.JoinType, x.InnerChildIdx, x.LeftConditions, x.RightConditions, x.OtherConditions,
			x.LeftJoinKeys, x.RightJoinKeys, x.IsNullEQ)
		o["eq"] = fbStrs(sctx, x.EqualConditions)
		o["naEq"] = fbStrs(sctx, x.NAEqualConditions)
		o["outerBuild"] = x.UseOuterToBuild
		o["conc"] = x.Concurrency
	case *core.PhysicalMergeJoin:
		fbJoinDump(sctx, o, x.JoinType, x.InnerChildIdx, x.LeftConditions, x.RightConditions, x.OtherConditions,
			x.LeftJoinKeys, x.RightJoinKeys, x.IsNullEQ)
		o["desc"] = x.Desc
	case *core.PhysicalIndexJoin:
		fbIndexJoinDump(sctx, o, x)
	case *core.PhysicalIndexHashJoin:
		fbIndexJoinDump(sctx, o, &x.PhysicalIndexJoin)
		o["keepOuterOrder"] = x.KeepOuterOrder
	case *core.PhysicalIndexMergeJoin:
		fbIndexJoinDump(sctx, o, &x.PhysicalIndexJoin)
		offs := []any{}
		for _, v := range x.KeyOff2KeyOffOrderByIdx {
			offs = append(offs, v)
		}
		o["keyOff2KeyOffOrderByIdx"] = offs
		o["needOuterSort"], o["desc"] = x.NeedOuterSort, x.Desc
		o["nCmp"], o["nOuterCmp"] = len(x.CompareFuncs), len(x.OuterCompareFuncs)
	default:
		o["other"] = true
	}
	children := []any{}
	for _, c := range p.Children() {
		children = append(children, fbDump(sctx, c))
	}
	o["children"] = children
	return o
}

// fbJoinDump: the fields of a physical join (tidb-rs VSJ-03).
func fbJoinDump(sctx *mock.Context, o map[string]any, jt logicalop.JoinType, inner int, l, r, oth []expression.Expression,
	lk, rk []*expression.Column, nullEQ []bool) {
	o["joinType"] = jt.String()
	o["inner"] = inner
	o["lConds"], o["rConds"], o["oConds"] = fbStrs(sctx, l), fbStrs(sctx, r), fbStrs(sctx, oth)
	o["lKeys"], o["rKeys"] = fbStrs(sctx, lk), fbStrs(sctx, rk)
	ne := []any{}
	for _, b := range nullEQ {
		ne = append(ne, b)
	}
	o["nullEQ"] = ne
}

// fbIndexJoinDump: the fields of an index join (tidb-rs VSJ-05a): fbJoinDump plus the
// outer / inner keys, the index join's ranges (Ranges.Range()), KeyOff2IdxOff, IdxColLens,
// CompareFilters.String() (null when nil), the hash keys of the index hash join and the
// join's root cost (GetPlanCostVer2 after the optimization: the memoized cost of the
// physical optimization, a 'g' float string).
func fbIndexJoinDump(sctx *mock.Context, o map[string]any, x *core.PhysicalIndexJoin) {
	fbJoinDump(sctx, o, x.JoinType, x.InnerChildIdx, x.LeftConditions, x.RightConditions, x.OtherConditions,
		x.LeftJoinKeys, x.RightJoinKeys, x.IsNullEQ)
	o["outerKeys"], o["innerKeys"] = fbStrs(sctx, x.OuterJoinKeys), fbStrs(sctx, x.InnerJoinKeys)
	ranges := []any{}
	for _, r := range x.Ranges.Range() {
		ranges = append(ranges, vec.GoString(r.String()))
	}
	o["ranges"] = ranges
	ints := func(v []int) []any {
		out := []any{}
		for _, i := range v {
			out = append(out, i)
		}
		return out
	}
	o["keyOff2IdxOff"], o["idxColLens"] = ints(x.KeyOff2IdxOff), ints(x.IdxColLens)
	if x.CompareFilters != nil {
		o["cmpFilters"] = vec.GoString(x.CompareFilters.String())
	} else {
		o["cmpFilters"] = nil
	}
	o["outerHashKeys"], o["innerHashKeys"] = fbStrs(sctx, x.OuterHashKeys), fbStrs(sctx, x.InnerHashKeys)
	cost, err := x.GetPlanCostVer2(property.RootTaskType, optimizetrace.NewDefaultPlanCostOption())
	if err != nil {
		o["cost"] = map[string]any{"err": vec.GoString(err.Error())}
	} else {
		o["cost"] = strconv.FormatFloat(cost.GetCost(), 'g', -1, 64)
	}
}

// ---------------------------------------------------------------- exec

func findbestExec(op string, p []json.RawMessage) (out any, err error) {
	fbMu.Lock()
	defer fbMu.Unlock()
	switch op {
	case "tables":
		return odOptimize(op, p)
	case "plan":
		return fbPlan(p)
	case "prune":
		return fbPrune(p)
	}
	return nil, fmt.Errorf("findbest: unknown op %s", op)
}

// fbSession: the shared mock context (rbSession) with a domain without a statistics handle
// (every table gets the pseudo statistics of getStatsTable's first case, as the new stack of
// tidb-rs) and no synchronous statistics loading; the returned function restores the
// shared context for the other domains.
func fbSession() (*mock.Context, func()) {
	sctx := rbSession(rbDefaultOpts)
	oldDomain := sctx.GetDomain()
	vars := sctx.GetSessionVars()
	oldWait := vars.StatsLoadSyncWait.Load()
	sctx.BindDomain(domain.NewMockDomain())
	vars.StatsLoadSyncWait.Store(0)
	return sctx, func() {
		sctx.BindDomain(oldDomain)
		vars.StatsLoadSyncWait.Store(oldWait)
		vars.EnableStableResultMode = false
	}
}

// fbBuild: parse, preprocess, hint handler and build (as optdriver's odOptimize).
func fbBuild(sctx *mock.Context, p []json.RawMessage, o odOpts) (*core.PlanBuilder, base.LogicalPlan, map[string]any) {
	collate.SetNewCollationEnabledForTest(true)
	is, err := rbIS(arg[[]string](p, 0))
	if err != nil {
		return nil, nil, sbErr(err)
	}
	vars := sctx.GetSessionVars()
	vars.SQLMode = o.Mode
	vars.RemoveOrderbyInSubquery = !o.KeepOrder
	vars.EnableStableResultMode = o.Stable
	vars.StmtCtx.UseDynamicPruneMode = o.Dynamic
	stmt, err := parser.New().ParseOneStmt(arg[string](p, 1), "", "")
	if err != nil {
		return nil, nil, sbErr(err)
	}
	nodeW := resolve.NewNodeW(stmt)
	ret := &core.PreprocessorReturn{InfoSchema: is}
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(ret)); err != nil {
		return nil, nil, sbErr(err)
	}
	hintProcessor := utilhint.NewQBHintHandler(vars.StmtCtx)
	nodeW.Node.Accept(hintProcessor)
	builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, hintProcessor)
	plan, err := builder.Build(context.Background(), nodeW)
	if err != nil {
		return nil, nil, sbErr(err)
	}
	lp, ok := plan.(base.LogicalPlan)
	if !ok {
		return nil, nil, map[string]any{"unsupported": fmt.Sprintf("%T", plan)}
	}
	if s := fbSupported(lp, o.JoinRules); s != "" {
		return nil, nil, map[string]any{"unsupported": s}
	}
	return builder, lp, nil
}

// fbSupported is odSupported, which also accepts a LogicalJoin when joins is set.
func fbSupported(p base.LogicalPlan, joins bool) string {
	if !joins {
		return odSupported(p)
	}
	switch p.(type) {
	case *logicalop.DataSource, *logicalop.LogicalSelection, *logicalop.LogicalProjection, *logicalop.LogicalLimit,
		*logicalop.LogicalSort, *logicalop.LogicalTableDual, *logicalop.LogicalTopN, *logicalop.LogicalAggregation,
		*logicalop.LogicalJoin:
	default:
		return p.TP()
	}
	for _, c := range p.Children() {
		if s := fbSupported(c, joins); s != "" {
			return s
		}
	}
	return ""
}

// fbJoinMaskedRules: the logical rules not run for a JoinRules record. Their LogicalJoin
// arms are not ported in tidb-rs yet (column pruning, predicate push down, constant
// propagation, the outer join conversion / elimination, TopN and aggregation push down,
// predicate simplification, the semi join rewrite: VSJ-01 / later VS-Join tasks), so the
// records compare the physical planning of the join as built (its ON conditions attached
// by the builder).
const fbJoinMaskedRules = rule.FlagPruneColumns | rule.FlagPruneColumnsAgain | rule.FlagPredicatePushDown |
	rule.FlagConstantPropagation | rule.FlagConvertOuterToInnerJoin | rule.FlagEliminateOuterJoin |
	rule.FlagPushDownTopN | rule.FlagPushDownAgg | rule.FlagPredicateSimplification | rule.FlagSemiJoinRewrite |
	rule.FlagDecorrelate

// fbJoinRun: the rule flags a record runs.
func fbJoinRun(run uint64, o odOpts) uint64 {
	if o.JoinRules {
		return run &^ fbJoinMaskedRules
	}
	return run
}

// fbJoinVars sets the session variables of the index join options (odOpts.InlMulti,
// IndexMergeJoin, NoHashJoin; off in the shared context otherwise); the returned function
// turns them off again.
func fbJoinVars(sctx *mock.Context, o odOpts) func() {
	vars := sctx.GetSessionVars()
	vars.EnableINLJoinInnerMultiPattern = o.InlMulti
	vars.EnableIndexMergeJoin = o.IndexMergeJoin
	vars.DisableHashJoin = o.NoHashJoin
	return func() {
		vars.EnableINLJoinInnerMultiPattern = false
		vars.EnableIndexMergeJoin = false
		vars.DisableHashJoin = false
	}
}

func fbPlan(p []json.RawMessage) (out any, err error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	o := arg[odOpts](p, 2)
	sctx, restore := fbSession()
	defer restore()
	if o.NoIndexMerge {
		prev := sctx.GetSessionVars().GetEnableIndexMerge()
		sctx.GetSessionVars().SetEnableIndexMerge(false)
		defer sctx.GetSessionVars().SetEnableIndexMerge(prev)
	}
	defer fbJoinVars(sctx, o)()
	if o.PushdownPolicy != "" {
		vars := sctx.GetSessionVars()
		prevPolicy := vars.IndexLookUpPushDownPolicy
		prevIso := vars.TxnCtx.Isolation
		vars.IndexLookUpPushDownPolicy = o.PushdownPolicy
		vars.TxnCtx.Isolation = "REPEATABLE-READ"
		defer func() {
			vars.IndexLookUpPushDownPolicy = prevPolicy
			vars.TxnCtx.Isolation = prevIso
		}()
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = map[string]any{"panic": vec.GoString(fmt.Sprint(r))}, nil
		}
	}()
	builder, lp, early := fbBuild(sctx, p, o)
	if early != nil {
		return early, nil
	}
	vars := sctx.GetSessionVars()
	flag := odAdjustOptimizationFlags(builder.GetOptFlag(), lp)
	run := fbJoinRun(flag&^(rule.FlagCollectPredicateColumnsPoint|rule.FlagSyncWaitStatsLoadPoint), o)
	final, _, err := core.DoOptimize(context.Background(), sctx.GetPlanCtx(), run, lp)
	if err != nil {
		return sbErr(err), nil
	}
	warns := []any{}
	for _, w := range vars.StmtCtx.GetWarnings() {
		warns = append(warns, vec.GoString(w.Err.Error()))
	}
	return map[string]any{"plan": fbDump(sctx, final), "plan_id": vars.PlanID.Load(), "w": warns}, nil
}

func fbFirstDataSource(p base.LogicalPlan) *logicalop.DataSource {
	if ds, ok := p.(*logicalop.DataSource); ok {
		return ds
	}
	for _, c := range p.Children() {
		if ds := fbFirstDataSource(c); ds != nil {
			return ds
		}
	}
	return nil
}

func fbPathName(path *plannerutil.AccessPath) string {
	if path.IsTablePath() {
		if path.StoreType == kv.TiFlash {
			return "<table:tiflash>"
		}
		return "<table>"
	}
	return path.Index.Name.O
}

func fbPrune(p []json.RawMessage) (any, error) {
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
	ds := fbFirstDataSource(lp)
	if ds == nil {
		return map[string]any{"unsupported": "no DataSource"}, nil
	}
	cols := []*expression.Column{}
	for _, i := range arg[[]int](p, 2) {
		if i < ds.Schema().Len() {
			cols = append(cols, ds.Schema().Columns[i])
		}
	}
	paths := ds.AllPossibleAccessPaths
	if arg[bool](p, 4) {
		for _, path := range paths {
			if path.IsTablePath() || path.Index == nil {
				continue
			}
			path.IdxCols, path.IdxColLens, path.FullIdxCols, path.FullIdxColLens =
				plannerutil.IndexInfo2Cols(ds.Columns, ds.Schema().Columns, path.Index)
		}
	}
	_ = sctx
	kept := rule.PruneIndexesByWhereAndOrder(ds, paths, cols, arg[int](p, 3))
	names := []any{}
	for _, path := range kept {
		names = append(names, fbPathName(path))
	}
	single := []any{}
	for _, path := range paths {
		single = append(single, path.IsSingleScan)
	}
	return map[string]any{"kept": names, "single": single}, nil
}

// ---------------------------------------------------------------- generate

// fbVS1: the statements of the first vertical slice on sbtest1 (sysbench read_only without
// aggregation, and the shapes of VS1 plan §1.1). None may stop at an index reader.
var fbVS1 = []string{
	"SELECT c FROM sbtest1 WHERE id=10",
	"SELECT c FROM sbtest1 WHERE id=1",
	"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100",
	"SELECT c FROM sbtest1 WHERE id BETWEEN 5000 AND 5099",
	"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
	"SELECT c FROM sbtest1 WHERE id BETWEEN 5000 AND 5099 ORDER BY c",
	"SELECT * FROM sbtest1",
	"SELECT * FROM sbtest1 WHERE id > 5",
	"SELECT id, c FROM sbtest1 WHERE id > 5 AND pad = 'a'",
	"SELECT id, c FROM sbtest1 WHERE id < 100 AND c > 'x'",
	"SELECT id + 1, pad FROM sbtest1 WHERE id >= 10",
	"SELECT c FROM sbtest1 LIMIT 10",
	"SELECT c FROM sbtest1 WHERE id > 7 LIMIT 3",
	"SELECT c FROM sbtest1 LIMIT 5, 10",
	"SELECT c FROM sbtest1 ORDER BY c",
	"SELECT c FROM sbtest1 ORDER BY id",
	"SELECT c FROM sbtest1 ORDER BY id DESC LIMIT 5",
	"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c LIMIT 10",
	"SELECT c, pad FROM sbtest1 ORDER BY c DESC, pad LIMIT 3",
	"SELECT c FROM sbtest1 WHERE 1 = 0",
	"SELECT c FROM sbtest1 WHERE id = 3 AND id = 4",
	"SELECT 1",
	"SELECT 1 + 2, 'a'",
	"SELECT c FROM sbtest1 WHERE id IN (1)",
	"SELECT c FROM sbtest1 WHERE id = 10 AND pad = 'x'",
	"SELECT id FROM sbtest1 WHERE id BETWEEN 1 AND 100",
	"SELECT pad FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY id LIMIT 7",
}

func findbestGenerate(g *vec.Gen, rng *rand.Rand) {
	g.Add("sys/tables", "tables", fbDDLs)
	def := odOpts{Mode: mysql.ModeOnlyFullGroupBy}
	for _, sql := range fbVS1 {
		g.Add("sys/vs1", "plan", fbDDLs, sql, def)
	}
	for _, sql := range sbFixed {
		g.Add("sys/fixed", "plan", fbDDLs, sql, def)
		g.Add("sys/fixed", "plan", fbDDLs, sql, odOpts{KeepOrder: true, Stable: true, Dynamic: true})
	}
	for _, sql := range fbIndexQueries {
		g.Add("sys/index", "plan", fbDDLs, sql, def)
	}
	pushForce := odOpts{Mode: mysql.ModeOnlyFullGroupBy, PushdownPolicy: "force"}
	for _, sql := range []string{
		"SELECT c FROM sbtest1 WHERE k = 5",
		"SELECT * FROM t2 WHERE a = 1",
		"SELECT * FROM tm WHERE a = 1 AND e = 2",
		"SELECT * FROM tc WHERE b = 'xyz' AND a = 2",
		"SELECT c FROM sbtest1 ORDER BY k LIMIT 3",
		"SELECT * FROM tm WHERE b = 1 ORDER BY a LIMIT 2",
	} {
		g.Add("sys/pushdown", "plan", fbDDLs, sql, pushForce)
	}
	noMerge := odOpts{Mode: mysql.ModeOnlyFullGroupBy, NoIndexMerge: true}
	for _, sql := range fbGroupRangeQueries {
		g.Add("sys/index", "plan", fbDDLs, sql, noMerge)
	}
	for n := 0; n < 1500; n++ {
		m := sbModes(rng)
		var sql string
		if rng.IntN(4) == 0 {
			sql = fbRandTM(rng)
		} else {
			sql = sbRandQuery(rng)
		}
		g.Add("rand/query", "plan", fbDDLs, sql,
			odOpts{Mode: m.Mode, KeepOrder: m.KeepOrder, Stable: rng.IntN(3) == 0, Dynamic: rng.IntN(2) == 0})
	}
	fbGenPrune(g, rng)
	for _, sql := range fbVS2Agg {
		g.Add("sys/vs2_agg", "plan", fbDDLs, sql, def)
	}
	// Clustered common-handle table without secondary indexes so single-read TableRangeScan
	// GroupRangesByCols vectors (including the 2048/2049 cap) run without hitting the D10.2
	// double-read boundary on tc's prefix index ip(b(3)).
	tchDDLs := []string{
		"CREATE TABLE tch (a INT, b VARCHAR(10), c INT, PRIMARY KEY (b, a) CLUSTERED)",
	}
	g.Add("sys/tables", "tables", tchDDLs)
	for _, sql := range fbClusteredGroupRangeQueries {
		g.Add("sys/index", "plan", tchDDLs, sql, noMerge)
	}
	// Joins (tidb-rs VSJ-03): tables without an index or an integer primary key on the join
	// keys (no index join candidate), with the rules of fbJoinMaskedRules off.
	joins := odOpts{Mode: mysql.ModeOnlyFullGroupBy, JoinRules: true}
	g.Add("sys/tables", "tables", fbJoinDDLs)
	for _, sql := range fbJoinQueries {
		g.Add("sys/join", "plan", fbJoinDDLs, sql, joins)
		g.Add("sys/join", "plan", fbJoinDDLs, sql, odOpts{JoinRules: true, KeepOrder: true, Stable: true})
	}
	fbGenIndexJoin(g)
}

// fbIndexJoinDDLs: fbJoinDDLs plus the inner tables of the index join records (tidb-rs
// VSJ-05a): an integer primary key with secondary indexes, a clustered common handle, a
// prefix / unique / composite index and an unsigned integer primary key.
var fbIndexJoinDDLs = append(append([]string{}, fbJoinDDLs...),
	"CREATE TABLE ti1 (id INT PRIMARY KEY, a INT, b INT, c VARCHAR(10), KEY ia(a), KEY iab(a, b))",
	"CREATE TABLE ti2 (a INT, b VARCHAR(10), c INT, PRIMARY KEY (b, a) CLUSTERED)",
	"CREATE TABLE ti3 (a INT, b INT, c VARCHAR(20), d BIGINT, KEY ic(c(3)), KEY ibd(b, d), UNIQUE KEY ua(a))",
	"CREATE TABLE ti4 (a BIGINT UNSIGNED PRIMARY KEY, b INT)",
)

// fbIndexJoinQueries: outer joins (the ON conditions of an inner join stay in a Selection
// above it while predicate push down is off, fbJoinMaskedRules) whose inner side has an
// index or a handle on the join keys: an integer handle, a single / composite / prefix /
// unique index, a clustered common handle, an unsigned handle, ranges on the next index
// column (the compare filters of the index join), filters on either side, RIGHT JOIN (the
// inner side is the left child), an order on the outer or inner keys, three tables, and a
// derived table that leaves a Selection, a Projection or an Aggregation between the join
// and the inner DataSource (tidb_enable_inl_join_inner_multi_pattern; a derived table keeps
// all the table's columns: one that drops some, or an aggregation's own columns, leaves one
// more Projection above the join in tidb-rs, a difference of the logical optimization outside
// the index join, also without any index). No join hints:
// tidb-rs keeps comment hints opaque (D02.2), so the index joins are chosen by the session
// variables of fbGenIndexJoin.
var fbIndexJoinQueries = []string{
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.id",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a AND tj1.b = ti1.b",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.b = ti1.b",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a AND ti1.b > 3",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a AND ti1.b > tj1.b",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a AND ti1.b >= tj1.b AND ti1.b < tj1.b + 10",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a AND ti1.c = 'x'",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.id AND ti1.b > tj1.b",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a AND tj1.c = 'y'",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a <=> ti1.a",
	"SELECT tj1.c, ti1.b FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a",
	"SELECT * FROM tj1 LEFT JOIN ti2 ON tj1.c = ti2.b AND tj1.a = ti2.a",
	"SELECT * FROM tj1 LEFT JOIN ti2 ON tj1.c = ti2.b",
	"SELECT * FROM tj1 LEFT JOIN ti2 ON tj1.c = ti2.b AND ti2.a > tj1.a",
	"SELECT * FROM tj2 LEFT JOIN ti1 ON tj2.b = ti1.a",
	"SELECT * FROM tj2 LEFT JOIN ti1 ON tj2.b = ti1.id",
	"SELECT * FROM tj2 LEFT JOIN ti2 ON tj2.e = ti2.b",
	"SELECT * FROM tj1 LEFT JOIN ti3 ON tj1.c = ti3.c",
	"SELECT * FROM tj1 LEFT JOIN ti3 ON tj1.a = ti3.a",
	"SELECT * FROM tj1 LEFT JOIN ti3 ON tj1.b = ti3.b AND tj1.a = ti3.d",
	"SELECT * FROM tj1 LEFT JOIN ti3 ON tj1.b = ti3.b AND ti3.d > tj1.a",
	"SELECT * FROM tj1 LEFT JOIN ti4 ON tj1.a = ti4.a",
	"SELECT * FROM tj2 LEFT JOIN ti4 ON tj2.b = ti4.a",
	"SELECT * FROM ti1 RIGHT JOIN tj1 ON tj1.a = ti1.a",
	"SELECT * FROM ti1 RIGHT JOIN tj1 ON tj1.a = ti1.id AND tj1.b > 2",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a ORDER BY tj1.a",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a ORDER BY tj1.a DESC LIMIT 5",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.id ORDER BY tj1.a",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a AND tj1.b = ti1.b ORDER BY tj1.a, tj1.b",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a ORDER BY ti1.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT * FROM ti1 WHERE b > 1) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT id, a, b, c FROM ti1 WHERE b > 1) x ON tj1.a = x.id",
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, b + 1 AS b1 FROM ti1) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT id, b * 2 AS b2 FROM ti1) x ON tj1.a = x.id",
	"SELECT * FROM tj1 LEFT JOIN (SELECT b + 1 AS b1, id, a, c FROM ti1) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, b + 1 AS b1 FROM ti1 WHERE c = 'z') x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT * FROM ti1 GROUP BY a) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT id, a, b, c FROM ti1 GROUP BY a) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT * FROM ti1 GROUP BY a, b) x ON tj1.a = x.a AND tj1.b = x.b",
	"SELECT * FROM tj1 LEFT JOIN (SELECT * FROM ti1 WHERE b > 1 GROUP BY a) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT * FROM ti1 GROUP BY id) x ON tj1.a = x.id",
	"SELECT * FROM tj1 LEFT JOIN (SELECT * FROM ti2 GROUP BY b) x ON tj1.c = x.b",
	"SELECT * FROM tj1 LEFT JOIN (SELECT DISTINCT * FROM ti1) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN ti1 ON tj1.a = ti1.a LEFT JOIN ti4 ON ti4.a = tj1.b",
}

// fbGenIndexJoin: the index join records (tidb-rs VSJ-05a): every query with the hash join
// on (it wins over the index joins with pseudo statistics) and off
// (tidb_opt_enable_hash_join, then the index joins compete with the merge join), the latter
// also with tidb_enable_index_merge_join (the index merge join competes too), without
// tidb_enable_inl_join_inner_multi_pattern (a derived inner side has no index join) and with
// the other options of the join records.
func fbGenIndexJoin(g *vec.Gen) {
	g.Add("sys/tables", "tables", fbIndexJoinDDLs)
	// SQL mode 0 (no ONLY_FULL_GROUP_BY): the aggregations of the derived tables select all
	// the columns.
	for _, q := range fbIndexJoinQueries {
		for _, o := range []odOpts{
			{JoinRules: true, InlMulti: true},
			{JoinRules: true, InlMulti: true, NoHashJoin: true},
			{JoinRules: true, InlMulti: true, NoHashJoin: true, IndexMergeJoin: true},
			{JoinRules: true, NoHashJoin: true},
			{JoinRules: true, KeepOrder: true, Stable: true, InlMulti: true, NoHashJoin: true},
		} {
			g.Add("sys/index_join", "plan", fbIndexJoinDDLs, q, o)
		}
	}
}

// fbJoinDDLs: fbDDLs plus two tables without secondary indexes (the hidden row id is the
// handle) for the join records.
var fbJoinDDLs = append(append([]string{}, fbDDLs...),
	"CREATE TABLE tj1 (a INT, b INT, c VARCHAR(10))",
	"CREATE TABLE tj2 (a INT, b BIGINT, d DOUBLE, e VARCHAR(10) COLLATE utf8mb4_general_ci)",
	"CREATE TABLE tn (a INT, b VARCHAR(20), c DOUBLE, d BIGINT UNSIGNED, e DECIMAL(10,2))",
)

// fbJoinQueries: two-table equi joins, CARTESIAN, both outer joins, other conditions, an
// order on the join keys and three tables (join reorder). Without hints (tidb-rs keeps
// comment hints opaque, D02.2) and without an index (index join, VSJ-05a) no merge join is
// chosen: GetMergeJoin needs an ordered child (an index) or the MERGE_JOIN hint (the
// enforced merge join); merge joins are compared in physops / costver2 and postprocess's
// "join_resolve" records. USING / NATURAL joins are left out: tidb-rs's plan has one more
// Projection above the join than Go's (the join builder's coalesced columns, VSJ-01; not a
// physical join difference).
var fbJoinQueries = []string{
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a",
	"SELECT tj1.a, tj2.d FROM tj1 JOIN tj2 ON tj1.a = tj2.a",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a AND tj1.b = tj2.b",
	"SELECT * FROM tj1, tj2",
	"SELECT tj1.c, tj2.e FROM tj1 CROSS JOIN tj2",
	"SELECT * FROM tj1 LEFT JOIN tj2 ON tj1.a = tj2.a",
	"SELECT * FROM tj1 RIGHT JOIN tj2 ON tj1.a = tj2.a",
	"SELECT * FROM tj1 LEFT JOIN tj2 ON tj1.a = tj2.a AND tj1.c = 'x'",
	"SELECT * FROM tj1 RIGHT JOIN tj2 ON tj1.a = tj2.a AND tj2.d > 1",
	"SELECT * FROM tj1 LEFT JOIN tj2 ON tj1.a = tj2.a AND tj1.b > tj2.b",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a AND tj1.b < tj2.d",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a WHERE tj1.b > 3",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a + 1 = tj2.a",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.c = tj2.e",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.b",
	"SELECT * FROM tj1 STRAIGHT_JOIN tj2 ON tj1.a = tj2.a",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a ORDER BY tj1.a",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a ORDER BY tj2.a DESC",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a ORDER BY tj1.a, tj1.b",
	"SELECT * FROM tj1 LEFT JOIN tj2 ON tj1.a = tj2.a ORDER BY tj1.a LIMIT 10",
	"SELECT tj1.a, COUNT(*) FROM tj1 JOIN tj2 ON tj1.a = tj2.a GROUP BY tj1.a",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a <=> tj2.a",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a JOIN tn ON tn.a = tj2.a",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a LEFT JOIN tn ON tn.a = tj1.b",
	"SELECT * FROM tj1 AS x JOIN tj1 AS y ON x.a = y.b",
}

// fbVS2Agg: aggregation queries of VS2-02 (sysbench oltp_read_only SUM/DISTINCT plus
// GROUP BY, COUNT, MIN/MAX, AVG, HAVING, multi-agg, hints, and InjectProjBelowAgg).
var fbVS2Agg = []string{
	"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
	"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 5000 AND 5099",
	"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 5 AND 5",
	"SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
	"SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 5000 AND 5099 ORDER BY c",
	"SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 5 AND 5 ORDER BY c",
	"SELECT COUNT(*) FROM sbtest1",
	"SELECT COUNT(k), COUNT(c), SUM(k), AVG(k), MIN(k), MAX(k) FROM sbtest1",
	"SELECT COUNT(k), SUM(k), AVG(k), MIN(c), MAX(c) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
	"SELECT k, COUNT(*), SUM(id), AVG(id) FROM sbtest1 GROUP BY k",
	"SELECT k, COUNT(*) FROM sbtest1 GROUP BY k HAVING COUNT(*) > 2",
	"SELECT k, SUM(id) FROM sbtest1 GROUP BY k ORDER BY k LIMIT 10",
	"SELECT c, COUNT(*), MIN(k), MAX(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100 GROUP BY c HAVING MAX(k) > 5 ORDER BY c",
	"SELECT COUNT(DISTINCT k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
	"SELECT k, COUNT(DISTINCT c) FROM sbtest1 GROUP BY k",
	"SELECT SUM(k + 1), COUNT(id * 2) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
	"SELECT k + 1, SUM(id + 2) FROM sbtest1 WHERE id BETWEEN 1 AND 100 GROUP BY k + 1",
	"SELECT SUM(k + 1) FROM sbtest1 WHERE id = 5",
	"SELECT SUM(k) FROM sbtest1 WHERE 1 = 0",
	"SELECT a, COUNT(*), SUM(d), AVG(c), MIN(b), MAX(b) FROM t2 GROUP BY a",
	"SELECT /*+ HASH_AGG() */ SUM(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
	"SELECT /*+ STREAM_AGG() */ k, COUNT(*) FROM sbtest1 GROUP BY k",
	"SELECT /*+ AGG_TO_COP() */ k, SUM(id) FROM sbtest1 GROUP BY k",
	"SELECT DISTINCT a, b FROM tm WHERE a = 1 ORDER BY b",
	"SELECT a, COUNT(*), SUM(b) FROM tm GROUP BY a ORDER BY a DESC LIMIT 5",
	"SELECT AVG(k) FROM sbtest1 WHERE id = 5",
	// Double-read IndexLookUp with no table-side filter: exercises cop.finishIndexPlan()
	// copying index stats onto TableRowIDScan before pushing partial HashAgg/StreamAgg.
	"SELECT COUNT(c), MIN(pad), MAX(pad) FROM sbtest1 WHERE k = 5",
	"SELECT c, COUNT(pad) FROM sbtest1 WHERE k = 5 GROUP BY c",
	"SELECT SUM(id), MAX(pad) FROM sbtest1 WHERE k = 5",
	"SELECT c, MAX(pad) FROM sbtest1 WHERE k = 5 GROUP BY c",
}

// fbIndexQueries: shapes on tables with secondary indexes (the skyline pruning keeps or
// drops the index paths; an index path left is a boundary in tidb-rs).
var fbIndexQueries = []string{
	"SELECT c FROM sbtest1 WHERE k = 5",
	"SELECT id, k FROM sbtest1 WHERE k > 5 AND k < 10",
	"SELECT k FROM sbtest1 ORDER BY k LIMIT 3",
	"SELECT * FROM t2 WHERE a = 1",
	"SELECT a FROM t2 WHERE b = 'x' AND c = 1.5",
	"SELECT a FROM t2 WHERE d > 3",
	"SELECT * FROM t2 WHERE e < 3",
	"SELECT * FROM tc WHERE c = 4",
	"SELECT * FROM tc WHERE b = 'xyz' AND a = 2",
	"SELECT * FROM tc WHERE b > 'a'",
	"SELECT * FROM ti WHERE b = 3",
	"SELECT * FROM ti WHERE c = 'x'",
	"SELECT * FROM t3 WHERE x = 'q'",
	"SELECT f FROM tm WHERE f = 'abc'",
	"SELECT * FROM tm WHERE a = 1 AND e = 2",
	"SELECT * FROM tm WHERE b = 1 ORDER BY a LIMIT 2",
	"SELECT d FROM tm WHERE c > 2",
	"SELECT * FROM tm",
	"SELECT k FROM sbtest1 WHERE k BETWEEN 1 AND 100",
}

// fbBalancedOr builds a balanced binary OR tree of `terms` (depth O(log n)) so 2048/2049
// distinct point predicates exercise GroupRangesByCols's maxGroupCount=2048 boundary without
// hitting IN (D08.9) or deep parser/rewriter recursion.
func fbBalancedOr(terms []string) string {
	if len(terms) == 1 {
		return terms[0]
	}
	mid := len(terms) / 2
	return "(" + fbBalancedOr(terms[:mid]) + " OR " + fbBalancedOr(terms[mid:]) + ")"
}

func fbIntOrQuery(n int) string {
	terms := make([]string, n)
	for i := 0; i < n; i++ {
		terms[i] = fmt.Sprintf("a = %d", i*2)
	}
	return "SELECT a, b FROM tm WHERE " + fbBalancedOr(terms) + " ORDER BY b LIMIT 10"
}

func fbStrOrQuery(n int) string {
	terms := make([]string, n)
	for i := 0; i < n; i++ {
		terms[i] = fmt.Sprintf("b = 'k%04d'", i)
	}
	return "SELECT * FROM tch WHERE " + fbBalancedOr(terms) + " ORDER BY a LIMIT 10"
}

// fbGroupRangeQueries: multi-point OR queries with index merge disabled so Go and Rust both
// exercise GroupRangesByCols on single-read IndexScan without hitting the D10.7 index-merge
// boundary (including the maxGroupCount = 2048 / 2049 boundary).
var fbGroupRangeQueries = []string{
	"SELECT a, b FROM tm WHERE (a = 1 OR a = 3 OR a = 5) ORDER BY b",
	"SELECT a, b FROM tm WHERE (a = 1 OR a = 3 OR a = 5) ORDER BY b LIMIT 5",
	"SELECT b, c FROM tm WHERE (b = 1 OR b = 4) ORDER BY c LIMIT 4",
	"SELECT * FROM tc WHERE (b = 'a' OR b = 'b') ORDER BY a LIMIT 5",
	fbIntOrQuery(2048),
	fbIntOrQuery(2049),
}

// fbClusteredGroupRangeQueries: same GroupRangesByCols + 2048/2049 boundary on a clustered
// common-handle table with no secondary indexes (`tch`).
var fbClusteredGroupRangeQueries = []string{
	"SELECT * FROM tch WHERE (b = 'a' OR b = 'b') ORDER BY a LIMIT 5",
	fbStrOrQuery(2048),
	fbStrOrQuery(2049),
}

func fbRandTM(rng *rand.Rand) string {
	cols := []string{"a", "b", "c", "d", "e"}
	q := "SELECT * FROM tm"
	if rng.IntN(2) == 0 {
		q = "SELECT " + cols[rng.IntN(5)] + " FROM tm"
	}
	conds := []string{}
	for i := rng.IntN(3); i > 0; i-- {
		c := cols[rng.IntN(5)]
		switch rng.IntN(3) {
		case 0:
			conds = append(conds, c+" = "+strconv.Itoa(rng.IntN(9)))
		case 1:
			conds = append(conds, c+" > "+strconv.Itoa(rng.IntN(9)))
		default:
			conds = append(conds, c+" BETWEEN 1 AND "+strconv.Itoa(1+rng.IntN(9)))
		}
	}
	for i, c := range conds {
		if i == 0 {
			q += " WHERE " + c
		} else {
			q += " AND " + c
		}
	}
	if rng.IntN(3) == 0 {
		q += " ORDER BY " + cols[rng.IntN(5)]
		if rng.IntN(2) == 0 {
			q += " LIMIT " + strconv.Itoa(1+rng.IntN(9))
		}
	}
	return q
}

func fbGenPrune(g *vec.Gen, rng *rand.Rand) {
	type tbl struct {
		name  string
		ncols int
	}
	tables := []tbl{{"tm", 6}, {"t2", 5}, {"sbtest1", 4}, {"tc", 3}, {"ti", 3}}
	thresholds := []int{-1, 0, 1, 2, 3, 5, 10, 20}
	for _, t := range tables {
		for _, th := range thresholds {
			g.Add("sys/prune", "prune", fbDDLs, "SELECT * FROM "+t.name, []int{0}, th, false)
			g.Add("sys/prune", "prune", fbDDLs, "SELECT * FROM "+t.name, []int{0, 1}, th, true)
			g.Add("sys/prune", "prune", fbDDLs, "SELECT * FROM "+t.name, []int{}, th, true)
		}
	}
	for n := 0; n < 300; n++ {
		t := tables[rng.IntN(len(tables))]
		cols := []int{}
		for i := rng.IntN(4); i > 0; i-- {
			cols = append(cols, rng.IntN(t.ncols))
		}
		sel := "*"
		if rng.IntN(3) == 0 {
			sel = "a"
			if t.name == "sbtest1" {
				sel = "k"
			}
		}
		g.Add("rand/prune", "prune", fbDDLs, "SELECT "+sel+" FROM "+t.name, cols,
			thresholds[rng.IntN(len(thresholds))], rng.IntN(2) == 0)
	}
}

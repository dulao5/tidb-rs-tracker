package domains

// Domain "findbest": FindBestTask and the access paths of the first vertical slice (tidb-rs
// VS1-28, specs/D10.2-find-best-task): the final physical plan of a query after the whole
// DoOptimize (logical optimization, statistics derivation, FindBestTask, postOptimize), and
// the index pruning of the statistics loading point (PruneIndexesByWhereAndOrder).
//
// Records:
//   - "tables": as domain "selectbuild" (the same DDLs plus fbDDLs); an optional second
//     argument names the tables with a TiFlash replica (tiflash_opts.go, the `sys/tiflash`
//     records at the end, whose opts carry "tiflash", "engines" and "stream_count").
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
//     "values", "access"}, BatchPointGet (tidb-rs VSJ-06) {"table", "handles", "index", "values":
//     [rows of values], "access", "keep", "desc"}, Selection {"conds"}, Projection {"exprs"}, Sort / TopN {"by"},
//     TopN / Limit {"offset", "count"}, TableDual {"rows"}, any other operator {"other": true}
//     (IndexReader, IndexLookUp, ...: the index paths of tidb-rs are a boundary).
//     HashJoin / MergeJoin (tidb-rs VSJ-03) {"joinType", "inner", "lConds", "rConds",
//     "oConds", "lKeys", "rKeys", "nullEQ"} plus HashJoin {"eq", "naEq", "outerBuild",
//     "conc"} and MergeJoin {"desc"} (fbSupported, fbJoinQueries). Joins run every logical
//     rule (tidb-rs VSJ-01 ported their LogicalJoin arms).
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
		Blocks:   []string{"D10.2", "D09.13", "D10.6", "D10.7", "D09.0", "D13.1", "D09.7", "D09.14"},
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
		"findBestTask4LogicalShow",
		"findBestTask4LogicalDataSource", "tryToGetDualTask", "compareBool", "compareIndexBack", "compareGlobalIndex",
		"compareCandidates", "isCandidatesPseudo", "comparePseudo", "compareEqOrIn", "isFullIndexMatch", "matchProperty",
		"getTableCandidate", "getIndexCandidate", "skylinePruning", "candidatePath.hasOnlyEqualPredicatesInDNF",
		"candidatePath.equalPredicateCount", "getPruningInfo", "isPointGetConvertableSchema", "exploreEnforcedPlan",
		"indexCoveringColumn", "isIndexColsCoveringCol", "isIndexCoveringColumns", "isIndexCoveringCondition",
		"isSingleScan", "SplitSelCondsWithVirtualColumn", "splitIndexFilterConditions", "convertToTableScan",
		"convertToPointGet", "convertToBatchPointGet", "convertToIndexScan", "PhysicalTableScan.addPushedDownSelection", "getOriginalPhysicalTableScan",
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
		"LogicalTopN.PreparePossibleProperties", "LogicalTableDual.FindBestTask", "LogicalShow.FindBestTask",
		"pkg/planner/core/property_cols_prune.go:preparePossibleProperties",
		// the statistics derivation of the slice's operators (D10.6)
		"BaseLogicalPlan.DeriveStats", "BaseLogicalPlan.ExtractColGroups", "BaseLogicalPlan.RecursiveDeriveStats",
		"DataSource.DeriveStats", "LogicalLimit.DeriveStats", "LogicalProjection.DeriveStats",
		"LogicalProjection.ExtractColGroups", "LogicalSelection.DeriveStats", "LogicalTableDual.DeriveStats",
		"LogicalShow.DeriveStats",
		"LogicalTopN.DeriveStats", "LogicalProjection.getGroupNDVs",
		"AdjustRowCountForTableScanByLimit", "crossEstimateTableRowCount",
		"AdjustRowCountForIndexScanByLimit", "crossEstimateIndexRowCount",
		// D09.0 / D13.1 helpers of the table, index and point get tasks
		"PointGetPlan.Init", "PhysicalIndexScan.Init", "PhysicalIndexReader.Init", "PhysicalIndexLookUpReader.Init",
		"PhysicalIndexMergeReader.Init",
		"PhysicalShow.Init", "preprocessor.resolveShowStmt",
		"basePhysicalAgg.initForHash", "basePhysicalAgg.initForStream",
		"PhysicalWindow.Init", "PhysicalShuffle.Init",
		"optimizeByShuffle", "optimizeByShuffle4Window", "optimizeByShuffle4StreamAgg", "optimizeByShuffle4MergeJoin",
		"isSafePointGetPath4PlanCache", "isSafePointGetPath4PlanCacheScenario1",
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
		// D10.7: IndexMerge path generation (normal + MVIndex) and FindBestTask conversion
		"matchPropForIndexMergeAlternatives", "removeCoveredIndexMergeTopLevelFilters",
		"indexMergeTopLevelFilterCovered", "indexMergePartialPathCoversFilter", "expressionContainsHash",
		"isMatchPropForIndexMerge", "convergeIndexMergeCandidate", "getIndexMergeCandidate",
		"convertToIndexMergeScan", "convertToPartialIndexScan", "checkColinSchema",
		"convertToPartialTableScan", "overwritePartialTableScanSchema", "setIndexMergeTableScanHandleCols",
		"buildIndexMergeTableScan", "extractFiltersForIndexMerge",
		"generateIndexMergePath", "generateNormalIndexPartialPaths4DNF", "generateIndexMergeOrPaths",
		"generateIndexMergeOrPathsWithTopLevelFilters", "normalORIndexMergeDirectlyUsable",
		"indexMergeUsesMultipleAccessPaths", "isInIndexMergeHints", "indexMergeHintsHasSpecifiedIdx",
		"isSpecifiedInIndexMergeHints", "accessPathsForConds", "buildIndexMergePartialPath",
		"buildIndexMergeOrPath", "generateNormalIndexPartialPath4And", "generateIndexMergeAndPaths",
		"generateMVIndexMergePartialPaths4And", "generateIndexMerge4NormalIndex",
		"generateIndexMergeOnDNF4MVIndex", "generateIndexMerge4ComposedIndex",
		"generateIndexMerge4MVIndex", "buildPartialPathUp4MVIndex", "buildPartialPaths4MVIndex",
		"isSafeTypeConversion4MVIndexRange", "buildPartialPath4MVIndex",
		"PrepareIdxColsAndUnwrapArrayType", "collectFilters4MVIndex", "CollectFilters4MVIndexMutations",
		"cleanAccessPathForMVIndexHint", "indexMergeContainSpecificIndex",
		"checkAccessFilter4IdxCol", "jsonArrayExpr2Exprs", "jsonValue2Expr", "unwrapJSONCast",
		"isMVIndexPath",
		"generateUnfinishedIndexMergePathFromORList", "initUnfinishedPathsFromExpr",
		"handleTopLevelANDListAndGenFinishedPath", "mergeANDItemIntoUnfinishedIndexMergePath",
		"buildIntoAccessPath",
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
	case *core.PhysicalIndexMergeReader:
		partPlans := make([]any, 0, len(x.PartialPlans))
		parts := make([]any, 0, len(x.PartialPlans))
		for _, pp := range x.PartialPlans {
			flat := make([]any, 0, len(pp))
			for _, p := range pp {
				flat = append(flat, []any{p.TP(), p.ID()})
			}
			partPlans = append(partPlans, flat)
			if len(pp) > 0 {
				parts = append(parts, fbDump(sctx, pp[len(pp)-1]))
			}
		}
		o["partialPlans"] = partPlans
		o["parts"] = parts
		tblPlans := make([]any, 0, len(x.TablePlans))
		for _, tp := range x.TablePlans {
			tblPlans = append(tblPlans, []any{tp.TP(), tp.ID()})
		}
		o["tablePlans"] = tblPlans
		if len(x.TablePlans) > 0 {
			o["tbl"] = fbDump(sctx, x.TablePlans[len(x.TablePlans)-1])
		}
		o["isIntersection"] = x.IsIntersectionType
		o["keepOrder"] = x.KeepOrder
		o["byItems"] = fbBy(sctx, x.ByItems)
		if x.PushedLimit != nil {
			o["pushedLimit"] = map[string]any{"offset": x.PushedLimit.Offset, "count": x.PushedLimit.Count}
		}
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
	case *core.BatchPointGetPlan:
		o["table"] = x.TblInfo.Name.O
		handles := []any{}
		for _, h := range x.Handles {
			handles = append(handles, vec.GoString(h.String()))
		}
		o["handles"] = handles
		if x.IndexInfo != nil {
			o["index"] = x.IndexInfo.Name.O
		}
		rows := []any{}
		for _, row := range x.IndexValues {
			vals := []any{}
			for _, d := range row {
				s, _ := d.ToString()
				vals = append(vals, vec.GoString(s))
			}
			rows = append(rows, vals)
		}
		o["values"] = rows
		o["access"] = fbStrs(sctx, x.AccessConditions)
		o["keep"], o["desc"] = x.KeepOrder, x.Desc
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
	case *core.PhysicalShow:
		o["showTp"] = int(x.Tp)
		o["dbName"] = x.DBName
		o["full"] = x.Full
		o["ifNotExists"] = x.IfNotExists
		o["globalScope"] = x.GlobalScope
		o["extended"] = x.Extended
		if x.Extractor != nil {
			o["extractor"] = x.Extractor.ExplainInfo()
		} else {
			o["extractor"] = nil
		}
		o["mem"] = x.MemoryUsage()
	case *core.PhysicalWindow:
		o["explain"] = vec.GoString(x.ExplainInfo())
		o["partBy"] = fbSortItems(sctx, x.PartitionBy)
		o["orderBy"] = fbSortItems(sctx, x.OrderBy)
		schemaIdx := make([]any, 0, len(x.Schema().Columns))
		for _, c := range x.Schema().Columns {
			schemaIdx = append(schemaIdx, c.Index)
		}
		o["schemaIdx"] = schemaIdx
	case *core.PhysicalShuffle:
		o["explain"] = vec.GoString(x.ExplainInfo())
		o["concurrency"] = x.Concurrency
		o["splitterType"] = int(x.SplitterType)
		tails := make([]any, 0, len(x.Tails))
		for _, t := range x.Tails {
			tails = append(tails, t.ID())
		}
		o["tails"] = tails
		ds := make([]any, 0, len(x.DataSources))
		for _, d := range x.DataSources {
			ds = append(ds, d.ID())
		}
		o["dataSources"] = ds
		byItems := make([]any, 0, len(x.ByItemArrays))
		byItemIdx := make([]any, 0, len(x.ByItemArrays))
		for _, arr := range x.ByItemArrays {
			byItems = append(byItems, fbStrs(sctx, arr))
			idxs := make([]any, 0, len(arr))
			for _, e := range arr {
				if col, ok := e.(*expression.Column); ok {
					idxs = append(idxs, col.Index)
				} else {
					idxs = append(idxs, -1)
				}
			}
			byItemIdx = append(byItemIdx, idxs)
		}
		o["byItems"] = byItems
		o["byItemIdx"] = byItemIdx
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

// fbSortItems: the columns, resolved indices and order of PartitionBy / OrderBy on PhysicalWindow.
func fbSortItems(sctx *mock.Context, items []property.SortItem) []any {
	out := make([]any, 0, len(items))
	ectx := sctx.GetExprCtx().GetEvalCtx()
	for _, it := range items {
		out = append(out, map[string]any{
			"col":  vec.GoString(it.Col.StringWithCtx(ectx, errors.RedactLogDisable)),
			"idx":  it.Col.Index,
			"desc": it.Desc,
		})
	}
	return out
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
	// fbBuild sets these per record; a record with KeepOrder must not leave ORDER BY
	// elimination off for the domains that share the context (logicalrules runs after
	// findbest in TestDomains and does not set it).
	oldMode, oldRemoveOrderBy := vars.SQLMode, vars.RemoveOrderbyInSubquery
	sctx.BindDomain(domain.NewMockDomain())
	vars.StatsLoadSyncWait.Store(0)
	return sctx, func() {
		sctx.BindDomain(oldDomain)
		vars.StatsLoadSyncWait.Store(oldWait)
		vars.EnableStableResultMode = false
		vars.SQLMode, vars.RemoveOrderbyInSubquery = oldMode, oldRemoveOrderBy
	}
}

// fbBuild: parse, preprocess, hint handler and build (as optdriver's odOptimize).
func fbBuild(sctx *mock.Context, p []json.RawMessage, o odOpts) (*core.PlanBuilder, base.LogicalPlan, map[string]any) {
	collate.SetNewCollationEnabledForTest(true)
	is, err := rbISWith(arg[[]string](p, 0), o.TiFlash)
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
	if s := fbSupported(lp); s != "" {
		return nil, nil, map[string]any{"unsupported": s}
	}
	return builder, lp, nil
}

// fbSupported is odSupported, which also accepts a LogicalJoin.
func fbSupported(p base.LogicalPlan) string {
	switch p.(type) {
	case *logicalop.DataSource, *logicalop.LogicalSelection, *logicalop.LogicalProjection, *logicalop.LogicalLimit,
		*logicalop.LogicalSort, *logicalop.LogicalTableDual, *logicalop.LogicalTopN, *logicalop.LogicalWindow,
		*logicalop.LogicalAggregation, *logicalop.LogicalJoin, *logicalop.LogicalShow:
	default:
		return p.TP()
	}
	for _, c := range p.Children() {
		if s := fbSupported(c); s != "" {
			return s
		}
	}
	return ""
}

// fbJoinVars sets the session variables of the index join options (odOpts.InlMulti,
// IndexMergeJoin, NoHashJoin; off in the shared context otherwise); the returned function
// turns them off again.
func fbJoinVars(sctx *mock.Context, o odOpts) func() {
	vars := sctx.GetSessionVars()
	vars.EnableINLJoinInnerMultiPattern = o.InlMulti
	vars.EnableIndexMergeJoin = o.IndexMergeJoin
	vars.DisableHashJoin = o.NoHashJoin
	prevWin, prevSA, prevMJ := vars.WindowConcurrency(), vars.StreamAggConcurrency(), vars.MergeJoinConcurrency()
	if o.WindowConcurrency > 0 {
		vars.SetWindowConcurrency(o.WindowConcurrency)
	}
	if o.StreamAggConcurrency > 0 {
		vars.SetStreamAggConcurrency(o.StreamAggConcurrency)
	}
	if o.MergeJoinConcurrency > 0 {
		vars.SetMergeJoinConcurrency(o.MergeJoinConcurrency)
	}
	return func() {
		vars.EnableINLJoinInnerMultiPattern = false
		vars.EnableIndexMergeJoin = false
		vars.DisableHashJoin = false
		vars.SetWindowConcurrency(prevWin)
		vars.SetStreamAggConcurrency(prevSA)
		vars.SetMergeJoinConcurrency(prevMJ)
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
	restoreTF, err := tfApply(sctx, o.tfOpts)
	if err != nil {
		return nil, err
	}
	defer restoreTF()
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
	run := flag &^ (rule.FlagCollectPredicateColumnsPoint | rule.FlagSyncWaitStatsLoadPoint)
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
	// keys (no index join candidate), with every logical rule (tidb-rs VSJ-01).
	joins := odOpts{Mode: mysql.ModeOnlyFullGroupBy}
	g.Add("sys/tables", "tables", fbJoinDDLs)
	for _, sql := range fbJoinQueries {
		g.Add("sys/join", "plan", fbJoinDDLs, sql, joins)
		g.Add("sys/join", "plan", fbJoinDDLs, sql, odOpts{KeepOrder: true, Stable: true})
	}
	fbGenIndexJoin(g)
	fbGenTiFlash(g)
	fbGenIndexMerge(g)
	fbGenGcSubstitute(g)
	fbGenMVIndex(g)
	fbGenWindowShuffle(g)
}

// fbWindowShuffleQueries: SQL-level physical window & shuffle planning vectors (D10.1/D10.3/D09.0).
var fbWindowShuffleQueries = []string{
	// No PARTITION BY -> no Shuffle even with WindowConcurrency > 1
	"SELECT a, ROW_NUMBER() OVER (ORDER BY b) FROM t2",
	"SELECT a, RANK() OVER (ORDER BY b DESC), DENSE_RANK() OVER (ORDER BY b DESC) FROM t2",
	"SELECT a, NTILE(4) OVER (ORDER BY b), CUME_DIST() OVER (ORDER BY b), PERCENT_RANK() OVER (ORDER BY b) FROM t2",
	// PARTITION BY on unsorted column -> PhysicalShuffle -> PhysicalWindow -> PhysicalSort
	"SELECT a, b, ROW_NUMBER() OVER (PARTITION BY a ORDER BY b) FROM t2",
	"SELECT a, b, SUM(c) OVER (PARTITION BY a ORDER BY b ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) FROM t2",
	"SELECT a, b, AVG(c) OVER (PARTITION BY a ORDER BY b ROWS BETWEEN 1 PRECEDING AND 2 FOLLOWING) FROM t2",
	"SELECT a, b, SUM(c) OVER (PARTITION BY a ORDER BY b RANGE BETWEEN 10 PRECEDING AND 20 FOLLOWING) FROM t2",
	"SELECT a, b, FIRST_VALUE(c) OVER (PARTITION BY a ORDER BY b ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING) FROM t2",
	"SELECT a, b, LAST_VALUE(c) OVER (PARTITION BY a ORDER BY b), NTH_VALUE(c, 2) OVER (PARTITION BY a ORDER BY b) FROM t2",
	"SELECT a, b, LEAD(c, 1, 0) OVER (PARTITION BY a ORDER BY b DESC), LAG(c, 2) OVER (PARTITION BY a ORDER BY b DESC) FROM t2",
	// Multiple window specs in one query (chained PhysicalWindow / PhysicalShuffle)
	"SELECT a, b, ROW_NUMBER() OVER (PARTITION BY a ORDER BY b), SUM(c) OVER (PARTITION BY b ORDER BY a) FROM t2",
	// PARTITION BY satisfied by PK order -> no PhysicalSort -> no Shuffle
	"SELECT id, k, ROW_NUMBER() OVER (PARTITION BY id ORDER BY k) FROM sbtest1",
	// Empty OVER() -> no Sort, no Shuffle
	"SELECT a, SUM(b) OVER () FROM t2",
	// Window with outer ORDER BY + LIMIT
	"SELECT a, b, SUM(c) OVER (PARTITION BY a ORDER BY b) AS s FROM t2 ORDER BY a, b LIMIT 5",
	// Range INTERVAL frame bound (DATE_ADD / DATE_SUB in formatFrameBound)
	"SELECT a, ts, SUM(a) OVER (PARTITION BY a ORDER BY ts RANGE BETWEEN INTERVAL 1 DAY PRECEDING AND INTERVAL 2 DAY FOLLOWING) FROM tw_dt",
}

func fbGenWindowShuffle(g *vec.Gen) {
	ddls := append(append([]string{}, fbJoinDDLs...),
		"CREATE TABLE tw_dt (id INT PRIMARY KEY, a INT, ts DATETIME)",
	)
	g.Add("sys/tables", "tables", ddls)
	for _, sql := range fbWindowShuffleQueries {
		// Concurrency 1: pure PhysicalWindow without PhysicalShuffle
		g.Add("sys/window", "plan", ddls, sql, odOpts{Mode: mysql.ModeOnlyFullGroupBy, WindowConcurrency: 1})
		// Concurrency 4: triggers optimizeByShuffle4Window when child is PhysicalSort & NDV > 1
		g.Add("sys/window", "plan", ddls, sql, odOpts{Mode: mysql.ModeOnlyFullGroupBy, WindowConcurrency: 4})
	}
	// optimizeByShuffle4StreamAgg: StreamAgg over PhysicalSort with tidb_streamagg_concurrency > 1
	g.Add("sys/window", "plan", ddls,
		"SELECT /*+ STREAM_AGG() */ b, SUM(c) FROM t2 GROUP BY b",
		odOpts{Mode: mysql.ModeOnlyFullGroupBy, StreamAggConcurrency: 4})
	// optimizeByShuffle4MergeJoin: MergeJoin over two PhysicalSorts with tidb_merge_join_concurrency > 1
	g.Add("sys/window", "plan", ddls,
		"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a",
		odOpts{Mode: mysql.ModeOnlyFullGroupBy, NoHashJoin: true, MergeJoinConcurrency: 4})
}

// fbIndexMergeQueries: SQL-level normal-index IndexMerge queries (tidb-rs D10.7 IM1b).
var fbIndexMergeQueries = []string{
	// OR Union across secondary indexes
	"SELECT * FROM tm WHERE a = 1 OR b = 2",
	// OR Union mixing PK int-handle partial TableScan and secondary IndexScan
	"SELECT * FROM sbtest1 WHERE id = 1 OR k = 2",
	// OR Union with index filters and global table filters
	"SELECT * FROM tm WHERE (a = 1 AND b > 2) OR (c = 3 AND d > 4)",
	"SELECT * FROM tm WHERE (a = 1 OR b = 2) AND e > 5",
	// OR-in-AND unfinishedAccessPath + removeCoveredIndexMergeTopLevelFilters
	"SELECT * FROM tm WHERE a = 1 AND (b = 2 OR f = 'x')",
	"SELECT * FROM tm WHERE a IN (1, 2) AND (b = 3 OR f = 'y')",
	// KeepOrder ASC / DESC
	"SELECT * FROM sbtest1 WHERE id = 1 OR k = 2 ORDER BY id LIMIT 5",
	"SELECT * FROM sbtest1 WHERE id = 1 OR k = 2 ORDER BY id DESC LIMIT 5",
	// Limit pushdown (Union + Intersection)
	"SELECT * FROM tm WHERE a = 1 OR b = 2 LIMIT 5",
	"SELECT a FROM tm WHERE a = 1 OR b = 2 LIMIT 3, 5",
	// TopN + AdvisorySortItems (partial paths partially/fully satisfying sort order)
	"SELECT * FROM tm WHERE a = 1 OR b = 2 ORDER BY b LIMIT 5",
	"SELECT * FROM tm WHERE (a = 1 AND b > 0) OR c = 3 ORDER BY b LIMIT 5",
	// USE_INDEX_MERGE Union & Intersection + Limit
	"SELECT /*+ USE_INDEX_MERGE(tm, ia, ib) */ * FROM tm WHERE a = 1 AND b = 2",
	"SELECT /*+ USE_INDEX_MERGE(tm, ia, ib) */ * FROM tm WHERE a = 1 AND b = 2 LIMIT 5",
	"SELECT /*+ USE_INDEX_MERGE(tm, ia, ib) */ * FROM tm WHERE a = 1 OR b = 2",
	// NO_INDEX_MERGE hint
	"SELECT /*+ NO_INDEX_MERGE() */ * FROM tm WHERE a = 1 OR b = 2",
	// Common handle table OR Union
	"SELECT * FROM tc WHERE c = 1 OR b = 'x'",
}

func fbGenIndexMerge(g *vec.Gen) {
	g.Add("sys/tables", "tables", fbDDLs)
	def := odOpts{Mode: mysql.ModeOnlyFullGroupBy}
	for _, sql := range fbIndexMergeQueries {
		g.Add("sys/index_merge", "plan", fbDDLs, sql, def)
	}
}

func fbGenGcSubstitute(g *vec.Gen) {
	g.Add("sys/tables", "tables", odGcDDLs)
	def := odOpts{Mode: mysql.ModeOnlyFullGroupBy}
	for _, sql := range odGcQueries {
		g.Add("sys/gc_substitute", "plan", odGcDDLs, sql, def)
	}
}

// fbMVIndexDDLs and fbMVIndexQueries: SQL-level multi-valued index IndexMerge queries (tidb-rs
// D10.7 close-out): single MVIndex (MEMBER OF, JSON_CONTAINS, JSON_OVERLAPS, composite prefix,
// DNF), composed MVIndex + normal index (CNF intersection with mutations and DNF union),
// forced MVIndex hints, and unsafe type conversions.
var fbMVIndexDDLs = []string{
	"CREATE TABLE tmv (" +
		"id INT PRIMARY KEY, a INT, b INT, c INT, j JSON, j2 JSON, " +
		"KEY ia(a), KEY ib(b), " +
		"KEY imv_s((CAST(j AS SIGNED ARRAY))), " +
		"KEY imv_c(c, (CAST(j AS SIGNED ARRAY))), " +
		"KEY imv_path((CAST(j->'$.a' AS UNSIGNED ARRAY))), " +
		"KEY imv_str((CAST(j->'$.s' AS CHAR(10) ARRAY))), " +
		"KEY imv_j2((CAST(j2 AS SIGNED ARRAY))))",
}

var fbMVIndexQueries = []string{
	// Single MVIndex: MEMBER OF (root, path, string array)
	"SELECT * FROM tmv WHERE 1 MEMBER OF (j)",
	"SELECT * FROM tmv WHERE 1 MEMBER OF (j->'$.a')",
	"SELECT * FROM tmv WHERE 'ab' MEMBER OF (j->'$.s')",
	// Single MVIndex: JSON_CONTAINS (multi-elem intersection, single-elem, empty array fallback, strings)
	"SELECT * FROM tmv WHERE JSON_CONTAINS(j, '[1, 2, 3]')",
	"SELECT * FROM tmv WHERE JSON_CONTAINS(j, '1')",
	"SELECT * FROM tmv WHERE JSON_CONTAINS(j, '[]')",
	"SELECT * FROM tmv WHERE JSON_CONTAINS(j->'$.s', '[\"a\", \"b\"]')",
	// Single MVIndex: JSON_OVERLAPS (both arg orders, path, empty array)
	"SELECT * FROM tmv WHERE JSON_OVERLAPS(j, '[1, 2, 3]')",
	"SELECT * FROM tmv WHERE JSON_OVERLAPS('[1, 2]', j)",
	"SELECT * FROM tmv WHERE JSON_OVERLAPS(j->'$.a', '[10, 20]')",
	"SELECT * FROM tmv WHERE JSON_OVERLAPS(j, '[]')",
	// Composite MVIndex (c, CAST(j AS SIGNED ARRAY)) with prefix = / IN and residual filter
	"SELECT * FROM tmv WHERE c = 1 AND 2 MEMBER OF (j)",
	"SELECT * FROM tmv WHERE c IN (1, 2) AND JSON_OVERLAPS(j, '[3, 4]') AND b > 5",
	// DNF on single MVIndex (generateIndexMergeOnDNF4MVIndex)
	"SELECT * FROM tmv WHERE (1 MEMBER OF (j) AND c = 1) OR (2 MEMBER OF (j) AND c = 2)",
	"SELECT * FROM tmv WHERE (1 MEMBER OF (j) OR 2 MEMBER OF (j)) AND b > 0",
	// Composed MVIndex + normal index CNF intersection (mutations + normal index merge)
	"SELECT * FROM tmv WHERE 1 MEMBER OF (j) AND 2 MEMBER OF (j)",
	"SELECT /*+ USE_INDEX_MERGE(tmv, ia, imv_s) */ * FROM tmv WHERE a = 1 AND 2 MEMBER OF (j)",
	"SELECT /*+ USE_INDEX_MERGE(tmv, ia, imv_s, imv_j2) */ * FROM tmv WHERE a = 1 AND 2 MEMBER OF (j) AND 3 MEMBER OF (j2) AND b > 5",
	"SELECT * FROM tmv WHERE 1 MEMBER OF (j) AND JSON_CONTAINS(j2, '[2, 3]')",
	// Composed MVIndex + normal index DNF union
	"SELECT * FROM tmv WHERE 1 MEMBER OF (j) OR a = 1",
	"SELECT * FROM tmv WHERE 1 MEMBER OF (j) OR 2 MEMBER OF (j2)",
	"SELECT * FROM tmv WHERE c = 1 AND (1 MEMBER OF (j) OR 2 MEMBER OF (j2))",
	"SELECT * FROM tmv WHERE JSON_OVERLAPS(j, '[1, 2]') OR a = 1",
	// Forced MVIndex hint (cleanAccessPathForMVIndexHint + indexMergeContainSpecificIndex)
	"SELECT * FROM tmv FORCE INDEX (imv_s) WHERE 1 MEMBER OF (j) AND a = 1",
	"SELECT * FROM tmv USE INDEX (imv_c) WHERE c = 1 AND 2 MEMBER OF (j)",
	// Unsafe type conversion (isSafeTypeConversion4MVIndexRange rejects string->int)
	"SELECT * FROM tmv WHERE '1' MEMBER OF (j)",
	"SELECT * FROM tmv WHERE JSON_CONTAINS(j, '\"1\"')",
	// Ordinary OR query on a table carrying MVIndexes still uses normal IndexMerge
	"SELECT * FROM tmv WHERE a = 1 OR b = 2",
}

func fbGenMVIndex(g *vec.Gen) {
	g.Add("sys/tables", "tables", fbMVIndexDDLs)
	def := odOpts{Mode: mysql.ModeOnlyFullGroupBy}
	for _, sql := range fbMVIndexQueries {
		g.Add("sys/mv_index", "plan", fbMVIndexDDLs, sql, def)
	}
}

// fbTiFlashQueries: the smoke records of the TiFlash replica option (tiflash_opts.go; tidb-rs
// specs/DEF.MPP-mpp-planner/spec.md §6.2, part MP0): a scan with a filter, an aggregation and
// a join, on tables with a TiFlash replica.
var fbTiFlashQueries = []string{
	"SELECT c FROM sbtest1 WHERE id > 5",
	"SELECT COUNT(*) FROM sbtest1",
	"SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a",
}

// fbGenTiFlash: the TiFlash records, after every other record (the "tables" record with the
// replicas first, one without them last): each query with the default engines and the fine-
// grained shuffle off (-1), with tidb_isolation_read_engines = 'tiflash' (only the TiFlash
// paths are left) and a stream count of 8, and with 'tikv' (the replica is filtered out).
func fbGenTiFlash(g *vec.Gen) {
	tf := []string{"sbtest1", "tj1", "tj2"}
	g.Add("sys/tables", "tables", fbJoinDDLs, tf)
	for _, sql := range fbTiFlashQueries {
		for _, o := range []tfOpts{
			{TiFlash: tf, StreamCount: -1},
			{TiFlash: tf, Engines: "tiflash", StreamCount: 8},
			{TiFlash: tf, Engines: "tikv", StreamCount: -1},
		} {
			g.Add("sys/tiflash", "plan", fbJoinDDLs, sql, odOpts{Mode: mysql.ModeOnlyFullGroupBy, tfOpts: o})
		}
	}
	// SHOW statements (SHOW1A): LogicalShow -> PhysicalShow with ShowBaseExtractor, Selection, Projection, and Sort.
	for _, sql := range []string{
		"SHOW CREATE DATABASE test",
		"SHOW CREATE DATABASE IF NOT EXISTS other_db",
		"SHOW CREATE VIEW tj1",
		"SHOW CREATE SEQUENCE tj1",
		"SHOW CREATE TABLE tj1",
		"SHOW TABLES",
		"SHOW FULL TABLES LIKE 'tj1'",
		"SHOW TABLES LIKE 'tj%'",
		"SHOW TABLES WHERE Tables_in_test = 'tj1'",
		"SHOW COLUMNS FROM tj1 LIKE 'a'",
		"SHOW FULL COLUMNS FROM tj1 LIKE 'a_'",
		"SHOW INDEX FROM tj1 LIKE 'idx%'",
		"SHOW VARIABLES LIKE 'tidb%'",
		"SHOW GLOBAL STATUS WHERE Variable_name = 'Uptime'",
		"SHOW WARNINGS",
		"SHOW COUNT(*) WARNINGS",
		"SHOW COUNT(*) ERRORS",
	} {
		g.Add("sys/show", "plan", fbJoinDDLs, sql, odOpts{Mode: mysql.ModeOnlyFullGroupBy})
	}
	g.Add("sys/tables", "tables", fbJoinDDLs)
}

// fbIndexJoinDDLs: fbJoinDDLs plus the inner tables of the index join records (tidb-rs
// VSJ-05a): an integer primary key with secondary indexes, a clustered common handle, a
// prefix / unique / composite index and an unsigned integer primary key.
var fbIndexJoinDDLs = append(append([]string{}, fbJoinDDLs...),
	"CREATE TABLE ti1 (id INT PRIMARY KEY, a INT, b INT, c VARCHAR(10), KEY ia(a), KEY iab(a, b))",
	"CREATE TABLE ti2 (a INT, b VARCHAR(10), c INT, PRIMARY KEY (b, a) CLUSTERED)",
	"CREATE TABLE ti3 (a INT, b INT, c VARCHAR(20), d BIGINT, KEY ic(c(3)), KEY ibd(b, d), UNIQUE KEY ua(a))",
	"CREATE TABLE ti4 (a BIGINT UNSIGNED PRIMARY KEY, b INT)",
	"CREATE TABLE ti5 (a INT, b INT, c INT, s VARCHAR(20), KEY iabc(a, b, c), KEY ias(a, s(3)))",
)

// fbIndexJoinQueries: joins (every logical rule runs, tidb-rs VSJ-01: the ON conditions of
// the inner side reach its DataSource) whose inner side has an index or a handle on the
// join keys: inner, left / right outer, semi and anti semi joins (EXISTS, IN, NOT EXISTS,
// NOT IN subqueries); an integer handle, a single / composite / prefix / unique index, a
// clustered common handle, an unsigned handle; a constant prefix of the index before the
// join key, ranges and IN lists on the next index column (pushed conditions and the
// compare filters of the index join), a prefix index column after the join key; filters on
// either side, RIGHT JOIN (the inner side is the left child), an order on the outer or
// inner keys, three tables; and derived tables that leave a Selection, a Projection or an
// Aggregation (also nested) between the join and the inner DataSource
// (tidb_enable_inl_join_inner_multi_pattern). No join hints: tidb-rs keeps comment hints
// opaque (D02.2), so the index joins are chosen by the session variables of
// fbGenIndexJoin.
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
	// Inner, semi and anti semi joins.
	"SELECT * FROM tj1 JOIN ti1 ON tj1.a = ti1.a",
	"SELECT * FROM tj1 JOIN ti1 ON tj1.a = ti1.a AND ti1.b > 3",
	"SELECT * FROM tj1 JOIN ti1 ON tj1.a = ti1.a AND ti1.b > tj1.b",
	"SELECT * FROM tj1 JOIN ti1 ON tj1.a = ti1.id WHERE tj1.b < 10",
	"SELECT * FROM tj1 JOIN ti3 ON tj1.b = ti3.b AND ti3.d BETWEEN 1 AND 9",
	"SELECT * FROM tj1 WHERE EXISTS (SELECT 1 FROM ti1 WHERE ti1.a = tj1.a)",
	"SELECT * FROM tj1 WHERE tj1.a IN (SELECT a FROM ti1 WHERE b > 1)",
	"SELECT * FROM tj1 WHERE EXISTS (SELECT 1 FROM ti1 WHERE ti1.id = tj1.a AND ti1.b > tj1.b)",
	"SELECT * FROM tj1 WHERE NOT EXISTS (SELECT 1 FROM ti1 WHERE ti1.a = tj1.a)",
	"SELECT * FROM tj1 WHERE NOT EXISTS (SELECT 1 FROM ti2 WHERE ti2.b = tj1.c AND ti2.a = tj1.a)",
	"SELECT * FROM tj1 WHERE tj1.a NOT IN (SELECT id FROM ti1)",
	// A constant prefix of the index, then the join key, then a range or an IN list.
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.b = ti5.b AND ti5.a = 1",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.b = ti5.b AND ti5.a = 1 AND ti5.c > 5",
	"SELECT * FROM tj1 JOIN ti5 ON tj1.b = ti5.b AND ti5.a = 1 AND ti5.c BETWEEN 2 AND 8",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.b = ti5.b AND ti5.a IN (1, 2)",
	"SELECT * FROM tj1 JOIN ti5 ON tj1.b = ti5.b AND ti5.a IN (1, 2) AND ti5.c < 4",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.a = ti5.a AND tj1.b = ti5.b AND ti5.c IN (3, 4)",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.a = ti5.a AND ti5.b = 2 AND ti5.c = tj1.b",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.a = ti5.a AND ti5.b = tj1.b AND ti5.c > tj1.a",
	// A prefix index column after the join key.
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.a = ti5.a AND ti5.s = 'abcde'",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.a = ti5.a AND ti5.s > 'abc'",
	"SELECT * FROM tj1 JOIN ti5 ON tj1.a = ti5.a AND ti5.s IN ('ab', 'abcd')",
	"SELECT * FROM tj1 LEFT JOIN ti3 ON tj1.c = ti3.c AND ti3.c > 'x'",
	// Derived tables that drop columns or add aggregate columns, and a derived outer side
	// (tidb-rs#752: an extra Projection in tidb-rs before the join logical rules, VSJ-01).
	"SELECT * FROM (SELECT * FROM tj1 WHERE b = 1) y LEFT JOIN ti1 ON y.a = ti1.a",
	"SELECT * FROM (SELECT * FROM tj1 WHERE b = 1) y LEFT JOIN ti1 ON y.a = ti1.id",
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, b, COUNT(*) AS n FROM ti1 GROUP BY a, b) x ON tj1.a = x.a AND tj1.b = x.b",
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, COUNT(*) AS n FROM ti1 GROUP BY a) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, COUNT(*) AS n FROM ti1 WHERE b > 1 GROUP BY a) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, MAX(b) AS m, SUM(id) AS s FROM ti1 GROUP BY a) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT b, COUNT(c) AS n FROM ti2 GROUP BY b) x ON tj1.c = x.b",
	"SELECT * FROM tj1 LEFT JOIN (SELECT id, a FROM ti1 WHERE b > 1) x ON tj1.a = x.id",
	"SELECT * FROM tj1 LEFT JOIN (SELECT id, MAX(b) AS m FROM ti1 GROUP BY id) x ON tj1.a = x.id",
	// A nested aggregation on the inner side.
	"SELECT * FROM tj1 LEFT JOIN (SELECT * FROM (SELECT * FROM ti1 GROUP BY a, b) y GROUP BY a) x ON tj1.a = x.a",
	"SELECT * FROM tj1 JOIN (SELECT * FROM (SELECT * FROM ti1 WHERE b > 0 GROUP BY a, b) y GROUP BY a) x ON tj1.a = x.a",
	// An inner aggregation grouping by more columns than the index has (the index length
	// check of the stream aggregation on the inner side, tidb-rs VSJ-05a review).
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, b, c, COUNT(*) AS n FROM ti1 GROUP BY a, b, c) x ON tj1.a = x.a",
	"SELECT * FROM tj1 LEFT JOIN (SELECT a, b, c, COUNT(*) AS n FROM ti1 GROUP BY a, b, c) x ON tj1.a = x.a AND tj1.b = x.b",
	"SELECT * FROM tj1 JOIN (SELECT a, b, c, id FROM ti1 GROUP BY a, b, c, id) x ON tj1.a = x.a",
	// An OR of constants on the next index column: two ranges without the IN function (the
	// seeking cost of the index join's ranges, tidb-rs VSJ-05a review).
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.b = ti5.b AND ti5.a = 1 AND (ti5.c = 3 OR ti5.c = 7)",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.a = ti5.a AND tj1.b = ti5.b AND (ti5.c = 3 OR ti5.c = 4)",
	"SELECT * FROM tj1 JOIN ti5 ON tj1.b = ti5.b AND (ti5.a = 1 OR ti5.a = 2)",
	"SELECT * FROM tj1 JOIN ti1 ON tj1.a = ti1.a AND (ti1.b = 1 OR ti1.b = 5)",
	// The same with a selective outer filter: the index join wins over the merge join.
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.b = ti5.b AND ti5.a = 1 AND (ti5.c = 3 OR ti5.c = 7) WHERE tj1.a = 5",
	"SELECT * FROM tj1 JOIN ti1 ON tj1.a = ti1.a AND (ti1.b = 1 OR ti1.b = 5) WHERE tj1.b = 2",
	"SELECT * FROM tj1 JOIN ti5 ON tj1.a = ti5.a AND tj1.b = ti5.b AND (ti5.c = 3 OR ti5.c = 4) WHERE tj1.c = 'x'",
	// Two ranges on the next index column without OR (tidb-rs stops the OR records above at
	// the index merge paths, D10.7): a not-equal condition.
	"SELECT * FROM tj1 JOIN ti1 ON tj1.a = ti1.a AND ti1.b <> 3 WHERE tj1.b = 2",
	"SELECT * FROM tj1 JOIN ti5 ON tj1.a = ti5.a AND tj1.b = ti5.b AND ti5.c <> 3 WHERE tj1.c = 'x'",
	"SELECT * FROM tj1 LEFT JOIN ti5 ON tj1.b = ti5.b AND ti5.a = 1 AND ti5.c <> 7 WHERE tj1.a = 5",
	// A join without join keys whose inner constants cover every column of an index (the
	// exit of indexJoinPathBuild for a covered index without a join key).
	"SELECT * FROM tj1, ti1 WHERE ti1.a = 1 AND ti1.b = 1",
	"SELECT * FROM tj1, ti5 WHERE ti5.a = 1 AND ti5.b = 2 AND ti5.c = 3",
	"SELECT * FROM tj1, ti1 WHERE ti1.id = 1",
	"SELECT * FROM tj1, ti1 WHERE ti1.id = 1 AND tj1.b > 2",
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
			{InlMulti: true},
			{InlMulti: true, NoHashJoin: true},
			{InlMulti: true, NoHashJoin: true, IndexMergeJoin: true},
			{NoHashJoin: true},
			{KeepOrder: true, Stable: true, InlMulti: true, NoHashJoin: true},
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

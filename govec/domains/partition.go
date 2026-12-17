package domains

// Domain "partition": Deep Line A3 PART1 + PART2 — partitioned table read path (D06.4
// pkg/table/tables/partition.go), plan-less simple expression building (D08.2
// pkg/expression/simple_rewriter.go ParseSimpleExpr/ParseSimpleExprWithTableInfo,
// D09.2 pkg/planner/core/expression_rewriter.go buildSimpleExpr), and dynamic
// partition pruning + EXPLAIN / Plan Digest (D09.12 pkg/planner/core/partition_prune.go
// and pkg/planner/core/rule_partition_processor.go).
//
// Ops:
//   - "part_meta":       [tableJSON, findNames] -> TableFromMeta, PartitionedTable metadata,
//                        PartitionExpr shape, ForListPruning.Clone, GetPartColumnsForKeyPartition,
//                        FindPartitionByName.
//   - "locate_row":      [tableJSON, row (d2DatumIn[]), givenSetPids ([]int64|null)] ->
//                        GetPartitionIdxByRow, GetPartitionByRow, NewPartitionTableWithGivenSets.
//   - "range_compare":   [tableJSON, vals ([]int64)] -> ForRangePruning.Compare matrix.
//   - "list_range":      [tableJSON, low (d2DatumIn), high (d2DatumIn), lowExcl, highExcl] ->
//                        ForListPruning.LocatePartitionByRange (sorted []int).
//   - "list_col_ranges": [tableJSON, colIdx, low (d2DatumIn), high (d2DatumIn), lowExcl, highExcl, maxIdx] ->
//                        ForListColumnPruning.LocateRanges.
//   - "parse_simple":    [tableJSON|null, exprStr, castToFt (d2FtIn|null), useWithTableInfo] ->
//                        ParseSimpleExpr / ParseSimpleExprWithTableInfo -> {s, tp} or {err}.
//   - "prune_direct":    [tableJSON, whereExpr (string), partNames ([]string)] ->
//                        core.PartitionPruning -> {used: []int} or {err}.
//   - "prune_explain":   [tableJSONs ([]tableJSON), sql (string)] ->
//                        planner.Optimize (dynamic mode, skip_missing_partition_stats=true) ->
//                        {rows, norm, digest} or {err, code}.

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"sort"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/meta/autoid"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/partidx"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/table"
	"github.com/pingcap/tidb/pkg/table/tables"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/ranger"
)

const partitionSeed = 20261209

func init() {
	vec.Register(&vec.Domain{
		Name:     "partition",
		Seed:     partitionSeed,
		Errors:   append(append([]vec.NamedErr{}, tableErrors...), partitionErrors...),
		Coverage: partitionCoverage,
		Blocks:   []string{"D06.4", "D08.2", "D09.1", "D09.2", "D09.12", "D09.14", "D10.2"},
		Exempt:   partitionExempt(),
		Gzip:     true,
		Generate: partitionGenerate,
		Exec:     partitionExec,
	})
}

var partitionErrors = []vec.NamedErr{
	{Name: "ErrNoPartitionForGivenValue", Err: table.ErrNoPartitionForGivenValue},
	{Name: "ErrRowDoesNotMatchGivenPartitionSet", Err: table.ErrRowDoesNotMatchGivenPartitionSet},
	{Name: "ErrUnknownPartition", Err: table.ErrUnknownPartition},
}

var partitionCoverage = map[string]vec.Coverage{
	"part_meta": {Min: 10, GoFuncs: []string{
		"pkg/table/tables/partition.go:newPartitionedTable",
		"pkg/table/tables/partition.go:initPartition",
		"pkg/table/tables/partition.go:initEvalBufferType",
		"pkg/table/tables/partition.go:initEvalBuffer",
		"pkg/table/tables/partition.go:NewPartitionExprBuildCtx",
		"pkg/table/tables/partition.go:newPartitionExpr",
		"pkg/table/tables/partition.go:fixOldVersionPartitionInfo",
		"pkg/table/tables/partition.go:generateRangePartitionExpr",
		"pkg/table/tables/partition.go:generateHashPartitionExpr",
		"pkg/table/tables/partition.go:generateKeyPartitionExpr",
		"pkg/table/tables/partition.go:generateListPartitionExpr",
		"pkg/table/tables/partition.go:rangePartitionExprStrings",
		"pkg/table/tables/partition.go:getRangeLocateExprs",
		"pkg/table/tables/partition.go:getColumnsOffset",
		"pkg/table/tables/partition.go:findIdxByColUniqueID",
		"pkg/table/tables/partition.go:extractPartitionExprColumns",
		"pkg/table/tables/partition.go:dataForRangePruning",
		"pkg/table/tables/partition.go:dataForRangeColumnsPruning",
		"pkg/table/tables/partition.go:parseExpr",
		"pkg/table/tables/partition.go:parseSimpleExprWithNames",
		"pkg/table/tables/partition.go:partition.GetPhysicalID",
		"pkg/table/tables/partition.go:partition.GetPartitionedTable",
		"pkg/table/tables/partition.go:partitionedTable.GetPartitionedTable",
		"pkg/table/tables/partition.go:partitionedTable.PartitionExpr",
		"pkg/table/tables/partition.go:partitionedTable.GetAllPartitionIDs",
		"pkg/table/tables/partition.go:partitionedTable.GetPartition",
		"pkg/table/tables/partition.go:partitionedTable.getPartition",
		"pkg/table/tables/partition.go:partitionedTable.GetPartitionColumnIDs",
		"pkg/table/tables/partition.go:partitionedTable.GetPartitionColumnNames",
		"pkg/table/tables/partition.go:FindPartitionByName",
		"pkg/table/tables/partition.go:PartitionExpr.GetPartColumnsForKeyPartition",
		"pkg/table/tables/partition.go:ForListPruning.Clone",
		"pkg/table/tables/partition.go:ForListPruning.GetDefaultIdx",
		"pkg/table/tables/partition.go:ForListPruning.buildListPruner",
		"pkg/table/tables/partition.go:ForListPruning.buildListPartitionValueMap",
		"pkg/table/tables/partition.go:ForListPruning.buildListColumnsPruner",
		"pkg/table/tables/partition.go:ForListColumnPruning.HasDefault",
		"pkg/table/tables/partition.go:ForListColumnPruning.buildPartitionValueMapAndSorted",
		"pkg/table/tables/partition.go:ForListColumnPruning.buildListPartitionValueMapAndSorted",
		"pkg/table/tables/partition.go:ForListColumnPruning.RebuildPartitionValueMapAndSorted",
		"pkg/table/tables/partition.go:ForListColumnPruning.genConstExprKey",
		"pkg/table/tables/partition.go:ForListColumnPruning.genKey",
		"pkg/table/tables/partition.go:newBtreeListColumnItem",
		"pkg/table/tables/partition.go:btreeListColumnItem.Less",
		"pkg/table/tables/partition.go:lessBtreeListColumnItem",
	}},
	"locate_row": {Min: 60, GoFuncs: []string{
		"pkg/table/tables/partition.go:partitionedTable.GetPartitionByRow",
		"pkg/table/tables/partition.go:partitionedTable.GetPartitionIdxByRow",
		"pkg/table/tables/partition.go:partitionedTable.locatePartition",
		"pkg/table/tables/partition.go:partitionedTable.locatePartitionIdx",
		"pkg/table/tables/partition.go:partitionedTable.locatePartitionCommon",
		"pkg/table/tables/partition.go:partitionedTable.locateRangePartition",
		"pkg/table/tables/partition.go:partitionedTable.locateRangeColumnPartition",
		"pkg/table/tables/partition.go:partitionedTable.locateHashPartition",
		"pkg/table/tables/partition.go:ForKeyPruning.LocateKeyPartition",
		"pkg/table/tables/partition.go:PartitionExpr.locateListPartition",
		"pkg/table/tables/partition.go:ForListPruning.locateListPartitionByRow",
		"pkg/table/tables/partition.go:ForListPruning.locateListColumnsPartitionByRow",
		"pkg/table/tables/partition.go:ForListPruning.LocatePartition",
		"pkg/table/tables/partition.go:ForListColumnPruning.LocatePartition",
		"pkg/table/tables/partition.go:NewListPartitionLocationHelper",
		"pkg/table/tables/partition.go:listPartitionLocationHelper.GetLocation",
		"pkg/table/tables/partition.go:listPartitionLocationHelper.Union",
		"pkg/table/tables/partition.go:listPartitionLocationHelper.UnionPartitionGroup",
		"pkg/table/tables/partition.go:listPartitionLocationHelper.Intersect",
		"pkg/table/tables/partition.go:ListPartitionLocation.IsEmpty",
		"pkg/table/tables/partition.go:ListPartitionLocation.findByPartitionIdx",
		"pkg/table/tables/partition.go:ListPartitionGroup.findGroupIdx",
		"pkg/table/tables/partition.go:ListPartitionGroup.union",
		"pkg/table/tables/partition.go:ListPartitionGroup.intersect",
		"pkg/table/tables/partition.go:NewPartitionTableWithGivenSets",
		"pkg/table/tables/partition.go:partitionTableWithGivenSets.GetPartitionByRow",
		"pkg/table/tables/partition.go:partitionTableWithGivenSets.GetAllPartitionIDs",
	}},
	"range_compare": {Min: 4, GoFuncs: []string{
		"pkg/table/tables/partition.go:ForRangePruning.Compare",
		"pkg/table/tables/partition.go:compareUnsigned",
	}},
	"list_range": {Min: 20, GoFuncs: []string{
		"pkg/table/tables/partition.go:ForListPruning.LocatePartitionByRange",
	}},
	"list_col_ranges": {Min: 20, GoFuncs: []string{
		"pkg/table/tables/partition.go:ForListColumnPruning.LocateRanges",
		"pkg/table/tables/partition.go:newBtreeListColumnSearchItem",
	}},
	"parse_simple": {Min: 15, GoFuncs: []string{
		"pkg/expression/simple_rewriter.go:ParseSimpleExpr",
		"pkg/expression/simple_rewriter.go:ParseSimpleExprWithTableInfo",
		"pkg/planner/core/expression_rewriter.go:buildSimpleExpr",
	}},
	"prune_direct": {Min: 60, GoFuncs: []string{
		"pkg/planner/core/partition_prune.go:PartitionPruning",
		"pkg/planner/core/partition_prune.go:handleDroppingForRange",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.convertToIntSlice",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.findByName",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.findUsedListPartitions",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.findUsedPartitions",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.getUsedHashPartitions",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.getUsedKeyPartitions",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.getUsedPartitions",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.pruneHashOrKeyPartition",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.pruneListPartition",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.pruneRangeColumnsPartition",
		"pkg/planner/core/rule_partition_processor.go:PartitionProcessor.pruneRangePartition",
		"pkg/planner/core/rule_partition_processor.go:fullRange",
		"pkg/planner/core/rule_partition_processor.go:generateHashPartitionExpr",
		"pkg/planner/core/rule_partition_processor.go:getMonotoneMode",
		"pkg/planner/core/rule_partition_processor.go:getPartColumnsForHashPartition",
		"pkg/planner/core/rule_partition_processor.go:intersectionRange",
		"pkg/planner/core/rule_partition_processor.go:lessThanDataInt.compare",
		"pkg/planner/core/rule_partition_processor.go:lessThanDataInt.length",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.detachCondAndBuildRange",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.findUsedListColumnsPartitions",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.findUsedListPartitions",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.locateColumnPartitionsByCondition",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.locatePartition",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.locatePartitionByCNFCondition",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.locatePartitionByColumn",
		"pkg/planner/core/rule_partition_processor.go:listPartitionPruner.locatePartitionByDNFCondition",
		"pkg/planner/core/rule_partition_processor.go:makePartitionByFnCol",
		"pkg/planner/core/rule_partition_processor.go:makeRangeColumnPruner",
		"pkg/planner/core/rule_partition_processor.go:maxCmp",
		"pkg/planner/core/rule_partition_processor.go:minCmp",
		"pkg/planner/core/rule_partition_processor.go:multiColumnRangeColumnsPruner",
		"pkg/planner/core/rule_partition_processor.go:newListPartitionPruner",
		"pkg/planner/core/rule_partition_processor.go:opposite",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeColumnForInExpr",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeForCNFExpr",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeForExpr",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeForInExpr",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeForOrExpr",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeOR.Len",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeOR.Less",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeOR.Swap",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeOR.intersection",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeOR.intersectionRange",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeOR.simplify",
		"pkg/planner/core/rule_partition_processor.go:partitionRangeOR.union",
		"pkg/planner/core/rule_partition_processor.go:pruneUseBinarySearch",
		"pkg/planner/core/rule_partition_processor.go:rangeColumnsPruner.fullRange",
		"pkg/planner/core/rule_partition_processor.go:rangeColumnsPruner.getPartCol",
		"pkg/planner/core/rule_partition_processor.go:rangeColumnsPruner.partitionRangeForExpr",
		"pkg/planner/core/rule_partition_processor.go:rangeColumnsPruner.pruneUseBinarySearch",
		"pkg/planner/core/rule_partition_processor.go:rangePruner.extractDataForPrune",
		"pkg/planner/core/rule_partition_processor.go:rangePruner.fullRange",
		"pkg/planner/core/rule_partition_processor.go:rangePruner.partitionRangeForExpr",
		"pkg/planner/core/rule_partition_processor.go:relaxOP",
		"pkg/planner/core/rule_partition_processor.go:replaceColumnWithConst",
	}},
	"prune_explain": {Min: 35, GoFuncs: []string{
		"pkg/planner/core/partition_prune.go:PartitionPruning",
		"pkg/planner/core/find_best_task.go:PhysicalIndexScan.addSelectionConditionForGlobalIndex",
		"pkg/planner/core/find_best_task.go:PhysicalIndexScan.NeedExtraOutputCol",
		"pkg/planner/core/logical_plan_builder.go:addExtraPhysTblIDColumn4DS",
		"pkg/planner/core/operator/logicalop/logical_datasource.go:DataSource.CheckPartialIndexes",
		"pkg/planner/core/operator/logicalop/logical_datasource.go:DataSource.CheckPartialIndexByFilters",
	}},
	"partidx_check": {Min: 15, GoFuncs: []string{
		"pkg/planner/core/partidx/check_constraint.go:CheckConstraints",
		"pkg/planner/core/partidx/check_constraint.go:exactMatch",
		"pkg/planner/core/partidx/check_constraint.go:canBeImpliedFromExprs",
		"pkg/planner/core/partidx/check_constraint.go:implCompareExpr",
		"pkg/planner/core/partidx/check_constraint.go:implIsNotNull",
		"pkg/planner/core/partidx/check_constraint.go:AlwaysMeetConstraints",
		"pkg/planner/core/partidx/check_constraint.go:checkIsNullRejected",
	}},
}

func partitionExempt() map[string]string {
	writePath := "write path / DDL reorganization: tidb-rs is read-only (permanent; D06.4 spec §1.2)"
	staticOnly := "static partition pruning mode (B1 / EXC.B): dynamic pruning mode only (D09.12 spec §1.2)"
	ex := map[string]string{}
	for _, f := range []string{
		"GetReorganizedPartitionedTable",
		"PartitionRecordKey",
		"checkConstraintForExchangePartition",
		"dataEqRec",
		"partitionTableWithGivenSets.AddRecord",
		"partitionTableWithGivenSets.UpdateRecord",
		"partitionedTable.AddRecord",
		"partitionedTable.CheckForExchangePartition",
		"partitionedTable.RemoveRecord",
		"partitionedTable.UpdateRecord",
		"partitionedTable.locateReorgPartition",
		"partitionedTableAddRecord",
		"partitionedTableUpdateRecord",
	} {
		ex["pkg/table/tables/partition.go:"+f] = writePath
	}
	for _, f := range []string{
		"PartitionProcessor.Optimize",
		"PartitionProcessor.Name",
		"PartitionProcessor.rewriteDataSource",
		"convertToRangeOr",
		"PartitionProcessor.reconstructTableColNames",
		"PartitionProcessor.processHashOrKeyPartition",
		"PartitionProcessor.prune",
		"PartitionProcessor.processRangePartition",
		"PartitionProcessor.processListPartition",
		"PartitionProcessor.makeUnionAllChildren",
		"PartitionProcessor.resolveOptimizeHint",
		"PartitionProcessor.resolveAccessPaths",
		"PartitionProcessor.checkHintsApplicable",
		"checkTableHintsApplicableForPartition",
		"appendWarnForUnknownPartitions",
		"appendMakeUnionAllChildrenTranceStep",
		"appendNoPartitionChildTraceStep",
	} {
		ex["pkg/planner/core/rule_partition_processor.go:"+f] = staticOnly
	}
	return ex
}

func partErrStr(err error) any {
	if err == nil {
		return nil
	}
	return vec.GoString(errors.Cause(err).Error())
}

func partExprOf(pt table.PartitionedTable) (*tables.PartitionExpr, error) {
	return pt.(interface {
		PartitionExpr() *tables.PartitionExpr
	}).PartitionExpr(), nil
}

func partitionExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "part_meta":
		meta := tblIn(args[0])
		var findNames []string
		must(json.Unmarshal(args[1], &findNames))
		tbl, err := tables.TableFromMeta(autoid.Allocators{}, meta)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		pt := tbl.GetPartitionedTable()
		if pt == nil {
			return map[string]any{"partitioned": false}, nil
		}
		allPids := pt.GetAllPartitionIDs()
		sort.Slice(allPids, func(i, j int) bool { return allPids[i] < allPids[j] })
		partPhys := make([]int64, 0, len(allPids))
		for _, pid := range allPids {
			p := pt.GetPartition(pid)
			partPhys = append(partPhys, p.GetPhysicalID())
		}
		colNamesRaw := pt.GetPartitionColumnNames()
		colNames := make([]string, len(colNamesRaw))
		for i, c := range colNamesRaw {
			colNames[i] = c.O
		}
		pe, err := partExprOf(pt)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		var hasOrigExpr, hasExpr, rangeMaxVal, rangeUnsigned bool
		var upperBoundsLen, rangeColsLen, keyColsLen int
		var colOffsets []int
		listDefaultIdx := -1
		var listColHasDefault []bool
		if pe != nil {
			hasOrigExpr = pe.OrigExpr != nil
			hasExpr = pe.Expr != nil
			upperBoundsLen = len(pe.UpperBounds)
			colOffsets = pe.ColumnOffset
			if pe.ForRangePruning != nil {
				rangeMaxVal = pe.ForRangePruning.MaxValue
				rangeUnsigned = pe.ForRangePruning.Unsigned
			}
			if pe.ForRangeColumnsPruning != nil {
				rangeColsLen = len(pe.ForRangeColumnsPruning.LessThan)
			}
			if pe.ForKeyPruning != nil {
				keyColsLen = len(pe.ForKeyPruning.KeyPartCols)
				// Also exercise GetPartColumnsForKeyPartition.
				bctx := tables.NewPartitionExprBuildCtx()
				cols, _, cerr := expression.ColumnInfos2ColumnsAndNames(bctx, pmodel.NewCIStr(""), meta.Name, meta.Cols(), meta)
				if cerr == nil {
					kcols, klens := pe.GetPartColumnsForKeyPartition(cols)
					if len(kcols) != len(klens) {
						return nil, errors.New("key columns/lens mismatch")
					}
				}
			}
			if pe.ForListPruning != nil {
				cloned := pe.ForListPruning.Clone()
				listDefaultIdx = cloned.GetDefaultIdx()
				for _, cp := range cloned.ColPrunes {
					listColHasDefault = append(listColHasDefault, cp.HasDefault())
				}
			}
		}
		findRes := make([]any, 0, len(findNames))
		for _, nm := range findNames {
			pid, ferr := tables.FindPartitionByName(meta, nm)
			if ferr != nil {
				findRes = append(findRes, map[string]any{"err": partErrStr(ferr)})
			} else {
				findRes = append(findRes, map[string]any{"id": pid})
			}
		}
		return map[string]any{
			"physId":            tbl.(table.PhysicalTable).GetPhysicalID(),
			"allPids":           allPids,
			"partPhysIds":       partPhys,
			"colIds":            pt.GetPartitionColumnIDs(),
			"colNames":          colNames,
			"hasOrigExpr":       hasOrigExpr,
			"hasExpr":           hasExpr,
			"upperBoundsLen":    upperBoundsLen,
			"colOffsets":        colOffsets,
			"rangeMaxVal":       rangeMaxVal,
			"rangeUnsigned":     rangeUnsigned,
			"rangeColsLen":      rangeColsLen,
			"keyColsLen":        keyColsLen,
			"listDefaultIdx":    listDefaultIdx,
			"listColHasDefault": listColHasDefault,
			"findByName":        findRes,
		}, nil

	case "locate_row":
		meta := tblIn(args[0])
		rawRow := exArr(args[1])
		row := make([]types.Datum, len(rawRow))
		for i, r := range rawRow {
			row[i] = d2DatumIn(exArr(r))
		}
		var givenPids []int64
		if string(args[2]) != "null" {
			must(json.Unmarshal(args[2], &givenPids))
		}
		tbl, err := tables.TableFromMeta(autoid.Allocators{}, meta)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		pt := tbl.GetPartitionedTable()
		ectx := tables.NewPartitionExprBuildCtx().GetEvalCtx()
		idx, idxErr := pt.GetPartitionIdxByRow(ectx, row)
		p, pErr := pt.GetPartitionByRow(ectx, row)
		res := map[string]any{
			"idx":    idx,
			"idxErr": partErrStr(idxErr),
			"pidErr": partErrStr(pErr),
		}
		if pErr == nil && p != nil {
			res["pid"] = p.GetPhysicalID()
		}
		if givenPids != nil {
			set := make(map[int64]struct{}, len(givenPids))
			for _, pid := range givenPids {
				set[pid] = struct{}{}
			}
			gs := tables.NewPartitionTableWithGivenSets(pt, set)
			gAll := gs.GetAllPartitionIDs()
			sort.Slice(gAll, func(i, j int) bool { return gAll[i] < gAll[j] })
			gp, gErr := gs.GetPartitionByRow(ectx, row)
			res["givenAll"] = gAll
			res["givenErr"] = partErrStr(gErr)
			if gErr == nil && gp != nil {
				res["givenPid"] = gp.GetPhysicalID()
			}
		}
		return res, nil

	case "range_compare":
		meta := tblIn(args[0])
		var vals []int64
		must(json.Unmarshal(args[1], &vals))
		tbl, err := tables.TableFromMeta(autoid.Allocators{}, meta)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		pe, err := partExprOf(tbl.GetPartitionedTable())
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		frp := pe.ForRangePruning
		matrix := make([][]int, len(frp.LessThan))
		for i := range frp.LessThan {
			row := make([]int, len(vals))
			for j, v := range vals {
				row[j] = frp.Compare(i, v, frp.Unsigned)
			}
			matrix[i] = row
		}
		return map[string]any{"matrix": matrix, "unsigned": frp.Unsigned, "maxVal": frp.MaxValue}, nil

	case "list_range":
		meta := tblIn(args[0])
		low := d2DatumIn(exArr(args[1]))
		high := d2DatumIn(exArr(args[2]))
		lowExcl := arg[bool](args, 3)
		highExcl := arg[bool](args, 4)
		tbl, err := tables.TableFromMeta(autoid.Allocators{}, meta)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		pe, err := partExprOf(tbl.GetPartitionedTable())
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		ectx := tables.NewPartitionExprBuildCtx().GetEvalCtx()
		r := &ranger.Range{
			LowVal:      []types.Datum{low},
			HighVal:     []types.Datum{high},
			LowExclude:  lowExcl,
			HighExclude: highExcl,
		}
		got, err := pe.ForListPruning.LocatePartitionByRange(ectx, r)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		idxs := make([]int, 0, len(got))
		for k := range got {
			idxs = append(idxs, k)
		}
		sort.Ints(idxs)
		return map[string]any{"idxs": idxs}, nil

	case "list_col_ranges":
		meta := tblIn(args[0])
		colIdx := arg[int](args, 1)
		low := d2DatumIn(exArr(args[2]))
		high := d2DatumIn(exArr(args[3]))
		lowExcl := arg[bool](args, 4)
		highExcl := arg[bool](args, 5)
		maxIdx := arg[int](args, 6)
		tbl, err := tables.TableFromMeta(autoid.Allocators{}, meta)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		pe, err := partExprOf(tbl.GetPartitionedTable())
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		ectx := tables.NewPartitionExprBuildCtx().GetEvalCtx()
		r := &ranger.Range{
			LowVal:      []types.Datum{low},
			HighVal:     []types.Datum{high},
			LowExclude:  lowExcl,
			HighExclude: highExcl,
		}
		locs, err := pe.ForListPruning.ColPrunes[colIdx].LocateRanges(ectx.TypeCtx(), ectx.ErrCtx(), r, maxIdx)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		out := make([][]map[string]any, len(locs))
		for i, loc := range locs {
			grps := make([]map[string]any, len(loc))
			for j, pg := range loc {
				grps[j] = map[string]any{"p": pg.PartIdx, "g": pg.GroupIdxs}
			}
			out[i] = grps
		}
		return map[string]any{"locs": out}, nil

	case "parse_simple":
		var meta *model.TableInfo
		if string(args[0]) != "null" {
			meta = tblIn(args[0])
		}
		exprStr := arg[string](args, 1)
		var castFt *types.FieldType
		if string(args[2]) != "null" {
			castFt = d2FtIn(exArr(args[2]))
		}
		useWithTableInfo := arg[bool](args, 3)
		ctx := tables.NewPartitionExprBuildCtx()
		var e expression.Expression
		var err error
		if useWithTableInfo {
			e, err = expression.ParseSimpleExprWithTableInfo(ctx, exprStr, meta)
		} else {
			var opts []expression.BuildOption
			if meta != nil {
				opts = append(opts, expression.WithTableInfo("test", meta))
			}
			if castFt != nil {
				opts = append(opts, expression.WithCastExprTo(castFt))
			}
			e, err = expression.ParseSimpleExpr(ctx, exprStr, opts...)
		}
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		ft := e.GetType(ctx.GetEvalCtx())
		return map[string]any{
			"s":  e.StringWithCtx(ctx.GetEvalCtx(), errors.RedactLogDisable),
			"tp": int(ft.GetType()),
		}, nil

	case "prune_direct":
		sbMu.Lock()
		defer sbMu.Unlock()
		rbMu.Lock()
		defer rbMu.Unlock()
		collate.SetNewCollationEnabledForTest(true)

		meta := tblIn(args[0])
		whereExpr := arg[string](args, 1)
		partNamesRaw := arg[[]string](args, 2)

		tbl, err := tables.TableFromMeta(autoid.Allocators{}, meta)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		pt := tbl.GetPartitionedTable()
		if pt == nil {
			return nil, errors.New("prune_direct: table is not partitioned")
		}

		sctx, restore := fbSession()
		defer restore()
		vars := sctx.GetSessionVars()
		prevMode := vars.PartitionPruneMode.Load()
		prevSkip := vars.SkipMissingPartitionStats
		prevDyn := vars.StmtCtx.UseDynamicPruneMode
		vars.PartitionPruneMode.Store("dynamic")
		vars.SkipMissingPartitionStats = true
		vars.StmtCtx.UseDynamicPruneMode = true
		defer func() {
			vars.PartitionPruneMode.Store(prevMode)
			vars.SkipMissingPartitionStats = prevSkip
			vars.StmtCtx.UseDynamicPruneMode = prevDyn
		}()

		cols, names, err := expression.ColumnInfos2ColumnsAndNames(sctx.GetExprCtx(), pmodel.NewCIStr("test"), meta.Name, meta.Cols(), meta)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		var conds []expression.Expression
		if whereExpr != "" {
			schema := expression.NewSchema(cols...)
			e, err := expression.ParseSimpleExpr(sctx.GetExprCtx(), whereExpr, expression.WithInputSchemaAndNames(schema, names, meta))
			if err != nil {
				return map[string]any{"err": partErrStr(err)}, nil
			}
			conds = expression.SplitCNFItems(e)
		}
		partNames := make([]pmodel.CIStr, len(partNamesRaw))
		for i, n := range partNamesRaw {
			partNames[i] = pmodel.NewCIStr(n)
		}
		used, err := core.PartitionPruning(sctx.GetPlanCtx(), pt, conds, partNames, cols, names)
		if err != nil {
			return map[string]any{"err": partErrStr(err)}, nil
		}
		if used == nil {
			used = []int{}
		}
		return map[string]any{"used": used}, nil

	case "prune_explain":
		sbMu.Lock()
		defer sbMu.Unlock()
		rbMu.Lock()
		defer rbMu.Unlock()
		collate.SetNewCollationEnabledForTest(true)

		tblRaws := arg[[]json.RawMessage](args, 0)
		sqlStr := arg[string](args, 1)

		tblInfos := make([]*model.TableInfo, len(tblRaws))
		for i, raw := range tblRaws {
			tblInfos[i] = tblIn(raw)
		}
		is := infoschema.MockInfoSchemaWithSchemaVer(tblInfos, 1)
		if db, ok := is.SchemaByName(pmodel.NewCIStr("test")); ok {
			db.Charset = "utf8mb4"
			db.Collate = "utf8mb4_bin"
		}

		sctx, restore := fbSession()
		defer restore()
		vars := sctx.GetSessionVars()
		prevMode := vars.PartitionPruneMode.Load()
		prevSkip := vars.SkipMissingPartitionStats
		prevDyn := vars.StmtCtx.UseDynamicPruneMode
		prevSnap := vars.SnapshotInfoschema
		vars.PartitionPruneMode.Store("dynamic")
		vars.SkipMissingPartitionStats = true
		vars.StmtCtx.UseDynamicPruneMode = true
		vars.SnapshotInfoschema = is
		vars.CurrentDB = "test"
		vars.PlanID.Store(0)
		vars.PlanColumnID.Store(0)
		domain.GetDomain(sctx).MockInfoCacheAndLoadInfoSchema(is)
		defer func() {
			vars.PartitionPruneMode.Store(prevMode)
			vars.SkipMissingPartitionStats = prevSkip
			vars.StmtCtx.UseDynamicPruneMode = prevDyn
			vars.SnapshotInfoschema = prevSnap
		}()

		stmt, err := parser.New().ParseOneStmt(sqlStr, "", "")
		if err != nil {
			return sbErr(err), nil
		}
		nodeW := resolve.NewNodeW(stmt)
		ret := &core.PreprocessorReturn{InfoSchema: is}
		if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(ret)); err != nil {
			return sbErr(err), nil
		}
		plan, _, err := planner.Optimize(context.Background(), sctx, nodeW, is)
		if err != nil {
			return sbErr(err), nil
		}
		phys, ok := plan.(base.PhysicalPlan)
		if !ok {
			return nil, errors.Errorf("prune_explain: expected base.PhysicalPlan, got %T", plan)
		}
		rows := core.GetExplainRowsForPlan(phys)
		rowsOut := make([][]any, len(rows))
		for i, r := range rows {
			row := make([]any, len(r))
			for j, cell := range r {
				row[j] = vec.GoString(cell)
			}
			rowsOut[i] = row
		}
		norm, digest := core.NormalizePlan(phys)
		return map[string]any{
			"rows":   rowsOut,
			"norm":   vec.GoString(norm),
			"digest": digest.String(),
		}, nil

	case "partidx_check":
		sbMu.Lock()
		defer sbMu.Unlock()
		rbMu.Lock()
		defer rbMu.Unlock()
		collate.SetNewCollationEnabledForTest(true)

		meta := tblIn(args[0])
		preExprStr := arg[string](args, 1)
		filterStrs := arg[[]string](args, 2)

		sctx, restore := fbSession()
		defer restore()
		cols, names, err := expression.ColumnInfos2ColumnsAndNames(sctx.GetExprCtx(), pmodel.NewCIStr("test"), meta.Name, meta.Cols(), meta)
		if err != nil {
			return nil, err
		}
		schema := expression.NewSchema(cols...)
		var prePreds []expression.Expression
		if preExprStr != "" {
			e, err := expression.ParseSimpleExpr(sctx.GetExprCtx(), preExprStr, expression.WithInputSchemaAndNames(schema, names, meta))
			if err != nil {
				return nil, err
			}
			prePreds = expression.SplitCNFItems(e)
		}
		filters := make([]expression.Expression, 0, len(filterStrs))
		for _, fs := range filterStrs {
			e, err := expression.ParseSimpleExpr(sctx.GetExprCtx(), fs, expression.WithInputSchemaAndNames(schema, names, meta))
			if err != nil {
				return nil, err
			}
			for _, c := range expression.SplitCNFItems(e) {
				c = expression.PushDownNot(sctx.GetExprCtx(), c)
				c = expression.EliminateNoPrecisionLossCast(sctx.GetExprCtx(), c)
				filters = append(filters, c)
			}
		}
		return map[string]any{
			"check":  partidx.CheckConstraints(sctx, prePreds, filters),
			"always": partidx.AlwaysMeetConstraints(sctx, prePreds, filters),
		}, nil
	}
	return nil, errors.Errorf("unknown op %s", op)
}

// ---------------------------------------------------------------- generation

func partCol(id int64, name string, offset int, tp byte, unsigned bool) *model.ColumnInfo {
	ft := types.NewFieldType(tp)
	if unsigned {
		ft.AddFlag(mysql.UnsignedFlag)
	}
	if tp == mysql.TypeVarchar {
		ft.SetFlen(64)
		ft.SetCharset("utf8mb4")
		ft.SetCollate("utf8mb4_bin")
	}
	return &model.ColumnInfo{
		ID:        id,
		Name:      pmodel.NewCIStr(name),
		Offset:    offset,
		FieldType: *ft,
		State:     model.StatePublic,
	}
}

func partTable(id int64, name string, ver uint16, cols []*model.ColumnInfo, pi *model.PartitionInfo) *model.TableInfo {
	return &model.TableInfo{
		ID:          id,
		Name:        pmodel.NewCIStr(name),
		Columns:     cols,
		State:       model.StatePublic,
		Version:     ver,
		MaxColumnID: int64(len(cols) + 1),
		Partition:   pi,
	}
}

func dInt(v int64) []any           { return []any{int(types.KindInt64), v} }
func dUint(v uint64) []any         { return []any{int(types.KindUint64), v} }
func dNull() []any                 { return []any{int(types.KindNull)} }
func dMinNotNull() []any           { return []any{int(types.KindMinNotNull)} }
func dMaxVal() []any               { return []any{int(types.KindMaxValue)} }
func dStr(s string) []any          { return []any{int(types.KindString), s, "utf8mb4_bin"} }

func partitionGenerate(g *vec.Gen, _ *rand.Rand) {
	// 1. RANGE(a) signed + MAXVALUE
	tRange := tblJSON(partTable(10, "t_range", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false), partCol(2, "b", 1, mysql.TypeVarchar, false)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeRange,
			Expr:   "`a`",
			Enable: true,
			Num:    4,
			Definitions: []model.PartitionDefinition{
				{ID: 101, Name: pmodel.NewCIStr("p0"), LessThan: []string{"-10"}},
				{ID: 102, Name: pmodel.NewCIStr("p1"), LessThan: []string{"0"}},
				{ID: 103, Name: pmodel.NewCIStr("p2"), LessThan: []string{"100"}},
				{ID: 104, Name: pmodel.NewCIStr("pmax"), LessThan: []string{"MAXVALUE"}},
			},
		},
	))
	// 2. RANGE(a) unsigned without MAXVALUE
	tRangeU := tblJSON(partTable(11, "t_range_u", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLonglong, true)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeRange,
			Expr:   "`a`",
			Enable: true,
			Num:    2,
			Definitions: []model.PartitionDefinition{
				{ID: 111, Name: pmodel.NewCIStr("p0"), LessThan: []string{"100"}},
				{ID: 112, Name: pmodel.NewCIStr("p1"), LessThan: []string{"18446744073709551610"}},
			},
		},
	))
	// 3. RANGE COLUMNS(a, b) with MAXVALUE in second col
	tRangeCols := tblJSON(partTable(12, "t_rc", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "b", 1, mysql.TypeLong, false),
		},
		&model.PartitionInfo{
			Type:    pmodel.PartitionTypeRange,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
			Enable:  true,
			Num:     3,
			Definitions: []model.PartitionDefinition{
				{ID: 121, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10", "MAXVALUE"}},
				{ID: 122, Name: pmodel.NewCIStr("p1"), LessThan: []string{"20", "5"}},
				{ID: 123, Name: pmodel.NewCIStr("p2"), LessThan: []string{"30", "10"}},
			},
		},
	))
	// 4. RANGE COLUMNS(d) with DATE column (exercises BuildCastFunction)
	tRangeDate := tblJSON(partTable(13, "t_rc_date", 5,
		[]*model.ColumnInfo{partCol(1, "d", 0, mysql.TypeDate, false)},
		&model.PartitionInfo{
			Type:    pmodel.PartitionTypeRange,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("d")},
			Enable:  true,
			Num:     2,
			Definitions: []model.PartitionDefinition{
				{ID: 131, Name: pmodel.NewCIStr("p0"), LessThan: []string{"'2025-01-01'"}},
				{ID: 132, Name: pmodel.NewCIStr("p1"), LessThan: []string{"MAXVALUE"}},
			},
		},
	))
	// 5. HASH(a) + old version (< 2) to exercise fixOldVersionPartitionInfo
	tHash := tblJSON(partTable(20, "t_hash", 1,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeHash,
			Expr:   "a",
			Enable: true,
			Num:    4,
			Definitions: []model.PartitionDefinition{
				{ID: 201, Name: pmodel.NewCIStr("p0")},
				{ID: 202, Name: pmodel.NewCIStr("p1")},
				{ID: 203, Name: pmodel.NewCIStr("p2")},
				{ID: 204, Name: pmodel.NewCIStr("p3")},
			},
		},
	))
	// 6. HASH(a + 1) expression
	tHashExpr := tblJSON(partTable(21, "t_hash_expr", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeHash,
			Expr:   "`a` + 1",
			Enable: true,
			Num:    4,
			Definitions: []model.PartitionDefinition{
				{ID: 211, Name: pmodel.NewCIStr("p0")},
				{ID: 212, Name: pmodel.NewCIStr("p1")},
				{ID: 213, Name: pmodel.NewCIStr("p2")},
				{ID: 214, Name: pmodel.NewCIStr("p3")},
			},
		},
	))
	// 7. KEY(b, a) (non-trivial column order!)
	tKey := tblJSON(partTable(22, "t_key", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "b", 1, mysql.TypeVarchar, false),
		},
		&model.PartitionInfo{
			Type:    pmodel.PartitionTypeKey,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("b"), pmodel.NewCIStr("a")},
			Enable:  true,
			Num:     5,
			Definitions: []model.PartitionDefinition{
				{ID: 221, Name: pmodel.NewCIStr("p0")},
				{ID: 222, Name: pmodel.NewCIStr("p1")},
				{ID: 223, Name: pmodel.NewCIStr("p2")},
				{ID: 224, Name: pmodel.NewCIStr("p3")},
				{ID: 225, Name: pmodel.NewCIStr("p4")},
			},
		},
	))
	// 8. LIST(a) with NULL + DEFAULT
	tList := tblJSON(partTable(30, "t_list", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeList,
			Expr:   "`a`",
			Enable: true,
			Num:    3,
			Definitions: []model.PartitionDefinition{
				{ID: 301, Name: pmodel.NewCIStr("p0"), InValues: [][]string{{"-5"}, {"1"}, {"5"}, {"NULL"}}},
				{ID: 302, Name: pmodel.NewCIStr("p1"), InValues: [][]string{{"10"}, {"20"}}},
				{ID: 303, Name: pmodel.NewCIStr("pdef"), InValues: [][]string{{"DEFAULT"}}},
			},
		},
	))
	// 9. LIST(a) without DEFAULT and without NULL
	tListNoDef := tblJSON(partTable(31, "t_list_nodef", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeList,
			Expr:   "`a`",
			Enable: true,
			Num:    2,
			Definitions: []model.PartitionDefinition{
				{ID: 311, Name: pmodel.NewCIStr("p0"), InValues: [][]string{{"1"}, {"3"}}},
				{ID: 312, Name: pmodel.NewCIStr("p1"), InValues: [][]string{{"10"}}},
			},
		},
	))
	// 10. LIST COLUMNS(a, b) with multi-group intersection + NULL + DEFAULT
	tListCols := tblJSON(partTable(32, "t_lc", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "b", 1, mysql.TypeVarchar, false),
		},
		&model.PartitionInfo{
			Type:    pmodel.PartitionTypeList,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
			Enable:  true,
			Num:     3,
			Definitions: []model.PartitionDefinition{
				{ID: 321, Name: pmodel.NewCIStr("p0"), InValues: [][]string{{"1", "'x'"}, {"1", "'y'"}, {"NULL", "'z'"}}},
				{ID: 322, Name: pmodel.NewCIStr("p1"), InValues: [][]string{{"1", "'z'"}, {"2", "'x'"}}},
				{ID: 323, Name: pmodel.NewCIStr("pdef"), InValues: [][]string{{"DEFAULT"}}},
			},
		},
	))

	// --- part_meta (10+ records)
	for _, tc := range []struct {
		src   string
		tbl   string
		names []string
	}{
		{"meta/range", tRange, []string{"p0", "P2", "pmax", "missing"}},
		{"meta/range_u", tRangeU, []string{"p0", "p1"}},
		{"meta/rc", tRangeCols, []string{"p0", "p1", "p2", "nope"}},
		{"meta/rc_date", tRangeDate, []string{"p0", "p1"}},
		{"meta/hash", tHash, []string{"p0", "p3", "P1"}},
		{"meta/hash_expr", tHashExpr, []string{"p0", "p2"}},
		{"meta/key", tKey, []string{"p0", "p4"}},
		{"meta/list", tList, []string{"p0", "pdef", "PDEF"}},
		{"meta/list_nodef", tListNoDef, []string{"p0", "p1"}},
		{"meta/lc", tListCols, []string{"p0", "p1", "pdef"}},
	} {
		g.Add(tc.src, "part_meta", tc.tbl, tc.names)
	}

	// --- locate_row (60+ records across all 6 partition types + given sets)
	for _, r := range [][]any{
		{dNull(), dStr("a")},
		{dInt(-100), dStr("a")},
		{dInt(-10), dStr("a")},
		{dInt(-1), dStr("a")},
		{dInt(0), dStr("a")},
		{dInt(99), dStr("a")},
		{dInt(100), dStr("a")},
		{dInt(99999), dStr("a")},
	} {
		g.Add("locate/range", "locate_row", tRange, r, nil)
	}
	g.Add("locate/range_given_hit", "locate_row", tRange, []any{dInt(50), dStr("x")}, []int64{103, 104})
	g.Add("locate/range_given_miss", "locate_row", tRange, []any{dInt(-20), dStr("x")}, []int64{103, 104})

	for _, r := range [][]any{
		{dUint(0)},
		{dUint(99)},
		{dUint(100)},
		{dUint(18446744073709551609)},
		{dUint(18446744073709551610)},
	} {
		g.Add("locate/range_u", "locate_row", tRangeU, r, nil)
	}

	for _, r := range [][]any{
		{dNull(), dNull()},
		{dInt(10), dInt(-1)},
		{dInt(10), dInt(999999)},
		{dInt(11), dInt(0)},
		{dInt(20), dInt(4)},
		{dInt(20), dInt(5)},
		{dInt(29), dInt(100)},
		{dInt(30), dInt(9)},
		{dInt(30), dInt(10)},
	} {
		g.Add("locate/rc", "locate_row", tRangeCols, r, nil)
	}

	for _, v := range []any{dNull(), dInt(-100), dInt(-7), dInt(-1), dInt(0), dInt(1), dInt(6), dInt(100)} {
		g.Add("locate/hash", "locate_row", tHash, []any{v}, nil)
		g.Add("locate/hash_expr", "locate_row", tHashExpr, []any{v}, nil)
	}
	g.Add("locate/hash_given_hit", "locate_row", tHash, []any{dInt(6)}, []int64{203})
	g.Add("locate/hash_given_miss", "locate_row", tHash, []any{dInt(6)}, []int64{201, 202})

	for _, r := range [][]any{
		{dNull(), dNull()},
		{dInt(0), dStr("")},
		{dInt(1), dStr("a")},
		{dInt(42), dStr("hello")},
		{dInt(-42), dStr("world")},
		{dNull(), dStr("hello")},
		{dInt(42), dNull()},
		{dInt(123456), dStr("TiDB-RS")},
	} {
		g.Add("locate/key", "locate_row", tKey, r, nil)
	}

	for _, v := range []any{dNull(), dInt(-10), dInt(-5), dInt(0), dInt(1), dInt(5), dInt(10), dInt(15), dInt(20), dInt(999)} {
		g.Add("locate/list", "locate_row", tList, []any{v}, nil)
		g.Add("locate/list_nodef", "locate_row", tListNoDef, []any{v}, nil)
	}

	for _, r := range [][]any{
		{dInt(1), dStr("x")},
		{dInt(1), dStr("y")},
		{dInt(1), dStr("z")},
		{dInt(2), dStr("x")},
		{dInt(2), dStr("y")},
		{dNull(), dStr("z")},
		{dNull(), dStr("x")},
		{dInt(99), dStr("none")},
	} {
		g.Add("locate/lc", "locate_row", tListCols, r, nil)
	}

	// --- range_compare
	g.Add("cmp/signed", "range_compare", tRange, []int64{-100, -10, -1, 0, 50, 100, 999})
	g.Add("cmp/unsigned", "range_compare", tRangeU, []int64{0, 99, 100, 101, -1, -6, -7})
	g.Add("cmp/signed2", "range_compare", tRange, []int64{-9223372036854775808, 9223372036854775807})
	g.Add("cmp/unsigned2", "range_compare", tRangeU, []int64{0, 1, 99, 100})

	// --- list_range (20+ records)
	listRanges := []struct {
		low, high        []any
		lowExcl, highExcl bool
	}{
		{dNull(), dInt(10), false, false},
		{dNull(), dInt(10), true, false},
		{dMinNotNull(), dMaxVal(), false, false},
		{dMinNotNull(), dInt(5), false, false},
		{dMinNotNull(), dInt(5), false, true},
		{dInt(-5), dInt(5), false, false},
		{dInt(-5), dInt(5), true, false},
		{dInt(-5), dInt(5), false, true},
		{dInt(-5), dInt(5), true, true},
		{dInt(2), dInt(10), false, false},
		{dInt(5), dInt(10), true, true},
		{dInt(10), dInt(10), false, false},
		{dInt(10), dInt(20), true, false},
		{dInt(21), dMaxVal(), false, false},
	}
	for _, lr := range listRanges {
		g.Add("list_range/def", "list_range", tList, lr.low, lr.high, lr.lowExcl, lr.highExcl)
		g.Add("list_range/nodef", "list_range", tListNoDef, lr.low, lr.high, lr.lowExcl, lr.highExcl)
	}

	// --- list_col_ranges (20+ records)
	col0Ranges := []struct {
		low, high         []any
		lowExcl, highExcl bool
	}{
		{dNull(), dNull(), false, false},
		{dNull(), dInt(1), false, false},
		{dNull(), dInt(1), true, false},
		{dMinNotNull(), dMaxVal(), false, false},
		{dInt(1), dInt(1), false, false},
		{dInt(1), dInt(2), false, false},
		{dInt(1), dInt(2), true, false},
		{dInt(1), dInt(2), false, true},
		{dInt(1), dInt(2), true, true},
		{dInt(2), dMaxVal(), false, false},
		{dInt(3), dMaxVal(), false, false},
	}
	for _, cr := range col0Ranges {
		g.Add("lc_ranges/col0", "list_col_ranges", tListCols, 0, cr.low, cr.high, cr.lowExcl, cr.highExcl, 2)
	}
	col1Ranges := []struct {
		low, high         []any
		lowExcl, highExcl bool
	}{
		{dNull(), dMaxVal(), false, false},
		{dMinNotNull(), dMaxVal(), false, false},
		{dStr("a"), dStr("y"), false, false},
		{dStr("x"), dStr("x"), false, false},
		{dStr("x"), dStr("z"), false, false},
		{dStr("x"), dStr("z"), true, false},
		{dStr("x"), dStr("z"), false, true},
		{dStr("x"), dStr("z"), true, true},
		{dStr("y"), dStr("z"), false, false},
		{dStr("zz"), dMaxVal(), false, false},
	}
	for _, cr := range col1Ranges {
		g.Add("lc_ranges/col1", "list_col_ranges", tListCols, 1, cr.low, cr.high, cr.lowExcl, cr.highExcl, 2)
	}

	// --- parse_simple (15+ records)
	ftDt := []any{int(mysql.TypeDatetime), 0, 19, 0, "binary", "binary", nil}
	ftBigint := []any{int(mysql.TypeLonglong), 0, 20, 0, "binary", "binary", nil}
	for _, tc := range []struct {
		src              string
		tbl              any
		expr             string
		castFt           any
		useWithTableInfo bool
	}{
		{"simple/lit_int", nil, "1 + 2 * 3", nil, false},
		{"simple/lit_str", nil, "'hello'", nil, false},
		{"simple/lit_null", nil, "NULL", nil, false},
		{"simple/cast_dt", nil, "'2026-12-08 10:20:30'", ftDt, false},
		{"simple/cast_int", nil, "'42'", ftBigint, false},
		{"simple/tbl_col", tRange, "`a` + 10", nil, false},
		{"simple/tbl_col_wti", tRange, "`a` < 100", nil, true},
		{"simple/tbl_two_cols", tRange, "`b` = 'x' and `a` > 0", nil, true},
		{"simple/tbl_unknown_col", tRange, "`no_such_col` + 1", nil, true},
		{"simple/tbl_tuple", tRangeCols, "((`a`, `b`) < (20, 5))", nil, true},
		{"simple/tbl_le", tRangeCols, "((`a`) <= (10))", nil, true},
		{"simple/tbl_cast", tRange, "`a`", ftBigint, false},
		{"simple/hash_mod", tHashExpr, "abs(`a` + 1)", nil, true},
		{"simple/date_cmp", tRangeDate, "`d` < '2025-01-01'", nil, true},
		{"simple/bad_syntax", nil, "1 + * 2", nil, false},
	} {
		g.Add(tc.src, "parse_simple", tc.tbl, tc.expr, tc.castFt, tc.useWithTableInfo)
	}

	// --- PART2 extra tables for D09.12 dynamic pruning coverage ---
	// 12. RANGE(a + 10) strict monotone fn
	tRangePlus := tblJSON(partTable(60, "t_range_plus", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeRange,
			Expr:   "`a` + 10",
			Enable: true,
			Num:    3,
			Definitions: []model.PartitionDefinition{
				{ID: 601, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10"}},
				{ID: 602, Name: pmodel.NewCIStr("p1"), LessThan: []string{"20"}},
				{ID: 603, Name: pmodel.NewCIStr("pmax"), LessThan: []string{"MAXVALUE"}},
			},
		},
	))
	// 13. RANGE(EXTRACT(YEAR FROM d)) non-strict monotone fn
	tRangeExtract := tblJSON(partTable(61, "t_range_extract", 5,
		[]*model.ColumnInfo{partCol(1, "d", 0, mysql.TypeDate, false)},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeRange,
			Expr:   "extract(year from `d`)",
			Enable: true,
			Num:    3,
			Definitions: []model.PartitionDefinition{
				{ID: 611, Name: pmodel.NewCIStr("p2023"), LessThan: []string{"2024"}},
				{ID: 612, Name: pmodel.NewCIStr("p2024"), LessThan: []string{"2025"}},
				{ID: 613, Name: pmodel.NewCIStr("pmax"), LessThan: []string{"MAXVALUE"}},
			},
		},
	))
	// 14. RANGE with DroppingDefinitions (exercises handleDroppingForRange)
	tRangeDrop := tblJSON(partTable(62, "t_range_drop", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		&model.PartitionInfo{
			Type:     pmodel.PartitionTypeRange,
			Expr:     "`a`",
			Enable:   true,
			Num:      3,
			DDLState: model.StateDeleteReorganization,
			DDLAction: model.ActionReorganizePartition,
			Definitions: []model.PartitionDefinition{
				{ID: 621, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10"}},
				{ID: 622, Name: pmodel.NewCIStr("p1"), LessThan: []string{"20"}},
				{ID: 623, Name: pmodel.NewCIStr("p2"), LessThan: []string{"30"}},
			},
			DroppingDefinitions: []model.PartitionDefinition{
				{ID: 622, Name: pmodel.NewCIStr("p1"), LessThan: []string{"20"}},
			},
		},
	))
	// 15. HASH(b) on BIT(2) column (exercises TypeBit branch in getUsedHashPartitions)
	bitCol := partCol(1, "b", 0, mysql.TypeBit, false)
	bitCol.FieldType.SetFlen(2)
	tHashBit := tblJSON(partTable(63, "t_hash_bit", 5,
		[]*model.ColumnInfo{bitCol},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeHash,
			Expr:   "`b`",
			Enable: true,
			Num:    8,
			Definitions: []model.PartitionDefinition{
				{ID: 631, Name: pmodel.NewCIStr("p0")},
				{ID: 632, Name: pmodel.NewCIStr("p1")},
				{ID: 633, Name: pmodel.NewCIStr("p2")},
				{ID: 634, Name: pmodel.NewCIStr("p3")},
				{ID: 635, Name: pmodel.NewCIStr("p4")},
				{ID: 636, Name: pmodel.NewCIStr("p5")},
				{ID: 637, Name: pmodel.NewCIStr("p6")},
				{ID: 638, Name: pmodel.NewCIStr("p7")},
			},
		},
	))
	// 16. KEY(a) single-column
	tKey1 := tblJSON(partTable(64, "t_key1", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		&model.PartitionInfo{
			Type:    pmodel.PartitionTypeKey,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("a")},
			Enable:  true,
			Num:     4,
			Definitions: []model.PartitionDefinition{
				{ID: 641, Name: pmodel.NewCIStr("p0")},
				{ID: 642, Name: pmodel.NewCIStr("p1")},
				{ID: 643, Name: pmodel.NewCIStr("p2")},
				{ID: 644, Name: pmodel.NewCIStr("p3")},
			},
		},
	))
	// 17. LIST COLUMNS(a, b) without DEFAULT
	tListColsNoDef := tblJSON(partTable(65, "t_lc_nodef", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "b", 1, mysql.TypeVarchar, false),
		},
		&model.PartitionInfo{
			Type:    pmodel.PartitionTypeList,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
			Enable:  true,
			Num:     2,
			Definitions: []model.PartitionDefinition{
				{ID: 651, Name: pmodel.NewCIStr("p0"), InValues: [][]string{{"1", "'x'"}, {"2", "'y'"}}},
				{ID: 652, Name: pmodel.NewCIStr("p1"), InValues: [][]string{{"1", "'z'"}, {"NULL", "'n'"}}},
			},
		},
	))

	// --- prune_direct (65+ records covering all 57 D09.12 dynamic pruning funcs) ---
	for _, tc := range []struct {
		src       string
		tbl       any
		whereExpr string
		partNames []string
	}{
		// RANGE(a) signed + MAXVALUE
		{"prune/range_all", tRange, "", nil},
		{"prune/range_eq_neg", tRange, "`a` = -20", nil},
		{"prune/range_eq_mid", tRange, "`a` = 50", nil},
		{"prune/range_lt", tRange, "`a` < 0", nil},
		{"prune/range_le", tRange, "`a` <= 0", nil},
		{"prune/range_gt", tRange, "`a` > 0", nil},
		{"prune/range_ge", tRange, "`a` >= 100", nil},
		{"prune/range_ne", tRange, "`a` != 5", nil},
		{"prune/range_isnull", tRange, "`a` IS NULL", nil},
		{"prune/range_isnotnull", tRange, "`a` IS NOT NULL", nil},
		{"prune/range_in", tRange, "`a` IN (-20, 50, 500)", nil},
		{"prune/range_or", tRange, "`a` < -15 OR `a` >= 200", nil},
		{"prune/range_or_overlap", tRange, "`a` < 50 OR `a` > -5", nil},
		{"prune/range_and", tRange, "`a` >= -10 AND `a` < 100", nil},
		{"prune/range_dual", tRange, "`a` < -10 AND `a` >= 100", nil},
		{"prune/range_const_lhs", tRange, "100 <= `a`", nil},
		{"prune/range_part_filter", tRange, "`a` >= -10", []string{"p1", "pmax"}},
		{"prune/range_part_dual", tRange, "`a` = 50", []string{"p0"}},
		// RANGE(a) unsigned
		{"prune/rangeu_lt", tRangeU, "`a` < 100", nil},
		{"prune/rangeu_ge", tRangeU, "`a` >= 100", nil},
		{"prune/rangeu_isnull", tRangeU, "`a` IS NULL", nil},
		// RANGE(a + 10) strict monotone
		{"prune/rplus_eq", tRangePlus, "`a` = 5", nil},
		{"prune/rplus_lt", tRangePlus, "`a` < 0", nil},
		{"prune/rplus_ge", tRangePlus, "`a` >= 10", nil},
		{"prune/rplus_between", tRangePlus, "`a` >= 0 AND `a` < 10", nil},
		// RANGE(EXTRACT(YEAR FROM d)) non-strict monotone
		{"prune/rextract_eq", tRangeExtract, "`d` = '2024-06-15'", nil},
		{"prune/rextract_range", tRangeExtract, "`d` >= '2024-01-01' AND `d` < '2024-12-31'", nil},
		{"prune/rextract_gt", tRangeExtract, "`d` > '2025-01-01'", nil},
		{"prune/rextract_lt", tRangeExtract, "`d` < '2023-12-31'", nil},
		// RANGE DroppingDefinitions (handleDroppingForRange)
		{"prune/rdrop_all", tRangeDrop, "", nil},
		{"prune/rdrop_p1", tRangeDrop, "`a` = 15", nil},
		{"prune/rdrop_p0_p2", tRangeDrop, "`a` < 5 OR `a` >= 20", nil},
		{"prune/rdrop_part_name", tRangeDrop, "", []string{"p0", "p1"}},
		// RANGE COLUMNS(d) single-column
		{"prune/rc1_lt", tRangeDate, "`d` < '2025-01-01'", nil},
		{"prune/rc1_ge", tRangeDate, "`d` >= '2025-01-01'", nil},
		{"prune/rc1_in", tRangeDate, "`d` IN ('2024-05-01', '2025-06-01')", nil},
		{"prune/rc1_isnull", tRangeDate, "`d` IS NULL", nil},
		// RANGE COLUMNS(a, b) multi-column
		{"prune/rc_eq_both", tRangeCols, "`a` = 15 AND `b` = 5", nil},
		{"prune/rc_eq_boundary", tRangeCols, "`a` = 20 AND `b` = 5", nil},
		{"prune/rc_eq_boundary_lt", tRangeCols, "`a` = 20 AND `b` < 5", nil},
		{"prune/rc_gt_a", tRangeCols, "`a` > 20", nil},
		{"prune/rc_lt_a", tRangeCols, "`a` < 10", nil},
		{"prune/rc_or", tRangeCols, "(`a` = 5 AND `b` = 1) OR (`a` = 25 AND `b` = 2)", nil},
		{"prune/rc_in_a", tRangeCols, "`a` IN (5, 25)", nil},
		{"prune/rc_dual", tRangeCols, "`a` >= 30 AND `b` >= 10", nil},
		// HASH(a), HASH(a+1), HASH(bit_col)
		{"prune/hash_eq", tHash, "`a` = 6", nil},
		{"prune/hash_neg", tHash, "`a` = -7", nil},
		{"prune/hash_isnull", tHash, "`a` IS NULL", nil},
		{"prune/hash_in", tHash, "`a` IN (1, 3)", nil},
		{"prune/hash_small_range", tHash, "`a` >= 5 AND `a` <= 6", nil},
		{"prune/hash_full_range", tHash, "`a` >= 1 AND `a` <= 20", nil},
		{"prune/hash_part_filter", tHash, "`a` IN (1, 2, 3)", []string{"p1", "p3"}},
		{"prune/hash_expr_eq", tHashExpr, "`a` = 5", nil},
		{"prune/hash_bit_range", tHashBit, "`b` >= 0", nil},
		// KEY(a) & KEY(a, b)
		{"prune/key1_eq", tKey1, "`a` = 42", nil},
		{"prune/key1_in", tKey1, "`a` IN (1, 2)", nil},
		{"prune/key1_isnull", tKey1, "`a` IS NULL", nil},
		{"prune/key2_eq", tKey, "`a` = 42 AND `b` = 'hello'", nil},
		{"prune/key2_partial", tKey, "`a` = 42", nil},
		{"prune/key2_part_filter", tKey, "`a` = 42", []string{"p0", "p2"}},
		// LIST(a) with & without DEFAULT
		{"prune/list_eq", tList, "`a` = 10", nil},
		{"prune/list_in", tList, "`a` IN (1, 10)", nil},
		{"prune/list_default", tList, "`a` = 999", nil},
		{"prune/list_isnull", tList, "`a` IS NULL", nil},
		{"prune/list_or", tList, "`a` = 2 OR `a` = 20", nil},
		{"prune/list_range", tList, "`a` >= 2 AND `a` <= 10", nil},
		{"prune/list_nodef_miss", tListNoDef, "`a` = 999", nil},
		{"prune/list_nodef_and", tListNoDef, "`a` >= 1 AND `a` <= 5", nil},
		{"prune/list_part_filter", tList, "`a` IN (1, 10)", []string{"p1"}},
		// LIST COLUMNS(a, b) with & without DEFAULT
		{"prune/lc_eq_both", tListCols, "`a` = 1 AND `b` = 'x'", nil},
		{"prune/lc_eq_a", tListCols, "`a` = 1", nil},
		{"prune/lc_eq_b", tListCols, "`b` = 'y'", nil},
		{"prune/lc_or", tListCols, "(`a` = 1 AND `b` = 'x') OR (`a` = 1 AND `b` = 'z')", nil},
		{"prune/lc_default", tListCols, "`a` = 99 AND `b` = 'none'", nil},
		{"prune/lc_isnull", tListCols, "`a` IS NULL AND `b` = 'n'", nil},
		{"prune/lc_nodef_miss", tListColsNoDef, "`a` = 99 AND `b` = 'none'", nil},
		{"prune/lc_nodef_eq", tListColsNoDef, "`a` = 2 AND `b` = 'y'", nil},
	} {
		g.Add(tc.src, "prune_direct", tc.tbl, tc.whereExpr, tc.partNames)
	}

	// --- prune_explain (40 records: full Optimize + EXPLAIN + NormalizePlan + PlanDigest) ---
	tPlain := tblJSON(partTable(66, "t_plain", 5,
		[]*model.ColumnInfo{partCol(1, "a", 0, mysql.TypeLong, false)},
		nil,
	))
	// Global index on RANGE partitioned table (unique uk_k GLOBAL + local idx_v).
	tGlobalMeta := partTable(67, "t_global", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "k", 1, mysql.TypeLong, false),
			partCol(3, "v", 2, mysql.TypeLong, false),
		},
		&model.PartitionInfo{
			Type:   pmodel.PartitionTypeRange,
			Expr:   "`a`",
			Enable: true,
			Definitions: []model.PartitionDefinition{
				{ID: 6701, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10"}},
				{ID: 6702, Name: pmodel.NewCIStr("p1"), LessThan: []string{"20"}},
				{ID: 6703, Name: pmodel.NewCIStr("p2"), LessThan: []string{"30"}},
			},
		},
	)
	tGlobalMeta.Indices = []*model.IndexInfo{
		{
			ID:     1,
			Name:   pmodel.NewCIStr("uk_k"),
			Table:  pmodel.NewCIStr("t_global"),
			Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("k"), Offset: 1, Length: types.UnspecifiedLength}},
			Unique: true,
			Global: true,
			State:  model.StatePublic,
		},
		{
			ID:     2,
			Name:   pmodel.NewCIStr("idx_v"),
			Table:  pmodel.NewCIStr("t_global"),
			Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("v"), Offset: 2, Length: types.UnspecifiedLength}},
			State:  model.StatePublic,
		},
	}
	tGlobal := tblJSON(tGlobalMeta)

	// Global index table with DroppingDefinitions in DeleteOnly state (exercises IDsInDDLToIgnore FULL_RANGE NOT IN).
	tGlobalDropMeta := partTable(68, "t_global_drop", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "k", 1, mysql.TypeLong, false),
		},
		&model.PartitionInfo{
			Type:      pmodel.PartitionTypeRange,
			Expr:      "`a`",
			Enable:    true,
			DDLAction: model.ActionDropTablePartition,
			DDLState:  model.StateDeleteOnly,
			Definitions: []model.PartitionDefinition{
				{ID: 6801, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10"}},
				{ID: 6802, Name: pmodel.NewCIStr("p1"), LessThan: []string{"20"}},
			},
			DroppingDefinitions: []model.PartitionDefinition{
				{ID: 6899, Name: pmodel.NewCIStr("p_drop"), LessThan: []string{"30"}},
			},
		},
	)
	tGlobalDropMeta.Indices = []*model.IndexInfo{
		{
			ID:      1,
			Name:    pmodel.NewCIStr("uk_k"),
			Table:   pmodel.NewCIStr("t_global_drop"),
			Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("k"), Offset: 1, Length: types.UnspecifiedLength}},
			Unique:  true,
			Global:  true,
			State:   model.StatePublic,
		},
	}
	tGlobalDrop := tblJSON(tGlobalDropMeta)

	// Global index table with TruncateTablePartition in WriteOnly state (exercises IDsInDDLToIgnore on pruned subset).
	tGlobalTruncMeta := partTable(70, "t_global_trunc", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "k", 1, mysql.TypeLong, false),
		},
		&model.PartitionInfo{
			Type:            pmodel.PartitionTypeRange,
			Expr:            "`a`",
			Enable:          true,
			DDLAction:       model.ActionTruncateTablePartition,
			DDLState:        model.StateWriteOnly,
			NewPartitionIDs: []int64{7002},
			Definitions: []model.PartitionDefinition{
				{ID: 7001, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10"}},
				{ID: 7002, Name: pmodel.NewCIStr("p1"), LessThan: []string{"20"}},
				{ID: 7003, Name: pmodel.NewCIStr("p2"), LessThan: []string{"30"}},
			},
		},
	)
	tGlobalTruncMeta.Indices = []*model.IndexInfo{
		{
			ID:      1,
			Name:    pmodel.NewCIStr("uk_k"),
			Table:   pmodel.NewCIStr("t_global_trunc"),
			Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("k"), Offset: 1, Length: types.UnspecifiedLength}},
			Unique:  true,
			Global:  true,
			State:   model.StatePublic,
		},
	}
	tGlobalTrunc := tblJSON(tGlobalTruncMeta)

	// Partial index table (exercises DataSource.CheckPartialIndexes / CheckPartialIndexByFilters).
	tPartialMeta := partTable(69, "t_partial", 5,
		[]*model.ColumnInfo{
			partCol(1, "a", 0, mysql.TypeLong, false),
			partCol(2, "b", 1, mysql.TypeLong, false),
			partCol(3, "c", 2, mysql.TypeLong, false),
		},
		nil,
	)
	tPartialMeta.Indices = []*model.IndexInfo{
		{
			ID:                  1,
			Name:                pmodel.NewCIStr("idx_nn"),
			Table:               pmodel.NewCIStr("t_partial"),
			Columns:             []*model.IndexColumn{{Name: pmodel.NewCIStr("b"), Offset: 1, Length: types.UnspecifiedLength}},
			ConditionExprString: "`a` IS NOT NULL",
			State:               model.StatePublic,
		},
		{
			ID:                  2,
			Name:                pmodel.NewCIStr("idx_gt10"),
			Table:               pmodel.NewCIStr("t_partial"),
			Columns:             []*model.IndexColumn{{Name: pmodel.NewCIStr("c"), Offset: 2, Length: types.UnspecifiedLength}},
			ConditionExprString: "`a` > 10",
			State:               model.StatePublic,
		},
		{
			ID:                  3,
			Name:                pmodel.NewCIStr("idx_b_all"),
			Table:               pmodel.NewCIStr("t_partial"),
			Columns:             []*model.IndexColumn{{Name: pmodel.NewCIStr("b"), Offset: 1, Length: types.UnspecifiedLength}},
			State:               model.StatePublic,
		},
	}
	tPartial := tblJSON(tPartialMeta)

	allTables := []any{tRange, tRangePlus, tRangeExtract, tRangeCols, tRangeDate, tHash, tKey, tList, tListCols, tPlain, tGlobal, tGlobalDrop, tGlobalTrunc, tPartial}
	for _, tc := range []struct {
		src string
		sql string
	}{
		{"explain/range_p0", "SELECT * FROM t_range WHERE a = -20"},
		{"explain/range_p2", "SELECT * FROM t_range WHERE a = 50"},
		{"explain/range_multi", "SELECT * FROM t_range WHERE a >= 0"},
		{"explain/range_all", "SELECT * FROM t_range"},
		{"explain/range_dual", "SELECT * FROM t_range PARTITION (p0) WHERE a = 50"},
		{"explain/range_explicit", "SELECT * FROM t_range PARTITION (p1, p2) WHERE a > -5"},
		{"explain/range_or", "SELECT * FROM t_range WHERE a < -20 OR a >= 200"},
		{"explain/rplus_p1", "SELECT * FROM t_range_plus WHERE a = 5"},
		{"explain/rextract_2024", "SELECT * FROM t_range_extract WHERE d >= '2024-03-01' AND d < '2024-11-01'"},
		{"explain/rc_p1", "SELECT * FROM t_rc WHERE a = 15 AND b = 5"},
		{"explain/rc_date_p0", "SELECT * FROM t_rc_date WHERE d < '2024-06-01'"},
		{"explain/hash_eq", "SELECT * FROM t_hash WHERE a = 6"},
		{"explain/hash_between", "SELECT * FROM t_hash WHERE a BETWEEN 5 AND 6"},
		{"explain/hash_all", "SELECT * FROM t_hash WHERE a > 5"},
		{"explain/key_eq", "SELECT * FROM t_key WHERE a = 42 AND b = 'hello'"},
		{"explain/list_in", "SELECT * FROM t_list WHERE a IN (1, 10)"},
		{"explain/list_def", "SELECT * FROM t_list WHERE a = 999"},
		{"explain/lc_eq", "SELECT * FROM t_lc WHERE a = 1 AND b = 'z'"},
		{"explain/lc_or", "SELECT * FROM t_lc WHERE (a = 1 AND b = 'x') OR (a = 2 AND b = 'y')"},
		{"explain/join_two_part", "SELECT * FROM t_range r JOIN t_hash h ON r.a = h.a WHERE r.a = 50 AND h.a = 6"},
		{"explain/err_1735", "SELECT * FROM t_range PARTITION (no_such_p)"},
		{"explain/err_1747", "SELECT * FROM t_plain PARTITION (p0)"},
		// PART5: Global index on partitioned tables
		{"explain/global_point_get", "SELECT * FROM t_global WHERE k = 10"},
		{"explain/global_batch_point_get", "SELECT * FROM t_global WHERE k IN (10, 20)"},
		{"explain/global_part_in_lookup", "SELECT * FROM t_global PARTITION (p0) WHERE k IN (10, 20)"},
		{"explain/global_index_reader", "SELECT /*+ USE_INDEX(t_global, uk_k) */ k FROM t_global WHERE k >= 10 AND a < 20"},
		{"explain/global_index_lookup_pruned", "SELECT /*+ USE_INDEX(t_global, uk_k) */ * FROM t_global WHERE k >= 10 AND a < 20"},
		{"explain/global_index_lookup_all", "SELECT /*+ USE_INDEX(t_global, uk_k) */ * FROM t_global WHERE k >= 10"},
		{"explain/global_index_lookup_empty", "SELECT /*+ USE_INDEX(t_global, uk_k) */ * FROM t_global PARTITION (p0) WHERE a = 25 AND k >= 10"},
		{"explain/global_index_drop_ignore", "SELECT /*+ USE_INDEX(t_global_drop, uk_k) */ * FROM t_global_drop WHERE k >= 10"},
		{"explain/global_index_trunc_pruned_ignore", "SELECT /*+ USE_INDEX(t_global_trunc, uk_k) */ * FROM t_global_trunc WHERE k >= 10 AND a < 20"},
		{"explain/global_index_merge_union", "SELECT /*+ USE_INDEX_MERGE(t_global, uk_k, idx_v) */ * FROM t_global WHERE k = 10 OR v = 5"},
		{"explain/global_index_merge_inter", "SELECT /*+ USE_INDEX_MERGE(t_global, uk_k, idx_v) */ * FROM t_global WHERE k >= 10 AND k <= 30 AND v = 5"},
		// PART5: Partial index CheckPartialIndexes / CheckPartialIndexByFilters
		{"explain/partial_nn_match", "SELECT /*+ USE_INDEX(t_partial, idx_nn) */ * FROM t_partial WHERE b = 1 AND a IS NOT NULL"},
		{"explain/partial_nn_forced_sql_hint", "SELECT * FROM t_partial USE INDEX (idx_nn) WHERE b = 1 AND a IS NOT NULL"},
		{"explain/partial_nn_implied", "SELECT /*+ USE_INDEX(t_partial, idx_nn) */ * FROM t_partial WHERE b = 1 AND a > 5"},
		{"explain/partial_nn_miss", "SELECT /*+ USE_INDEX(t_partial, idx_nn) */ * FROM t_partial WHERE b = 1"},
		{"explain/partial_gt10_implied", "SELECT /*+ USE_INDEX(t_partial, idx_gt10) */ * FROM t_partial WHERE c = 1 AND a > 20"},
		{"explain/partial_gt10_miss", "SELECT /*+ USE_INDEX(t_partial, idx_gt10) */ * FROM t_partial WHERE c = 1 AND a > 5"},
		{"explain/partial_no_hint_prune", "SELECT * FROM t_partial WHERE c = 1 AND a > 5"},
	} {
		g.Add(tc.src, "prune_explain", allTables, tc.sql)
	}

	// --- partidx_check (22 records covering all 7 D09.12 partidx/check_constraint.go funcs) ---
	for _, tc := range []struct {
		src     string
		pre     string
		filters []string
	}{
		{"partidx/empty_pre", "", []string{"`a` = 1"}},
		{"partidx/exact_match", "`a` = 5", []string{"`b` = 2", "`a` = 5"}},
		{"partidx/exact_non_cmp_hit", "sin(`a`) > 0", []string{"sin(`a`) > 0"}},
		{"partidx/exact_non_cmp_miss", "sin(`a`) > 0", []string{"`a` > 0"}},
		{"partidx/is_not_null_exact", "`a` IS NOT NULL", []string{"`a` IS NOT NULL"}},
		{"partidx/is_not_null_gt", "`a` IS NOT NULL", []string{"`a` > 10"}},
		{"partidx/is_not_null_lt_rhs", "`a` IS NOT NULL", []string{"10 < `a`"}},
		{"partidx/is_not_null_or_both", "`a` IS NOT NULL", []string{"`a` > 10 OR `a` < 0"}},
		{"partidx/is_not_null_or_one", "`a` IS NOT NULL", []string{"`a` > 10 OR `b` = 1"}},
		{"partidx/is_not_null_or_isnull_gt", "`a` IS NOT NULL", []string{"`b` = 1", "`a` IS NULL OR `a` > 0"}},
		{"partidx/is_not_null_and", "`a` IS NOT NULL", []string{"`b` = 1 AND `a` = 5"}},
		{"partidx/is_not_null_nullequal", "`a` IS NOT NULL", []string{"`a` <=> 5"}},
		{"partidx/is_not_null_isnull", "`a` IS NOT NULL", []string{"`a` IS NULL"}},
		{"partidx/is_not_null_other_col", "`a` IS NOT NULL", []string{"`b` > 10"}},
		{"partidx/cmp_gt_implied", "`a` > 10", []string{"`a` > 20"}},
		{"partidx/cmp_gt_in_implied", "`a` > 10", []string{"`a` IN (15, 25)"}},
		{"partidx/cmp_gt_not_implied", "`a` > 10", []string{"`a` > 5"}},
		{"partidx/cmp_lt_in_partial", "`c` < 10", []string{"`c` IN (5, 20)"}},
		{"partidx/cmp_rhs_col_implied", "10 < `a`", []string{"`a` >= 20"}},
		{"partidx/cmp_range_subrange", "`a` >= 10", []string{"`a` >= 15 AND `a` <= 30"}},
		{"partidx/cmp_no_col_cond", "`a` > 10", []string{"`b` = 20"}},
		{"partidx/not_cmp_or", "`a` > 10 OR `b` > 10", []string{"`a` > 20"}},
	} {
		g.Add(tc.src, "partidx_check", tPartial, tc.pre, tc.filters)
	}
}

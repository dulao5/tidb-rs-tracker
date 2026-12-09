package domains

// Domain "partition": Deep Line A3 PART1 — partitioned table read path (D06.4
// pkg/table/tables/partition.go) and plan-less simple expression building (D08.2
// pkg/expression/simple_rewriter.go ParseSimpleExpr/ParseSimpleExprWithTableInfo,
// D09.2 pkg/planner/core/expression_rewriter.go buildSimpleExpr).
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

import (
	"encoding/json"
	"math/rand/v2"
	"sort"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/meta/autoid"
	"github.com/pingcap/tidb/pkg/meta/model"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	_ "github.com/pingcap/tidb/pkg/planner/core" // registers expression.BuildSimpleExpr
	"github.com/pingcap/tidb/pkg/table"
	"github.com/pingcap/tidb/pkg/table/tables"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/ranger"
)

const partitionSeed = 20261209

func init() {
	vec.Register(&vec.Domain{
		Name:     "partition",
		Seed:     partitionSeed,
		Errors:   append(append([]vec.NamedErr{}, tableErrors...), partitionErrors...),
		Coverage: partitionCoverage,
		Blocks:   []string{"D06.4", "D08.2", "D09.2"},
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
}

func partitionExempt() map[string]string {
	writePath := "write path / DDL reorganization: tidb-rs is read-only (permanent; D06.4 spec §1.2)"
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
}

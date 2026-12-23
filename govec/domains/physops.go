package domains

// Domain "physops": the physical operators, tasks and plan enumeration of the first vertical
// slice (tidb-rs VS1-27, specs/D10.1-physical-plans/spec.md): the pure helpers of
// physical_plans.go / task.go and exhaustPhysicalPlans of LogicalLimit, LogicalTopN,
// LogicalSort, LogicalSelection and LogicalProjection (exhaust_physical_plans.go).
//
// Records:
//   - "read_req": args [n] -> ReadReqType(n).Name().
//   - "expand": args [schema, columns, tableCols, virt] -> {"cols": [ids], "schema": [[id,
//     uid]]}: ExpandVirtualColumn(columns, schema, tableCols). schema is [[id, uid]],
//     columns / tableCols are column ids (ColumnInfo{ID}), virt is [[id, dep]]: a column with
//     id `id` is virtual on the column `dep` (uid 1000+dep, itself virtual when listed).
//   - "match_items": args [sortItems [[uid, desc]], byItems [[kind, uid, desc]]] (kind "c"
//     column, "k" constant 1) -> MatchItems(prop, items).
//   - "paging": args [indexRows, [leafRows], expectCnt, seekFactor, cpuFactor] (row counts as
//     float strings; a factor "" is the default) -> calcPagingCost(ctx, Selection with
//     indexRows rows over table scans with leafRows rows, expectCnt).
//   - "avg_row_size": args [[ft]] -> getAvgRowSize(stats without HistColl, columns of the
//     types); ft is [tp, flag, flen, decimal].
//   - "exhaust": args [case] -> {"plans": [candidate], "hint": bool, "prefer": bool,
//     "warnings": [msg]}: lp.ExhaustPhysicalPlans(prop) of a logical operator over a
//     DataSource or a TableDual (see phExhaustIn). A candidate is {"tp", "nominal", "rows",
//     fields of the operator, "child": the required child property}.
//   - "exhaust_join": args [case] -> LogicalJoin.ExhaustPhysicalPlans (tidb-rs VSJ-03, see
//     physops_join.go).

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"sync"
	gotime "time"
	"unsafe"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/aggregation"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/property"
	plannerutil "github.com/pingcap/tidb/pkg/planner/util"
	"github.com/pingcap/tidb/pkg/sessionctx/stmtctx"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/mock"
)

const physopsSeed = 20261121

//go:linkname phCalcPagingCost github.com/pingcap/tidb/pkg/planner/core.calcPagingCost
func phCalcPagingCost(ctx base.PlanContext, indexPlan base.PhysicalPlan, expectCnt uint64) float64

//go:linkname phGetAvgRowSize github.com/pingcap/tidb/pkg/planner/core.getAvgRowSize
func phGetAvgRowSize(stats *property.StatsInfo, cols []*expression.Column) float64

//go:linkname phComputePartialCursorOffset github.com/pingcap/tidb/pkg/planner/core.computePartialCursorOffset
func phComputePartialCursorOffset(name string) int

//go:linkname phGenFirstRowAggForGroupBy github.com/pingcap/tidb/pkg/planner/core.genFirstRowAggForGroupBy
func phGenFirstRowAggForGroupBy(ctx base.PlanContext, groupByItems []expression.Expression) ([]*aggregation.AggFuncDesc, error)

//go:linkname phHashAggCPUCostDivisor github.com/pingcap/tidb/pkg/planner/core.(*PhysicalHashAgg).cpuCostDivisor
func phHashAggCPUCostDivisor(p *core.PhysicalHashAgg, hasDistinct bool) (float64, float64)

func init() {
	vec.Register(&vec.Domain{
		Name:     "physops",
		Seed:     physopsSeed,
		Coverage: physopsCoverage,
		Blocks:   []string{"D10.1", "D10.3"},
		Exempt:   physopsExempt(),
		Gzip:     true,
		Generate: physopsGenerate,
		Exec:     physopsExec,
	})
}

var physopsCoverage = map[string]vec.Coverage{
	"read_req":     {Min: 4, GoFuncs: []string{"ReadReqType.Name"}},
	"expand":       {Min: 300, GoFuncs: []string{"ExpandVirtualColumn", "expandVirtualColumn"}},
	"match_items":  {Min: 300, GoFuncs: []string{"MatchItems"}},
	"paging":       {Min: 300, GoFuncs: []string{"calcPagingCost", "extractRows"}},
	"avg_row_size": {Min: 300, GoFuncs: []string{"getAvgRowSize"}},
	"exhaust": {Min: 1000, GoFuncs: []string{
		"LogicalLimit.ExhaustPhysicalPlans", "exhaustPhysicalPlans4LogicalLimit", "getLimitPhysicalPlans",
		"LogicalTopN.ExhaustPhysicalPlans", "exhaustPhysicalPlans4LogicalTopN", "getPhysTopN", "getPhysLimits",
		"canUsePartialOrder4TopN", "checkPartialOrderPattern", "getPhysTopNWithPartialOrderProperty",
		"pushLimitOrTopNForcibly",
		"LogicalSort.ExhaustPhysicalPlans", "exhaustPhysicalPlans4LogicalSort", "getPhysicalSort", "getNominalSort",
		"getNominalSortSimple",
		"LogicalSelection.ExhaustPhysicalPlans", "exhaustPhysicalPlans4LogicalSelection",
		"LogicalProjection.ExhaustPhysicalPlans", "exhaustPhysicalPlans4LogicalProjection",
		"LogicalAggregation.ExhaustPhysicalPlans", "exhaustPhysicalPlans4LogicalAggregation",
		"disableAggPushDownToCop", "getEnforcedStreamAggs", "getStreamAggs", "getHashAggs",
		"checkCanPushDownToMPP", "choosePartitionKeys", "tryToGetMppHashAggs", "NewPhysicalHashAgg",
		"PhysicalLimit.GetPartitionBy",
	}},
	"agg_push": {Min: 300, GoFuncs: []string{
		"CheckAggCanPushCop", "BuildFinalModeAggregation", "basePhysicalAgg.newPartialAggregate",
		"genFirstRowAggForGroupBy", "RemoveUnnecessaryFirstRow", "computePartialCursorOffset",
		"basePhysicalAgg.IsFinalAgg", "basePhysicalAgg.numDistinctFunc", "basePhysicalAgg.getAggFuncCostFactor",
		"basePhysicalAgg.ExtractCorrelatedCols", "PhysicalHashAgg.cpuCostDivisor",
		"PhysicalStreamAgg.Attach2Task", "PhysicalHashAgg.Attach2Task",
	}},
	"exhaust_join": {Min: 1000, GoFuncs: physopsJoinGoFuncs},
}

func phF(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

var (
	phMu  sync.Mutex
	phCtx *mock.Context
)

// phSession: one mock context for all records (core.MockContext builds a mock domain with a
// stats handle, too heavy per record), with the statement context, the plan ids and the
// session variables the records set reset to their defaults.
func phSession() *mock.Context {
	if phCtx == nil {
		phCtx = core.MockContext()
	}
	sv := phCtx.GetSessionVars()
	sv.PlanColumnID.Store(0)
	sv.PlanID.Store(0)
	sv.StmtCtx = stmtctx.NewStmtCtxWithTimeZone(gotime.UTC)
	for name, v := range map[string]string{
		variable.TiDBAllowMPPExecution: "ON",
		variable.TiDBOptSeekFactor:     phF(variable.DefOptSeekFactor),
		variable.TiDBOptCPUFactor:      phF(variable.DefOptCPUFactor),
	} {
		if err := sv.SetSystemVar(name, v); err != nil {
			panic(err)
		}
	}
	sv.LimitPushDownThreshold = variable.DefOptLimitPushDownThreshold
	sv.OptPartialOrderedIndexForTopN = variable.DefTiDBOptPartialOrderedIndexForTopN
	sv.AllowProjectionPushDown = variable.DefOptEnableProjectionPushDown
	sv.AllowDistinctAggPushDown = false
	sv.EnableSkewDistinctAgg = false
	sv.SetHashAggPartialConcurrency(variable.DefTiDBHashAggPartialConcurrency)
	sv.SetHashAggFinalConcurrency(variable.DefTiDBHashAggFinalConcurrency)
	return phCtx
}

func phCol(uid, id int64) *expression.Column {
	return &expression.Column{UniqueID: uid, ID: id, RetType: types.NewFieldType(mysql.TypeLonglong)}
}

// ---------------------------------------------------------------- generate

func physopsGenerate(g *vec.Gen, rng *rand.Rand) {
	for n := 0; n < 4; n++ {
		g.Add("sys/read_req", "read_req", n)
	}
	// expand: random schemas over a table of columns 1..8, with virtual columns on smaller
	// ids, and the extra handle / physical table id columns at the end.
	for i := 0; i < 400; i++ {
		nt := 2 + rng.IntN(7)
		tableCols := []int64{}
		for id := 1; id <= nt; id++ {
			tableCols = append(tableCols, int64(id))
		}
		virt := [][]int64{}
		for id := 2; id <= nt; id++ {
			if rng.IntN(3) == 0 {
				virt = append(virt, []int64{int64(id), int64(1 + rng.IntN(id-1))})
			}
		}
		schema := [][]int64{}
		cols := []int64{}
		for id := 1; id <= nt; id++ {
			if rng.IntN(2) == 0 {
				schema = append(schema, []int64{int64(id), 1000 + int64(id)})
				cols = append(cols, int64(id))
			}
		}
		extra := rng.IntN(4)
		if extra&1 != 0 {
			schema = append(schema, []int64{model.ExtraHandleID, 5000})
			cols = append(cols, model.ExtraHandleID)
		}
		if extra&2 != 0 {
			schema = append(schema, []int64{model.ExtraPhysTblID, 5001})
			cols = append(cols, model.ExtraPhysTblID)
		}
		g.Add(fmt.Sprintf("rand/expand/%d", i), "expand", schema, cols, tableCols, virt)
	}
	// match_items.
	for i := 0; i < 400; i++ {
		np, nb := rng.IntN(4), rng.IntN(4)
		sort := [][]any{}
		for j := 0; j < np; j++ {
			sort = append(sort, []any{1 + rng.IntN(3), rng.IntN(2) == 0})
		}
		by := [][]any{}
		for j := 0; j < nb; j++ {
			kind := "c"
			if rng.IntN(5) == 0 {
				kind = "k"
			}
			by = append(by, []any{kind, 1 + rng.IntN(3), rng.IntN(2) == 0})
		}
		g.Add(fmt.Sprintf("rand/match/%d", i), "match_items", sort, by)
	}
	// paging.
	rows := []float64{0, 0.5, 1, 3, 10, 127, 128, 129, 1000, 8192, 50000, 1e6, 1e9}
	for i := 0; i < 400; i++ {
		leaves := []string{}
		total := 0.0
		for j := 0; j < 1+rng.IntN(3); j++ {
			// float64(...) rounds the product: no FMA in the generator (arguments must be
			// the same on every target).
			r := float64(rows[rng.IntN(len(rows))] * (0.5 + rng.Float64()))
			total += r
			leaves = append(leaves, phF(r))
		}
		indexRows := float64(total * (0.05 + rng.Float64()))
		if rng.IntN(4) == 0 {
			indexRows = float64(rows[rng.IntN(len(rows))] * rng.Float64())
		}
		expect := []uint64{0, 1, 10, 128, 129, 1000, 5000, 100000, math.MaxUint32}[rng.IntN(9)]
		factors := []string{"", "0.1", "1.7", "33.3"}
		g.Add(fmt.Sprintf("rand/paging/%d", i), "paging", phF(indexRows), leaves, expect,
			factors[rng.IntN(4)], factors[rng.IntN(4)])
	}
	// avg_row_size.
	tps := []byte{mysql.TypeTiny, mysql.TypeShort, mysql.TypeLong, mysql.TypeLonglong, mysql.TypeFloat,
		mysql.TypeDouble, mysql.TypeNewDecimal, mysql.TypeVarchar, mysql.TypeString, mysql.TypeBlob,
		mysql.TypeDate, mysql.TypeDatetime, mysql.TypeDuration, mysql.TypeJSON, mysql.TypeEnum, mysql.TypeBit}
	for i := 0; i < 400; i++ {
		fts := [][]any{}
		for j := 0; j < 1+rng.IntN(5); j++ {
			flen := []int{-1, 0, 1, 10, 255, 65535, 1 << 20}[rng.IntN(7)]
			fts = append(fts, []any{int(tps[rng.IntN(len(tps))]), 0, flen, rng.IntN(5) - 1})
		}
		g.Add(fmt.Sprintf("rand/avg_row_size/%d", i), "avg_row_size", fts)
	}
	// exhaust.
	for _, c := range phExhaustCases(rng) {
		g.Add(c.src, "exhaust", c.in)
	}
	// agg_push.
	for _, c := range phAggPushCases(rng) {
		g.Add(c.src, "agg_push", c.in)
	}
	// exhaust_join (VSJ-03, appended so the earlier records keep their RNG draws).
	for _, c := range phExhaustJoinCases(rng) {
		g.Add(c.src, "exhaust_join", c.in)
	}
}

// phExhaustIn is one exhaust case: a logical operator over a child, a required property and
// the session variables.
type phExhaustIn struct {
	Op               string     `json:"op"`    // limit, topn, sort, sel, proj, agg
	Child            string     `json:"child"` // ds (TiKV path), ds_flash (TiKV and TiFlash paths), ds_cached, dual, sel_ds (Selection over ds)
	Offset           uint64     `json:"offset"`
	Count            uint64     `json:"count"`
	By               [][]any    `json:"by"`    // [[kind, uid, desc]]
	Exprs            [][]any    `json:"exprs"` // proj: [[kind, uid]] (output column uid 100+i)
	Prefer           bool       `json:"prefer"`
	Rows             string     `json:"rows"`
	PropTp           int        `json:"prop_tp"`
	PropSort         [][]any    `json:"prop_sort"` // [[uid, desc]]
	PropExp          string     `json:"prop_exp"`
	Reject           bool       `json:"reject"`
	PropPart         [][]any    `json:"prop_part"` // partial order sort items or null
	MPP              bool       `json:"mpp"`
	Threshold        int64      `json:"threshold"`
	Partial          bool       `json:"partial"`
	ProjPush         bool       `json:"proj_push"`
	Extra            [][]string `json:"extra,omitempty"`
	AggFuncs         [][]any    `json:"agg_funcs,omitempty"`          // [[name, col_uid, has_distinct, mode, has_order]]
	Gby              [][]any    `json:"gby,omitempty"`                // [[kind, uid]]
	PreferAggType    uint       `json:"prefer_agg_type,omitempty"`    // hint.Prefer* bits
	NoCopPush        bool       `json:"no_cop_push,omitempty"`        // la.NoCopPushDown
	AllowDistPush    bool       `json:"allow_dist_push,omitempty"`    // sv.AllowDistinctAggPushDown
	SkewDistAgg      bool       `json:"skew_dist_agg,omitempty"`      // sv.EnableSkewDistinctAgg
	PossProps        [][]int64  `json:"poss_props,omitempty"`         // la.PossibleProperties
	MPPPartTp        int        `json:"mpp_part_tp,omitempty"`        // prop.MPPPartitionTp
	MPPPartCols      []int64    `json:"mpp_part_cols,omitempty"`      // prop.MPPPartitionCols
	CanAddEnforcer   bool       `json:"can_add_enforcer,omitempty"`   // prop.CanAddEnforcer
}

type phCase struct {
	src string
	in  phExhaustIn
}

type phAggPushIn struct {
	Stream        bool    `json:"stream"`
	Store         int     `json:"store"`
	AggFuncs      [][]any `json:"agg_funcs"` // [[name, col_uid, has_distinct, mode, has_order]]
	Gby           [][]any `json:"gby"`       // [[kind, uid]] ("c", "k", "cor")
	AllowDistinct bool    `json:"allow_distinct"`
	PartialConc   int     `json:"partial_conc"`
	FinalConc     int     `json:"final_conc"`
	CopTask       bool    `json:"cop_task"`
	KeepOrder     bool    `json:"keep_order"`
	PartialIsCop  bool    `json:"partial_is_cop"`
	IsMPP         bool    `json:"is_mpp"`
}

type phAggPushCase struct {
	src string
	in  phAggPushIn
}

func phExhaustCases(rng *rand.Rand) []phCase {
	out := []phCase{}
	ops := []string{"limit", "topn", "sort", "sel", "proj"}
	children := []string{"ds", "ds_flash", "ds_cached", "dual", "sel_ds"}
	exps := []string{"0", "1", "5", "10", "100", phF(math.MaxFloat64)}
	for i := 0; i < 1500; i++ {
		c := phExhaustIn{
			Op:        ops[rng.IntN(len(ops))],
			Child:     children[rng.IntN(len(children))],
			Offset:    []uint64{0, 0, 1, 5, 50}[rng.IntN(5)],
			Count:     []uint64{0, 1, 10, 60, 100, 1000}[rng.IntN(6)],
			Prefer:    rng.IntN(4) == 0,
			Rows:      []string{"0", "0.5", "1", "20", "1000"}[rng.IntN(5)],
			PropTp:    rng.IntN(4),
			PropExp:   exps[rng.IntN(len(exps))],
			Reject:    rng.IntN(3) == 0,
			MPP:       rng.IntN(2) == 0,
			Threshold: []int64{0, 100, 1000}[rng.IntN(3)],
			Partial:   rng.IntN(3) == 0,
			ProjPush:  rng.IntN(2) == 0,
		}
		nb := rng.IntN(3)
		if c.Op == "topn" || c.Op == "sort" {
			nb = 1 + rng.IntN(2)
		}
		for j := 0; j < nb; j++ {
			kind := "c"
			if rng.IntN(6) == 0 {
				kind = "k"
			}
			c.By = append(c.By, []any{kind, 1 + rng.IntN(3), rng.IntN(2) == 0})
		}
		for j := 0; j < 1+rng.IntN(3); j++ {
			kind := "c"
			if rng.IntN(5) == 0 {
				kind = "k"
			}
			c.Exprs = append(c.Exprs, []any{kind, 1 + rng.IntN(3)})
		}
		// The required order: often the operator's own items, else random. A projection
		// can only be asked for its own output columns (Go indexes Exprs by the position).
		if c.Op == "proj" {
			for j := 0; j < rng.IntN(3); j++ {
				c.PropSort = append(c.PropSort, []any{100 + rng.IntN(len(c.Exprs)), rng.IntN(2) == 0})
			}
		} else if rng.IntN(2) == 0 {
			for _, b := range c.By {
				if b[0] == "c" && rng.IntN(4) != 0 {
					c.PropSort = append(c.PropSort, []any{b[1], b[2]})
				}
			}
		} else {
			for j := 0; j < rng.IntN(3); j++ {
				c.PropSort = append(c.PropSort, []any{1 + rng.IntN(3), rng.IntN(2) == 0})
			}
		}
		if c.Op == "proj" && rng.IntN(4) == 0 {
			c.PropPart = [][]any{{100 + rng.IntN(len(c.Exprs)), rng.IntN(2) == 0}}
		}
		out = append(out, phCase{fmt.Sprintf("rand/exhaust/%d", i), c})
	}
	// VS2-02: LogicalAggregation.ExhaustPhysicalPlans cases (appended so the first 1500
	// cases keep their exact RNG draws).
	aggNames := []string{ast.AggFuncCount, ast.AggFuncSum, ast.AggFuncAvg, ast.AggFuncMin, ast.AggFuncMax,
		ast.AggFuncFirstRow, ast.AggFuncBitOr, ast.AggFuncApproxCountDistinct, ast.AggFuncGroupConcat}
	hintBits := []uint{0, 0, 0, utilhint.PreferHashAgg, utilhint.PreferStreamAgg,
		utilhint.PreferHashAgg | utilhint.PreferStreamAgg, utilhint.PreferMPP1PhaseAgg, utilhint.PreferMPP2PhaseAgg}
	for i := 0; i < 400; i++ {
		c := phExhaustIn{
			Op:             "agg",
			Child:          children[rng.IntN(len(children))],
			Prefer:         rng.IntN(4) == 0,
			Rows:           []string{"0", "1", "20", "1000"}[rng.IntN(4)],
			PropTp:         rng.IntN(4),
			PropExp:        exps[rng.IntN(len(exps))],
			Reject:         rng.IntN(3) == 0,
			MPP:            rng.IntN(2) == 0,
			Threshold:      100,
			PreferAggType:  hintBits[rng.IntN(len(hintBits))],
			NoCopPush:      rng.IntN(5) == 0,
			AllowDistPush:  rng.IntN(3) == 0,
			SkewDistAgg:    rng.IntN(4) == 0,
			MPPPartTp:      []int{0, 0, int(property.BroadcastType), int(property.HashType), int(property.AnyType)}[rng.IntN(5)],
			CanAddEnforcer: rng.IntN(2) == 0,
		}
		nf := 1 + rng.IntN(3)
		for j := 0; j < nf; j++ {
			name := aggNames[rng.IntN(len(aggNames))]
			uid := 1 + rng.IntN(3)
			if name == ast.AggFuncCount && rng.IntN(2) == 0 {
				uid = 0
			}
			hasDist := rng.IntN(5) == 0 && name != ast.AggFuncFirstRow && name != ast.AggFuncApproxCountDistinct
			hasOrder := name == ast.AggFuncGroupConcat && rng.IntN(2) == 0
			c.AggFuncs = append(c.AggFuncs, []any{name, uid, hasDist, int(aggregation.CompleteMode), hasOrder})
		}
		ng := rng.IntN(3)
		for j := 0; j < ng; j++ {
			kind := "c"
			if rng.IntN(6) == 0 {
				kind = "k"
			}
			c.Gby = append(c.Gby, []any{kind, 1 + rng.IntN(3)})
		}
		// PossibleProperties on LogicalAggregation: permutations of gby columns (matching
		// PreparePossibleProperties's invariant len(prop) >= len(groupByCols)).
		gbyColUIDs := []int64{}
		for _, g := range c.Gby {
			if g[0] == "c" {
				gbyColUIDs = append(gbyColUIDs, int64(g[1].(int)))
			}
		}
		np := rng.IntN(3)
		for j := 0; j < np && len(gbyColUIDs) > 0; j++ {
			propCols := append([]int64{}, gbyColUIDs...)
			if len(propCols) > 1 && rng.IntN(2) == 0 {
				propCols[0], propCols[1] = propCols[1], propCols[0]
			}
			c.PossProps = append(c.PossProps, propCols)
		}
		// Required sort items: either empty, a prefix of gby/output columns, or random.
		if rng.IntN(3) == 0 {
			for j := 0; j < 1+rng.IntN(2); j++ {
				c.PropSort = append(c.PropSort, []any{1 + rng.IntN(3), rng.IntN(2) == 0})
			}
		}
		if c.MPPPartTp == int(property.HashType) {
			c.MPPPartCols = []int64{int64(1 + rng.IntN(3))}
		}
		out = append(out, phCase{fmt.Sprintf("rand/exhaust_agg/%d", i), c})
	}
	return out
}

func phAggPushCases(rng *rand.Rand) []phAggPushCase {
	out := []phAggPushCase{}
	aggNames := []string{ast.AggFuncCount, ast.AggFuncSum, ast.AggFuncAvg, ast.AggFuncMin, ast.AggFuncMax,
		ast.AggFuncFirstRow, ast.AggFuncBitOr, ast.AggFuncBitAnd, ast.AggFuncBitXor,
		ast.AggFuncApproxCountDistinct, ast.AggFuncGroupConcat}
	stores := []int{int(kv.TiKV), int(kv.TiKV), int(kv.TiFlash), int(kv.TiDB)}
	modes := []int{int(aggregation.CompleteMode), int(aggregation.CompleteMode), int(aggregation.Partial1Mode), int(aggregation.FinalMode)}
	for i := 0; i < 400; i++ {
		c := phAggPushIn{
			Stream:        rng.IntN(2) == 0,
			Store:         stores[rng.IntN(len(stores))],
			AllowDistinct: rng.IntN(3) == 0,
			PartialConc:   []int{1, 2, 4, 8}[rng.IntN(4)],
			FinalConc:     []int{1, 2, 4, 8}[rng.IntN(4)],
			CopTask:       rng.IntN(2) == 0,
			KeepOrder:     rng.IntN(2) == 0,
			PartialIsCop:  rng.IntN(2) == 0,
			IsMPP:         rng.IntN(3) == 0,
		}
		nf := 1 + rng.IntN(4)
		for j := 0; j < nf; j++ {
			name := aggNames[rng.IntN(len(aggNames))]
			uid := 1 + rng.IntN(3)
			if name == ast.AggFuncCount && rng.IntN(3) == 0 {
				uid = 0
			} else if rng.IntN(10) == 0 {
				uid = -1 // correlated column
			}
			hasDist := rng.IntN(5) == 0 && name != ast.AggFuncFirstRow && name != ast.AggFuncApproxCountDistinct
			hasOrder := name == ast.AggFuncGroupConcat && rng.IntN(2) == 0
			mode := modes[rng.IntN(len(modes))]
			// CompleteMode when CopTask to exercise partial/final split.
			if c.CopTask && i%2 == 0 {
				mode = int(aggregation.CompleteMode)
			}
			c.AggFuncs = append(c.AggFuncs, []any{name, uid, hasDist, mode, hasOrder})
		}
		ng := rng.IntN(3)
		for j := 0; j < ng; j++ {
			kind := []string{"c", "c", "k", "cor"}[rng.IntN(4)]
			c.Gby = append(c.Gby, []any{kind, 1 + rng.IntN(3)})
		}
		out = append(out, phAggPushCase{fmt.Sprintf("rand/agg_push/%d", i), c})
	}
	return out
}

// ---------------------------------------------------------------- exec

func physopsExec(op string, args []json.RawMessage) (out any, err error) {
	phMu.Lock()
	defer phMu.Unlock()
	switch op {
	case "read_req":
		return core.ReadReqType(arg[int](args, 0)).Name(), nil
	case "expand":
		return phExpand(args), nil
	case "match_items":
		sort, by := arg[[][]any](args, 0), arg[[][]any](args, 1)
		prop := &property.PhysicalProperty{SortItems: phSortItems(sort)}
		return core.MatchItems(prop, phByItems(by)), nil
	case "paging":
		return phPaging(args), nil
	case "avg_row_size":
		fts := arg[[][]int](args, 0)
		cols := []*expression.Column{}
		for i, ft := range fts {
			tp := types.NewFieldType(byte(ft[0]))
			tp.SetFlag(uint(ft[1]))
			tp.SetFlen(ft[2])
			tp.SetDecimal(ft[3])
			cols = append(cols, &expression.Column{UniqueID: int64(i + 1), RetType: tp})
		}
		return phF(phGetAvgRowSize(&property.StatsInfo{RowCount: 1}, cols)), nil
	case "exhaust":
		return phExhaust(arg[phExhaustIn](args, 0))
	case "agg_push":
		return phAggPush(arg[phAggPushIn](args, 0))
	case "exhaust_join":
		return phExhaustJoin(arg[phJoinIn](args, 0))
	}
	return nil, fmt.Errorf("physops: unknown op %s", op)
}

func phSortItems(items [][]any) []property.SortItem {
	out := []property.SortItem{}
	for _, it := range items {
		uid := int64(it[0].(float64))
		out = append(out, property.SortItem{Col: phCol(uid, uid), Desc: it[1].(bool)})
	}
	return out
}

func phByItems(items [][]any) []*plannerutil.ByItems {
	out := []*plannerutil.ByItems{}
	for _, it := range items {
		uid := int64(it[1].(float64))
		var e expression.Expression = phCol(uid, uid)
		if it[0] == "k" {
			e = expression.NewOne()
		}
		out = append(out, &plannerutil.ByItems{Expr: e, Desc: it[2].(bool)})
	}
	return out
}

func phExpand(args []json.RawMessage) any {
	schemaIn, colIDs, tableIDs, virt := arg[[][]int64](args, 0), arg[[]int64](args, 1), arg[[]int64](args, 2),
		arg[[][]int64](args, 3)
	deps := map[int64]int64{}
	for _, v := range virt {
		deps[v[0]] = v[1]
	}
	var mk func(id, uid int64) *expression.Column
	mk = func(id, uid int64) *expression.Column {
		c := phCol(uid, id)
		if d, ok := deps[id]; ok {
			c.VirtualExpr = mk(d, 1000+d)
		}
		return c
	}
	schema := expression.NewSchema()
	for _, s := range schemaIn {
		schema.Append(mk(s[0], s[1]))
	}
	info := func(ids []int64) []*model.ColumnInfo {
		out := []*model.ColumnInfo{}
		for _, id := range ids {
			out = append(out, &model.ColumnInfo{ID: id})
		}
		return out
	}
	cols := core.ExpandVirtualColumn(info(colIDs), schema, info(tableIDs))
	outCols := []any{}
	for _, c := range cols {
		if c == nil {
			outCols = append(outCols, nil)
		} else {
			outCols = append(outCols, c.ID)
		}
	}
	outSchema := [][]int64{}
	for _, c := range schema.Columns {
		outSchema = append(outSchema, []int64{c.ID, c.UniqueID})
	}
	return map[string]any{"cols": outCols, "schema": outSchema}
}

func phPaging(args []json.RawMessage) any {
	indexRowsS, leaves, expect := arg[string](args, 0), arg[[]string](args, 1), arg[uint64](args, 2)
	indexRows, _ := strconv.ParseFloat(indexRowsS, 64)
	sctx := phSession()
	for i, name := range []string{variable.TiDBOptSeekFactor, variable.TiDBOptCPUFactor} {
		if v := arg[string](args, 3+i); v != "" {
			if err := sctx.GetSessionVars().SetSystemVar(name, v); err != nil {
				panic(err)
			}
		}
	}
	children := []base.PhysicalPlan{}
	for _, rs := range leaves {
		r, _ := strconv.ParseFloat(rs, 64)
		ts := core.PhysicalTableScan{}.Init(sctx, 0)
		ts.SetStats(&property.StatsInfo{RowCount: r})
		children = append(children, ts)
	}
	sel := core.PhysicalSelection{}.Init(sctx, &property.StatsInfo{RowCount: indexRows}, 0)
	sel.SetChildren(children...)
	return phF(phCalcPagingCost(sctx, sel, expect))
}

func phDataSource(sctx *mock.Context, child string) *logicalop.DataSource {
	tbl := &model.TableInfo{ID: 100}
	if child == "ds_cached" {
		tbl.TableCacheStatusType = model.TableCacheStatusEnable
	}
	paths := []*plannerutil.AccessPath{{StoreType: kv.TiKV}}
	if child == "ds_flash" {
		paths = append(paths, &plannerutil.AccessPath{StoreType: kv.TiFlash})
	}
	ds := logicalop.DataSource{TableInfo: tbl, PossibleAccessPaths: paths}.Init(sctx, 0)
	ds.SetSchema(expression.NewSchema(phCol(1, 1), phCol(2, 2), phCol(3, 3)))
	ds.SetStats(&property.StatsInfo{RowCount: 1000})
	return ds
}

func phExhaust(in phExhaustIn) (any, error) {
	sctx := phSession()
	sv := sctx.GetSessionVars()
	mpp := "OFF"
	if in.MPP {
		mpp = "ON"
	}
	if err := sv.SetSystemVar(variable.TiDBAllowMPPExecution, mpp); err != nil {
		return nil, err
	}
	sv.LimitPushDownThreshold = in.Threshold
	if in.Partial {
		sv.OptPartialOrderedIndexForTopN = "COST"
	}
	sv.AllowProjectionPushDown = in.ProjPush
	sv.AllowDistinctAggPushDown = in.AllowDistPush
	sv.EnableSkewDistinctAgg = in.SkewDistAgg

	var child base.LogicalPlan
	switch in.Child {
	case "dual":
		d := logicalop.LogicalTableDual{}.Init(sctx, 0)
		d.SetSchema(expression.NewSchema(phCol(1, 1), phCol(2, 2), phCol(3, 3)))
		d.SetStats(&property.StatsInfo{RowCount: 1})
		child = d
	case "sel_ds":
		ds := phDataSource(sctx, "ds")
		s := logicalop.LogicalSelection{Conditions: []expression.Expression{phCol(1, 1)}}.Init(sctx, 0)
		s.SetChildren(ds)
		s.SetStats(&property.StatsInfo{RowCount: 500})
		child = s
	default:
		child = phDataSource(sctx, in.Child)
	}
	rows, _ := strconv.ParseFloat(in.Rows, 64)
	propExp, _ := strconv.ParseFloat(in.PropExp, 64)
	stats := &property.StatsInfo{RowCount: rows}
	var lp base.LogicalPlan
	prefer := func() bool { return false }
	switch in.Op {
	case "limit":
		l := logicalop.LogicalLimit{Offset: in.Offset, Count: in.Count, PreferLimitToCop: in.Prefer}.Init(sctx, 0)
		prefer = func() bool { return l.PreferLimitToCop }
		lp = l
	case "topn":
		t := logicalop.LogicalTopN{ByItems: phByItems(in.By), Offset: in.Offset, Count: in.Count,
			PreferLimitToCop: in.Prefer}.Init(sctx, 0)
		prefer = func() bool { return t.PreferLimitToCop }
		lp = t
	case "sort":
		lp = logicalop.LogicalSort{ByItems: phByItems(in.By)}.Init(sctx, 0)
	case "sel":
		conds := []expression.Expression{}
		for _, b := range phByItems(in.By) {
			conds = append(conds, b.Expr)
		}
		lp = logicalop.LogicalSelection{Conditions: conds}.Init(sctx, 0)
	case "proj":
		exprs := []expression.Expression{}
		cols := []*expression.Column{}
		for i, e := range in.Exprs {
			uid := int64(e[1].(float64))
			var x expression.Expression = phCol(uid, uid)
			if e[0] == "k" {
				x = expression.NewOne()
			}
			exprs = append(exprs, x)
			cols = append(cols, phCol(100+int64(i), 0))
		}
		p := logicalop.LogicalProjection{Exprs: exprs}.Init(sctx, 0)
		p.SetSchema(expression.NewSchema(cols...))
		lp = p
	case "agg":
		aggFuncs, schemaCols := phBuildAggFuncs(sctx, in.AggFuncs)
		gby := phBuildGby(in.Gby)
		la := logicalop.LogicalAggregation{
			AggFuncs:       aggFuncs,
			GroupByItems:   gby,
			PreferAggType:  in.PreferAggType,
			PreferAggToCop: in.Prefer,
			NoCopPushDown:  in.NoCopPush,
		}.Init(sctx, 0)
		la.SetSchema(expression.NewSchema(schemaCols...))
		if len(in.PossProps) > 0 {
			pp := make([][]*expression.Column, 0, len(in.PossProps))
			for _, grp := range in.PossProps {
				cols := make([]*expression.Column, 0, len(grp))
				for _, u := range grp {
					cols = append(cols, phCol(u, u))
				}
				pp = append(pp, cols)
			}
			la.PossibleProperties = pp
		}
		prefer = func() bool { return la.PreferAggToCop }
		lp = la
	}
	lp.SetChildren(child)
	lp.(interface{ SetStats(*property.StatsInfo) }).SetStats(stats)
	prop := &property.PhysicalProperty{TaskTp: property.TaskType(in.PropTp), SortItems: phSortItems(in.PropSort),
		ExpectedCnt: propExp, RejectSort: in.Reject, CanAddEnforcer: in.CanAddEnforcer}
	if in.MPPPartTp != 0 {
		prop.MPPPartitionTp = property.MPPPartitionType(in.MPPPartTp)
	}
	if len(in.MPPPartCols) > 0 {
		pcols := make([]*property.MPPPartitionColumn, 0, len(in.MPPPartCols))
		for _, u := range in.MPPPartCols {
			pcols = append(pcols, &property.MPPPartitionColumn{Col: phCol(u, u)})
		}
		prop.MPPPartitionCols = pcols
	}
	if in.PropPart != nil {
		ptrs := []*property.SortItem{}
		for _, s := range phSortItems(in.PropPart) {
			s := s
			ptrs = append(ptrs, &s)
		}
		prop.PartialOrderInfo = &property.PartialOrderInfo{SortItems: ptrs}
	}
	plans, hint, err := lp.ExhaustPhysicalPlans(prop)
	if err != nil {
		return nil, err
	}
	outPlans := []any{}
	for _, p := range plans {
		outPlans = append(outPlans, phCandidate(p))
	}
	warns := []string{}
	for _, w := range sv.StmtCtx.GetWarnings() {
		warns = append(warns, w.Err.Error())
	}
	return map[string]any{"plans": outPlans, "hint": hint, "prefer": prefer(), "warnings": warns}, nil
}

func phBuildAggFuncs(sctx *mock.Context, specs [][]any) ([]*aggregation.AggFuncDesc, []*expression.Column) {
	aggFuncs := make([]*aggregation.AggFuncDesc, 0, len(specs))
	schemaCols := make([]*expression.Column, 0, len(specs))
	for i, sp := range specs {
		name := sp[0].(string)
		uid := int64(sp[1].(float64))
		hasDist := sp[2].(bool)
		mode := aggregation.AggFunctionMode(int(sp[3].(float64)))
		hasOrder := len(sp) > 4 && sp[4].(bool)
		var argExpr expression.Expression
		if uid == 0 {
			argExpr = expression.NewOne()
		} else if uid < 0 {
			d := types.NewIntDatum(0)
			argExpr = &expression.CorrelatedColumn{Column: *phCol(50, 50), Data: &d}
		} else {
			argExpr = phCol(uid, uid)
		}
		args := []expression.Expression{argExpr}
		if name == ast.AggFuncGroupConcat {
			args = append(args, &expression.Constant{Value: types.NewStringDatum(","), RetType: types.NewFieldType(mysql.TypeVarchar)})
		}
		desc, err := aggregation.NewAggFuncDesc(sctx.GetExprCtx(), name, args, hasDist)
		if err != nil {
			panic(fmt.Sprintf("phBuildAggFuncs(%s): %v", name, err))
		}
		desc.Mode = mode
		if hasOrder {
			desc.OrderByItems = []*plannerutil.ByItems{{Expr: phCol(1, 1), Desc: false}}
		}
		aggFuncs = append(aggFuncs, desc)
		if name == ast.AggFuncFirstRow {
			if c, ok := argExpr.(*expression.Column); ok {
				schemaCols = append(schemaCols, c.Clone().(*expression.Column))
				continue
			}
		}
		schemaCols = append(schemaCols, &expression.Column{UniqueID: 100 + int64(i), RetType: desc.RetTp.Clone()})
	}
	return aggFuncs, schemaCols
}

func phBuildGby(specs [][]any) []expression.Expression {
	out := make([]expression.Expression, 0, len(specs))
	for _, g := range specs {
		kind := g[0].(string)
		uid := int64(g[1].(float64))
		switch kind {
		case "k":
			out = append(out, expression.NewOne())
		case "cor":
			d := types.NewIntDatum(0)
			out = append(out, &expression.CorrelatedColumn{Column: *phCol(51, 51), Data: &d})
		default:
			out = append(out, phCol(uid, uid))
		}
	}
	return out
}

func phAggDescDump(descs []*aggregation.AggFuncDesc) []any {
	out := make([]any, 0, len(descs))
	for _, d := range descs {
		argUIDs := make([]any, 0, len(d.Args))
		for _, a := range d.Args {
			switch x := a.(type) {
			case *expression.Column:
				argUIDs = append(argUIDs, x.UniqueID)
			case *expression.CorrelatedColumn:
				argUIDs = append(argUIDs, -x.UniqueID)
			default:
				argUIDs = append(argUIDs, nil)
			}
		}
		out = append(out, []any{d.Name, int(d.Mode), d.HasDistinct, argUIDs, len(d.OrderByItems), int(d.RetTp.GetType())})
	}
	return out
}

func phTaskPlanDump(p base.PhysicalPlan) any {
	if p == nil {
		return nil
	}
	o := map[string]any{"tp": p.TP(), "schema": phSchema(p.Schema())}
	switch x := p.(type) {
	case *core.PhysicalHashAgg:
		o["is_final"] = x.IsFinalAgg()
		o["funcs"] = phAggDescDump(x.AggFuncs)
		o["gby"] = phExprs(x.GroupByItems)
	case *core.PhysicalStreamAgg:
		o["is_final"] = x.IsFinalAgg()
		o["funcs"] = phAggDescDump(x.AggFuncs)
		o["gby"] = phExprs(x.GroupByItems)
	case *core.PhysicalTableReader:
		o["tbl"] = phTaskPlanDump(x.GetTablePlan())
	}
	children := []any{}
	for _, c := range p.Children() {
		children = append(children, phTaskPlanDump(c))
	}
	o["children"] = children
	return o
}

func phAggPush(in phAggPushIn) (any, error) {
	sctx := phSession()
	sv := sctx.GetSessionVars()
	sv.AllowDistinctAggPushDown = in.AllowDistinct
	sv.SetHashAggPartialConcurrency(in.PartialConc)
	sv.SetHashAggFinalConcurrency(in.FinalConc)

	aggFuncs, schemaCols := phBuildAggFuncs(sctx, in.AggFuncs)
	gby := phBuildGby(in.Gby)
	schema := expression.NewSchema(schemaCols...)

	// 1. CheckAggCanPushCop across stores.
	canPush := map[string]bool{
		"tikv":    core.CheckAggCanPushCop(sctx, aggFuncs, gby, kv.TiKV),
		"tiflash": core.CheckAggCanPushCop(sctx, aggFuncs, gby, kv.TiFlash),
		"tidb":    core.CheckAggCanPushCop(sctx, aggFuncs, gby, kv.TiDB),
	}

	// 2. computePartialCursorOffset on each agg func name.
	offsets := make([]int, 0, len(aggFuncs))
	for _, af := range aggFuncs {
		offsets = append(offsets, phComputePartialCursorOffset(af.Name))
	}

	// 3. genFirstRowAggForGroupBy.
	genFirstRows, err := phGenFirstRowAggForGroupBy(sctx, gby)
	if err != nil {
		return nil, err
	}

	// 4. BuildFinalModeAggregation + RemoveUnnecessaryFirstRow.
	sv.PlanColumnID.Store(0)
	orig := &core.AggInfo{
		AggFuncs:     make([]*aggregation.AggFuncDesc, len(aggFuncs)),
		GroupByItems: gby,
		Schema:       schema.Clone(),
	}
	for i, f := range aggFuncs {
		orig.AggFuncs[i] = f.Clone()
	}
	partial, final, frMap := core.BuildFinalModeAggregation(sctx, orig, in.PartialIsCop, in.IsMPP)
	var bfmaOut any
	if partial != nil && final != nil {
		// Also test RemoveUnnecessaryFirstRow directly.
		partial.AggFuncs = core.RemoveUnnecessaryFirstRow(sctx, final.GroupByItems, partial.AggFuncs, partial.GroupByItems, partial.Schema, frMap)
		bfmaOut = map[string]any{
			"partial_funcs":  phAggDescDump(partial.AggFuncs),
			"partial_gby":    phExprs(partial.GroupByItems),
			"partial_schema": phSchema(partial.Schema),
			"final_funcs":    phAggDescDump(final.AggFuncs),
			"final_gby":      phExprs(final.GroupByItems),
			"final_schema":   phSchema(final.Schema),
			"fr_map_len":     len(frMap),
		}
	}

	// 5. PhysicalHashAgg / PhysicalStreamAgg helpers + Attach2Task.
	sv.PlanColumnID.Store(0)
	sv.PlanID.Store(0)
	// Build via LogicalAggregation.ExhaustPhysicalPlans or directly through NewPhysicalHashAgg / PhysicalStreamAgg.
	la := logicalop.LogicalAggregation{
		AggFuncs:     aggFuncs,
		GroupByItems: gby,
	}.Init(sctx, 0)
	la.SetSchema(schema.Clone())
	la.SetStats(&property.StatsInfo{RowCount: 100})
	ts := core.PhysicalTableScan{Table: &model.TableInfo{ID: 100}, StoreType: kv.TiKV}.Init(sctx, 0)
	ts.SetSchema(expression.NewSchema(phCol(1, 1), phCol(2, 2), phCol(3, 3)))
	ts.SetStats(&property.StatsInfo{RowCount: 1000})

	var aggPlan base.PhysicalPlan
	var isFinal bool
	corUIDs := []int64{}
	var divisor []any
	if in.Stream {
		la.PreferAggType = utilhint.PreferStreamAgg
		ds := phDataSource(sctx, "ds")
		la.SetChildren(ds)
		ps, _, err := la.ExhaustPhysicalPlans(&property.PhysicalProperty{TaskTp: property.RootTaskType, ExpectedCnt: 100})
		if err != nil {
			return nil, err
		}
		var saPtr *core.PhysicalStreamAgg
		for _, p := range ps {
			if x, ok := p.(*core.PhysicalStreamAgg); ok {
				saPtr = x
				break
			}
		}
		if saPtr == nil {
			// Fallback: when agg has GroupByItems with no possible props, getEnforcedStreamAggs returns a StreamAgg when CanAddEnforcer=true.
			ps, _, err = la.ExhaustPhysicalPlans(&property.PhysicalProperty{TaskTp: property.RootTaskType, ExpectedCnt: 100, CanAddEnforcer: true})
			if err != nil {
				return nil, err
			}
			for _, p := range ps {
				if x, ok := p.(*core.PhysicalStreamAgg); ok {
					saPtr = x
					break
				}
			}
		}
		if saPtr != nil {
			saPtr.AggFuncs = aggFuncs
			saPtr.GroupByItems = gby
			saPtr.SetSchema(schema.Clone())
			isFinal = saPtr.IsFinalAgg()
			for _, c := range saPtr.ExtractCorrelatedCols() {
				corUIDs = append(corUIDs, c.UniqueID)
			}
			aggPlan = saPtr
		}
	} else {
		ha := core.NewPhysicalHashAgg(la, &property.StatsInfo{RowCount: 100}, &property.PhysicalProperty{ExpectedCnt: 100})
		ha.SetSchema(schema.Clone())
		isFinal = ha.IsFinalAgg()
		for _, c := range ha.ExtractCorrelatedCols() {
			corUIDs = append(corUIDs, c.UniqueID)
		}
		d0, c0 := phHashAggCPUCostDivisor(ha, false)
		d1, c1 := phHashAggCPUCostDivisor(ha, true)
		divisor = []any{phF(d0), phF(c0), phF(d1), phF(c1)}
		aggPlan = ha
	}

	var attachOut any
	if aggPlan != nil {
		var task base.Task
		if in.CopTask {
			ct := &core.CopTask{}
			cvSetField(ct, "tablePlan", base.PhysicalPlan(ts))
			cvSetField(ct, "indexPlanFinished", true)
			cvSetField(ct, "keepOrder", in.KeepOrder)
			cvSetField(ct, "tblCols", []*expression.Column{phCol(1, 1), phCol(2, 2), phCol(3, 3)})
			task = ct
		} else {
			r := core.PhysicalTableReader{StoreType: kv.TiKV}
			cvSetField(&r, "tablePlan", base.PhysicalPlan(ts))
			reader := r.Init(sctx, 0)
			reader.SetStats(&property.StatsInfo{RowCount: 1000})
			rt := &core.RootTask{}
			rt.SetPlan(reader)
			task = rt
		}
		res := aggPlan.Attach2Task(task)
		if res.Invalid() {
			attachOut = map[string]any{"invalid": true}
		} else {
			attachOut = map[string]any{"invalid": false, "plan": phTaskPlanDump(res.Plan())}
		}
	}

	return map[string]any{
		"can_push":       canPush,
		"offsets":        offsets,
		"gen_first_rows": phAggDescDump(genFirstRows),
		"bfma":           bfmaOut,
		"is_final":       isFinal,
		"cor_uids":       corUIDs,
		"divisor":        divisor,
		"attach":         attachOut,
	}, nil
}

func phItems(items []property.SortItem) []any {
	out := []any{}
	for _, s := range items {
		out = append(out, []any{s.Col.UniqueID, s.Desc})
	}
	return out
}

func phBy(by []*plannerutil.ByItems) []any {
	out := []any{}
	for _, b := range by {
		var uid any = nil
		if c, ok := b.Expr.(*expression.Column); ok {
			uid = c.UniqueID
		}
		out = append(out, []any{uid, b.Desc})
	}
	return out
}

func phExprs(es []expression.Expression) []any {
	out := []any{}
	for _, e := range es {
		var uid any = nil
		if c, ok := e.(*expression.Column); ok {
			uid = c.UniqueID
		}
		out = append(out, uid)
	}
	return out
}

func phProp(p *property.PhysicalProperty) any {
	if p == nil {
		return nil
	}
	o := map[string]any{"tp": int(p.TaskTp), "exp": phF(p.ExpectedCnt), "sort": phItems(p.SortItems),
		"reject": p.RejectSort, "cte": int(p.CTEProducerStatus), "advisory": phItems(p.AdvisorySortItems),
		"part": nil, "vec": p.VectorProp.VectorHelper != nil}
	if p.PartialOrderInfo != nil {
		items := []any{}
		for _, s := range p.PartialOrderInfo.SortItems {
			items = append(items, []any{s.Col.UniqueID, s.Desc})
		}
		o["part"] = items
	}
	if p.MPPPartitionTp != 0 || len(p.MPPPartitionCols) > 0 {
		o["mpp_tp"] = int(p.MPPPartitionTp)
		cols := []any{}
		for _, c := range p.MPPPartitionCols {
			cols = append(cols, c.Col.UniqueID)
		}
		o["mpp_cols"] = cols
	}
	return o
}

func phSchema(s *expression.Schema) []any {
	out := []any{}
	for _, c := range s.Columns {
		out = append(out, c.UniqueID)
	}
	return out
}

func phCandidate(p base.PhysicalPlan) any {
	o := map[string]any{"tp": p.TP(), "nominal": false, "rows": phF(p.StatsInfo().RowCount),
		"child": phProp(p.GetChildReqProps(0))}
	switch x := p.(type) {
	case *core.PhysicalLimit:
		o["offset"], o["count"] = x.Offset, x.Count
		o["part_by"] = len(x.GetPartitionBy())
		o["schema"] = phSchema(x.Schema())
	case *core.PhysicalTopN:
		o["offset"], o["count"] = x.Offset, x.Count
		o["by"] = phBy(x.ByItems)
	case *core.PhysicalSort:
		o["by"] = phBy(x.ByItems)
	case *core.NominalSort:
		o["nominal"] = true
		o["only"] = x.OnlyColumn
		o["by"] = phBy(x.ByItems)
	case *core.PhysicalSelection:
		o["conds"] = phExprs(x.Conditions)
	case *core.PhysicalProjection:
		o["exprs"] = phExprs(x.Exprs)
		o["schema"] = phSchema(x.Schema())
	case *core.PhysicalHashAgg:
		o["is_final"] = x.IsFinalAgg()
		o["mpp_mode"] = int(x.MppRunMode)
		o["n_funcs"] = len(x.AggFuncs)
		o["gby"] = phExprs(x.GroupByItems)
		o["schema"] = phSchema(x.Schema())
	case *core.PhysicalStreamAgg:
		o["is_final"] = x.IsFinalAgg()
		o["n_funcs"] = len(x.AggFuncs)
		o["gby"] = phExprs(x.GroupByItems)
		o["schema"] = phSchema(x.Schema())
	}
	return o
}

var _ = unsafe.Sizeof(0)

package domains

// The "join" records of domain "costver2" (tidb-rs VSJ-03, specs/D10.3-physical-join/spec.md):
// GetPlanCostVer2 of PhysicalHashJoin and PhysicalMergeJoin.
//
//   - "join": args [cvJoin] -> as "plan" (cost, nodes, again; no ranges): a join over two
//     children, each a PhysicalTableReader over a PhysicalTableScan (TiKV, full range,
//     pseudo statistics), optionally under a PhysicalSort on its first column. The join keys
//     are the first NKeys columns of each side; the conditions are expressions (f, c, k as in
//     "plan") on the first column of the left / right side (other conditions: of the left).
//     "again" doubles the scan / reader / sort factors and the join's own cost factor.

import (
	"fmt"
	"math/rand/v2"

	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/property"
	plannerutil "github.com/pingcap/tidb/pkg/planner/util"
	"github.com/pingcap/tidb/pkg/planner/util/costusage"
	"github.com/pingcap/tidb/pkg/planner/util/optimizetrace"
	"github.com/pingcap/tidb/pkg/util/ranger"
)

var costver2JoinGoFuncs = []string{"PhysicalHashJoin.GetPlanCostVer2", "PhysicalMergeJoin.GetPlanCostVer2"}

type cvJoinSide struct {
	Cols       []int  `json:"cols"`
	ScanRows   string `json:"scan_rows"`
	ReaderRows string `json:"reader_rows"`
	Sort       bool   `json:"sort"`
	SortRows   string `json:"sort_rows"`
}

type cvJoin struct {
	Merge      bool       `json:"merge"`
	JoinType   int        `json:"join_type"`
	InnerIdx   int        `json:"inner_idx"`
	OuterBuild bool       `json:"outer_build"`
	Conc       uint       `json:"conc"`
	NKeys      int        `json:"n_keys"`
	LConds     []string   `json:"l_conds"`
	RConds     []string   `json:"r_conds"`
	OConds     []string   `json:"o_conds"`
	Rows       string     `json:"rows"`
	Left       cvJoinSide `json:"left"`
	Right      cvJoinSide `json:"right"`
	Task       int        `json:"task"`
	Flags      uint64     `json:"flags"`
	Factors    []string   `json:"factors"` // cvFactorVars
	JoinFactor string     `json:"join_factor"`
}

func cvJoinChild(sctx base.PlanContext, s cvJoinSide, uidBase int64) (base.PhysicalPlan, []*expression.Column) {
	tbl := cvTable(false, false, false, s.Cols)
	cols := []*expression.Column{}
	for i, tp := range s.Cols {
		cols = append(cols, cvColumn(uidBase+int64(i+1), tp))
	}
	hist := cvHistColl(cvHist{Pseudo: true, Count: -1})
	ts := core.PhysicalTableScan{Table: tbl, StoreType: kv.TiKV, Ranges: ranger.FullIntRange(false)}.Init(sctx, 0)
	ts.SetSchema(expression.NewSchema(cols...))
	ts.SetStats(&property.StatsInfo{RowCount: cvFloat(s.ScanRows)})
	cvSetField(ts, "tblCols", cols)
	cvSetField(ts, "tblColHists", hist)
	r := core.PhysicalTableReader{StoreType: kv.TiKV}
	cvSetField(&r, "tablePlan", base.PhysicalPlan(ts))
	reader := r.Init(sctx, 0)
	reader.SetStats(&property.StatsInfo{RowCount: cvFloat(s.ReaderRows)})
	var cur base.PhysicalPlan = reader
	if s.Sort {
		sort := core.PhysicalSort{ByItems: []*plannerutil.ByItems{{Expr: cols[0]}}}.Init(sctx,
			&property.StatsInfo{RowCount: cvFloat(s.SortRows)}, 0)
		sort.SetChildren(cur)
		cur = sort
	}
	return cur, cols
}

func cvRunJoin(in cvJoin) (any, error) {
	sctx := cvSession()
	sv := sctx.GetSessionVars()
	for i, f := range cvFactorVars {
		cvSetFactor(sv, f, cvFloat(in.Factors[i]))
	}
	sv.HashJoinCostFactor, sv.MergeJoinCostFactor = 1, 1
	defer func() { sv.HashJoinCostFactor, sv.MergeJoinCostFactor = 1, 1 }()
	if in.Merge {
		sv.MergeJoinCostFactor = cvFloat(in.JoinFactor)
	} else {
		sv.HashJoinCostFactor = cvFloat(in.JoinFactor)
	}
	left, lcols := cvJoinChild(sctx, in.Left, 0)
	right, rcols := cvJoinChild(sctx, in.Right, 100)
	conds := func(kinds []string, col *expression.Column) []expression.Expression {
		out := []expression.Expression{}
		for _, k := range kinds {
			out = append(out, cvExpr(sctx, k, col))
		}
		return out
	}
	stats := &property.StatsInfo{RowCount: cvFloat(in.Rows)}
	schema := expression.MergeSchema(left.Schema(), right.Schema())
	var root base.PhysicalPlan
	setBase := func(jt *logicalop.JoinType, inner *int, l, r, o *expression.CNFExprs, lk, rk *[]*expression.Column) {
		*jt = logicalop.JoinType(in.JoinType)
		*inner = in.InnerIdx
		*l, *r, *o = conds(in.LConds, lcols[0]), conds(in.RConds, rcols[0]), conds(in.OConds, lcols[0])
		*lk, *rk = lcols[:in.NKeys], rcols[:in.NKeys]
	}
	if in.Merge {
		mj := core.PhysicalMergeJoin{}.Init(sctx, stats, 0)
		setBase(&mj.JoinType, &mj.InnerChildIdx, &mj.LeftConditions, &mj.RightConditions, &mj.OtherConditions,
			&mj.LeftJoinKeys, &mj.RightJoinKeys)
		mj.SetChildren(left, right)
		mj.SetSchema(schema)
		root = mj
	} else {
		hj := core.PhysicalHashJoin{Concurrency: in.Conc, UseOuterToBuild: in.OuterBuild}.Init(sctx, stats, 0)
		setBase(&hj.JoinType, &hj.InnerChildIdx, &hj.LeftConditions, &hj.RightConditions, &hj.OtherConditions,
			&hj.LeftJoinKeys, &hj.RightJoinKeys)
		hj.SetChildren(left, right)
		hj.SetSchema(schema)
		root = hj
	}

	opt := optimizetrace.NewDefaultPlanCostOption().WithCostFlag(in.Flags)
	taskType := property.TaskType(in.Task)
	cost, err := core.GetPlanCost(root, taskType, opt)
	if err != nil {
		return nil, err
	}
	nodes := []any{}
	cvCollect(root, &nodes)
	for _, f := range cvFactorVars {
		cvSetFactor(sv, f, cvGetFactor(sv, f)*2)
	}
	sv.HashJoinCostFactor *= 2
	sv.MergeJoinCostFactor *= 2
	again, err := core.GetPlanCost(root, taskType, opt)
	if err != nil {
		return nil, err
	}
	return map[string]any{"cost": phF(cost), "nodes": nodes, "again": phF(again)}, nil
}

func cvJoinCases(rng *rand.Rand, add func(src string, in cvJoin)) {
	side := func() cvJoinSide {
		s := cvJoinSide{ScanRows: cvRows(rng), ReaderRows: cvRows(rng), Sort: rng.IntN(3) == 0, SortRows: cvRows(rng)}
		for i := 0; i < 1+rng.IntN(4); i++ {
			s.Cols = append(s.Cols, cvTypes[rng.IntN(len(cvTypes))])
		}
		return s
	}
	for i := 0; i < 600; i++ {
		in := cvJoin{
			Merge:      rng.IntN(3) == 0,
			JoinType:   rng.IntN(7),
			InnerIdx:   rng.IntN(2),
			OuterBuild: rng.IntN(3) == 0,
			Conc:       []uint{1, 5, 8}[rng.IntN(3)],
			Rows:       cvRows(rng),
			Left:       side(),
			Right:      side(),
			Task:       []int{0, 0, 0, 1, 3}[rng.IntN(5)],
			JoinFactor: []string{"1", "1", "0.5", "3"}[rng.IntN(4)],
		}
		n := min(len(in.Left.Cols), len(in.Right.Cols))
		in.NKeys = rng.IntN(n + 1)
		in.LConds = cvExprs(rng, rng.IntN(3))
		in.RConds = cvExprs(rng, rng.IntN(3))
		in.OConds = cvExprs(rng, rng.IntN(3))
		if rng.IntN(3) == 0 {
			in.Flags |= costusage.CostFlagRecalculate
		}
		if rng.IntN(2) == 0 {
			in.Flags |= costusage.CostFlagTrace
		}
		for range cvFactorVars {
			in.Factors = append(in.Factors, []string{"1", "1", "0.5", "2.25"}[rng.IntN(4)])
		}
		add(fmt.Sprintf("rand/join/%d", i), in)
	}
}

package domains

// The "join_resolve" records of domain "postprocess" (tidb-rs VSJ-03,
// specs/D10.3-physical-join/spec.md): PhysicalHashJoin.ResolveIndices(Itself) and
// PhysicalMergeJoin.ResolveIndices on a join built by hand over two PhysicalTableDual
// children (the SQL records of "plan" / "missing" have hash joins only, see fbJoinQueries).
//
//   - "join_resolve": args [ppJoinIn] -> {"err": message} or {"err": null, "l_keys",
//     "r_keys", "l_na", "r_na", "eq", "na_eq", "l_conds", "r_conds", "o_conds", "cols"} (the
//     Index of every column reference, as ppJoinDump).
//
// The children's columns have small UniqueIDs (1..3 left, 11..13 right, repeated: the
// schema [col0, col0, col1] case of the merge join), the output schema is the children's
// columns in order or shuffled (the hash join resolves by marking, the merge join in order),
// UniqueID 1<<20 is a column no child has.

import (
	"fmt"
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/property"
	"github.com/pingcap/tidb/pkg/types"
)

var postprocessJoinGoFuncs = []string{
	"PhysicalHashJoin.ResolveIndices", "PhysicalHashJoin.ResolveIndicesItself", "PhysicalMergeJoin.ResolveIndices",
}

type ppJoinIn struct {
	Merge    bool      `json:"merge"`
	JoinType int       `json:"join_type"`
	Left     []int64   `json:"left"`  // the left child's column UniqueIDs
	Right    []int64   `json:"right"` // the right child's
	Keys     [][]int64 `json:"keys"`  // [[left uid, right uid]]
	NAKeys   [][]int64 `json:"na_keys"`
	LConds   []int64   `json:"l_conds"`
	RConds   []int64   `json:"r_conds"`
	OConds   []int64   `json:"o_conds"`
	Schema   []int64   `json:"schema"` // the join's output columns
}

func ppJoinCol(uid int64) *expression.Column {
	return &expression.Column{UniqueID: uid, ID: uid, RetType: types.NewFieldType(mysql.TypeLonglong)}
}

func ppJoinColsOf(uids []int64) []*expression.Column {
	out := []*expression.Column{}
	for _, u := range uids {
		out = append(out, ppJoinCol(u))
	}
	return out
}

func ppJoinExprs(uids []int64) []expression.Expression {
	out := []expression.Expression{}
	for _, u := range uids {
		out = append(out, ppJoinCol(u))
	}
	return out
}

func ppJoinResolve(in ppJoinIn) (any, error) {
	phMu.Lock()
	defer phMu.Unlock()
	sctx := phSession()
	child := func(uids []int64) base.PhysicalPlan {
		d := core.PhysicalTableDual{}.Init(sctx, &property.StatsInfo{RowCount: 1}, 0)
		d.SetSchema(expression.NewSchema(ppJoinColsOf(uids)...))
		return d
	}
	left, right := child(in.Left), child(in.Right)
	eqs := func(keys [][]int64) []*expression.ScalarFunction {
		out := []*expression.ScalarFunction{}
		for _, k := range keys {
			f := expression.NewFunctionInternal(sctx.GetExprCtx(), ast.EQ, types.NewFieldType(mysql.TypeTiny),
				ppJoinCol(k[0]), ppJoinCol(k[1]))
			out = append(out, f.(*expression.ScalarFunction))
		}
		return out
	}
	lk, rk, lna, rna := []int64{}, []int64{}, []int64{}, []int64{}
	for _, k := range in.Keys {
		lk, rk = append(lk, k[0]), append(rk, k[1])
	}
	for _, k := range in.NAKeys {
		lna, rna = append(lna, k[0]), append(rna, k[1])
	}
	stats := &property.StatsInfo{RowCount: 1}
	var p base.PhysicalPlan
	dump := func(l, r, oth []expression.Expression, lkc, rkc, lnac, rnac []*expression.Column, schema *expression.Schema) map[string]any {
		o := map[string]any{"err": nil}
		ppJoinDump(o, l, r, oth, lkc, rkc, lnac, rnac, schema)
		return o
	}
	var out func() map[string]any
	if in.Merge {
		mj := core.PhysicalMergeJoin{}.Init(sctx, stats, 0)
		mj.JoinType = logicalop.JoinType(in.JoinType)
		mj.LeftJoinKeys, mj.RightJoinKeys = ppJoinColsOf(lk), ppJoinColsOf(rk)
		mj.LeftConditions, mj.RightConditions, mj.OtherConditions = ppJoinExprs(in.LConds), ppJoinExprs(in.RConds), ppJoinExprs(in.OConds)
		mj.SetChildren(left, right)
		mj.SetSchema(expression.NewSchema(ppJoinColsOf(in.Schema)...))
		p = mj
		out = func() map[string]any {
			return dump(mj.LeftConditions, mj.RightConditions, mj.OtherConditions, mj.LeftJoinKeys, mj.RightJoinKeys,
				mj.LeftNAJoinKeys, mj.RightNAJoinKeys, mj.Schema())
		}
	} else {
		hj := core.PhysicalHashJoin{}.Init(sctx, stats, 0)
		hj.JoinType = logicalop.JoinType(in.JoinType)
		hj.EqualConditions, hj.NAEqualConditions = eqs(in.Keys), eqs(in.NAKeys)
		hj.LeftJoinKeys, hj.RightJoinKeys = ppJoinColsOf(lk), ppJoinColsOf(rk)
		hj.LeftNAJoinKeys, hj.RightNAJoinKeys = ppJoinColsOf(lna), ppJoinColsOf(rna)
		hj.LeftConditions, hj.RightConditions, hj.OtherConditions = ppJoinExprs(in.LConds), ppJoinExprs(in.RConds), ppJoinExprs(in.OConds)
		hj.SetChildren(left, right)
		hj.SetSchema(expression.NewSchema(ppJoinColsOf(in.Schema)...))
		p = hj
		out = func() map[string]any {
			o := dump(hj.LeftConditions, hj.RightConditions, hj.OtherConditions, hj.LeftJoinKeys, hj.RightJoinKeys,
				hj.LeftNAJoinKeys, hj.RightNAJoinKeys, hj.Schema())
			o["eq"] = ppIdxs(hj.EqualConditions)
			o["naEq"] = ppIdxs(hj.NAEqualConditions)
			return o
		}
	}
	if err := p.ResolveIndices(); err != nil {
		return map[string]any{"err": vec.GoString(err.Error())}, nil
	}
	return out(), nil
}

func ppJoinResolveCases(rng *rand.Rand, add func(src string, in ppJoinIn)) {
	const miss = 1 << 20
	pick := func(cols []int64) int64 {
		if rng.IntN(25) == 0 {
			return miss
		}
		return cols[rng.IntN(len(cols))]
	}
	for i := 0; i < 600; i++ {
		in := ppJoinIn{Merge: rng.IntN(2) == 0, JoinType: rng.IntN(7)}
		for j := 0; j < 1+rng.IntN(4); j++ {
			in.Left = append(in.Left, int64(1+rng.IntN(3)))
		}
		for j := 0; j < 1+rng.IntN(4); j++ {
			in.Right = append(in.Right, int64(11+rng.IntN(3)))
		}
		for j := 0; j < rng.IntN(3); j++ {
			in.Keys = append(in.Keys, []int64{pick(in.Left), pick(in.Right)})
		}
		if !in.Merge && (in.JoinType == 4 || in.JoinType == 6) && rng.IntN(3) == 0 {
			in.NAKeys = append(in.NAKeys, []int64{pick(in.Left), pick(in.Right)})
		}
		for j := 0; j < rng.IntN(2); j++ {
			in.LConds = append(in.LConds, pick(in.Left))
		}
		for j := 0; j < rng.IntN(2); j++ {
			in.RConds = append(in.RConds, pick(in.Right))
		}
		for j := 0; j < rng.IntN(3); j++ {
			in.OConds = append(in.OConds, pick(append(append([]int64{}, in.Left...), in.Right...)))
		}
		switch in.JoinType {
		case 3, 4: // semi joins: the left columns
			in.Schema = append(in.Schema, in.Left...)
		case 5, 6: // left outer semi joins: the left columns and the match column
			in.Schema = append(append(in.Schema, in.Left...), 99)
		default:
			in.Schema = append(append(in.Schema, in.Left...), in.Right...)
		}
		switch rng.IntN(6) {
		case 0: // shuffled
			rng.Shuffle(len(in.Schema), func(a, b int) { in.Schema[a], in.Schema[b] = in.Schema[b], in.Schema[a] })
		case 1: // a column dropped
			k := rng.IntN(len(in.Schema))
			in.Schema = append(in.Schema[:k:k], in.Schema[k+1:]...)
		case 2: // a column no child has
			in.Schema = append([]int64{miss}, in.Schema...)
		}
		add(fmt.Sprintf("rand/join_resolve/%d", i), in)
	}
}

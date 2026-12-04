package domains

// The "exhaust_join" records of domain "physops" (tidb-rs VSJ-03,
// specs/D10.3-physical-join/spec.md): LogicalJoin.ExhaustPhysicalPlans
// (exhaustPhysicalPlans4LogicalJoin: getHashJoins, GetMergeJoin, the hint and session
// variable filters) of a join over two children.
//
//   - "exhaust_join": args [phJoinIn] -> {"plans": [candidate], "hint": bool, "prefer": the
//     join's PreferJoinType afterwards, "warnings": [msg]}. A join candidate is the
//     candidate of "exhaust" plus "child1" (the second required child property) and its
//     fields (see phJoinCandidate).
//
// The children have no index and no integer primary key (a table path only), so
// tryToGetIndexJoin has no candidate; no index join hint is used (tidb-rs's index join,
// VSJ-05a, is a boundary stub unless it provably has no candidate). MPP is never allowed
// together with two TiFlash children (the MPP hash join is a boundary, DEF.MPP).

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"

	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/property"
	plannerutil "github.com/pingcap/tidb/pkg/planner/util"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/mock"
)

var physopsJoinGoFuncs = []string{
	// (hasMPPJoinHints, isJoinHintSupportedInMPPMode and the Init of the joins run too; they
	// are functions of D09.3 / D09.0, outside the domain's blocks.)
	"LogicalJoin.ExhaustPhysicalPlans", "exhaustPhysicalPlans4LogicalJoin", "getHashJoins", "getHashJoin",
	"shouldSkipHashJoin", "NewPhysicalHashJoin", "GetMergeJoin", "getEnforcedMergeJoin",
	"PhysicalMergeJoin.tryToGetChildReqProp", "PhysicalMergeJoin.initCompareFuncs",
	"findMaxPrefixLen", "moveEqualToOtherConditions", "calcChildExpectedCnt", "checkJoinKeyCollation",
	"getNewJoinKeysByOffsets", "getNewNullEQByOffsets", "hasForceIndexJoinFamilyHint",
	"basePhysicalJoin.GetJoinType", "basePhysicalJoin.getInnerChildIdx", "PhysicalHashJoin.RightIsBuildSide",
}

// phJoinIn is one exhaust_join case.
type phJoinIn struct {
	JoinType  int       `json:"join_type"` // logicalop.JoinType
	Left      string    `json:"left"`      // ds, ds_flash, dual, sel_ds (columns uid 1..3)
	Right     string    `json:"right"`     // the same (columns uid 11..13)
	LRows     string    `json:"l_rows"`
	RRows     string    `json:"r_rows"`
	Rows      string    `json:"rows"`
	Eq        [][]any   `json:"eq"`    // [[left uid, right uid, null_eq]]
	NAEq      [][]int64 `json:"na_eq"` // [[left uid, right uid]]
	LConds    []int64   `json:"l_conds"`
	RConds    []int64   `json:"r_conds"`
	OConds    []int64   `json:"o_conds"`
	LProps    [][]int64 `json:"l_props"`
	RProps    [][]int64 `json:"r_props"`
	Prefer    uint      `json:"prefer"`
	PropTp    int       `json:"prop_tp"`
	PropSort  [][]any   `json:"prop_sort"` // [[uid, desc]]
	PropExp   string    `json:"prop_exp"`
	Reject    bool      `json:"reject"`
	MPPPartTp int       `json:"mpp_part_tp"`
	Enforcer  bool      `json:"enforcer"`
	MPP       bool      `json:"mpp"`
	NoHash    bool      `json:"no_hash"` // tidb_opt_enable_hash_join = OFF
	HashConc  int       `json:"hash_conc"`
}

func phJoinChild(sctx *mock.Context, kind string, base int64, rows string) base.LogicalPlan {
	cols := []*expression.Column{phCol(base+1, 1), phCol(base+2, 2), phCol(base+3, 3)}
	r, _ := strconv.ParseFloat(rows, 64)
	mkDS := func(flash bool) *logicalop.DataSource {
		paths := []*plannerutil.AccessPath{{StoreType: kv.TiKV}}
		if flash {
			paths = append(paths, &plannerutil.AccessPath{StoreType: kv.TiFlash})
		}
		ds := logicalop.DataSource{TableInfo: &model.TableInfo{ID: 100 + base}, PossibleAccessPaths: paths}.Init(sctx, 0)
		ds.SetStats(&property.StatsInfo{RowCount: r})
		return ds
	}
	switch kind {
	case "dual":
		d := logicalop.LogicalTableDual{}.Init(sctx, 0)
		d.SetSchema(expression.NewSchema(cols...))
		d.SetStats(&property.StatsInfo{RowCount: r})
		return d
	case "sel_ds":
		ds := mkDS(false)
		s := logicalop.LogicalSelection{Conditions: []expression.Expression{phCol(base+1, 1)}}.Init(sctx, 0)
		s.SetChildren(ds)
		s.SetStats(&property.StatsInfo{RowCount: r / 2})
		return s
	default:
		return mkDS(kind == "ds_flash")
	}
}

func phJoinEq(sctx *mock.Context, name string, l, r int64) *expression.ScalarFunction {
	f := expression.NewFunctionInternal(sctx.GetExprCtx(), name, types.NewFieldType(mysql.TypeTiny),
		phCol(l, (l-1)%10+1), phCol(r, (r-1)%10+1))
	return f.(*expression.ScalarFunction)
}

func phJoinCols(uids []int64) []expression.Expression {
	out := []expression.Expression{}
	for _, u := range uids {
		out = append(out, phCol(u, (u-1)%10+1))
	}
	return out
}

func phJoinSchema(jt logicalop.JoinType) *expression.Schema {
	cols := []*expression.Column{phCol(1, 1), phCol(2, 2), phCol(3, 3)}
	switch jt {
	case logicalop.SemiJoin, logicalop.AntiSemiJoin:
	case logicalop.LeftOuterSemiJoin, logicalop.AntiLeftOuterSemiJoin:
		cols = append(cols, phCol(99, 0))
	default:
		cols = append(cols, phCol(11, 1), phCol(12, 2), phCol(13, 3))
	}
	return expression.NewSchema(cols...)
}

func phExhaustJoin(in phJoinIn) (any, error) {
	sctx := phSession()
	sv := sctx.GetSessionVars()
	mpp := "OFF"
	if in.MPP {
		mpp = "ON"
	}
	if err := sv.SetSystemVar(variable.TiDBAllowMPPExecution, mpp); err != nil {
		return nil, err
	}
	sv.DisableHashJoin = in.NoHash
	sv.SetHashJoinConcurrency(in.HashConc)
	defer func() {
		sv.DisableHashJoin = false
		sv.SetHashJoinConcurrency(variable.DefTiDBHashJoinConcurrency)
	}()

	left := phJoinChild(sctx, in.Left, 0, in.LRows)
	right := phJoinChild(sctx, in.Right, 10, in.RRows)
	jt := logicalop.JoinType(in.JoinType)
	j := logicalop.LogicalJoin{JoinType: jt, PreferJoinType: in.Prefer}.Init(sctx, 0)
	j.SetChildren(left, right)
	j.SetSchema(phJoinSchema(jt))
	rows, _ := strconv.ParseFloat(in.Rows, 64)
	j.SetStats(&property.StatsInfo{RowCount: rows})
	for _, e := range in.Eq {
		name := ast.EQ
		if e[2].(bool) {
			name = ast.NullEQ
		}
		j.EqualConditions = append(j.EqualConditions, phJoinEq(sctx, name, int64(e[0].(float64)), int64(e[1].(float64))))
	}
	for _, e := range in.NAEq {
		j.NAEQConditions = append(j.NAEQConditions, phJoinEq(sctx, ast.EQ, e[0], e[1]))
	}
	j.LeftConditions = phJoinCols(in.LConds)
	j.RightConditions = phJoinCols(in.RConds)
	j.OtherConditions = phJoinCols(in.OConds)
	for _, ps := range in.LProps {
		cols := []*expression.Column{}
		for _, u := range ps {
			cols = append(cols, phCol(u, (u-1)%10+1))
		}
		j.LeftProperties = append(j.LeftProperties, cols)
	}
	for _, ps := range in.RProps {
		cols := []*expression.Column{}
		for _, u := range ps {
			cols = append(cols, phCol(u, (u-1)%10+1))
		}
		j.RightProperties = append(j.RightProperties, cols)
	}
	propExp, _ := strconv.ParseFloat(in.PropExp, 64)
	prop := &property.PhysicalProperty{TaskTp: property.TaskType(in.PropTp), SortItems: phSortItems(in.PropSort),
		ExpectedCnt: propExp, RejectSort: in.Reject, CanAddEnforcer: in.Enforcer,
		MPPPartitionTp: property.MPPPartitionType(in.MPPPartTp)}
	plans, hint, err := j.ExhaustPhysicalPlans(prop)
	if err != nil {
		return nil, err
	}
	outPlans := []any{}
	for _, p := range plans {
		outPlans = append(outPlans, phJoinCandidate(p))
	}
	warns := []string{}
	for _, w := range sv.StmtCtx.GetWarnings() {
		warns = append(warns, w.Err.Error())
	}
	return map[string]any{"plans": outPlans, "hint": hint, "prefer": j.PreferJoinType, "warnings": warns}, nil
}

func phUIDs(cols []*expression.Column) []any {
	out := []any{}
	for _, c := range cols {
		out = append(out, c.UniqueID)
	}
	return out
}

func phSfArgs(fs []*expression.ScalarFunction) []any {
	out := []any{}
	for _, f := range fs {
		args := []any{f.FuncName.L}
		for _, a := range f.GetArgs() {
			var uid any = nil
			if c, ok := a.(*expression.Column); ok {
				uid = c.UniqueID
			}
			args = append(args, uid)
		}
		out = append(out, args)
	}
	return out
}

// phJoinCandidate is phCandidate plus the join fields.
func phJoinCandidate(p base.PhysicalPlan) any {
	o := phCandidate(p).(map[string]any)
	o["child1"] = phProp(p.GetChildReqProps(1))
	o["schema"] = phSchema(p.Schema())
	base := func(jt logicalop.JoinType, inner int, l, r, oth []expression.Expression, lk, rk, ok, ik, lna, rna []*expression.Column, nulleq []bool, dv int) {
		o["join_type"] = int(jt)
		o["inner"] = inner
		o["l_conds"], o["r_conds"], o["o_conds"] = phExprs(l), phExprs(r), phExprs(oth)
		o["l_keys"], o["r_keys"], o["outer_keys"], o["inner_keys"] = phUIDs(lk), phUIDs(rk), phUIDs(ok), phUIDs(ik)
		o["l_na"], o["r_na"] = phUIDs(lna), phUIDs(rna)
		ne := []any{}
		for _, b := range nulleq {
			ne = append(ne, b)
		}
		o["null_eq"] = ne
		o["n_default"] = dv
	}
	switch x := p.(type) {
	case *core.PhysicalHashJoin:
		base(x.JoinType, x.InnerChildIdx, x.LeftConditions, x.RightConditions, x.OtherConditions, x.LeftJoinKeys,
			x.RightJoinKeys, x.OuterJoinKeys, x.InnerJoinKeys, x.LeftNAJoinKeys, x.RightNAJoinKeys, x.IsNullEQ, len(x.DefaultValues))
		o["conc"] = x.Concurrency
		o["eq"] = phSfArgs(x.EqualConditions)
		o["na_eq"] = phSfArgs(x.NAEqualConditions)
		o["outer_build"] = x.UseOuterToBuild
		o["right_build"] = x.RightIsBuildSide()
		o["store"] = int(cvGetField(x, "storeTp").Uint())
	case *core.PhysicalMergeJoin:
		base(x.JoinType, x.InnerChildIdx, x.LeftConditions, x.RightConditions, x.OtherConditions, x.LeftJoinKeys,
			x.RightJoinKeys, x.OuterJoinKeys, x.InnerJoinKeys, x.LeftNAJoinKeys, x.RightNAJoinKeys, x.IsNullEQ, len(x.DefaultValues))
		o["desc"] = x.Desc
		o["n_cmp"] = len(x.CompareFuncs)
	}
	return o
}

type phJoinCase struct {
	src string
	in  phJoinIn
}

func phExhaustJoinCases(rng *rand.Rand) []phJoinCase {
	out := []phJoinCase{}
	children := []string{"ds", "ds", "ds_flash", "dual", "sel_ds"}
	rowsL := []string{"0", "1", "10", "1000", "100000"}
	exps := []string{"0", "1", "5", "100", phF(math.MaxFloat64)}
	hints := []uint{0, 0, 0, 0, utilhint.PreferHashJoin, utilhint.PreferMergeJoin, utilhint.PreferNoHashJoin,
		utilhint.PreferNoMergeJoin, utilhint.PreferLeftAsHJBuild, utilhint.PreferRightAsHJBuild,
		utilhint.PreferLeftAsHJProbe, utilhint.PreferRightAsHJProbe,
		utilhint.PreferLeftAsHJBuild | utilhint.PreferRightAsHJBuild,
		utilhint.PreferHashJoin | utilhint.PreferMergeJoin, utilhint.PreferShuffleJoin, utilhint.PreferBCJoin,
		utilhint.PreferBCJoin | utilhint.PreferMergeJoin, utilhint.PreferNoHashJoin | utilhint.PreferNoMergeJoin,
		utilhint.PreferHashJoin | utilhint.PreferLeftAsHJBuild, utilhint.PreferMergeJoin | utilhint.PreferRightAsHJProbe}
	for i := 0; i < 1500; i++ {
		jt := []int{0, 0, 0, 1, 2, 3, 4, 5, 6}[rng.IntN(9)]
		c := phJoinIn{
			JoinType: jt,
			Left:     children[rng.IntN(len(children))],
			Right:    children[rng.IntN(len(children))],
			LRows:    rowsL[rng.IntN(len(rowsL))],
			RRows:    rowsL[rng.IntN(len(rowsL))],
			Rows:     rowsL[rng.IntN(len(rowsL))],
			Prefer:   hints[rng.IntN(len(hints))],
			PropTp:   []int{0, 0, 0, 1, 2, 3}[rng.IntN(6)],
			PropExp:  exps[rng.IntN(len(exps))],
			Reject:   rng.IntN(4) == 0,
			Enforcer: rng.IntN(3) == 0,
			MPP:      rng.IntN(3) == 0,
			NoHash:   rng.IntN(8) == 0,
			HashConc: []int{1, 5, 8}[rng.IntN(3)],
		}
		if rng.IntN(10) == 0 {
			c.MPPPartTp = []int{int(property.BroadcastType), int(property.HashType), int(property.AnyType)}[rng.IntN(3)]
		}
		if c.MPP && c.Left == "ds_flash" && c.Right == "ds_flash" {
			c.MPP = false
		}
		// The equal conditions: 0 (CARTESIAN) to 3 pairs.
		ne := []int{0, 1, 1, 1, 2, 2, 3}[rng.IntN(7)]
		for k := 0; k < ne; k++ {
			c.Eq = append(c.Eq, []any{1 + rng.IntN(3), 11 + rng.IntN(3), rng.IntN(8) == 0})
		}
		if (jt == 4 || jt == 6) && rng.IntN(3) == 0 {
			for k := 0; k < 1+rng.IntN(2); k++ {
				c.NAEq = append(c.NAEq, []int64{int64(1 + rng.IntN(3)), int64(11 + rng.IntN(3))})
			}
		}
		for k := 0; k < rng.IntN(2); k++ {
			c.LConds = append(c.LConds, int64(1+rng.IntN(3)))
		}
		for k := 0; k < rng.IntN(2); k++ {
			c.RConds = append(c.RConds, int64(11+rng.IntN(3)))
		}
		for k := 0; k < rng.IntN(2); k++ {
			c.OConds = append(c.OConds, []int64{int64(1 + rng.IntN(3)), int64(11 + rng.IntN(3))}[rng.IntN(2)])
		}
		// The possible properties: the left / right keys of the equal conditions, in order,
		// sometimes a prefix or a random column list.
		if len(c.Eq) > 0 && rng.IntN(5) != 0 {
			lp, rp := []int64{}, []int64{}
			for _, e := range c.Eq {
				lp = append(lp, int64(e[0].(int)))
				rp = append(rp, int64(e[1].(int)))
			}
			c.LProps = append(c.LProps, lp)
			c.RProps = append(c.RProps, rp)
			if len(lp) > 1 && rng.IntN(3) == 0 {
				c.LProps = append(c.LProps, lp[:1])
				c.RProps = append(c.RProps, rp[:1])
			}
		} else if rng.IntN(3) == 0 {
			c.LProps = append(c.LProps, []int64{int64(1 + rng.IntN(3))})
			c.RProps = append(c.RProps, []int64{int64(11 + rng.IntN(3))})
		}
		// The required order: none, the left keys, the right keys or random columns.
		switch rng.IntN(5) {
		case 1:
			desc := rng.IntN(3) == 0
			for _, e := range c.Eq {
				c.PropSort = append(c.PropSort, []any{e[0], desc})
			}
		case 2:
			desc := rng.IntN(3) == 0
			for _, e := range c.Eq {
				c.PropSort = append(c.PropSort, []any{e[1], desc})
			}
		case 3:
			for k := 0; k < 1+rng.IntN(2); k++ {
				c.PropSort = append(c.PropSort, []any{[]int{1, 2, 3, 11, 12, 13}[rng.IntN(6)], rng.IntN(2) == 0})
			}
		}
		out = append(out, phJoinCase{fmt.Sprintf("rand/exhaust_join/%d", i), c})
	}
	return out
}

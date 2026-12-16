package domains

// Domain "funcdep": functional dependency graph (pkg/planner/funcdep/fd_graph.go, D09.13 /
// tidb-rs specs/D09.14-funcdep/spec.md part FD1).
//
// Three operations cover all 37 functions of pkg/planner/funcdep/fd_graph.go:
//   - "fd_script": args [steps] -> runs a script of FDSet mutations and queries and returns the
//     final FDSet snapshot plus query outputs.
//   - "fd_combine": args [kind, lhsSteps, rhsSteps, filterSteps, outerCols, innerCols, opts,
//     afterSteps] -> exercises MakeCartesianProduct, AddFrom, and MakeOuterJoin (Rules #1-#5),
//     followed by optional post-steps (e.g. MakeNotNull / ProjectCols to test ncEdges).
//   - "common_equiv": args [scripts] -> builds N FDSets and returns FindCommonEquivClasses.

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/planner/funcdep"
	"github.com/pingcap/tidb/pkg/util/intset"
)

const funcdepSeed = 20261216

const fdGraphGo = "pkg/planner/funcdep/fd_graph.go"

func init() {
	vec.Register(&vec.Domain{
		Name:     "funcdep",
		Seed:     funcdepSeed,
		Coverage: funcdepCoverage,
		Blocks:   []string{"D09.13", "D09.14", "D09.3", "D09.4", "D09.0", "D10.10"},
		Files:    []string{fdGraphGo},
		Gzip:     true,
		Generate: funcdepGenerate,
		Exec:     funcdepExec,
	})
}

var funcdepCoverage = map[string]vec.Coverage{
	"fd_script": {
		Min: 200,
		GoFuncs: []string{
			fdGraphGo + ":FDSet.ClosureOfStrict",
			fdGraphGo + ":FDSet.closureOfStrict",
			fdGraphGo + ":FDSet.ClosureOfLax",
			fdGraphGo + ":FDSet.closureOfLax",
			fdGraphGo + ":FDSet.closureOfEquivalence",
			fdGraphGo + ":FDSet.InClosure",
			fdGraphGo + ":FDSet.ReduceCols",
			fdGraphGo + ":FDSet.AddStrictFunctionalDependency",
			fdGraphGo + ":FDSet.AddLaxFunctionalDependency",
			fdGraphGo + ":FDSet.AddNCFunctionalDependency",
			fdGraphGo + ":FDSet.addFunctionalDependency",
			fdGraphGo + ":fdEdge.implies",
			fdGraphGo + ":FDSet.addEquivalence",
			fdGraphGo + ":FDSet.AddEquivalence",
			fdGraphGo + ":FDSet.AddEquivalenceUnion",
			fdGraphGo + ":FDSet.AddConstants",
			fdGraphGo + ":fdEdge.removeColumnsFromSide",
			fdGraphGo + ":fdEdge.isConstant",
			fdGraphGo + ":fdEdge.isEquivalence",
			fdGraphGo + ":fdEdge.removeColumnsToSide",
			fdGraphGo + ":FDSet.ConstantCols",
			fdGraphGo + ":FDSet.EquivalenceCols",
			fdGraphGo + ":FDSet.MakeNotNull",
			fdGraphGo + ":FDSet.MakeNullable",
			fdGraphGo + ":FDSet.FindPrimaryKey",
			fdGraphGo + ":FDSet.AllCols",
			fdGraphGo + ":FDSet.MaxOneRow",
			fdGraphGo + ":FDSet.ProjectCols",
			fdGraphGo + ":FDSet.makeEquivMap",
			fdGraphGo + ":FDSet.String",
			fdGraphGo + ":fdEdge.String",
			fdGraphGo + ":FDSet.RegisterUniqueID",
			fdGraphGo + ":FDSet.IsHashCodeRegistered",
		},
	},
	"fd_combine": {
		Min: 150,
		GoFuncs: []string{
			fdGraphGo + ":FDSet.MakeCartesianProduct",
			fdGraphGo + ":FDSet.MakeOuterJoin",
			fdGraphGo + ":FDSet.AddFrom",
		},
	},
	"common_equiv": {
		Min: 80,
		GoFuncs: []string{
			fdGraphGo + ":FindCommonEquivClasses",
		},
	},
	"tables": {Min: 1},
	"extract_fd": {
		Min: 60,
		GoFuncs: []string{
			fdMiscGo + ":ExtractNotNullFromConds",
			fdMiscGo + ":ExtractConstantCols",
			fdMiscGo + ":ExtractEquivalenceCols",
			fdStringerGo + ":FDToString",
			fdStringerGo + ":fdToString",
			fdBasePlanGo + ":BaseLogicalPlan.ExtractFD",
			fdBasePlanGo + ":BaseLogicalPlan.FDs",
			fdBasePlanGo + ":BaseLogicalPlan.SetFDs",
			fdDataSourceGo + ":DataSource.ExtractFD",
			fdSelectionGo + ":LogicalSelection.ExtractFD",
			fdProjectionGo + ":LogicalProjection.ExtractFD",
			fdAggGo + ":LogicalAggregation.ExtractFD",
			fdJoinGo + ":LogicalJoin.ExtractFD",
			fdJoinGo + ":LogicalJoin.ExtractFDForInnerJoin",
			fdJoinGo + ":LogicalJoin.ExtractFDForOuterJoin",
			fdJoinGo + ":LogicalJoin.ExtractFDForSemiJoin",
			fdApplyGo + ":LogicalApply.ExtractFD",
		},
	},
}

type fdStep struct {
	Op     string `json:"op"`
	A      []int  `json:"a,omitempty"`
	B      []int  `json:"b,omitempty"`
	C      []int  `json:"c,omitempty"`
	Strict bool   `json:"strict,omitempty"`
	Equiv  bool   `json:"equiv,omitempty"`
	Hex    string `json:"hex,omitempty"`
	ID     int    `json:"id,omitempty"`
	Flag   bool   `json:"flag,omitempty"`
}

type fdOuterOpts struct {
	SkipFDRule331   bool `json:"skip_fd_rule_331,omitempty"`
	OnlyInnerFilter bool `json:"only_inner_filter,omitempty"`
	InnerIsFalse    bool `json:"inner_is_false,omitempty"`
}

type fdSnapshot struct {
	FD      string   `json:"fd"`
	Const   string   `json:"const"`
	Equivs  []string `json:"equivs"`
	NotNull string   `json:"not_null"`
	AllCols string   `json:"all_cols"`
	PK      string   `json:"pk"`
	GroupBy string   `json:"group_by"`
	HasAgg  bool     `json:"has_agg"`
	Queries []string `json:"queries,omitempty"`
}

func makeIntSet(vals []int) intset.FastIntSet {
	return intset.NewFastIntSet(vals...)
}

func applyFDSteps(s *funcdep.FDSet, steps []fdStep) ([]string, error) {
	var queries []string
	for _, st := range steps {
		switch st.Op {
		case "strict":
			s.AddStrictFunctionalDependency(makeIntSet(st.A), makeIntSet(st.B))
		case "lax":
			s.AddLaxFunctionalDependency(makeIntSet(st.A), makeIntSet(st.B))
		case "nc":
			s.AddNCFunctionalDependency(makeIntSet(st.A), makeIntSet(st.B), makeIntSet(st.C), st.Strict, st.Equiv)
		case "equiv":
			s.AddEquivalence(makeIntSet(st.A), makeIntSet(st.B))
		case "equiv_union":
			s.AddEquivalenceUnion(makeIntSet(st.A))
		case "const":
			s.AddConstants(makeIntSet(st.A))
		case "not_null":
			s.MakeNotNull(makeIntSet(st.A))
		case "nullable":
			s.MakeNullable(makeIntSet(st.A))
		case "project":
			s.ProjectCols(makeIntSet(st.A))
		case "max_one_row":
			s.MaxOneRow(makeIntSet(st.A))
		case "register":
			raw, err := hex.DecodeString(st.Hex)
			if err != nil {
				return nil, fmt.Errorf("bad hex %q: %w", st.Hex, err)
			}
			s.RegisterUniqueID(string(raw), st.ID)
		case "set_meta":
			s.GroupByCols = makeIntSet(st.A)
			s.HasAggBuilt = st.Flag
		case "closure_strict":
			queries = append(queries, s.ClosureOfStrict(makeIntSet(st.A)).String())
		case "closure_lax":
			queries = append(queries, s.ClosureOfLax(makeIntSet(st.A)).String())
		case "in_closure":
			queries = append(queries, strconv.FormatBool(s.InClosure(makeIntSet(st.A), makeIntSet(st.B))))
		case "reduce":
			queries = append(queries, s.ReduceCols(makeIntSet(st.A)).String())
		case "lookup":
			raw, err := hex.DecodeString(st.Hex)
			if err != nil {
				return nil, fmt.Errorf("bad hex %q: %w", st.Hex, err)
			}
			id, ok := s.IsHashCodeRegistered(string(raw))
			queries = append(queries, fmt.Sprintf("%d:%t", id, ok))
		default:
			return nil, fmt.Errorf("unknown fdStep op %q", st.Op)
		}
	}
	return queries, nil
}

func snapshotFD(s *funcdep.FDSet, queries []string) fdSnapshot {
	eqPtrs := s.EquivalenceCols()
	equivs := make([]string, len(eqPtrs))
	for i, eq := range eqPtrs {
		equivs[i] = eq.String()
	}
	pkStr := ""
	if pk, ok := s.FindPrimaryKey(); ok {
		pkStr = pk.String()
	}
	return fdSnapshot{
		FD:      s.String(),
		Const:   s.ConstantCols().String(),
		Equivs:  equivs,
		NotNull: s.NotNullCols.String(),
		AllCols: s.AllCols().String(),
		PK:      pkStr,
		GroupBy: s.GroupByCols.String(),
		HasAgg:  s.HasAggBuilt,
		Queries: queries,
	}
}

func newFDSet() *funcdep.FDSet {
	return &funcdep.FDSet{HashCodeToUniqueID: make(map[string]int)}
}

func funcdepExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "fd_script":
		var steps []fdStep
		if err := json.Unmarshal(args[0], &steps); err != nil {
			return nil, err
		}
		s := newFDSet()
		queries, err := applyFDSteps(s, steps)
		if err != nil {
			return nil, err
		}
		return snapshotFD(s, queries), nil

	case "fd_combine":
		var kind string
		var lhsSteps, rhsSteps, filterSteps, afterSteps []fdStep
		var outerCols, innerCols []int
		var opts fdOuterOpts
		if err := json.Unmarshal(args[0], &kind); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(args[1], &lhsSteps); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(args[2], &rhsSteps); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(args[3], &filterSteps); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(args[4], &outerCols); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(args[5], &innerCols); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(args[6], &opts); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(args[7], &afterSteps); err != nil {
			return nil, err
		}
		lhs := newFDSet()
		if _, err := applyFDSteps(lhs, lhsSteps); err != nil {
			return nil, err
		}
		rhs := newFDSet()
		if _, err := applyFDSteps(rhs, rhsSteps); err != nil {
			return nil, err
		}
		switch kind {
		case "cartesian":
			lhs.MakeCartesianProduct(rhs)
		case "add_from":
			lhs.AddFrom(rhs)
		case "outer_join":
			filter := newFDSet()
			if _, err := applyFDSteps(filter, filterSteps); err != nil {
				return nil, err
			}
			lhs.MakeOuterJoin(rhs, filter, makeIntSet(outerCols), makeIntSet(innerCols), &funcdep.ArgOpts{
				SkipFDRule331:   opts.SkipFDRule331,
				OnlyInnerFilter: opts.OnlyInnerFilter,
				InnerIsFalse:    opts.InnerIsFalse,
			})
		default:
			return nil, fmt.Errorf("unknown fd_combine kind %q", kind)
		}
		queries, err := applyFDSteps(lhs, afterSteps)
		if err != nil {
			return nil, err
		}
		return snapshotFD(lhs, queries), nil

	case "common_equiv":
		var scripts [][]fdStep
		if err := json.Unmarshal(args[0], &scripts); err != nil {
			return nil, err
		}
		sets := make([]*funcdep.FDSet, len(scripts))
		for i, sc := range scripts {
			s := newFDSet()
			if _, err := applyFDSteps(s, sc); err != nil {
				return nil, err
			}
			sets[i] = s
		}
		common := funcdep.FindCommonEquivClasses(sets)
		out := make([]string, len(common))
		for i, c := range common {
			out[i] = c.String()
		}
		return out, nil

	case "tables":
		return fdExecTables(args)

	case "extract_fd":
		return fdExecExtract(args)

	default:
		return nil, fmt.Errorf("unknown funcdep op %q", op)
	}
}

func randColSet(rng *rand.Rand, minCol, maxCol, maxLen int) []int {
	n := 1 + rng.IntN(maxLen)
	out := make([]int, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, minCol+rng.IntN(maxCol-minCol+1))
	}
	return out
}

func randHexKey(rng *rand.Rand) string {
	keys := []string{"", "0102", "ff00aa", "deadbeef", "616263"}
	return keys[rng.IntN(len(keys))]
}

func randFDSteps(rng *rand.Rand, minCol, maxCol, count int, allowProject bool) []fdStep {
	steps := make([]fdStep, 0, count)
	for i := 0; i < count; i++ {
		r := rng.IntN(12)
		switch r {
		case 0, 1:
			steps = append(steps, fdStep{Op: "strict", A: randColSet(rng, minCol, maxCol, 2), B: randColSet(rng, minCol, maxCol, 3)})
		case 2, 3:
			steps = append(steps, fdStep{Op: "lax", A: randColSet(rng, minCol, maxCol, 2), B: randColSet(rng, minCol, maxCol, 3)})
		case 4:
			steps = append(steps, fdStep{Op: "equiv", A: randColSet(rng, minCol, maxCol, 2), B: randColSet(rng, minCol, maxCol, 2)})
		case 5:
			steps = append(steps, fdStep{Op: "equiv_union", A: randColSet(rng, minCol, maxCol, 3)})
		case 6:
			steps = append(steps, fdStep{Op: "const", A: randColSet(rng, minCol, maxCol, 2)})
		case 7:
			steps = append(steps, fdStep{Op: "not_null", A: randColSet(rng, minCol, maxCol, 2)})
		case 8:
			steps = append(steps, fdStep{Op: "nullable", A: randColSet(rng, minCol, maxCol, 2)})
		case 9:
			if rng.IntN(2) == 0 {
				steps = append(steps, fdStep{Op: "nc", A: []int{}, B: randColSet(rng, minCol, maxCol, 2), C: randColSet(rng, minCol, maxCol, 2), Strict: true, Equiv: false})
			} else {
				steps = append(steps, fdStep{Op: "nc", A: randColSet(rng, minCol, maxCol, 2), B: randColSet(rng, minCol, maxCol, 2), C: randColSet(rng, minCol, maxCol, 2), Strict: true, Equiv: true})
			}
		case 10:
			steps = append(steps, fdStep{Op: "register", Hex: randHexKey(rng), ID: minCol + rng.IntN(20)})
		case 11:
			if allowProject && rng.IntN(2) == 0 {
				steps = append(steps, fdStep{Op: "project", A: randColSet(rng, minCol, maxCol, 4)})
			} else {
				steps = append(steps, fdStep{Op: "set_meta", A: randColSet(rng, minCol, maxCol, 2), Flag: rng.IntN(2) == 0})
			}
		}
	}
	return steps
}

func funcdepGenerate(g *vec.Gen, rng *rand.Rand) {
	// 1. Handcrafted targeted scripts (edge cases, fd_graph_test scenarios, #1156 quirks).
	handScripts := []struct {
		src   string
		steps []fdStep
	}{
		{
			src: "sys/empty",
			steps: []fdStep{
				{Op: "closure_strict", A: []int{1}},
				{Op: "closure_lax", A: []int{1}},
				{Op: "in_closure", A: []int{1}, B: []int{1}},
				{Op: "in_closure", A: []int{1}, B: []int{2}},
				{Op: "reduce", A: []int{1, 2}},
				{Op: "lookup", Hex: "deadbeef"},
			},
		},
		{
			src: "sys/lax_into_strict_merge",
			steps: []fdStep{
				{Op: "strict", A: []int{1}, B: []int{2}},
				{Op: "lax", A: []int{1}, B: []int{3}},
				{Op: "closure_strict", A: []int{1}},
				{Op: "closure_lax", A: []int{1}},
			},
		},
		{
			src: "TestFDSet_LaxImplies",
			steps: []fdStep{
				{Op: "lax", A: []int{1}, B: []int{2, 3}},
				{Op: "lax", A: []int{1}, B: []int{2}},
				{Op: "lax", A: []int{1, 2}, B: []int{2, 3}},
				{Op: "closure_lax", A: []int{1}},
				{Op: "not_null", A: []int{1}},
				{Op: "closure_strict", A: []int{1}},
			},
		},
		{
			src: "TestFDSet_AddEquivalence",
			steps: []fdStep{
				{Op: "equiv", A: []int{1}, B: []int{2}},
				{Op: "equiv", A: []int{3}, B: []int{4}},
				{Op: "const", A: []int{4, 5}},
				{Op: "strict", A: []int{2, 3}, B: []int{5, 6}},
				{Op: "equiv", A: []int{2}, B: []int{3}},
				{Op: "not_null", A: []int{1}},
				{Op: "nullable", A: []int{2}},
				{Op: "closure_strict", A: []int{}},
			},
		},
		{
			src: "sys/project_cols_nc_edges",
			steps: []fdStep{
				{Op: "strict", A: []int{1}, B: []int{2}},
				{Op: "strict", A: []int{2}, B: []int{3}},
				{Op: "equiv", A: []int{1}, B: []int{4}},
				{Op: "lax", A: []int{4}, B: []int{5, 6}},
				{Op: "not_null", A: []int{5}},
				{Op: "nc", A: []int{}, B: []int{6}, C: []int{7}, Strict: true, Equiv: false},
				{Op: "nc", A: []int{4}, B: []int{6}, C: []int{6}, Strict: true, Equiv: true},
				{Op: "project", A: []int{3, 4, 6}},
				{Op: "closure_strict", A: []int{4}},
				{Op: "not_null", A: []int{6}},
				{Op: "not_null", A: []int{7}},
			},
		},
		{
			src: "sys/max_one_row",
			steps: []fdStep{
				{Op: "strict", A: []int{1}, B: []int{2, 3}},
				{Op: "equiv", A: []int{1}, B: []int{2}},
				{Op: "equiv", A: []int{4}, B: []int{5}},
				{Op: "max_one_row", A: []int{1, 2, 3}},
				{Op: "closure_strict", A: []int{}},
			},
		},
		{
			src: "sys/register_and_sparse",
			steps: []fdStep{
				{Op: "register", Hex: "", ID: 1},
				{Op: "register", Hex: "ff00fe", ID: 70},
				{Op: "register", Hex: "ff00fe", ID: 99},
				{Op: "lookup", Hex: ""},
				{Op: "lookup", Hex: "ff00fe"},
				{Op: "strict", A: []int{70}, B: []int{71, 130}},
				{Op: "reduce", A: []int{70, 71, 130}},
			},
		},
		// Kills MakeNotNull lax-upgrade restart mutant (`i = 0` vs `i += 1`).
		{
			src: "sys/not_null_restart",
			steps: []fdStep{
				{Op: "strict", A: []int{1, 2}, B: []int{3}},
				{Op: "lax", A: []int{1}, B: []int{3}},
				{Op: "lax", A: []int{5}, B: []int{6}},
				{Op: "not_null", A: []int{1, 5}},
			},
		},
		// Kills ProjectCols lax decomposition with NOT NULL dropped `to` column mutant.
		{
			src: "sys/project_lax_not_null",
			steps: []fdStep{
				{Op: "lax", A: []int{1}, B: []int{2, 3}},
				{Op: "not_null", A: []int{3}},
				{Op: "project", A: []int{1, 2}},
			},
		},
		// Kills MaxOneRow empty-cols guard mutant.
		{
			src: "sys/max_one_row_empty",
			steps: []fdStep{
				{Op: "strict", A: []int{1}, B: []int{2}},
				{Op: "equiv", A: []int{3}, B: []int{4}},
				{Op: "max_one_row", A: []int{}},
			},
		},
	}
	for _, sc := range handScripts {
		g.Add(sc.src, "fd_script", sc.steps)
	}

	// 2. Randomized fd_script cases (>= 210 total).
	for i := 0; i < 210; i++ {
		maxCol := 8
		if i%5 == 0 {
			maxCol = 75 // exercise FastIntSet Sparse (> 64)
		}
		steps := randFDSteps(rng, 1, maxCol, 4+rng.IntN(8), true)
		if i%7 == 0 {
			steps = append(steps, fdStep{Op: "max_one_row", A: randColSet(rng, 1, maxCol, 4)})
		}
		steps = append(steps,
			fdStep{Op: "closure_strict", A: randColSet(rng, 1, maxCol, 2)},
			fdStep{Op: "closure_lax", A: randColSet(rng, 1, maxCol, 2)},
			fdStep{Op: "in_closure", A: randColSet(rng, 1, maxCol, 2), B: randColSet(rng, 1, maxCol, 2)},
			fdStep{Op: "reduce", A: randColSet(rng, 1, maxCol, 3)},
			fdStep{Op: "lookup", Hex: randHexKey(rng)},
		)
		g.Add("rand/fd_script", "fd_script", steps)
	}

	// 3. Handcrafted & randomized fd_combine cases (cartesian, add_from, outer_join Rules #1-#5).
	g.Add("sys/outer_join_nc_activation", "fd_combine", "outer_join",
		[]fdStep{{Op: "strict", A: []int{1}, B: []int{2}}, {Op: "not_null", A: []int{1}}, {Op: "register", Hex: "0102", ID: 10}},
		[]fdStep{{Op: "strict", A: []int{3}, B: []int{4}}, {Op: "register", Hex: "0102", ID: 20}, {Op: "set_meta", A: []int{3}, Flag: true}},
		[]fdStep{{Op: "equiv", A: []int{2}, B: []int{3}}, {Op: "const", A: []int{4}}},
		[]int{1, 2}, []int{3, 4},
		fdOuterOpts{},
		[]fdStep{{Op: "not_null", A: []int{3}}, {Op: "closure_strict", A: []int{1}}, {Op: "lookup", Hex: "0102"}},
	)
	g.Add("sys/outer_join_rule5_equiv_drop", "fd_combine", "outer_join",
		[]fdStep{{Op: "strict", A: []int{1}, B: []int{2}}, {Op: "not_null", A: []int{1}}},
		[]fdStep{{Op: "strict", A: []int{3}, B: []int{4}}},
		[]fdStep{{Op: "equiv", A: []int{3}, B: []int{4}}},
		[]int{1, 2}, []int{3, 4},
		fdOuterOpts{SkipFDRule331: true, OnlyInnerFilter: true, InnerIsFalse: false},
		[]fdStep{{Op: "closure_strict", A: []int{1, 3}}},
	)
	g.Add("sys/outer_join_rule5_inner_false", "fd_combine", "outer_join",
		[]fdStep{{Op: "strict", A: []int{1}, B: []int{2}}, {Op: "not_null", A: []int{1}}},
		[]fdStep{{Op: "strict", A: []int{3}, B: []int{4}}},
		[]fdStep{},
		[]int{1, 2}, []int{3, 4},
		fdOuterOpts{SkipFDRule331: true, OnlyInnerFilter: true, InnerIsFalse: true},
		[]fdStep{{Op: "closure_strict", A: []int{1}}},
	)
	g.Add("sys/add_from_hash_collision", "fd_combine", "add_from",
		[]fdStep{{Op: "strict", A: []int{1}, B: []int{2}}, {Op: "register", Hex: "0102", ID: 10}, {Op: "set_meta", A: []int{1}, Flag: true}},
		[]fdStep{{Op: "strict", A: []int{2}, B: []int{3}}, {Op: "register", Hex: "0102", ID: 20}, {Op: "set_meta", A: []int{2}, Flag: false}},
		[]fdStep{}, []int{}, []int{}, fdOuterOpts{},
		[]fdStep{{Op: "lookup", Hex: "0102"}, {Op: "closure_strict", A: []int{1}}},
	)

	kinds := []string{"cartesian", "add_from", "outer_join"}
	for i := 0; i < 160; i++ {
		kind := kinds[i%len(kinds)]
		lhs := randFDSteps(rng, 1, 4, 3+rng.IntN(4), false)
		rhs := randFDSteps(rng, 5, 8, 3+rng.IntN(4), false)
		var filter []fdStep
		var opts fdOuterOpts
		if kind == "outer_join" {
			filter = randFDSteps(rng, 1, 8, 1+rng.IntN(4), false)
			opts = fdOuterOpts{
				SkipFDRule331:   rng.IntN(2) == 0,
				OnlyInnerFilter: rng.IntN(4) == 0,
				InnerIsFalse:    rng.IntN(5) == 0,
			}
		}
		after := []fdStep{
			{Op: "not_null", A: randColSet(rng, 5, 8, 2)},
			{Op: "project", A: randColSet(rng, 1, 8, 5)},
			{Op: "closure_strict", A: randColSet(rng, 1, 8, 2)},
			{Op: "closure_lax", A: randColSet(rng, 1, 8, 2)},
			{Op: "lookup", Hex: randHexKey(rng)},
		}
		g.Add("rand/fd_combine", "fd_combine", kind, lhs, rhs, filter, []int{1, 2, 3, 4}, []int{5, 6, 7, 8}, opts, after)
	}
	// Sparse (> 64) fd_combine batch exercising FastIntSet large-bit storage across joins/AddFrom.
	for i := 0; i < 24; i++ {
		kind := kinds[i%len(kinds)]
		lhs := randFDSteps(rng, 65, 70, 3+rng.IntN(4), false)
		rhs := randFDSteps(rng, 71, 76, 3+rng.IntN(4), false)
		var filter []fdStep
		var opts fdOuterOpts
		if kind == "outer_join" {
			filter = randFDSteps(rng, 65, 76, 1+rng.IntN(4), false)
			opts = fdOuterOpts{
				SkipFDRule331:   rng.IntN(2) == 0,
				OnlyInnerFilter: rng.IntN(4) == 0,
				InnerIsFalse:    rng.IntN(5) == 0,
			}
		}
		after := []fdStep{
			{Op: "not_null", A: randColSet(rng, 71, 76, 2)},
			{Op: "project", A: randColSet(rng, 65, 76, 5)},
			{Op: "closure_strict", A: randColSet(rng, 65, 76, 2)},
			{Op: "closure_lax", A: randColSet(rng, 65, 76, 2)},
		}
		g.Add("rand/fd_combine_sparse", "fd_combine", kind, lhs, rhs, filter, []int{65, 66, 67, 68, 69, 70}, []int{71, 72, 73, 74, 75, 76}, opts, after)
	}

	// 4. common_equiv cases (>= 80).
	g.Add("sys/common_equiv_empty", "common_equiv", [][]fdStep{})
	g.Add("TestFindCommonEquivClasses", "common_equiv", [][]fdStep{
		{{Op: "equiv_union", A: []int{1, 2}}, {Op: "equiv_union", A: []int{3, 4}}},
		{{Op: "equiv_union", A: []int{1}}, {Op: "equiv_union", A: []int{3, 4}}},
	})
	g.Add("sys/common_equiv_three", "common_equiv", [][]fdStep{
		{{Op: "equiv_union", A: []int{1, 2, 3}}, {Op: "equiv_union", A: []int{4, 5}}},
		{{Op: "equiv_union", A: []int{2, 3, 4}}},
		{{Op: "equiv_union", A: []int{1, 2, 3, 4}}},
	})
	for i := 0; i < 85; i++ {
		nSets := 1 + rng.IntN(4)
		scripts := make([][]fdStep, nSets)
		for j := 0; j < nSets; j++ {
			nEq := 1 + rng.IntN(3)
			sc := make([]fdStep, 0, nEq)
			for k := 0; k < nEq; k++ {
				sc = append(sc, fdStep{Op: "equiv_union", A: randColSet(rng, 1, 6, 3)})
			}
			scripts[j] = sc
		}
		g.Add("rand/common_equiv", "common_equiv", scripts)
	}

	// 5. FD2 ExtractFD + FDToString cases.
	funcdepGenerateExtract(g)
}

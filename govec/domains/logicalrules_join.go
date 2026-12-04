package domains

// The "join" records of domain "logicalrules": the logical rules over LogicalJoin (the logical
// join methods of the join builder, tidb-rs VSJ-01, specs/D09.3-join-build §10): predicate push
// down through a join (LogicalJoin.PredicatePushDown: simplifyOuterJoin, outerJoinPropConst,
// DeriveOtherConditions, updateEQCond, SemiJoinRewrite; constraint.DeleteTrueExprsBySchema),
// constant propagation across a join (LogicalJoin.ConstantPropagation), the outer to inner
// join conversion (ConvertOuterToInnerJoin), column pruning (LogicalJoin.PruneColumns) and
// TopN / Limit push down (LogicalJoin.PushDownTopN).
//
// Each record builds the query in Go TiDB v8.5.8 as domain "joinreorder" does (preprocess,
// hint handler, plan builder; a mock domain without a statistics handle), runs the `pre`
// rules without a tracer (only Go runs them: "decorrelate" turns the Apply of an uncorrelated
// subquery into a semi join), records the input plan, then runs `rules` in order with the
// optimizer tracer on and records the plan and the trace after each rule.
//
// Record:
//   - "join": args [ddls, sql, pre, rules, opts] (rules from lrJoinRules; opts is lrJoinOpts, read
//     by the plan builder only) ->
//     {"in": plan (full), "plan_id", "col_id", "vars": {"naaj": tidb_enable_null_aware_anti_join,
//     "semi_join_rewrite": tidb_opt_enable_semi_join_rewrite}, "steps": [{"rule": name,
//     "plan": plan (light), "trace": [[id, tp, action, reason]]}], "w": [[level, msg]]}
//     (or {"err": msg} / {"unsupported": tp} / {"panic": msg} at the top, or "err" /
//     "unsupported" / "panic" in a step). Plans are domain "joinreorder"'s jrDump (full and
//     light forms, "rows" in the light form); a column of the input plan carries "in_operand":
//     true when Column.InOperand is set (the columns of a `[not] in (subq)` condition, lrFull).

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/planner/util/optimizetrace"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/tracing"
)

func init() {
	logicalrulesCoverage["join"] = vec.Coverage{Min: 600, GoFuncs: []string{
		// D09.3: the logical join methods of the join builder (part B).
		"pkg/planner/core/operator/logicalop/logical_join.go:DeriveOtherConditions",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.ExtractUsedCols",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.SemiJoinRewrite",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.getProj",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.outerJoinPropConst",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.updateEQCond",
		"pkg/planner/core/operator/logicalop/logical_join.go:addCandidateSelection",
		"pkg/planner/core/operator/logicalop/logical_join.go:appendTopNPushDownJoinTraceStep",
		"pkg/planner/core/operator/logicalop/logical_join.go:deriveNotNullExpr",
		"pkg/planner/core/operator/logicalop/logical_join.go:mergeOnClausePredicates",
		"pkg/planner/core/operator/logicalop/logical_join.go:simplifyOuterJoin",
		// D09.3 part A helpers only reached from the join's predicate push down and constant
		// propagation.
		"pkg/planner/core/operator/logicalop/logical_join.go:AppendAddSelectionTraceStep",
		"pkg/planner/core/operator/logicalop/logical_join.go:Conds2TableDual",
		// D09.7: column pruning of a join.
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.PruneColumns",
		// D09.8: predicate push down, constant propagation, outer to inner join.
		"pkg/planner/core/constraint/exprs.go:DeleteTrueExprsBySchema",
		"pkg/planner/core/constraint/exprs.go:isNullWithNotNullColumn",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.ConstantPropagation",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.ConvertOuterToInnerJoin",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.PredicatePushDown",
		"pkg/planner/core/rule_outer_to_inner_join.go:ConvertOuterToInnerJoin.Name",
		"pkg/planner/core/rule_outer_to_inner_join.go:ConvertOuterToInnerJoin.Optimize",
		// D09.11: TopN / Limit push down through a join.
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.PushDownTopN",
		"pkg/planner/core/operator/logicalop/logical_join.go:LogicalJoin.pushDownTopNToChild",
	}}
}

// lrJoinOpts: the session variables the plan builder reads.
type lrJoinOpts struct {
	InToJoinAgg bool `json:"in_to_join_agg"` // tidb_opt_insubq_to_join_and_agg
}

// lrJoinDefault: the v8.5.8 default.
var lrJoinDefault = lrJoinOpts{InToJoinAgg: true}

// lrJoinRules: the rules of the "join" records, by the name the record lists ("decorrelate"
// only as a pre rule).
var lrJoinRules = map[string]base.LogicalOptRule{
	"decorrelate":              &core.DecorrelateSolver{},
	"column_prune":             &core.ColumnPruner{},
	"build_keys":               &rule.BuildKeySolver{},
	"aggregation_eliminate":    &core.AggregationEliminator{},
	"projection_eliminate":     &core.ProjectionEliminator{},
	"constant_propagation":     &rule.ConstantPropagationSolver{},
	"convert_outer_to_inner":   &core.ConvertOuterToInnerJoin{},
	"predicate_push_down":      &core.PPDSolver{},
	"predicate_simplification": &core.PredicateSimplification{},
	"topn_push_down":           &core.PushDownTopNOptimizer{},
}

// lrJoinAll: the rules in optRuleList order (optimizer.go), column pruning again at the end.
var lrJoinAll = []string{"column_prune", "build_keys", "aggregation_eliminate", "projection_eliminate",
	"constant_propagation", "convert_outer_to_inner", "predicate_push_down", "predicate_simplification",
	"topn_push_down", "column_prune"}

// lrJoinSingle: the rules a record may run alone.
var lrJoinSingle = []string{"column_prune", "constant_propagation", "convert_outer_to_inner",
	"predicate_push_down", "topn_push_down"}

func lrJoinExec(p []json.RawMessage) (out any, err error) {
	jrMu.Lock()
	defer jrMu.Unlock()
	lrMu.Lock()
	defer lrMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)
	lrFullInOperand = true
	defer func() { lrFullInOperand = false }()
	sctx, restore := fbSession()
	defer restore()
	vars := sctx.GetSessionVars()
	opts := arg[lrJoinOpts](p, 4)
	prevInToJoinAgg := vars.GetAllowInSubqToJoinAndAgg()
	vars.SetAllowInSubqToJoinAndAgg(opts.InToJoinAgg)
	defer vars.SetAllowInSubqToJoinAndAgg(prevInToJoinAgg)
	defer func() {
		if r := recover(); r != nil {
			out, err = map[string]any{"panic": vec.GoString(fmt.Sprint(r))}, nil
		}
	}()
	lp, err := jrBuild(sctx, arg[[]string](p, 0), arg[string](p, 1))
	if err != nil {
		return map[string]any{"err": vec.GoString(err.Error())}, nil
	}
	preOpt := optimizetrace.DefaultLogicalOptimizeOption()
	for _, name := range arg[[]string](p, 2) {
		r := lrJoinRules[name]
		if r == nil {
			return nil, fmt.Errorf("logicalrules: unknown join pre rule %s", name)
		}
		lp, _, err = r.Optimize(context.Background(), lp, preOpt)
		if err != nil {
			return map[string]any{"err": vec.GoString(err.Error())}, nil
		}
	}
	if s := jrSupported(lp); s != "" {
		return map[string]any{"unsupported": s}, nil
	}
	res := map[string]any{
		"in":      jrDump(sctx, lp, true, jrHints{}),
		"plan_id": vars.PlanID.Load(),
		"col_id":  vars.PlanColumnID.Load(),
		"vars":    map[string]any{"naaj": vars.OptimizerEnableNAAJ, "semi_join_rewrite": vars.EnableSemiJoinRewrite},
	}
	warnsBefore := len(vars.StmtCtx.GetWarnings())
	tracer := &tracing.LogicalOptimizeTracer{}
	opt := optimizetrace.DefaultLogicalOptimizeOption().WithEnableOptimizeTracer(tracer)
	steps := []any{}
	for i, name := range arg[[]string](p, 3) {
		r := lrJoinRules[name]
		if r == nil || name == "decorrelate" {
			return nil, fmt.Errorf("logicalrules: unknown join rule %s", name)
		}
		rname := r.Name()
		opt.AppendBeforeRuleOptimize(i, rname, func() *tracing.PlanTrace { return &tracing.PlanTrace{} })
		panicked := false
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					steps = append(steps, map[string]any{"rule": rname, "panic": vec.GoString(fmt.Sprint(rec))})
					panicked = true
				}
			}()
			lp, _, err = r.Optimize(context.Background(), lp, opt)
		}()
		if panicked {
			break
		}
		if err != nil {
			steps = append(steps, map[string]any{"rule": rname, "err": vec.GoString(err.Error())})
			break
		}
		trace := []any{}
		for _, s := range tracer.Steps[len(tracer.Steps)-1].Steps {
			trace = append(trace, []any{s.ID, s.TP, vec.GoString(s.Action), vec.GoString(s.Reason)})
		}
		if s := jrSupported(lp); s != "" {
			steps = append(steps, map[string]any{"rule": rname, "unsupported": s, "trace": trace})
			break
		}
		steps = append(steps, map[string]any{"rule": rname, "plan": jrDump(sctx, lp, false, jrHints{}), "trace": trace})
	}
	res["steps"] = steps
	warns := []any{}
	for _, w := range vars.StmtCtx.GetWarnings()[warnsBefore:] {
		warns = append(warns, []any{w.Level, vec.GoString(w.Err.Error())})
	}
	res["w"] = warns
	return res, nil
}

// ---------------------------------------------------------------- generate

var lrJoinRejected int

func lrJoinAdd(g *vec.Gen, src, sql string, pre, rules []string, opts lrJoinOpts) bool {
	if pre == nil {
		pre = []string{}
	}
	g.Add(src, "join", jrDDLs, sql, pre, rules, opts)
	out, _ := lrJoinExec(g.Calls[len(g.Calls)-1].Args)
	m := out.(map[string]any)
	_, e := m["err"]
	_, u := m["unsupported"]
	_, pn := m["panic"]
	if !e && !u && !pn {
		lrJoinRejected = 0
		return true
	}
	g.Calls = g.Calls[:len(g.Calls)-1]
	if lrJoinRejected++; lrJoinRejected > 200 {
		panic(fmt.Sprintf("logicalrules: every join query rejected: %s %v", sql, m))
	}
	return false
}

// lrJoinFixed: hand-picked join shapes over jrDDLs (t1..t8: a INT NOT NULL primary key, b, c
// (unique), d nullable; tn: every column nullable, no key).
var lrJoinFixed = []string{
	// predicate push down into both sides, equal conditions
	"SELECT t1.a, t2.b FROM t1 JOIN t2 ON t1.a = t2.a WHERE t1.b > 1",
	"SELECT * FROM t1, t2 WHERE t1.a = t2.a AND t1.b = 3 AND t2.c < 4",
	"SELECT * FROM t1, t2 WHERE t1.b < t2.b",
	"SELECT * FROM t1 JOIN t2 ON t1.b = t2.b AND t1.c + 1 = t2.c",
	"SELECT * FROM t1 JOIN t2 ON t1.a = t2.a WHERE 1 = 0",
	"SELECT * FROM t1 JOIN t2 ON t1.a = t2.a WHERE NULL",
	"SELECT * FROM t1 JOIN t2 ON t1.a = t2.a WHERE t1.b = 1 OR t2.b = 2",
	"SELECT * FROM t1 JOIN t2 ON t1.a = t2.a WHERE (t1.b = 1 AND t2.c = 1) OR (t1.b = 2 AND t2.c = 2)",
	"SELECT * FROM t1 JOIN t2 ON t1.b = t2.b WHERE t1.a IS NOT NULL AND t2.b IS NOT NULL",
	"SELECT * FROM tn n1 JOIN tn n2 ON n1.a = n2.a WHERE n1.b IS NOT NULL",
	// an equality whose left operand comes from the right child and whose right operand comes
	// from the left child: not a column equality, so it stays in OtherConditions until
	// updateEQCond's second branch swaps the keys (a projection on the side of an expression)
	"SELECT * FROM t1 JOIN t2 ON t2.a = t1.a + 1",
	"SELECT * FROM t1 JOIN t2 ON t2.b = t1.b + 1 AND t1.c = t2.c",
	"SELECT * FROM t1 JOIN t2 ON t2.b + 1 = t1.b * 2",
	"SELECT * FROM t1, t2 WHERE t2.c = t1.c - 1 AND t1.b > 0",
	"SELECT * FROM t1 LEFT JOIN t2 ON t2.b = t1.b + 1",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t2.b - 1 = t1.c",
	"SELECT * FROM tn n1 JOIN tn n2 ON n2.a = n1.b + 1 WHERE n1.c > 0",
	// outer joins: null rejection, outer to inner, constant propagation over the outer side
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t2.b > 1",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t2.b IS NULL",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t2.b IS NOT NULL",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t2.b > 1 OR t2.c > 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t2.b > 1 OR t1.c > 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE IFNULL(t2.b, 0) = 0",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a WHERE t1.c = 3",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a WHERE t2.c = 3",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a AND t1.b = 1 AND t2.c = 2",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a AND t1.b = 1 AND t2.c = 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t1.a = 5",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a AND t1.a = 5",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a AND t2.b = 3 WHERE t2.a = 1",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.b < t2.b",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.b < t2.b AND t1.c > t2.c",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a AND ((t1.b = 1 AND t2.c = 1) OR (t1.b = 2 AND t2.c = 2))",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a AND ((t1.b = 1 AND t2.c = 1) OR (t1.b = 2 AND t2.c = 2))",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE 1 = 0",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a LEFT JOIN t3 ON t2.b = t3.b WHERE t3.c > 0",
	"SELECT * FROM t1 LEFT JOIN (t2 JOIN t3 ON t2.a = t3.a) ON t1.a = t2.a WHERE t3.b = 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b",
	"SELECT * FROM tn n1 LEFT JOIN tn n2 ON n1.a = n2.a WHERE n2.a + 1 > 0",
	"SELECT * FROM tn n1 LEFT JOIN tn n2 ON n1.a = n2.b WHERE n2.c IS NULL",
	"SELECT t1.a FROM t1 LEFT JOIN t2 USING (a) WHERE t2.d = 4",
	"SELECT * FROM t1 NATURAL LEFT JOIN t2 WHERE t2.d = 4",
	// a repeated condition on one side of an outer join (RemoveDupExprs on the pushed down
	// conditions)
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t1.b > 1 AND t1.b > 1",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE (t1.b > 1 OR t1.c > 2) AND (t1.b > 1 OR t1.c > 2)",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a AND t2.b > 1 AND t2.b > 1",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a WHERE t2.c < 3 AND t2.c < 3",
	// constant propagation across a join
	"SELECT * FROM t1 JOIN t2 ON t1.a = t2.a AND t1.a = 1",
	"SELECT * FROM t1, t2 WHERE t1.a = t2.a AND t2.a = 5",
	"SELECT * FROM t1 JOIN (SELECT * FROM t2 WHERE t2.b = 1) s ON t1.a = s.a",
	"SELECT * FROM (SELECT * FROM t1 WHERE t1.c = 2) s JOIN t2 ON s.a = t2.a",
	"SELECT * FROM (SELECT a, b FROM t1 WHERE t1.b = 2) s JOIN (SELECT a, c FROM t2 WHERE t2.c = 3) r ON s.a = r.a",
	"SELECT * FROM t1 JOIN (SELECT a, b + 1 AS x FROM t2 WHERE t2.b = 1) s ON t1.a = s.a",
	"SELECT * FROM t1 LEFT JOIN (SELECT * FROM t2 WHERE t2.b = 1) s ON t1.a = s.a",
	"SELECT * FROM (SELECT * FROM t1 WHERE t1.b = 1) s LEFT JOIN t2 ON s.a = t2.a",
	"SELECT * FROM t1 JOIN (SELECT 1 AS x, a FROM t2) s ON t1.a = s.a WHERE s.x = 1",
	// column pruning
	"SELECT t1.a FROM t1 JOIN t2 ON t1.b = t2.b",
	"SELECT 1 FROM t1 JOIN t2 ON t1.b = t2.b",
	"SELECT t2.d FROM t1 LEFT JOIN t2 ON t1.a = t2.a",
	"SELECT t1.c FROM t1, t2",
	"SELECT s.x FROM (SELECT t1.a + t2.b AS x, t1.c FROM t1 JOIN t2 ON t1.a = t2.a) s",
	// TopN / Limit push down
	"SELECT t1.b FROM t1 JOIN t2 ON t1.a = t2.a ORDER BY t1.b LIMIT 3",
	"SELECT t1.b FROM t1 LEFT JOIN t2 ON t1.a = t2.a ORDER BY t1.b LIMIT 3",
	"SELECT t1.b FROM t1 LEFT JOIN t2 ON t1.a = t2.a ORDER BY t1.b DESC, t1.c LIMIT 3 OFFSET 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a LIMIT 5",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a LIMIT 5 OFFSET 10",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a ORDER BY t2.c LIMIT 2 OFFSET 1",
	"SELECT * FROM t1 RIGHT JOIN t2 ON t1.a = t2.a LIMIT 4",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a ORDER BY t1.b, t2.b LIMIT 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a ORDER BY t2.b LIMIT 2",
	"SELECT * FROM t1 JOIN t2 ON t1.a = t2.a LIMIT 3",
	"SELECT t1.b + 1 AS x FROM t1 LEFT JOIN t2 ON t1.a = t2.a ORDER BY x LIMIT 3",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a ORDER BY t1.b LIMIT 0",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a ORDER BY t1.b",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a LEFT JOIN t3 ON t1.a = t3.a ORDER BY t1.c LIMIT 7",
	"SELECT * FROM (SELECT * FROM t1 LEFT JOIN t2 USING (a) LIMIT 10) s ORDER BY s.a LIMIT 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t2.b > 1 ORDER BY t1.b LIMIT 3",
	// joins under other operators
	"SELECT t1.b, COUNT(*) FROM t1 JOIN t2 ON t1.a = t2.a WHERE t2.c > 0 GROUP BY t1.b",
	"SELECT * FROM (SELECT t1.a, t2.b FROM t1 LEFT JOIN t2 ON t1.a = t2.a) s WHERE s.b = 3",
	"SELECT * FROM t1 STRAIGHT_JOIN t2 ON t1.a = t2.a WHERE t2.d > 0",
}

// lrJoinSubq: semi joins from IN / EXISTS subqueries, built with tidb_opt_insubq_to_join_and_agg OFF
// (ON builds an inner join over a distinct aggregation) and decorrelated by the pre rule
// (NOT IN and IN in the field list build an Apply), with and without SEMI_JOIN_REWRITE().
var lrJoinSubq = []string{
	"SELECT * FROM t1 WHERE t1.b IN (SELECT b FROM t2)",
	"SELECT * FROM t1 WHERE t1.b IN (SELECT b FROM t2 WHERE t2.c > 1)",
	"SELECT * FROM t1 WHERE t1.b IN (SELECT /*+ SEMI_JOIN_REWRITE() */ b FROM t2)",
	"SELECT * FROM t1 WHERE t1.b IN (SELECT /*+ SEMI_JOIN_REWRITE() */ b FROM t2 WHERE t2.c > 1)",
	"SELECT * FROM t1 WHERE t1.a IN (SELECT /*+ SEMI_JOIN_REWRITE() */ a FROM t2) AND t1.b > 2",
	"SELECT * FROM t1 WHERE (t1.b, t1.c) IN (SELECT /*+ SEMI_JOIN_REWRITE() */ b, c FROM t2)",
	"SELECT * FROM t1 WHERE t1.b + 1 IN (SELECT /*+ SEMI_JOIN_REWRITE() */ b FROM t2)",
	"SELECT * FROM t1 WHERE t1.b IN (SELECT /*+ SEMI_JOIN_REWRITE() */ b FROM t2 WHERE t2.c > t2.d)",
	"SELECT * FROM t1 WHERE t1.b NOT IN (SELECT b FROM t2)",
	"SELECT * FROM t1 WHERE t1.a NOT IN (SELECT a FROM t2)",
	"SELECT * FROM tn WHERE tn.a NOT IN (SELECT b FROM t2)",
	"SELECT * FROM tn WHERE tn.a NOT IN (SELECT a FROM tn n2 WHERE n2.b > 0)",
	"SELECT * FROM tn WHERE tn.a NOT IN (SELECT /*+ SEMI_JOIN_REWRITE() */ b FROM t2)",
	"SELECT t1.b IN (SELECT b FROM t2) FROM t1",
	"SELECT t1.b NOT IN (SELECT b FROM t2) FROM t1",
	"SELECT t1.b IN (SELECT /*+ SEMI_JOIN_REWRITE() */ b FROM t2) FROM t1",
	"SELECT * FROM t1 WHERE t1.b IN (SELECT b FROM t2) ORDER BY t1.c LIMIT 2",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE t1.b IN (SELECT b FROM t3)",
	// an outer join under an anti semi join (ConvertOuterToInnerJoin: the anti semi join gives
	// its own conditions to the inner child only) and over one
	"SELECT * FROM t1 WHERE t1.a NOT IN (SELECT t2.a FROM t2 LEFT JOIN t3 ON t2.b = t3.b WHERE t3.c > 1)",
	"SELECT * FROM t1 WHERE t1.a NOT IN (SELECT t3.b FROM t2 LEFT JOIN t3 ON t2.a = t3.a)",
	"SELECT * FROM tn WHERE tn.b NOT IN (SELECT t3.b FROM t2 LEFT JOIN t3 ON t2.a = t3.a)",
	"SELECT * FROM t1 WHERE NOT EXISTS (SELECT 1 FROM t2 LEFT JOIN t3 ON t2.a = t3.a WHERE t3.b = t1.b)",
	"SELECT * FROM t1 WHERE NOT EXISTS (SELECT 1 FROM t2 RIGHT JOIN t3 ON t2.a = t3.a WHERE t2.b = t1.b)",
	"SELECT * FROM t1 LEFT JOIN t2 ON t1.a = t2.a WHERE NOT EXISTS (SELECT 1 FROM t3 WHERE t3.b = t2.b)",
	"SELECT * FROM t1 WHERE EXISTS (SELECT 1 FROM t2 LEFT JOIN t3 ON t2.a = t3.a WHERE t3.b = t1.b)",
}

func lrJoinGenerate(g *vec.Gen, rng *rand.Rand) {
	for _, sql := range lrJoinFixed {
		lrJoinAdd(g, "join/fixed", sql, nil, lrJoinAll, lrJoinDefault)
		for _, r := range lrJoinSingle {
			lrJoinAdd(g, "join/fixed", sql, nil, []string{r}, lrJoinDefault)
		}
	}
	for _, sql := range lrJoinSubq {
		for _, opts := range []lrJoinOpts{lrJoinDefault, {InToJoinAgg: false}} {
			pre := []string{"decorrelate"}
			lrJoinAdd(g, "join/subq", sql, pre, lrJoinAll, opts)
			lrJoinAdd(g, "join/subq", sql, pre, []string{"predicate_push_down"}, opts)
			lrJoinAdd(g, "join/subq", sql, pre, []string{"column_prune"}, opts)
		}
	}
	for n := 0; n < 400; {
		sql := lrJoinRandQuery(rng)
		rules := lrJoinAll
		switch rng.IntN(4) {
		case 0:
			rules = []string{lrPick(rng, lrJoinSingle)}
		case 1:
			// the join rules alone on the built plan (no pre pass: column pruning followed by
			// predicate push down leaves join keys over pruned columns, which the replay cannot
			// rebuild)
			rules = []string{"constant_propagation", "convert_outer_to_inner", "predicate_push_down",
				"topn_push_down", "column_prune"}
		}
		if lrJoinAdd(g, "join/rand", sql, nil, rules, lrJoinDefault) {
			n++
		}
	}
}

var lrJoinTables = []string{"t1", "t2", "t3", "t4", "tn"}

func lrJoinAtom(rng *rand.Rand, aliases []string) string {
	al := lrPick(rng, aliases)
	col := al + "." + lrPick(rng, []string{"a", "b", "c", "d"})
	switch rng.IntN(9) {
	case 0:
		return col + " IS NULL"
	case 1:
		return col + " IS NOT NULL"
	case 2:
		other := lrPick(rng, aliases) + "." + lrPick(rng, []string{"a", "b", "c", "d"})
		return col + " " + lrPick(rng, []string{"=", "<", ">", "!=", "<=>"}) + " " + other
	case 3:
		return fmt.Sprintf("%s + %d > %d", col, rng.IntN(3), rng.IntN(10))
	case 4:
		return fmt.Sprintf("IFNULL(%s, %d) = %d", col, rng.IntN(3), rng.IntN(3))
	default:
		return fmt.Sprintf("%s %s %d", col, lrPick(rng, []string{"=", "<", ">", "!=", ">="}), rng.IntN(10))
	}
}

func lrJoinCond(rng *rand.Rand, aliases []string) string {
	c := lrJoinAtom(rng, aliases)
	switch rng.IntN(5) {
	case 0:
		return "(" + c + " OR " + lrJoinAtom(rng, aliases) + ")"
	case 1:
		return "(" + c + " AND " + lrJoinAtom(rng, aliases) + ") OR (" + lrJoinAtom(rng, aliases) + " AND " +
			lrJoinAtom(rng, aliases) + ")"
	}
	return c
}

func lrJoinRandQuery(rng *rand.Rand) string {
	n := 2 + rng.IntN(2)
	aliases := []string{}
	from := ""
	for i := 0; i < n; i++ {
		al := fmt.Sprintf("x%d", i)
		tbl := lrPick(rng, lrJoinTables)
		if i == 0 {
			from = tbl + " " + al
			aliases = append(aliases, al)
			continue
		}
		prev := lrPick(rng, aliases)
		on := fmt.Sprintf("%s.%s = %s.%s", prev, lrPick(rng, []string{"a", "b", "c"}), al,
			lrPick(rng, []string{"a", "b", "c"}))
		aliases = append(aliases, al)
		if rng.IntN(3) == 0 {
			on += " AND " + lrJoinCond(rng, aliases)
		}
		switch rng.IntN(5) {
		case 0, 1:
			from += " LEFT JOIN " + tbl + " " + al + " ON " + on
		case 2:
			from += " RIGHT JOIN " + tbl + " " + al + " ON " + on
		case 3:
			from += " JOIN " + tbl + " " + al + " ON " + on
		default:
			from += ", " + tbl + " " + al
		}
	}
	fields := "*"
	if rng.IntN(2) == 0 {
		fs := []string{}
		for i := 0; i < 1+rng.IntN(3); i++ {
			fs = append(fs, lrPick(rng, aliases)+"."+lrPick(rng, []string{"a", "b", "c", "d"}))
		}
		fields = strings.Join(fs, ", ")
	}
	sql := "SELECT " + fields + " FROM " + from
	if rng.IntN(4) != 0 {
		conds := []string{}
		for i := 0; i < 1+rng.IntN(3); i++ {
			conds = append(conds, lrJoinCond(rng, aliases))
		}
		sql += " WHERE " + strings.Join(conds, " AND ")
	}
	switch rng.IntN(4) {
	case 0:
		sql += fmt.Sprintf(" ORDER BY %s.%s LIMIT %d", lrPick(rng, aliases), lrPick(rng, []string{"a", "b", "c"}),
			1+rng.IntN(5))
	case 1:
		sql += fmt.Sprintf(" LIMIT %d", 1+rng.IntN(5))
	}
	return sql
}

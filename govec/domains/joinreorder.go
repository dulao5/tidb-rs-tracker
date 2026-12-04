package domains

// Domain "joinreorder": the join reorder of the new framework (D09.10, tidb-rs VSJ-02,
// specs/D09.10-join-reorder/spec.md): JoinReOrderSolver with
// tidb_opt_enable_advanced_join_reorder ON (pkg/planner/core/joinorder: the conflict
// detector, the greedy and DP orders, LEADING hints), the OuterJoinEliminator
// (rule_join_elimination.go), and the join parts of the aggregation rules (D09.9 Part 2: the
// aggregation push down across a join, the multi max/min composition by inner joins).
//
// Each record builds a query into a logical plan in Go TiDB v8.5.8, runs the `pre` rules to
// prepare the input plan (the rules Go runs before join reorder: column pruning, keys,
// predicate push down, ...), records the input plan ("in", with the joins' conditions, join
// method preferences, hint structures and identities, and every operator's output names),
// then runs `rules` in order with the optimizer tracer on and records, after each rule, the
// resulting plan with the row count of every operator whose statistics are derived ("rows":
// float64 bits, null when not derived), the trace steps, and finally the warnings the rules
// appended and the Warn+ log lines they wrote (the give-up log of the greedy order).
//
// Record:
//   - "rules": args [ddls, sql, pre, rules, opts] where opts is jrOpts ->
//     {"in": plan (full), "plan_id": int, "col_id": int, "steps": [{"rule": name,
//     "plan": plan (light), "trace": [[id, tp, action, reason]]}], "w": [[level, msg]],
//     "logs": [[level, msg, [[key, value]]]]} (or {"err": msg} / {"unsupported": tp} /
//     {"panic": msg} at the top or in a step).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"sync"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/log"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/planner/util/optimizetrace"
	"github.com/pingcap/tidb/pkg/util/collate"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/pingcap/tidb/pkg/util/tracing"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

const joinreorderSeed = 20261205

var jrMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "joinreorder",
		Seed:     joinreorderSeed,
		Coverage: joinreorderCoverage,
		Blocks:   []string{"D09.10", "D09.9"},
		Exempt:   joinreorderExempt(),
		Gzip:     true,
		Generate: joinreorderGenerate,
		Exec:     joinreorderExec,
	})
}

var joinreorderCoverage = map[string]vec.Coverage{
	"rules": {Min: 400, GoFuncs: []string{
		// D09.10: the new join reorder framework (pkg/planner/core/joinorder).
		"pkg/planner/core/joinorder/conflict_detector.go:CheckConnectionResult.Connected",
		"pkg/planner/core/joinorder/conflict_detector.go:CheckConnectionResult.NoEQEdge",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.Build",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.CheckConnection",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.HasRemainingEdges",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.HasRemainingEdgesInSubset",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.MakeJoin",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.TryCreateCartesianCheckResult",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.buildRecursive",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.calcSES",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.iterateEdges",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.makeEdge",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.makeEdgeInternal",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.makeInnerEdge",
		"pkg/planner/core/joinorder/conflict_detector.go:ConflictDetector.makeNonInnerEdge",
		"pkg/planner/core/joinorder/conflict_detector.go:Node.checkUsedEdges",
		"pkg/planner/core/joinorder/conflict_detector.go:alignEQConds",
		"pkg/planner/core/joinorder/conflict_detector.go:alignNotNullWithSchema",
		"pkg/planner/core/joinorder/conflict_detector.go:assoc",
		"pkg/planner/core/joinorder/conflict_detector.go:calcCumCost",
		"pkg/planner/core/joinorder/conflict_detector.go:calcCumCostByChildren",
		"pkg/planner/core/joinorder/conflict_detector.go:edge.checkInnerEdgeApplicable",
		"pkg/planner/core/joinorder/conflict_detector.go:edge.checkNonInnerEdgeApplicable",
		"pkg/planner/core/joinorder/conflict_detector.go:edge.checkRules",
		"pkg/planner/core/joinorder/conflict_detector.go:leftAsscom",
		"pkg/planner/core/joinorder/conflict_detector.go:leftToRightRule",
		"pkg/planner/core/joinorder/conflict_detector.go:makeInnerJoin",
		"pkg/planner/core/joinorder/conflict_detector.go:makeNonInnerJoin",
		"pkg/planner/core/joinorder/conflict_detector.go:newCartesianJoin",
		"pkg/planner/core/joinorder/conflict_detector.go:newConflictDetector",
		"pkg/planner/core/joinorder/conflict_detector.go:rightAsscom",
		"pkg/planner/core/joinorder/conflict_detector.go:rightToLeftRule",
		"pkg/planner/core/joinorder/conflict_detector.go:validateCumCost",
		"pkg/planner/core/joinorder/join_order.go:Optimize",
		"pkg/planner/core/joinorder/join_order.go:applyCartesianFactor",
		"pkg/planner/core/joinorder/join_order.go:buildBushyTreeFromDP",
		"pkg/planner/core/joinorder/join_order.go:checkConnectionAndMakeJoin",
		"pkg/planner/core/joinorder/join_order.go:collectUsedEdges",
		"pkg/planner/core/joinorder/join_order.go:extractJoinGroup",
		"pkg/planner/core/joinorder/join_order.go:greedyConnectJoinNodes",
		"pkg/planner/core/joinorder/join_order.go:joinGroup.merge",
		"pkg/planner/core/joinorder/join_order.go:joinOrderDP.optimize",
		"pkg/planner/core/joinorder/join_order.go:joinOrderDP.optimizeWithDetector",
		"pkg/planner/core/joinorder/join_order.go:joinOrderGreedy.buildJoinByHint",
		"pkg/planner/core/joinorder/join_order.go:joinOrderGreedy.optimize",
		"pkg/planner/core/joinorder/join_order.go:makeBushyTree",
		"pkg/planner/core/joinorder/join_order.go:makeJoinWithDetector",
		"pkg/planner/core/joinorder/join_order.go:makeSingleGroup",
		"pkg/planner/core/joinorder/join_order.go:newJoinOrderDP",
		"pkg/planner/core/joinorder/join_order.go:newJoinOrderGreedy",
		"pkg/planner/core/joinorder/join_order.go:optimizeForJoinGroup",
		"pkg/planner/core/joinorder/join_order.go:optimizeRecursive",
		"pkg/planner/core/joinorder/join_order.go:replaceJoinGroupVertexes",
		"pkg/planner/core/joinorder/util.go:BuildLeadingTreeFromList",
		"pkg/planner/core/joinorder/util.go:CheckAndGenerateLeadingHint",
		"pkg/planner/core/joinorder/util.go:FindAndRemovePlanByAstHint",
		"pkg/planner/core/joinorder/util.go:IsDerivedTableInLeadingHint",
		"pkg/planner/core/joinorder/util.go:SetNewJoinWithHint",
		"pkg/planner/core/joinorder/util.go:containsTableInLeadingList",
		"pkg/planner/core/joinorder/util.go:extractSelectOffset",
		// D09.10: JoinReOrderSolver (rule_join_reorder.go) with the new framework.
		"pkg/planner/core/rule_join_reorder.go:JoinReOrderSolver.Name",
		"pkg/planner/core/rule_join_reorder.go:JoinReOrderSolver.Optimize",
		// D09.10: OuterJoinEliminator (rule_join_elimination.go).
		"pkg/planner/core/rule_join_elimination.go:GetDupAgnosticAggCols",
		"pkg/planner/core/rule_join_elimination.go:IsColFromInnerTable",
		"pkg/planner/core/rule_join_elimination.go:IsColsAllFromOuterTable",
		"pkg/planner/core/rule_join_elimination.go:OuterJoinEliminator.Name",
		"pkg/planner/core/rule_join_elimination.go:OuterJoinEliminator.Optimize",
		"pkg/planner/core/rule_join_elimination.go:OuterJoinEliminator.doOptimize",
		"pkg/planner/core/rule_join_elimination.go:OuterJoinEliminator.extractInnerJoinKeys",
		"pkg/planner/core/rule_join_elimination.go:OuterJoinEliminator.isInnerJoinKeysContainIndex",
		"pkg/planner/core/rule_join_elimination.go:OuterJoinEliminator.isInnerJoinKeysContainUniqueKey",
		"pkg/planner/core/rule_join_elimination.go:OuterJoinEliminator.tryToEliminateOuterJoin",
		"pkg/planner/core/rule_join_elimination.go:appendOuterJoinEliminateAggregationTraceStep",
		"pkg/planner/core/rule_join_elimination.go:appendOuterJoinEliminateTraceStep",
		// D09.9 Part 2: the aggregation push down across a join and the multi max/min
		// composition (the join paths of rule_aggregation_push_down.go / rule_max_min_eliminate.go).
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.checkAnyCountAndSum",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.decompose",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.getDefaultValues",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.makeNewAgg",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.tryToPushDownAgg",
		"pkg/planner/core/rule_aggregation_push_down.go:appendAggPushDownAcrossJoinTraceStep",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.addGbyCol",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.checkAllArgsColumn",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.checkValidJoin",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.collectAggFuncs",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.collectGbyCols",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.getAggFuncChildIdx",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.isDecomposableWithJoin",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.splitAggFuncsAndGbyCols",
		"pkg/planner/core/rule_aggregation_elimination.go:CheckCanConvertAggToProj",
		"pkg/planner/core/rule_max_min_eliminate.go:MaxMinEliminator.composeAggsByInnerJoin",
		"pkg/planner/core/rule_max_min_eliminate.go:appendEliminateMultiMinMaxTraceStep",
	}},
}

// ---------------------------------------------------------------- rules

var jrRules = map[string]base.LogicalOptRule{
	"column_prune":          &core.ColumnPruner{},
	"build_keys":            &rule.BuildKeySolver{},
	"decorrelate":           &core.DecorrelateSolver{},
	"aggregation_eliminate": &core.AggregationEliminator{},
	"projection_eliminate":  &core.ProjectionEliminator{},
	"max_min_eliminate":     &core.MaxMinEliminator{},
	"predicate_push_down":   &core.PPDSolver{},
	"outer_join_eliminate":  &core.OuterJoinEliminator{},
	"aggregation_push_down": &core.AggregationPushDownSolver{},
	"join_reorder":          &core.JoinReOrderSolver{},
}

// jrOpts: the session variables the rules read.
type jrOpts struct {
	Advanced    bool `json:"advanced"`      // tidb_opt_enable_advanced_join_reorder
	Outer       bool `json:"outer"`         // tidb_enable_outer_join_reorder
	ThroughSel  bool `json:"through_sel"`   // tidb_opt_join_reorder_through_sel
	AdvHint     bool `json:"adv_hint"`      // tidb_opt_advanced_join_hint
	Threshold   int  `json:"threshold"`     // tidb_opt_join_reorder_threshold
	AggPushDown bool `json:"agg_push_down"` // tidb_opt_agg_push_down
}

// jrDefault: the v8.5.8 defaults.
var jrDefault = jrOpts{Advanced: true, Outer: true, AdvHint: true}

func jrSupported(p base.LogicalPlan) string {
	switch p.(type) {
	case *logicalop.DataSource, *logicalop.LogicalSelection, *logicalop.LogicalProjection,
		*logicalop.LogicalLimit, *logicalop.LogicalSort, *logicalop.LogicalTopN,
		*logicalop.LogicalTableDual, *logicalop.LogicalAggregation, *logicalop.LogicalJoin:
	default:
		return p.TP()
	}
	for _, c := range p.Children() {
		if s := jrSupported(c); s != "" {
			return s
		}
	}
	return ""
}

// ---------------------------------------------------------------- dumps

// jrHints numbers the distinct *PlanHints of one dump in the order they are met (pre-order),
// so that the replay can rebuild the sharing (CheckAndGenerateLeadingHint compares pointers).
type jrHints map[*utilhint.PlanHints]int

func jrLeading(l *ast.LeadingList) any {
	if l == nil {
		return nil
	}
	items := []any{}
	for _, it := range l.Items {
		switch x := it.(type) {
		case *ast.HintTable:
			parts := []any{}
			for _, p := range x.PartitionList {
				parts = append(parts, p.O)
			}
			items = append(items, map[string]any{"db": x.DBName.O, "tbl": x.TableName.O, "qb": x.QBName.O, "parts": parts})
		case *ast.LeadingList:
			items = append(items, map[string]any{"list": jrLeading(x)})
		default:
			panic(fmt.Sprintf("jrLeading %T", it))
		}
	}
	return items
}

func jrHint(h *utilhint.PlanHints, ids jrHints) any {
	if h == nil {
		return nil
	}
	id, ok := ids[h]
	if !ok {
		id = len(ids)
		ids[h] = id
	}
	return map[string]any{"ref": id, "leading": jrLeading(h.LeadingList)}
}

func jrDump(sctx *mock.Context, p base.LogicalPlan, full bool, ids jrHints) map[string]any {
	var o map[string]any
	if x, ok := p.(*logicalop.LogicalJoin); ok {
		f := lrLight(sctx)
		if full {
			f = lrFull
		}
		o = map[string]any{
			"tp":          p.TP(),
			"id":          p.ID(),
			"schema":      lrExprs(p.Schema().Columns, f),
			"keys":        arKeys(p.Schema().Keys),
			"unique_keys": arKeys(p.Schema().UniqueKeys),
			"max_one_row": p.MaxOneRow(),
			"join_type":   int(x.JoinType),
			"reordered":   x.Reordered,
			"cartesian":   x.CartesianJoin,
			"straight":    x.StraightJoin,
			"prefer":      []any{x.PreferJoinType, x.PreferJoinOrder, x.LeftPreferJoinType, x.RightPreferJoinType},
			"eq":          lrExprs(x.EqualConditions, f),
			"na_eq":       lrExprs(x.NAEQConditions, f),
			"left_conds":  lrExprs(x.LeftConditions, f),
			"right_conds": lrExprs(x.RightConditions, f),
			"other_conds": lrExprs(x.OtherConditions, f),
			"hint":        jrHint(x.HintInfo, ids),
		}
		if full {
			o["qb"] = p.QueryBlockOffset()
		}
		var dv any
		if x.DefaultValues != nil {
			vals := []any{}
			for _, d := range x.DefaultValues {
				vals = append(vals, d2DatumInOf(d))
			}
			dv = vals
		}
		o["default_values"] = dv
	} else {
		o = arDumpNode(sctx, p, full)
	}
	if full {
		names := []any{}
		for _, n := range p.OutputNames() {
			names = append(names, []any{n.DBName.O, n.OrigTblName.O, n.TblName.O, n.OrigColName.O, n.ColName.O,
				n.Hidden, n.NotExplicitUsable, n.Redundant})
		}
		o["names"] = names
	} else {
		if st := p.StatsInfo(); st != nil {
			o["rows"] = math.Float64bits(st.RowCount)
		} else {
			o["rows"] = nil
		}
	}
	children := []any{}
	for _, c := range p.Children() {
		children = append(children, jrDump(sctx, c, full, ids))
	}
	o["children"] = children
	return o
}

// jrField: a zap field's value (the kinds the rules log).
func jrField(f zapcore.Field) any {
	switch f.Type {
	case zapcore.Int64Type, zapcore.Int32Type:
		return f.Integer
	case zapcore.BoolType:
		return f.Integer == 1
	case zapcore.StringType:
		return vec.GoString(f.String)
	}
	panic(fmt.Sprintf("jrField: type %d of %s", f.Type, f.Key))
}

// ---------------------------------------------------------------- exec

func jrBuild(sctx *mock.Context, ddls []string, sql string) (base.LogicalPlan, error) {
	is, err := rbIS(ddls)
	if err != nil {
		return nil, err
	}
	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return nil, err
	}
	nodeW := resolve.NewNodeW(stmt)
	ret := &core.PreprocessorReturn{InfoSchema: is}
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(ret)); err != nil {
		return nil, err
	}
	hintProcessor := utilhint.NewQBHintHandler(sctx.GetSessionVars().StmtCtx)
	nodeW.Node.Accept(hintProcessor)
	builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, hintProcessor)
	plan, err := builder.Build(context.Background(), nodeW)
	if err != nil {
		return nil, err
	}
	lp, ok := plan.(base.LogicalPlan)
	if !ok {
		return nil, fmt.Errorf("not a logical plan: %T", plan)
	}
	return lp, nil
}

func joinreorderExec(op string, p []json.RawMessage) (out any, err error) {
	jrMu.Lock()
	defer jrMu.Unlock()
	lrMu.Lock()
	defer lrMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)
	if op != "rules" {
		return nil, fmt.Errorf("joinreorder: unknown op %s", op)
	}
	// A mock domain without a statistics handle: pseudo statistics (as findbest).
	sctx, restore := fbSession()
	defer restore()
	vars := sctx.GetSessionVars()
	opts := arg[jrOpts](p, 4)
	prev := []any{vars.TiDBOptEnableAdvancedJoinReorder, vars.EnableOuterJoinReorder, vars.TiDBOptJoinReorderThroughSel,
		vars.EnableAdvancedJoinHint, vars.TiDBOptJoinReorderThreshold, vars.AllowAggPushDown}
	vars.TiDBOptEnableAdvancedJoinReorder = opts.Advanced
	vars.EnableOuterJoinReorder = opts.Outer
	vars.TiDBOptJoinReorderThroughSel = opts.ThroughSel
	vars.EnableAdvancedJoinHint = opts.AdvHint
	vars.TiDBOptJoinReorderThreshold = opts.Threshold
	vars.AllowAggPushDown = opts.AggPushDown
	defer func() {
		vars.TiDBOptEnableAdvancedJoinReorder = prev[0].(bool)
		vars.EnableOuterJoinReorder = prev[1].(bool)
		vars.TiDBOptJoinReorderThroughSel = prev[2].(bool)
		vars.EnableAdvancedJoinHint = prev[3].(bool)
		vars.TiDBOptJoinReorderThreshold = prev[4].(int)
		vars.AllowAggPushDown = prev[5].(bool)
	}()
	defer func() {
		if r := recover(); r != nil {
			out, err = map[string]any{"panic": vec.GoString(fmt.Sprint(r))}, nil
		}
	}()

	lp, err := jrBuild(sctx, arg[[]string](p, 0), arg[string](p, 1))
	if err != nil {
		return map[string]any{"err": vec.GoString(err.Error())}, nil
	}
	if s := jrSupported(lp); s != "" {
		return map[string]any{"unsupported": s}, nil
	}
	preOpt := optimizetrace.DefaultLogicalOptimizeOption()
	for _, name := range arg[[]string](p, 2) {
		r := jrRules[name]
		if r == nil {
			return nil, fmt.Errorf("joinreorder: unknown pre rule %s", name)
		}
		lp, _, err = r.Optimize(context.Background(), lp, preOpt)
		if err != nil {
			return map[string]any{"err": vec.GoString(err.Error())}, nil
		}
		if s := jrSupported(lp); s != "" {
			return map[string]any{"unsupported": s}, nil
		}
	}
	res := map[string]any{
		"in":      jrDump(sctx, lp, true, jrHints{}),
		"plan_id": vars.PlanID.Load(),
		"col_id":  vars.PlanColumnID.Load(),
	}
	warnsBefore := len(vars.StmtCtx.GetWarnings())

	// Capture the Warn+ log lines the rules write (logutil.BgLogger is log.L()).
	obsCore, logs := observer.New(zapcore.WarnLevel)
	prevLogger := log.L()
	log.ReplaceGlobals(zap.New(obsCore), &log.ZapProperties{Level: zap.NewAtomicLevelAt(zapcore.WarnLevel)})
	defer log.ReplaceGlobals(prevLogger, &log.ZapProperties{Level: zap.NewAtomicLevelAt(zapcore.FatalLevel)})

	tracer := &tracing.LogicalOptimizeTracer{}
	opt := optimizetrace.DefaultLogicalOptimizeOption().WithEnableOptimizeTracer(tracer)
	steps := []any{}
	for i, name := range arg[[]string](p, 3) {
		r := jrRules[name]
		if r == nil {
			return nil, fmt.Errorf("joinreorder: unknown rule %s", name)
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
	lines := []any{}
	for _, e := range logs.All() {
		fields := []any{}
		for _, f := range e.Context {
			fields = append(fields, []any{f.Key, jrField(f)})
		}
		lines = append(lines, []any{e.Level.String(), e.Message, fields})
	}
	res["logs"] = lines
	return res, nil
}

// ---------------------------------------------------------------- generate

// jrDDLs: t1..t8 share one shape (primary key a, index on b, unique index on c); tn has no
// key (OuterJoinEliminator needs a unique inner key), tu a composite unique key.
var jrDDLs = func() []string {
	out := []string{}
	for i := 1; i <= 8; i++ {
		out = append(out, fmt.Sprintf("CREATE TABLE t%d (a INT NOT NULL, b INT, c INT, d INT, PRIMARY KEY (a), KEY idx_b (b), UNIQUE KEY uk_c (c))", i))
	}
	out = append(out,
		"CREATE TABLE tn (a INT, b INT, c INT, d INT)",
		"CREATE TABLE tu (a INT NOT NULL, b INT NOT NULL, c INT, d INT, UNIQUE KEY uk_ab (a, b), KEY idx_c (c))",
	)
	return out
}()

// jrPre: the rules Go runs before outer join elimination and join reorder (optRuleList).
var jrPre = []string{"column_prune", "build_keys", "aggregation_eliminate", "projection_eliminate", "predicate_push_down"}

// jrPreNoPPD keeps the WHERE conditions in a Selection above the joins
// (tidb_opt_join_reorder_through_sel looks through it).
var jrPreNoPPD = []string{"column_prune", "build_keys", "aggregation_eliminate", "projection_eliminate"}

var jrRulesDefault = []string{"outer_join_eliminate", "aggregation_push_down", "join_reorder"}

var jrRejected int

func jrAdd(g *vec.Gen, src, sql string, pre, rules []string, opts jrOpts) bool {
	g.Add(src, "rules", jrDDLs, sql, pre, rules, opts)
	out, _ := joinreorderExec("rules", g.Calls[len(g.Calls)-1].Args)
	m := out.(map[string]any)
	_, e := m["err"]
	_, u := m["unsupported"]
	if !e && !u {
		jrRejected = 0
		return true
	}
	g.Calls = g.Calls[:len(g.Calls)-1]
	if jrRejected++; jrRejected > 200 {
		panic(fmt.Sprintf("joinreorder: every query rejected: %s %v", sql, m))
	}
	return false
}

type jrCase struct {
	src   string
	sql   string
	pre   []string
	rules []string
	opts  jrOpts
}

func jrWith(f func(o *jrOpts)) jrOpts {
	o := jrDefault
	f(&o)
	return o
}

var jrDP = jrWith(func(o *jrOpts) { o.Threshold = 8 })

var jrFixed = []jrCase{
	// ---- chains, stars, cycles (greedy and DP) ----
	{"sys/chain", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/chain", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t3.c > 10", jrPre, jrRulesDefault, jrDefault},
	{"sys/chain", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t3.c > 10", jrPre, jrRulesDefault, jrDP},
	{"sys/chain", "SELECT t1.a, t4.d FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b JOIN t4 ON t3.c = t4.c WHERE t1.b = 3 AND t4.d < 5", jrPre, jrRulesDefault, jrDefault},
	{"sys/chain", "SELECT t1.a, t4.d FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b JOIN t4 ON t3.c = t4.c WHERE t1.b = 3 AND t4.d < 5", jrPre, jrRulesDefault, jrDP},
	{"sys/star", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t1.b = t3.b JOIN t4 ON t1.c = t4.c JOIN t5 ON t1.d = t5.d WHERE t5.b = 1", jrPre, jrRulesDefault, jrDefault},
	{"sys/star", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t1.b = t3.b JOIN t4 ON t1.c = t4.c JOIN t5 ON t1.d = t5.d WHERE t5.b = 1", jrPre, jrRulesDefault, jrDP},
	{"sys/cycle", "SELECT * FROM t1, t2, t3 WHERE t1.a = t2.a AND t2.b = t3.b AND t3.c = t1.c AND t2.d > 7", jrPre, jrRulesDefault, jrDefault},
	{"sys/cycle", "SELECT * FROM t1, t2, t3 WHERE t1.a = t2.a AND t2.b = t3.b AND t3.c = t1.c AND t2.d > 7", jrPre, jrRulesDefault, jrDP},
	{"sys/chain8", "SELECT t1.a FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b JOIN t4 ON t3.c = t4.c JOIN t5 ON t4.d = t5.d JOIN t6 ON t5.a = t6.a JOIN t7 ON t6.b = t7.b JOIN t8 ON t7.c = t8.c WHERE t8.a > 100 AND t4.b = 2", jrPre, jrRulesDefault, jrDefault},
	{"sys/chain8", "SELECT t1.a FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b JOIN t4 ON t3.c = t4.c JOIN t5 ON t4.d = t5.d JOIN t6 ON t5.a = t6.a JOIN t7 ON t6.b = t7.b JOIN t8 ON t7.c = t8.c WHERE t8.a > 100 AND t4.b = 2", jrPre, jrRulesDefault, jrDP},
	// ---- cartesian products and non-equal edges ----
	{"sys/cartesian", "SELECT * FROM t1, t2, t3 WHERE t1.a = t2.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/cartesian", "SELECT * FROM t1, t2, t3 WHERE t1.a = t2.a", jrPre, jrRulesDefault, jrDP},
	{"sys/cartesian", "SELECT * FROM t1, t2, t3, t4 WHERE t1.a = t2.a AND t3.b = t4.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/noneq", "SELECT * FROM t1 JOIN t2 ON t1.a < t2.b JOIN t3 ON t2.a = t3.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/noneq", "SELECT * FROM t1 JOIN t2 ON t1.a < t2.b JOIN t3 ON t2.a = t3.a", jrPre, jrRulesDefault, jrDP},
	{"sys/noneq", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t1.b + t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/nulleq", "SELECT * FROM t1 JOIN t2 ON t1.b <=> t2.b JOIN t3 ON t2.a = t3.a", jrPre, jrRulesDefault, jrDefault},
	// ---- outer joins ----
	{"sys/outer", "SELECT * FROM t1 LEFT JOIN t2 ON t1.b = t2.b JOIN t3 ON t1.a = t3.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/outer", "SELECT * FROM t1 LEFT JOIN t2 ON t1.b = t2.b JOIN t3 ON t1.a = t3.a", jrPre, jrRulesDefault, jrDP},
	{"sys/outer", "SELECT * FROM t1 LEFT JOIN t2 ON t1.b = t2.b JOIN t3 ON t1.a = t3.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.Outer = false })},
	{"sys/outer", "SELECT * FROM t1 RIGHT JOIN t2 ON t1.b = t2.b JOIN t3 ON t2.a = t3.a WHERE t3.c = 1", jrPre, jrRulesDefault, jrDefault},
	{"sys/outer", "SELECT * FROM t1 LEFT JOIN t2 ON t1.b < t2.b JOIN t3 ON t1.a = t3.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/outer", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a LEFT JOIN t3 ON t2.b = t3.b LEFT JOIN t4 ON t3.c = t4.c", jrPre, jrRulesDefault, jrDefault},
	{"sys/outer", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a LEFT JOIN t3 ON t2.b = t3.b LEFT JOIN t4 ON t3.c = t4.c", jrPre, jrRulesDefault, jrDP},
	{"sys/outer", "SELECT * FROM t1 LEFT JOIN (t2 JOIN t3 ON t2.a = t3.a) ON t1.b = t2.b AND t1.c = t3.c", jrPre, jrRulesDefault, jrDefault},
	{"sys/outer", "SELECT * FROM t1 LEFT JOIN t2 ON t1.b = t2.b AND t2.c > 3 JOIN t3 ON t2.a = t3.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/semi", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a WHERE t1.b IN (SELECT b FROM t3)", append([]string{"decorrelate"}, jrPre...), jrRulesDefault, jrDefault},
	// ---- STRAIGHT_JOIN ----
	{"sys/straight", "SELECT STRAIGHT_JOIN * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t3.c > 10", jrPre, jrRulesDefault, jrDefault},
	{"sys/straight", "SELECT * FROM t1 STRAIGHT_JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t3.c > 10", jrPre, jrRulesDefault, jrDefault},
	{"sys/straight", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a STRAIGHT_JOIN t3 ON t2.b = t3.b JOIN t4 ON t3.c = t4.c", jrPre, jrRulesDefault, jrDefault},
	// ---- LEADING ----
	{"sys/leading", "SELECT /*+ LEADING(t3, t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t3, t2, t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t3, (t1, t2)) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING((t4, t3), (t1, t2)) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b JOIN t4 ON t3.c = t4.c", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t9, t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t1, t3) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t1, t3) LEADING(t2) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(test.t3, t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t3@sel_1, t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(x, y) */ * FROM t1 x JOIN t2 y ON x.a = y.a JOIN t3 ON y.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t3, t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDP},
	{"sys/leading", "SELECT /*+ LEADING(t2, t1) */ * FROM t1 LEFT JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t3, t1) */ * FROM t1, t2, t3 WHERE t1.a = t2.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t2, t1) */ * FROM t1 STRAIGHT_JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrDefault},
	// A derived table in LEADING (the query block names of the derived tables).
	{"sys/leading", "SELECT /*+ LEADING(s, t3) */ * FROM (SELECT t1.a, t2.b FROM t1 JOIN t2 ON t1.a = t2.a) s JOIN t3 ON s.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t3, s) */ * FROM (SELECT t1.a, t2.b FROM t1 JOIN t2 ON t1.a = t2.a) s JOIN t3 ON s.b = t3.b JOIN t4 ON t3.c = t4.c", jrPre, jrRulesDefault, jrDefault},
	{"sys/leading", "SELECT /*+ LEADING(t3, t1) */ * FROM (SELECT t1.a, t2.b FROM t1 JOIN t2 ON t1.a = t2.a) s JOIN t3 ON s.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	// ---- join method hints with and without tidb_opt_advanced_join_hint ----
	{"sys/hint", "SELECT /*+ HASH_JOIN(t2) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/hint", "SELECT /*+ HASH_JOIN(t2) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AdvHint = false })},
	{"sys/hint", "SELECT /*+ MERGE_JOIN(t1) INL_JOIN(t3) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/hint", "SELECT /*+ HASH_JOIN(t1) MERGE_JOIN(t2) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/hint", "SELECT /*+ LEADING(t3, t2) HASH_JOIN(t1) */ * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b", jrPre, jrRulesDefault, jrDefault},
	// ---- Selection-derived edges (tidb_opt_join_reorder_through_sel) and the give-up branch ----
	{"sys/through_sel", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t1.c = t3.c", jrPreNoPPD, jrRulesDefault, jrWith(func(o *jrOpts) { o.ThroughSel = true })},
	{"sys/through_sel", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t1.c = t3.c", jrPreNoPPD, jrRulesDefault, jrDefault},
	{"sys/through_sel", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t1.c = t3.c", jrPreNoPPD, jrRulesDefault, jrWith(func(o *jrOpts) { o.ThroughSel = true; o.Threshold = 8 })},
	{"sys/through_sel", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t1.c = t3.c AND RAND() > 0.5", jrPreNoPPD, jrRulesDefault, jrWith(func(o *jrOpts) { o.ThroughSel = true })},
	// Selection conditions over one table (no predicate push down): the Selection-derived
	// edge's TES is all the vertexes below the Selection.
	{"sys/through_sel", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a WHERE t1.b > 1", jrPreNoPPD, jrRulesDefault, jrWith(func(o *jrOpts) { o.ThroughSel = true })},
	{"sys/through_sel", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t1.b > 1 AND t3.d < 4", jrPreNoPPD, jrRulesDefault, jrWith(func(o *jrOpts) { o.ThroughSel = true })},
	{"sys/through_sel", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t1.b > 1", jrPreNoPPD, jrRulesDefault, jrWith(func(o *jrOpts) { o.ThroughSel = true; o.Threshold = 8 })},
	// ---- the legacy framework (tidb_opt_enable_advanced_join_reorder OFF) ----
	{"sys/legacy", "SELECT * FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b WHERE t3.c > 10", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.Advanced = false })},
	// ---- OuterJoinEliminator ----
	{"sys/oje", "SELECT t1.a, t1.b FROM t1 LEFT JOIN t2 ON t1.b = t2.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a, t1.b FROM t1 LEFT JOIN t2 ON t1.b = t2.c", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a, t1.b FROM t1 LEFT JOIN t2 ON t1.b = t2.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t2.a, t2.b FROM t1 RIGHT JOIN t2 ON t1.a = t2.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a, t2.b FROM t1 LEFT JOIN t2 ON t1.b = t2.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT DISTINCT t1.b FROM t1 LEFT JOIN t2 ON t1.b = t2.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT MAX(t1.b), MIN(t1.c) FROM t1 LEFT JOIN tn ON t1.b = tn.b GROUP BY t1.d", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT COUNT(t1.b) FROM t1 LEFT JOIN tn ON t1.b = tn.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT COUNT(DISTINCT t1.b) FROM t1 LEFT JOIN tn ON t1.b = tn.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a FROM t1 LEFT JOIN tu ON t1.a = tu.a AND t1.b = tu.b", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a FROM t1 LEFT JOIN tu ON t1.a = tu.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a FROM t1 LEFT JOIN tn ON t1.a = tn.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a FROM t1 LEFT JOIN t2 ON t1.a = t2.a LEFT JOIN t3 ON t2.b = t3.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a FROM t1 LEFT JOIN t2 ON t1.a + 1 = t2.a", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a, t1.b FROM t1 LEFT JOIN t2 ON t1.b = t2.a ORDER BY t1.b LIMIT 3", jrPre, jrRulesDefault, jrDefault},
	{"sys/oje", "SELECT t1.a FROM t1 LEFT JOIN t2 ON t1.c = t2.c WHERE t1.d > 1", jrPre, jrRulesDefault, jrDefault},
	// ---- aggregation push down across joins (tidb_opt_agg_push_down ON) ----
	{"sys/aggjoin", "SELECT SUM(t1.b) FROM t1 JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT t1.c, SUM(t1.b), COUNT(t1.d) FROM t1 JOIN t2 ON t1.a = t2.a GROUP BY t1.c", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT t2.c, MAX(t1.b), MIN(t2.d) FROM t1 JOIN t2 ON t1.a = t2.a GROUP BY t2.c", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT COUNT(t2.b) FROM t1 LEFT JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(t2.b) FROM t1 LEFT JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(t1.b) FROM t1 RIGHT JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT COUNT(DISTINCT t1.b) FROM t1 JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT AVG(t1.b) FROM t1 JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(t1.b + t2.b) FROM t1 JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(t1.b) FROM t1 JOIN t2 ON t1.a = t2.a JOIN t3 ON t2.b = t3.b GROUP BY t3.c", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(x) FROM (SELECT t1.b + 1 AS x, t2.c AS y FROM t1 JOIN t2 ON t1.a = t2.a) s GROUP BY y", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(t1.b) FROM t1 JOIN t2 ON t1.a = t2.a", jrPre, jrRulesDefault, jrDefault},
	// Join keys that are not keys of the child: the aggregation is pushed below the join.
	{"sys/aggjoin", "SELECT SUM(tn.b) FROM t1 JOIN tn ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT t1.c, SUM(tn.b), MAX(tn.c) FROM t1 JOIN tn ON t1.b = tn.d GROUP BY t1.c", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT COUNT(tn.b) FROM t1 LEFT JOIN tn ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(tn.b), COUNT(*) FROM t1 LEFT JOIN tn ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT MAX(tn.b), MIN(tn.c) FROM t1 LEFT JOIN tn ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT COUNT(tn.b) FROM tn RIGHT JOIN t1 ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT COUNT(tn.b), SUM(tn.c) FROM tn RIGHT JOIN t1 ON t1.b = tn.d GROUP BY t1.c", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(t1.b), MAX(tn.c) FROM t1 JOIN tn ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT MAX(t1.c), MIN(tn.c) FROM t1 JOIN tn ON t1.b = tn.d GROUP BY tn.a", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT AVG(tn.b) FROM t1 JOIN tn ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(tn.b + 1) FROM t1 JOIN tn ON t1.b = tn.d", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	{"sys/aggjoin", "SELECT SUM(tn.b) FROM t1 JOIN tn ON t1.b = tn.d JOIN t2 ON tn.c = t2.c", jrPre, jrRulesDefault, jrWith(func(o *jrOpts) { o.AggPushDown = true })},
	// ---- multi max/min composed by inner joins ----
	{"sys/maxmin", "SELECT MAX(a), MIN(a) FROM t1", []string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, jrDefault},
	{"sys/maxmin", "SELECT MAX(a) - MIN(a) FROM t1", []string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, jrDefault},
	{"sys/maxmin", "SELECT MAX(a), MIN(b) FROM t1 WHERE c > 3", []string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, jrDefault},
	{"sys/maxmin", "SELECT MAX(b), MIN(b), MAX(c) FROM t1", []string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, jrDefault},
	{"sys/maxmin", "SELECT MAX(a), MIN(a) FROM t1", []string{"column_prune", "build_keys"}, []string{"max_min_eliminate", "join_reorder"}, jrDefault},
}

func joinreorderGenerate(g *vec.Gen, rng *rand.Rand) {
	for _, c := range jrFixed {
		jrAdd(g, c.src, c.sql, c.pre, c.rules, c.opts)
	}
	for n := 0; n < 400; {
		sql, pre, opts := jrRandQuery(rng)
		if jrAdd(g, "rand/join", sql, pre, jrRulesDefault, opts) {
			n++
		}
	}
}

var jrCols = []string{"a", "b", "c", "d"}

// jrRandQuery: a join of 2..8 of t1..t8 (chain, star, cycle or random tree), each edge an
// inner / outer / comma join on an equal (sometimes non-equal or extra) condition, with
// filters, optionally an aggregation, a LEADING / STRAIGHT_JOIN / join method hint, and
// random session variables.
func jrRandQuery(rng *rand.Rand) (string, []string, jrOpts) {
	n := 2 + rng.IntN(7)
	perm := rng.Perm(8)
	tbls := make([]string, n)
	for i := range tbls {
		tbls[i] = fmt.Sprintf("t%d", perm[i]+1)
	}
	shape := rng.IntN(4) // 0 chain, 1 star, 2 cycle, 3 random tree
	opts := jrDefault
	if rng.IntN(3) == 0 {
		opts.Threshold = 8
	}
	if rng.IntN(10) == 0 {
		opts.Outer = false
	}
	if rng.IntN(6) == 0 {
		opts.AdvHint = false
	}
	if rng.IntN(4) == 0 {
		opts.AggPushDown = true
	}
	pre := jrPre
	if rng.IntN(5) == 0 {
		pre = jrPreNoPPD
		opts.ThroughSel = rng.IntN(2) == 0
	}

	var b strings.Builder
	where := []string{}
	b.WriteString(tbls[0])
	for i := 1; i < n; i++ {
		var j int
		switch shape {
		case 0, 2:
			j = i - 1
		case 1:
			j = 0
		default:
			j = rng.IntN(i)
		}
		cond := fmt.Sprintf("%s.%s = %s.%s", tbls[j], lrPick(rng, jrCols), tbls[i], lrPick(rng, jrCols))
		switch rng.IntN(10) {
		case 0:
			cond = fmt.Sprintf("%s.%s < %s.%s", tbls[j], lrPick(rng, jrCols), tbls[i], lrPick(rng, jrCols))
		case 1:
			cond += fmt.Sprintf(" AND %s.%s > %d", tbls[i], lrPick(rng, jrCols), rng.IntN(20))
		case 2:
			cond += fmt.Sprintf(" AND %s.%s = %s.%s", tbls[j], lrPick(rng, jrCols), tbls[i], lrPick(rng, jrCols))
		}
		switch k := rng.IntN(20); {
		case k < 12:
			fmt.Fprintf(&b, " JOIN %s ON %s", tbls[i], cond)
		case k < 15:
			fmt.Fprintf(&b, " LEFT JOIN %s ON %s", tbls[i], cond)
		case k < 16:
			fmt.Fprintf(&b, " RIGHT JOIN %s ON %s", tbls[i], cond)
		default:
			fmt.Fprintf(&b, ", %s", tbls[i])
			where = append(where, cond)
		}
	}
	if shape == 2 && n > 2 {
		where = append(where, fmt.Sprintf("%s.%s = %s.%s", tbls[n-1], lrPick(rng, jrCols), tbls[0], lrPick(rng, jrCols)))
	}
	for k := rng.IntN(3); k > 0; k-- {
		t := lrPick(rng, tbls)
		switch rng.IntN(3) {
		case 0:
			where = append(where, fmt.Sprintf("%s.%s = %d", t, lrPick(rng, jrCols), rng.IntN(50)))
		case 1:
			where = append(where, fmt.Sprintf("%s.%s > %d", t, lrPick(rng, jrCols), rng.IntN(50)))
		default:
			where = append(where, fmt.Sprintf("%s.%s BETWEEN %d AND %d", t, lrPick(rng, jrCols), rng.IntN(10), 10+rng.IntN(40)))
		}
	}

	hint := ""
	straight := ""
	switch rng.IntN(10) {
	case 0, 1:
		k := 1 + rng.IntN(n)
		order := rng.Perm(n)[:k]
		names := []string{}
		for _, o := range order {
			names = append(names, tbls[o])
		}
		if k >= 3 && rng.IntN(2) == 0 {
			names = append([]string{"(" + names[0] + ", " + names[1] + ")"}, names[2:]...)
		}
		hint = "/*+ LEADING(" + strings.Join(names, ", ") + ") */ "
	case 2:
		hint = fmt.Sprintf("/*+ %s(%s) */ ", lrPick(rng, []string{"HASH_JOIN", "MERGE_JOIN", "INL_JOIN", "HASH_JOIN_BUILD", "NO_HASH_JOIN"}), lrPick(rng, tbls))
	case 3:
		if rng.IntN(3) == 0 {
			straight = "STRAIGHT_JOIN "
		}
	}

	sel := "*"
	tail := ""
	switch rng.IntN(5) {
	case 0:
		sel = fmt.Sprintf("%s.%s, %s.%s", lrPick(rng, tbls), lrPick(rng, jrCols), lrPick(rng, tbls), lrPick(rng, jrCols))
	case 1:
		g := fmt.Sprintf("%s.%s", lrPick(rng, tbls), lrPick(rng, jrCols))
		sel = fmt.Sprintf("%s, %s(%s.%s)", g, lrPick(rng, []string{"SUM", "COUNT", "MAX", "MIN"}), lrPick(rng, tbls), lrPick(rng, jrCols))
		tail = " GROUP BY " + g
	case 2:
		sel = "COUNT(*)"
	}
	q := "SELECT " + hint + straight + sel + " FROM " + b.String()
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	return q + tail, pre, opts
}

package domains

// Domain "aggrules": buildKeyInfo (D09.13 / D09.14) and aggregation logical rewrite rules
// Part 1 (D09.9, tidb-rs VS2-01, specs/D09.9-agg-rules/spec.md):
//   - BuildKeySolver (build_keys) + DataSource/LogicalSelection/Projection/Limit/TopN/TableDual/Aggregation BuildKeyInfo
//   - AggregationEliminator (aggregation_eliminate)
//   - SkewDistinctAggRewriter (skew_distinct_agg_rewrite)
//   - MaxMinEliminator (max_min_eliminate)
//   - AggregationPushDownSolver (aggregation_push_down)
//
// Each record builds a single-table (or derived-table) SQL query into a logical plan in Go
// TiDB v8.5.8, optionally runs `pre` rules (such as column_prune / build_keys) to prepare the
// input plan (including Schema.Keys, Schema.UniqueKeys, MaxOneRow, and DataSource index paths),
// records the input plan ("in"), then runs `rules` in order with an optimizer tracer enabled
// and records the resulting plan and trace steps after each rule.
//
// Record:
//   - "rules": args [ddls, sql, pre, rules, opts] where opts is {"skew": bool, "agg_push_down": bool} ->
//     {"in": plan (full), "plan_id": int, "col_id": int, "steps": [{"rule": name, "plan": plan (light),
//      "trace": [[id, tp, action, reason]]}]} (or {"err": msg} / {"unsupported": tp} / {"panic": msg}).

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sync"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/operator/logicalop"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/planner/util/optimizetrace"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/pingcap/tidb/pkg/util/tracing"
)

const aggrulesSeed = 20261201

var arMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "aggrules",
		Seed:     aggrulesSeed,
		Coverage: aggrulesCoverage,
		Blocks:   []string{"D09.9", "D09.11", "D09.13", "D09.14"},
		Exempt:   aggrulesExempt(),
		Gzip:     true,
		Generate: aggrulesGenerate,
		Exec:     aggrulesExec,
	})
}

var aggrulesCoverage = map[string]vec.Coverage{
	"rules": {Min: 300, GoFuncs: []string{
		// D09.13: BuildKeySolver.
		"BuildKeySolver.Name", "BuildKeySolver.Optimize", "buildKeyInfo",
		// D09.14: BuildKeyInfo on logical operators.
		"BaseLogicalPlan.BuildKeyInfo",
		"LogicalSchemaProducer.BuildKeyInfo",
		"DataSource.BuildKeyInfo",
		"LogicalSelection.BuildKeyInfo",
		"LogicalProjection.BuildKeyInfo",
		"LogicalProjection.buildSchemaByExprs",
		"LogicalLimit.BuildKeyInfo",
		"LogicalTopN.BuildKeyInfo",
		"LogicalTableDual.BuildKeyInfo",
		// D09.9 Part 1: rule_aggregation_elimination.go (11 funcs).
		"AggregationEliminator.Optimize", "AggregationEliminator.Name",
		"aggregationEliminateChecker.tryToEliminateAggregation",
		"aggregationEliminateChecker.tryToEliminateDistinct",
		"ConvertAggToProj", "rewriteExpr", "rewriteCount", "rewriteBitFunc", "wrapCastFunction",
		"appendAggregationEliminateTraceStep", "appendDistinctEliminateTraceStep",
		// D09.9 Part 1: rule_aggregation_skew_rewrite.go (5 funcs).
		"SkewDistinctAggRewriter.Optimize", "SkewDistinctAggRewriter.Name",
		"SkewDistinctAggRewriter.rewriteSkewDistinctAgg", "SkewDistinctAggRewriter.isQualifiedAgg",
		"appendSkewDistinctAggRewriteTraceStep",
		// D09.9 Part 1: rule_max_min_eliminate.go (8 funcs).
		"MaxMinEliminator.Optimize", "MaxMinEliminator.Name",
		"MaxMinEliminator.eliminateMaxMin", "MaxMinEliminator.eliminateSingleMaxMin",
		"MaxMinEliminator.splitAggFuncAndCheckIndices", "MaxMinEliminator.checkColCanUseIndex",
		"MaxMinEliminator.cloneSubPlans", "appendEliminateSingleMaxMinTrace",
		// D09.9 Part 1: rule_aggregation_push_down.go (4 funcs).
		"AggregationPushDownSolver.Optimize", "AggregationPushDownSolver.Name",
		"AggregationPushDownSolver.aggPushDown", "appendAggPushDownAcrossProjTraceStep",
	}},
}

// ---------------------------------------------------------------- rules

var arRules = map[string]base.LogicalOptRule{
	"column_prune":              &core.ColumnPruner{},
	"build_keys":                &rule.BuildKeySolver{},
	"aggregation_eliminate":     &core.AggregationEliminator{},
	"skew_distinct_agg_rewrite": &core.SkewDistinctAggRewriter{},
	"projection_eliminate":      &core.ProjectionEliminator{},
	"max_min_eliminate":         &core.MaxMinEliminator{},
	"predicate_push_down":       &core.PPDSolver{},
	"aggregation_push_down":     &core.AggregationPushDownSolver{},
	"topn_push_down":            &core.PushDownTopNOptimizer{},
}

type arOpts struct {
	Skew        bool `json:"skew"`
	AggPushDown bool `json:"agg_push_down"`
}

func arSupported(p base.LogicalPlan) string {
	switch p.(type) {
	case *logicalop.DataSource, *logicalop.LogicalSelection, *logicalop.LogicalProjection,
		*logicalop.LogicalLimit, *logicalop.LogicalSort, *logicalop.LogicalTopN,
		*logicalop.LogicalTableDual, *logicalop.LogicalAggregation:
	default:
		return p.TP()
	}
	for _, c := range p.Children() {
		if s := arSupported(c); s != "" {
			return s
		}
	}
	return ""
}

// ---------------------------------------------------------------- dumps

func arKeys(keys []expression.KeyInfo) []any {
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		ids := make([]any, 0, len(k))
		for _, c := range k {
			ids = append(ids, c.UniqueID)
		}
		out = append(out, ids)
	}
	return out
}

func arDump(sctx *mock.Context, p base.LogicalPlan, full bool) map[string]any {
	o := arDumpNode(sctx, p, full)
	children := []any{}
	for _, c := range p.Children() {
		children = append(children, arDump(sctx, c, full))
	}
	o["children"] = children
	return o
}

// arDumpNode: one operator of arDump, without its children (the joinreorder domain reuses it).
func arDumpNode(sctx *mock.Context, p base.LogicalPlan, full bool) map[string]any {
	f := lrLight(sctx)
	if full {
		f = lrFull
	}
	o := map[string]any{
		"tp":          p.TP(),
		"id":          p.ID(),
		"schema":      lrExprs(p.Schema().Columns, f),
		"keys":        arKeys(p.Schema().Keys),
		"unique_keys": arKeys(p.Schema().UniqueKeys),
		"max_one_row": p.MaxOneRow(),
	}
	if full {
		o["qb"] = p.QueryBlockOffset()
	}
	switch x := p.(type) {
	case *logicalop.DataSource:
		ids := []any{}
		for _, c := range x.Columns {
			ids = append(ids, c.ID)
		}
		o["cols"] = ids
		o["handle"] = lrHandle(x.HandleCols, f)
		o["unmut"] = lrHandle(x.UnMutableHandleCols, f)
		o["pushed"] = lrExprs(x.PushedDownConds, f)
		o["all"] = lrExprs(x.AllConds, f)
		o["all_paths_len"] = len(x.AllPossibleAccessPaths)
		o["paths_len"] = len(x.PossibleAccessPaths)
		if full {
			cols := []any{}
			for _, c := range x.TableInfo.Columns {
				cols = append(cols, []any{c.ID, c.Name.O, c.Offset, sfFtIn(&c.FieldType)})
			}
			idxs := []any{}
			for _, idx := range x.TableInfo.Indices {
				icols := []any{}
				for _, ic := range idx.Columns {
					icols = append(icols, []any{ic.Name.O, ic.Offset, ic.Length})
				}
				idxs = append(idxs, map[string]any{
					"id":        idx.ID,
					"name":      idx.Name.O,
					"cols":      icols,
					"unique":    idx.Unique,
					"primary":   idx.Primary,
					"state":     int(idx.State),
					"mv":        idx.MVIndex,
					"invisible": idx.Invisible,
					"cond":      idx.ConditionExprString,
				})
			}
			o["tbl"] = map[string]any{
				"id":            x.TableInfo.ID,
				"name":          x.TableInfo.Name.O,
				"db":            x.DBName.O,
				"pk_handle":     x.TableInfo.PKIsHandle,
				"common_handle": x.TableInfo.IsCommonHandle,
				"cols":          cols,
				"indices":       idxs,
			}
			o["tbl_cols"] = lrExprs(x.TblCols, f)
			common := []any{}
			for _, c := range x.CommonHandleCols {
				common = append(common, c.UniqueID)
			}
			o["common_cols"] = common
			clens := []any{}
			for _, l := range x.CommonHandleLens {
				clens = append(clens, l)
			}
			o["common_lens"] = clens
			paths := []any{}
			for _, path := range x.AllPossibleAccessPaths {
				fcols := []any{}
				for _, fc := range path.FullIdxCols {
					if fc == nil {
						fcols = append(fcols, nil)
					} else {
						fcols = append(fcols, fc.UniqueID)
					}
				}
				flens := []any{}
				for _, fl := range path.FullIdxColLens {
					flens = append(flens, fl)
				}
				idxName := ""
				if path.Index != nil {
					idxName = path.Index.Name.O
				}
				paths = append(paths, map[string]any{
					"int_handle":    path.IsIntHandlePath,
					"common_handle": path.IsCommonHandlePath,
					"index":         idxName,
					"full_cols":     fcols,
					"full_lens":     flens,
					"store":         int(path.StoreType),
				})
			}
			o["all_paths"] = paths
		}
	case *logicalop.LogicalSelection:
		o["conds"] = lrExprs(x.Conditions, f)
	case *logicalop.LogicalProjection:
		o["exprs"] = lrExprs(x.Exprs, f)
		o["nodelay"] = x.CalculateNoDelay
	case *logicalop.LogicalLimit:
		o["offset"], o["count"] = x.Offset, x.Count
	case *logicalop.LogicalSort:
		o["by"] = lrBy(x.ByItems, f)
	case *logicalop.LogicalTopN:
		o["by"] = lrBy(x.ByItems, f)
		o["offset"], o["count"] = x.Offset, x.Count
	case *logicalop.LogicalTableDual:
		o["rows"] = x.RowCount
	case *logicalop.LogicalAggregation:
		aggs := []any{}
		for _, a := range x.AggFuncs {
			aggs = append(aggs, []any{a.Name, lrExprs(a.Args, f), a.HasDistinct, int(a.Mode), lrBy(a.OrderByItems, f), sfFtIn(a.RetTp)})
		}
		o["aggs"] = aggs
		o["gby"] = lrExprs(x.GroupByItems, f)
		o["prefer_agg_type"] = x.PreferAggType
		o["prefer_agg_to_cop"] = x.PreferAggToCop
	default:
		panic("arDump: " + p.TP())
	}
	return o
}

// ---------------------------------------------------------------- exec

func aggrulesExec(op string, p []json.RawMessage) (out any, err error) {
	arMu.Lock()
	defer arMu.Unlock()
	lrMu.Lock()
	defer lrMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)
	switch op {
	case "rules":
		sctx := rbSession(rbDefaultOpts)
		vars := sctx.GetSessionVars()
		opts := arg[arOpts](p, 4)
		prevSkew := vars.EnableSkewDistinctAgg
		prevPush := vars.AllowAggPushDown
		vars.EnableSkewDistinctAgg = opts.Skew
		vars.AllowAggPushDown = opts.AggPushDown
		defer func() {
			vars.EnableSkewDistinctAgg = prevSkew
			vars.AllowAggPushDown = prevPush
		}()

		lp, err := lrBuild(sctx, arg[[]string](p, 0), arg[string](p, 1))
		if err != nil {
			return map[string]any{"err": vec.GoString(err.Error())}, nil
		}
		if s := arSupported(lp); s != "" {
			return map[string]any{"unsupported": s}, nil
		}
		preOpt := optimizetrace.DefaultLogicalOptimizeOption()
		for _, name := range arg[[]string](p, 2) {
			r := arRules[name]
			if r == nil {
				return nil, fmt.Errorf("aggrules: unknown pre rule %s", name)
			}
			lp, _, err = r.Optimize(context.Background(), lp, preOpt)
			if err != nil {
				return map[string]any{"err": vec.GoString(err.Error())}, nil
			}
			if s := arSupported(lp); s != "" {
				return map[string]any{"unsupported": s}, nil
			}
		}
		res := map[string]any{
			"in":      arDump(sctx, lp, true),
			"plan_id": vars.PlanID.Load(),
			"col_id":  vars.PlanColumnID.Load(),
		}
		tracer := &tracing.LogicalOptimizeTracer{}
		opt := optimizetrace.DefaultLogicalOptimizeOption().WithEnableOptimizeTracer(tracer)
		steps := []any{}
		for i, name := range arg[[]string](p, 3) {
			r := arRules[name]
			if r == nil {
				return nil, fmt.Errorf("aggrules: unknown rule %s", name)
			}
			rname := r.Name()
			opt.AppendBeforeRuleOptimize(i, rname, func() *tracing.PlanTrace { return &tracing.PlanTrace{} })
			func() {
				defer func() {
					if rec := recover(); rec != nil {
						steps = append(steps, map[string]any{"rule": rname, "panic": vec.GoString(fmt.Sprint(rec))})
						lp = nil
					}
				}()
				lp, _, err = r.Optimize(context.Background(), lp, opt)
			}()
			if lp == nil {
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
			if s := arSupported(lp); s != "" {
				steps = append(steps, map[string]any{"rule": rname, "unsupported": s, "trace": trace})
				break
			}
			steps = append(steps, map[string]any{"rule": rname, "plan": arDump(sctx, lp, false), "trace": trace})
		}
		res["steps"] = steps
		return res, nil
	}
	return nil, fmt.Errorf("aggrules: unknown op %s", op)
}

// ---------------------------------------------------------------- generate

var arDDLs = []string{
	"CREATE TABLE sbtest1 (id INT NOT NULL AUTO_INCREMENT, k INT NOT NULL DEFAULT '0', c CHAR(120) NOT NULL DEFAULT '', pad CHAR(60) NOT NULL DEFAULT '', PRIMARY KEY (id), KEY k_1 (k))",
	"CREATE TABLE t (a INT NOT NULL, b INT, c INT NOT NULL, d INT NOT NULL, e INT, f INT, g VARCHAR(20), h DOUBLE, i BIGINT UNSIGNED, PRIMARY KEY (a), UNIQUE KEY uk_cd (c, d), UNIQUE KEY uk_f (f), UNIQUE KEY uk_g_pref (g(5)), KEY idx_b (b), KEY idx_bc (b, c))",
	"CREATE TABLE t_common (x VARCHAR(10) COLLATE utf8mb4_general_ci NOT NULL, y INT NOT NULL, z INT, PRIMARY KEY (x, y) CLUSTERED, KEY idx_z (z))",
	"CREATE TABLE t_nonclust (x VARCHAR(10) NOT NULL, y INT, PRIMARY KEY (x) NONCLUSTERED)",
	"CREATE TABLE t_enum (id INT NOT NULL PRIMARY KEY, en ENUM('a', 'b', 'c'), st SET('x', 'y', 'z'), KEY idx_en (en), KEY idx_st (st))",
}

var arRejected int

func arAdd(g *vec.Gen, src, sql string, pre, rules []string, opts arOpts) bool {
	g.Add(src, "rules", arDDLs, sql, pre, rules, opts)
	out, _ := aggrulesExec("rules", g.Calls[len(g.Calls)-1].Args)
	m := out.(map[string]any)
	_, e := m["err"]
	_, u := m["unsupported"]
	if !e && !u {
		arRejected = 0
		return true
	}
	g.Calls = g.Calls[:len(g.Calls)-1]
	if arRejected++; arRejected > 200 {
		panic(fmt.Sprintf("aggrules: every query rejected: %s %v", sql, m))
	}
	return false
}

type arCase struct {
	src   string
	sql   string
	pre   []string
	rules []string
	opts  arOpts
}

var arFixed = []arCase{
	// ---- Sysbench read-only aggregation queries (D09.9 spec §1, §7.2) ----
	{"sys/sysbench", "SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		[]string{"column_prune"},
		[]string{"build_keys", "aggregation_eliminate", "projection_eliminate", "max_min_eliminate", "predicate_push_down", "aggregation_push_down"},
		arOpts{}},
	{"sys/sysbench", "SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		[]string{"column_prune"},
		[]string{"build_keys", "aggregation_eliminate", "projection_eliminate", "max_min_eliminate", "predicate_push_down", "aggregation_push_down"},
		arOpts{}},

	// ---- BuildKeySolver + BuildKeyInfo across all operators ----
	{"sys/buildkeys", "SELECT id, k, c FROM sbtest1 WHERE id = 10",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b, c, d, f, g FROM t WHERE a = 1",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b, c, d, f FROM t WHERE c = 1 AND d = 2",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b, f FROM t WHERE f = 1",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b FROM t WHERE b = 1",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT x, y, z FROM t_common WHERE x = 'a' AND y = 1",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT x, y FROM t_nonclust WHERE x = 'a'",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b FROM t ORDER BY b LIMIT 1",
		[]string{"topn_push_down"}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b FROM t LIMIT 1",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b FROM t LIMIT 5",
		[]string{}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a, b FROM t WHERE 1 = 0",
		[]string{"predicate_push_down"}, []string{"build_keys"}, arOpts{}},
	{"sys/buildkeys", "SELECT a + 1, a FROM t",
		[]string{}, []string{"build_keys"}, arOpts{}},

	// ---- AggregationEliminator (TestSingleRuleTraceStep, TestAggPrune, all agg funcs) ----
	{"sys/elim", "SELECT MIN(DISTINCT a) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, MIN(b), MAX(e), SUM(b), AVG(b), SUM(i) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, COUNT(b) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, COUNT(c) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, COUNT(DISTINCT b, e) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, BIT_AND(b), BIT_OR(b), BIT_XOR(b) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, BIT_AND(c) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, BIT_OR(h) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, GROUP_CONCAT(b) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT SUM(b) FROM t GROUP BY c, d, e",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT tt.a, SUM(tt.b) FROM (SELECT a, b FROM t) tt GROUP BY tt.a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate", "projection_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT COUNT(1) FROM (SELECT COUNT(1), a AS b FROM t GROUP BY a) tt GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, APPROX_COUNT_DISTINCT(a, b) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	// Issue 23436: tryToEliminateDistinct over Keys and UniqueKeys.
	{"sys/elim", "SELECT COUNT(DISTINCT a) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT COUNT(DISTINCT a), SUM(DISTINCT a) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT COUNT(DISTINCT a), SUM(DISTINCT f) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT COUNT(DISTINCT e) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT COUNT(DISTINCT f), AVG(b) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT COUNT(DISTINCT c, d) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT COUNT(DISTINCT a + 1) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},
	{"sys/elim", "SELECT a, MIN(b) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_eliminate"}, arOpts{}},

	// ---- SkewDistinctAggRewriter (tidb_opt_skew_distinct_agg = ON) ----
	{"sys/skew", "SELECT b, COUNT(a), COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, SUM(a), COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, AVG(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, SUM(DISTINCT e), MAX(c), MIN(d) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b + 1, COUNT(DISTINCT e) FROM t GROUP BY b + 1",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b + b, COUNT(DISTINCT e) FROM t GROUP BY b + b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, COUNT(1), COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	// Non-qualifying skew queries (must remain unchanged).
	{"sys/skew", "SELECT COUNT(DISTINCT e) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, COUNT(DISTINCT a), COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, COUNT(DISTINCT a, e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, AVG(a), COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, BIT_OR(a), COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, COUNT(DISTINCT e + 1) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	{"sys/skew", "SELECT b, GROUP_CONCAT(a ORDER BY c), COUNT(DISTINCT e) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},
	// Upstream pitfall (#637): constant DISTINCT argument panics in Go at rule_aggregation_skew_rewrite.go:132.
	{"sys/skew", "SELECT b, COUNT(DISTINCT 1) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"skew_distinct_agg_rewrite"}, arOpts{Skew: true}},

	// ---- MaxMinEliminator (single, multi, composite index, common handle, ENUM/SET, const, expr) ----
	{"sys/maxmin", "SELECT MAX(a) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MIN(a) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(e) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MIN(b) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(1) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(b + 1) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(en) FROM t_enum",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MIN(st) FROM t_enum",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(a) FROM t GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(a), SUM(b) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	// Multi max/min: indexed (splits -> D09.3 boundary in Rust Part 1) and non-indexed (kept).
	{"sys/maxmin", "SELECT MAX(a) - MIN(a) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(a), MIN(b) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(a), MIN(a) FROM t WHERE a > 5",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(c), MIN(c) FROM t WHERE b = 1",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(e), MIN(e) FROM t WHERE b = 1",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(a), MIN(a) FROM t WHERE b = 1 AND e = 2",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(x), MIN(x) FROM t_common",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(y), MIN(y) FROM t_common WHERE x = 'a'",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(a + 1), MIN(a) FROM t",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},
	{"sys/maxmin", "SELECT MAX(a), MIN(a) FROM t WHERE a IN (1, 2, 3)",
		[]string{"column_prune", "build_keys"}, []string{"max_min_eliminate"}, arOpts{}},

	// ---- AggregationPushDownSolver (elim + merge across projection + side effects + eval type + order by) ----
	{"sys/pushdown", "SELECT SUM(x) FROM (SELECT k + 1 AS x FROM sbtest1) s",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT b, SUM(x) FROM (SELECT a + 1 AS x, b FROM t) s GROUP BY b",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT SUM(x) FROM (SELECT RAND() AS x FROM sbtest1) s",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT COUNT(1) FROM (SELECT RAND() AS x FROM sbtest1) s GROUP BY x",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT GROUP_CONCAT(x ORDER BY y DESC) FROM (SELECT a + 1 AS x, b + 2 AS y FROM t) s",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT GROUP_CONCAT(x ORDER BY y) FROM (SELECT a + 1 AS x, RAND() AS y FROM t) s",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT MIN(b) FROM t GROUP BY a",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
	{"sys/pushdown", "SELECT SUM(x) FROM (SELECT CAST(a AS CHAR) AS x FROM t) s",
		[]string{"column_prune", "build_keys"}, []string{"aggregation_push_down"}, arOpts{}},
}

var arFullSeq = []string{
	"build_keys", "aggregation_eliminate", "skew_distinct_agg_rewrite",
	"projection_eliminate", "max_min_eliminate", "predicate_push_down", "aggregation_push_down",
}

func aggrulesGenerate(g *vec.Gen, rng *rand.Rand) {
	for _, c := range arFixed {
		arAdd(g, c.src, c.sql, c.pre, c.rules, c.opts)
	}
	// Randomized single-table and derived-table aggregation queries.
	for n := 0; n < 300; {
		sql, opts := arRandQuery(rng)
		rules := arFullSeq
		if rng.IntN(3) == 0 {
			rules = []string{arFullSeq[rng.IntN(len(arFullSeq))]}
		}
		pre := []string{"column_prune"}
		if rules[0] != "build_keys" {
			pre = []string{"column_prune", "build_keys"}
		}
		if arAdd(g, "rand/agg", sql, pre, rules, opts) {
			n++
		}
	}
}

type arTable struct {
	name string
	cols []string
	ints []string
	keys []string
}

var arTables = []arTable{
	{"sbtest1", []string{"id", "k", "c", "pad"}, []string{"id", "k"}, []string{"id"}},
	{"t", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}, []string{"a", "b", "c", "d", "e", "f"}, []string{"a", "c, d", "f"}},
	{"t_common", []string{"x", "y", "z"}, []string{"y", "z"}, []string{"x, y"}},
}

func arRandQuery(rng *rand.Rand) (string, arOpts) {
	tbl := lrPick(rng, arTables)
	opts := arOpts{Skew: rng.IntN(4) == 0}

	switch rng.IntN(5) {
	case 0: // Scalar max/min (1 or 2 funcs)
		c1 := lrPick(rng, tbl.cols)
		f1 := lrPick(rng, []string{"MAX", "MIN"})
		sel := fmt.Sprintf("%s(%s)", f1, c1)
		if rng.IntN(2) == 0 {
			c2 := lrPick(rng, tbl.cols)
			f2 := lrPick(rng, []string{"MAX", "MIN"})
			sel += fmt.Sprintf(", %s(%s)", f2, c2)
		}
		q := "SELECT " + sel + " FROM " + tbl.name
		if rng.IntN(2) == 0 {
			ic := lrPick(rng, tbl.ints)
			op := lrPick(rng, []string{"=", ">", "<", ">="})
			q += fmt.Sprintf(" WHERE %s %s %d", ic, op, rng.IntN(20))
		}
		return q, opts
	case 1: // GROUP BY key or non-key with various agg funcs
		gby := lrPick(rng, tbl.cols)
		if rng.IntN(2) == 0 {
			gby = lrPick(rng, tbl.keys)
		}
		fn := lrPick(rng, []string{"MIN", "MAX", "SUM", "AVG", "COUNT", "BIT_AND", "BIT_OR", "BIT_XOR"})
		arg := lrPick(rng, tbl.ints)
		dist := ""
		if rng.IntN(3) == 0 && (fn == "COUNT" || fn == "SUM" || fn == "AVG" || fn == "MIN" || fn == "MAX") {
			dist = "DISTINCT "
		}
		q := fmt.Sprintf("SELECT %s, %s(%s%s) FROM %s", gby, fn, dist, arg, tbl.name)
		if rng.IntN(3) == 0 {
			q += fmt.Sprintf(" WHERE %s > %d", lrPick(rng, tbl.ints), rng.IntN(10))
		}
		q += " GROUP BY " + gby
		return q, opts
	case 2: // Skew distinct pattern
		gby := lrPick(rng, tbl.ints)
		c1 := lrPick(rng, tbl.ints)
		c2 := lrPick(rng, tbl.cols)
		fn1 := lrPick(rng, []string{"COUNT", "SUM", "MAX", "MIN"})
		fn2 := lrPick(rng, []string{"COUNT", "SUM", "AVG"})
		q := fmt.Sprintf("SELECT %s, %s(%s), %s(DISTINCT %s) FROM %s GROUP BY %s", gby, fn1, c1, fn2, c2, tbl.name, gby)
		opts.Skew = true
		return q, opts
	case 3: // Agg over derived projection
		c1 := lrPick(rng, tbl.ints)
		c2 := lrPick(rng, tbl.ints)
		fn := lrPick(rng, []string{"SUM", "MAX", "MIN", "COUNT"})
		inner := fmt.Sprintf("SELECT %s + %d AS x, %s AS y FROM %s", c1, 1+rng.IntN(5), c2, tbl.name)
		if rng.IntN(4) == 0 {
			inner = fmt.Sprintf("SELECT RAND() AS x, %s AS y FROM %s", c2, tbl.name)
		}
		q := fmt.Sprintf("SELECT %s(x) FROM (%s) s", fn, inner)
		if rng.IntN(2) == 0 {
			q += " GROUP BY y"
		}
		return q, opts
	default: // DISTINCT with optional WHERE + ORDER BY
		c := lrPick(rng, tbl.cols)
		q := fmt.Sprintf("SELECT DISTINCT %s FROM %s", c, tbl.name)
		if rng.IntN(2) == 0 {
			ic := lrPick(rng, tbl.ints)
			q += fmt.Sprintf(" WHERE %s BETWEEN %d AND %d", ic, rng.IntN(10), 10+rng.IntN(20))
		}
		if rng.IntN(2) == 0 {
			q += " ORDER BY " + c
		}
		return q, opts
	}
}

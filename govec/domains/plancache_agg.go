package domains

// Domain "plancache", op "agg_cache": prepared aggregation & DISTINCT plan-cache
// cacheability (`isPlanCacheable` / `isPhysicalPlanCacheable`), `CloneForPlanCache`, and
// parameter range rebuild (`RebuildPlan4CachedPlan` / `rebuildRange` /
// `buildRangeForTableScan` / `buildRangeForIndexScan` / `isSafeRange`) across
// `FinalAgg -> TableReader/IndexReader -> PartialAgg -> TableScan/IndexScan` and
// `StreamAgg -> Projection -> PointGet`.
//
// Args: [tables_json, sql, params_list] where tables_json is []string of TableInfo JSON
// and params_list is [][]int64 (params_list[0] builds and caches the plan;
// params_list[1..] test RebuildPlan4CachedPlan).
// Out: {"tree": tp-tree, "cacheable": bool, "reason": string, "clone_ok": bool,
//       "init_ranges": [...], "rebuilds": [{"ok": bool, "ranges": [...]|null}, ...]}.

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	_ "unsafe" // go:linkname

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/sessionctx/stmtctx"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/ranger"
)

//go:linkname pcIsPlanCacheable github.com/pingcap/tidb/pkg/planner/core.isPlanCacheable
func pcIsPlanCacheable(sctx base.PlanContext, p base.Plan, paramNum, limitParamNum int, hasSubQuery bool) (bool, string)

func pcTree(p base.PhysicalPlan) map[string]any {
	o := map[string]any{"tp": p.TP()}
	switch x := p.(type) {
	case *core.PhysicalTableReader:
		o["tbl"] = pcTree(x.GetTablePlan())
	case *core.PhysicalIndexReader:
		if len(x.IndexPlans) > 0 {
			o["idx"] = pcTree(x.IndexPlans[len(x.IndexPlans)-1])
		}
	case *core.PhysicalIndexLookUpReader:
		if len(x.IndexPlans) > 0 {
			o["idx"] = pcTree(x.IndexPlans[len(x.IndexPlans)-1])
		}
		if len(x.TablePlans) > 0 {
			o["tbl"] = pcTree(x.TablePlans[len(x.TablePlans)-1])
		}
	case *core.PhysicalIndexMergeReader:
		parts := []any{}
		for _, pp := range x.PartialPlans {
			if len(pp) > 0 {
				parts = append(parts, pcTree(pp[len(pp)-1]))
			}
		}
		o["parts"] = parts
		if len(x.TablePlans) > 0 {
			o["tbl"] = pcTree(x.TablePlans[len(x.TablePlans)-1])
		}
	}
	kids := []any{}
	for _, c := range p.Children() {
		kids = append(kids, pcTree(c))
	}
	o["children"] = kids
	return o
}

func pcFormatRanges(rs []*ranger.Range) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.String()
	}
	return out
}

func pcDumpRanges(p base.PhysicalPlan) []any {
	var out []any
	var walk func(n base.PhysicalPlan)
	walk = func(n base.PhysicalPlan) {
		switch x := n.(type) {
		case *core.PhysicalTableScan:
			out = append(out, map[string]any{"tp": "TableScan", "ranges": pcFormatRanges(x.Ranges)})
		case *core.PhysicalIndexScan:
			out = append(out, map[string]any{"tp": "IndexScan", "ranges": pcFormatRanges(x.Ranges)})
		case *core.PointGetPlan:
			if x.Handle != nil {
				out = append(out, map[string]any{"tp": "PointGet", "handle": x.Handle.String()})
			} else {
				vals := make([]string, len(x.IndexValues))
				for i, v := range x.IndexValues {
					vals[i] = v.String()
				}
				out = append(out, map[string]any{"tp": "PointGet", "idx_vals": vals})
			}
		case *core.PhysicalTableReader:
			if x.GetTablePlan() != nil {
				walk(x.GetTablePlan())
			}
		case *core.PhysicalIndexReader:
			if len(x.IndexPlans) > 0 {
				walk(x.IndexPlans[len(x.IndexPlans)-1])
			}
		case *core.PhysicalIndexLookUpReader:
			if len(x.IndexPlans) > 0 {
				walk(x.IndexPlans[len(x.IndexPlans)-1])
			}
		case *core.PhysicalIndexMergeReader:
			for _, pp := range x.PartialPlans {
				if len(pp) > 0 {
					walk(pp[len(pp)-1])
				}
			}
		}
		for _, c := range n.Children() {
			walk(c)
		}
	}
	walk(p)
	return out
}

func pcIntExprs(vals []int64) []expression.Expression {
	es := make([]expression.Expression, len(vals))
	for i, v := range vals {
		es[i] = &expression.Constant{
			Value:   types.NewIntDatum(v),
			RetType: types.NewFieldType(mysql.TypeLonglong),
		}
	}
	return es
}

func plancacheAggExec(args []json.RawMessage) (any, error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)

	tjs := arg[[]string](args, 0)
	sql := arg[string](args, 1)
	paramsList := arg[[][]int64](args, 2)

	sctx, restore := fbSession()
	defer restore()
	vars := sctx.GetSessionVars()
	oldSC := vars.StmtCtx
	defer func() {
		vars.StmtCtx = oldSC
		vars.PlanCacheParams.Reset()
		vars.EnablePreparedPlanCache = false
	}()
	vars.StmtCtx = stmtctx.NewStmtCtx()
	vars.EnablePreparedPlanCache = true
	vars.SQLMode = mysql.ModeOnlyFullGroupBy

	var tbls []*model.TableInfo
	for _, s := range tjs {
		t := &model.TableInfo{}
		must(json.Unmarshal([]byte(s), t))
		tbls = append(tbls, t)
	}
	is := infoschema.MockInfoSchema(tbls)
	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return nil, err
	}
	// PREPARE phase: plan cache tracker is not enabled yet (UseCache == false).
	pcStmt, _, _, err := core.GeneratePlanCacheStmtWithAST(context.Background(), sctx, true, sql, stmt, is)
	if err != nil {
		return nil, err
	}
	// EXECUTE #1 phase: enable plan cache, bind params, optimize.
	vars.StmtCtx = stmtctx.NewStmtCtx()
	vars.StmtCtx.EnablePlanCache()
	if err := core.SetParameterValuesIntoSCtx(sctx.GetPlanCtx(), false, pcStmt.Params, pcIntExprs(paramsList[0])); err != nil {
		return nil, err
	}
	nodeW := resolve.NewNodeW(pcStmt.PreparedAst.Stmt)
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.InPrepare, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: is})); err != nil {
		return nil, err
	}
	hintProcessor := hint.NewQBHintHandler(vars.StmtCtx)
	nodeW.Node.Accept(hintProcessor)
	vars.PlanID.Store(0)
	vars.PlanColumnID.Store(0)
	vars.StmtCtx.InPreparedPlanBuilding = true
	builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, hintProcessor)
	p, err := builder.Build(context.Background(), nodeW)
	vars.StmtCtx.InPreparedPlanBuilding = false
	if err != nil {
		return nil, err
	}
	lp, ok := p.(base.LogicalPlan)
	if !ok {
		return nil, fmt.Errorf("expected logical plan, got %T", p)
	}
	flag := odAdjustOptimizationFlags(builder.GetOptFlag(), lp)
	run := flag &^ (rule.FlagCollectPredicateColumnsPoint | rule.FlagSyncWaitStatsLoadPoint)
	vars.StmtCtx.InPreparedPlanBuilding = true
	final, _, err := core.DoOptimize(context.Background(), sctx.GetPlanCtx(), run, lp)
	vars.StmtCtx.InPreparedPlanBuilding = false
	if err != nil {
		return nil, err
	}

	cacheable, reason := pcIsPlanCacheable(sctx.GetPlanCtx(), final, len(paramsList[0]), 0, false)
	_, cloneOk := final.CloneForPlanCache(sctx.GetPlanCtx())

	rebuilds := make([]any, 0, len(paramsList)-1)
	if cacheable && cloneOk {
		for _, params := range paramsList[1:] {
			cloned, ok := final.CloneForPlanCache(sctx.GetPlanCtx())
			if !ok {
				rebuilds = append(rebuilds, map[string]any{"ok": false, "ranges": nil})
				continue
			}
			vars.StmtCtx = stmtctx.NewStmtCtx()
			vars.StmtCtx.EnablePlanCache()
			if err := core.SetParameterValuesIntoSCtx(sctx.GetPlanCtx(), false, pcStmt.Params, pcIntExprs(params)); err != nil {
				return nil, err
			}
			rebuiltOk := core.RebuildPlan4CachedPlan(cloned)
			if rebuiltOk {
				rebuilds = append(rebuilds, map[string]any{
					"ok":     true,
					"ranges": pcDumpRanges(cloned.(base.PhysicalPlan)),
				})
			} else {
				rebuilds = append(rebuilds, map[string]any{"ok": false, "ranges": nil})
			}
		}
	}

	return map[string]any{
		"tree":        pcTree(final),
		"cacheable":   cacheable,
		"reason":      vec.GoString(reason),
		"clone_ok":    cloneOk,
		"init_ranges": pcDumpRanges(final),
		"rebuilds":    rebuilds,
	}, nil
}

func plancacheAggGenerate(g *vec.Gen, _ *rand.Rand) {
	sbDDL := []string{
		"CREATE TABLE sbtest1 (id INT NOT NULL AUTO_INCREMENT, k INT NOT NULL DEFAULT '0', c CHAR(120) NOT NULL DEFAULT '', pad CHAR(60) NOT NULL DEFAULT '', PRIMARY KEY (id), KEY k_1 (k))",
	}
	is, err := rbIS(sbDDL)
	must(err)
	tbl, err := is.TableByName(context.Background(), pmodel.NewCIStr("test"), pmodel.NewCIStr("sbtest1"))
	must(err)
	b, err := json.Marshal(tbl.Meta())
	must(err)
	sbTables := []string{string(b)}
	_ = ast.SelectStmt{}
	cases := []struct {
		src    string
		sql    string
		params [][]int64
	}{
		{
			"sys/agg_sum_range",
			"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN ? AND ?",
			[][]int64{{1, 10}, {1, 10}, {2, 5}, {5, 5}, {200, 300}, {10, 1}},
		},
		{
			"sys/agg_distinct_range",
			"SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN ? AND ? ORDER BY c",
			[][]int64{{1, 10}, {1, 10}, {20, 40}, {5, 5}, {10, 1}},
		},
		{
			"sys/agg_multi_range",
			"SELECT COUNT(*), MIN(k), MAX(k), AVG(k) FROM sbtest1 WHERE id BETWEEN ? AND ?",
			[][]int64{{1, 10}, {1, 10}, {3, 8}, {50, 100}},
		},
		{
			"sys/agg_group_by_having",
			"SELECT k, COUNT(*), SUM(id) FROM sbtest1 WHERE id BETWEEN ? AND ? GROUP BY k HAVING SUM(id) > 5 ORDER BY k",
			[][]int64{{1, 10}, {1, 10}, {5, 25}},
		},
		{
			"sys/agg_index_range",
			"SELECT COUNT(k) FROM sbtest1 WHERE k BETWEEN ? AND ?",
			[][]int64{{1, 100}, {1, 100}, {10, 50}, {50, 10}},
		},
		{
			"sys/agg_index_distinct",
			"SELECT DISTINCT k FROM sbtest1 WHERE k BETWEEN ? AND ?",
			[][]int64{{1, 100}, {1, 100}, {20, 60}},
		},
		{
			"sys/agg_hash_group_c",
			"SELECT c, SUM(k) FROM sbtest1 WHERE id BETWEEN ? AND ? GROUP BY c",
			[][]int64{{1, 10}, {1, 10}, {15, 25}},
		},
		{
			"sys/agg_stream_index_k",
			"SELECT k, COUNT(*) FROM sbtest1 WHERE k BETWEEN ? AND ? GROUP BY k",
			[][]int64{{1, 100}, {1, 100}, {5, 15}},
		},
		{
			"sys/agg_point_get",
			"SELECT SUM(k) FROM sbtest1 WHERE id = ?",
			[][]int64{{5}, {5}, {42}},
		},
		{
			"sys/index_merge_union",
			"SELECT * FROM sbtest1 WHERE id = ? OR k = ?",
			[][]int64{{1, 2}, {1, 2}, {10, 20}, {100, 200}},
		},
		{
			"sys/index_merge_intersection",
			"SELECT /*+ USE_INDEX_MERGE(sbtest1, PRIMARY, k_1) */ * FROM sbtest1 WHERE id = ? AND k = ?",
			[][]int64{{1, 2}, {1, 2}, {10, 20}},
		},
		{
			"sys/index_merge_union_limit",
			"SELECT * FROM sbtest1 WHERE id = ? OR k = ? LIMIT 5",
			[][]int64{{1, 2}, {1, 2}, {10, 20}},
		},
	}
	for _, c := range cases {
		g.Add(c.src, "agg_cache", sbTables, c.sql, c.params)
	}
}

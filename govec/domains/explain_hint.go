package domains

// Records of domain "explain" for the plan hints of the statements summary (PLAN_HINT) and
// EXPLAIN FORMAT = 'hint' (tidb-rs spec D14.2 §6, #878). They come after every other explain
// record, so earlier records stay byte-identical.
//   - "plan_hint": [ddls, sql, opts] -> optimizes the statement as "plan_encode" / "binary_plan"
//     (with TiFlash opts when set), runs GenHintsFromFlatPlan(FlattenPhysicalPlan(p, false)),
//     and returns {"hint": RestoreOptimizerHints(hints), "each": [RestoreTableOptimizerHint(h)...]}
//     (plus "explain_hint": ex.Rows[0][0] when sql is EXPLAIN FORMAT = 'hint' ...), or
//     {"err", "code"}.
//   - "plan_hint_execute": the same arguments; the plan is wrapped in an Execute
//     (FlatPhysicalPlan.InExecute = true): unlike EncodeFlatPlan / BinaryPlanStrFromFlatPlan,
//     GenHintsFromFlatPlan still generates hints for the inner plan.

import (
	"encoding/json"
	"fmt"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
)

// explainHintCoverage: the ops of the plan hint records (merged into explainCoverage).
var explainHintCoverage = map[string]vec.Coverage{
	"plan_hint": {Min: 100, GoFuncs: []string{
		"pkg/planner/core/hint_utils.go:GenHintsFromFlatPlan",
		"pkg/planner/core/hint_utils.go:GenHintsFromPhysicalPlan",
		"pkg/planner/core/hint_utils.go:extractOrderedPhysicalJoinGroup",
		"pkg/planner/core/hint_utils.go:extractTableAsName",
		"pkg/planner/core/hint_utils.go:genHintTblForJoinNodes",
		"pkg/planner/core/hint_utils.go:genHintTblForSingleJoinNode",
		"pkg/planner/core/hint_utils.go:genHintsFromSingle",
		"pkg/planner/core/hint_utils.go:genJoinMethodHintForSinglePhysicalJoin",
		"pkg/planner/core/hint_utils.go:genJoinOrderHintFromRootPhysicalJoin",
		"pkg/planner/core/hint_utils.go:getTableName",
		"pkg/util/hint/hint.go:RemoveDuplicatedHints",
		"pkg/util/hint/hint_processor.go:RestoreOptimizerHints",
		"pkg/util/hint/hint_processor.go:RestoreTableOptimizerHint",
		"pkg/util/hint/hint_query_block.go:GenerateQBName",
	}},
	"plan_hint_execute": {Min: 6, GoFuncs: []string{
		"pkg/planner/core/hint_utils.go:GenHintsFromFlatPlan",
		"pkg/util/hint/hint_processor.go:RestoreOptimizerHints",
	}},
}

// exExecPlanHint: the "plan_hint" op, and the "plan_hint_execute" op when wrapExecute.
func exExecPlanHint(p []json.RawMessage, wrapExecute bool) (any, error) {
	return exExecFlatPlan(p, wrapExecute, func(_ base.PlanContext, flat *core.FlatPhysicalPlan) (any, error) {
		hints := core.GenHintsFromFlatPlan(flat)
		restored := utilhint.RestoreOptimizerHints(hints)
		each := make([]any, len(hints))
		for i, h := range hints {
			each[i] = vec.GoString(utilhint.RestoreTableOptimizerHint(h))
		}
		if !wrapExecute && len(flat.Main) > 0 {
			if fromPhys := utilhint.RestoreOptimizerHints(core.GenHintsFromPhysicalPlan(flat.Main[0].Origin)); fromPhys != restored {
				return nil, fmt.Errorf("GenHintsFromPhysicalPlan = %q, GenHintsFromFlatPlan = %q", fromPhys, restored)
			}
		}
		out := map[string]any{
			"hint": vec.GoString(restored),
			"each": each,
		}
		return out, nil
	})
}

// explainHintGenerate appends the plan_hint and plan_hint_execute records (after all earlier
// explain records so earlier vectors stay byte-identical).
func explainHintGenerate(g *vec.Gen, baseQueries, joinQueries []string) {
	defJoin := &exJoinVars{InlMulti: true}
	imJoin := &exJoinVars{InlMulti: true, IndexMergeJoin: true}

	g.Add("sys/plan_hint", "tables", exDDLs)
	for _, q := range baseQueries {
		g.Add("sys/plan_hint", "plan_hint", exDDLs, q, exPlanOpts{})
	}
	for _, q := range joinQueries {
		g.Add("sys/plan_hint", "plan_hint", exDDLs, q, exPlanOpts{Join: defJoin})
	}
	for _, q := range joinQueries[15:23] {
		g.Add("sys/plan_hint", "plan_hint", exDDLs, q, exPlanOpts{Join: imJoin})
	}

	// Extra hint-focused queries: multi-table leading, derived tables (PlannerSelectBlockAsName
	// and guessQBOffset), semi-joins, cartesian joins, mixed-case aliases, and EXPLAIN FORMAT='hint'.
	hintJoinQueries := []string{
		// 3-table and 4-table joins (leading + join methods, inner/left/right, hash_join_probe
		// when the smaller 2-table join is the build side and the single table is the probe side)
		"SELECT t1.c, t2.c, s.pad FROM t t1 JOIN t t2 ON t1.d = t2.d JOIN sbtest1 s ON s.k = t2.b",
		"SELECT t1.c, t2.c, s.pad FROM (t t1 JOIN t t2 ON t1.d = t2.d AND t1.b = 1 AND t1.c = 'x' AND t2.b = 2) RIGHT JOIN sbtest1 s ON s.k = t2.a",
		"SELECT t1.c, t2.c, s.pad FROM t t1 LEFT JOIN t t2 ON t1.d = t2.d LEFT JOIN sbtest1 s ON s.k = t2.b",
		"SELECT t1.c, t2.c, s.pad FROM t t1 RIGHT JOIN t t2 ON t1.d = t2.d JOIN sbtest1 s ON s.id = t2.a",
		"SELECT t1.c, t2.c, s.pad, tu.s FROM t t1 JOIN t t2 ON t1.d = t2.d JOIN sbtest1 s ON s.k = t2.b JOIN tu ON tu.v = t1.b",
		// Derived tables (PlannerSelectBlockAsName): single derived table, 3-table with derived
		// table, derived table with agg/limit, derived table with internal join (guessQBOffset).
		"SELECT dt.id, t2.c FROM (SELECT id, b FROM t WHERE a > 1) dt JOIN t t2 ON dt.b = t2.id",
		"SELECT dt.id, t2.c, s.pad FROM (SELECT id, b FROM t WHERE a > 1) dt JOIN t t2 ON dt.b = t2.id JOIN sbtest1 s ON s.id = t2.a",
		"SELECT dt.k, t1.c FROM (SELECT k, COUNT(*) AS cnt FROM sbtest1 GROUP BY k) dt JOIN t t1 ON dt.k = t1.b",
		"SELECT dt.c, t1.c FROM (SELECT id, c FROM sbtest1 ORDER BY id LIMIT 10) dt JOIN t t1 ON dt.id = t1.id",
		"SELECT dt.c, t1.c FROM t t1 JOIN (SELECT t2.id, t2.c FROM t t2 JOIN tc ON t2.id = tc.k1) dt ON t1.b = dt.id",
		"SELECT dt.c, t1.c, s.pad FROM t t1 JOIN (SELECT t2.id, t2.c FROM t t2 JOIN tc ON t2.id = tc.k1) dt ON t1.b = dt.id JOIN sbtest1 s ON s.id = t1.a",
		// Cartesian join (excluded from leading, still emits hash_join_build)
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2",
		// Mixed-case aliases (lowercased in RestoreTableOptimizerHint)
		"SELECT T1.c, T2.c FROM t AS T1 JOIN t AS T2 ON T1.d = T2.d WHERE T1.b > 1",
		// Agg / Limit / TopN pushdown & index order_index / no_order_index
		"SELECT id, k FROM sbtest1 ORDER BY k DESC LIMIT 5, 10",
		"SELECT k, COUNT(*) FROM sbtest1 GROUP BY k",
		"SELECT a, b FROM t WHERE b > 10 ORDER BY b LIMIT 5",
		"SELECT * FROM tc WHERE k1 = 1 ORDER BY k1, k2",
	}
	for _, q := range hintJoinQueries {
		g.Add("sys/plan_hint", "plan_hint", exDDLs, q, exPlanOpts{Join: defJoin})
	}

	// EXPLAIN FORMAT = 'hint' (FlattenPhysicalPlan unwraps Explain to its TargetPlan, so
	// GenHintsFromFlatPlan yields the target plan's hints).
	for _, q := range []string{
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT a, b FROM t WHERE id = 7",
		"SELECT t1.c, t2.c, s.pad FROM t t1 JOIN t t2 ON t1.b = t2.id JOIN sbtest1 s ON s.id = t2.a WHERE t1.c = 'x' ORDER BY t1.c LIMIT 10",
		"SELECT dt.k, t1.c FROM (SELECT k, COUNT(*) AS cnt FROM sbtest1 GROUP BY k) dt JOIN t t1 ON dt.k = t1.b",
		"SELECT 1, 2 + 3",
	} {
		g.Add("sys/plan_hint", "plan_hint", exDDLs, "EXPLAIN FORMAT = 'hint' "+q, exPlanOpts{Join: defJoin})
	}

	// Execute-wrapped plans: GenHintsFromFlatPlan ignores InExecute and still emits hints.
	for _, q := range []string{
		"SELECT a, b FROM t WHERE id = 7",
		"SELECT * FROM t WHERE id IN (1, 2, 3)",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT k FROM sbtest1 WHERE k BETWEEN 10 AND 50",
		"SELECT c FROM sbtest1 WHERE k = 5 ORDER BY id LIMIT 2, 3",
		"SELECT t1.c, t2.c FROM t t1 JOIN t t2 ON t1.d = t2.d",
		"SELECT 1, 2 + 3",
	} {
		g.Add("sys/plan_hint_execute", "plan_hint_execute", exDDLs, q, exPlanOpts{Join: defJoin})
	}
}

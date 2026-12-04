// The D09.9 functions not covered by aggrules Part 1 nor by the joinreorder domain (which
// covers Part 2, the join pushdown / multi max/min join path): Part 3, the UNION ALL pushdown.

package domains

// aggrulesExempt: the D09.9 functions not covered by govec vectors, with the reason.
func aggrulesExempt() map[string]string {
	part3 := "not ported: Part 3 UNION ALL pushdown path (waits for LogicalUnionAll D09.5; D09.9 spec §3.3)"
	return map[string]string{
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.isDecomposableWithUnion": part3,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.pushAggCrossUnion":       part3,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.splitPartialAgg":         "ported in VSJ-02 (D09.10 spec §3.1); its only caller is the Part 3 UNION ALL pushdown (pushAggCrossUnion, waits for LogicalUnionAll D09.5), so no vector reaches it",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.tryAggPushDownForUnion":  part3,
		"pkg/planner/core/rule_aggregation_push_down.go:appendAggPushDownAcrossUnionTraceStep":             part3,
	}
}

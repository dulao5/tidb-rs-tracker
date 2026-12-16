// The D09.9 functions ported in dulao5/tidb-rs#943 (and #732 for splitPartialAgg) whose
// UNION ALL agg-pushdown govec vectors are deferred to block D09.5 (LogicalUnionAll).

package domains

// aggrulesExempt: the D09.9 functions not covered by aggrules/joinreorder govec vectors yet, with the reason.
func aggrulesExempt() map[string]string {
	unionPushdown := "ported in dulao5/tidb-rs#943 (50/50 converge); UNION ALL agg pushdown vectors deferred to block D09.5 (LogicalUnionAll)"
	return map[string]string{
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.isDecomposableWithUnion": unionPushdown,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.pushAggCrossUnion":       unionPushdown,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.splitPartialAgg":         "ported in VSJ-02 (dulao5/tidb-rs#732); its only caller is pushAggCrossUnion, whose UNION ALL agg pushdown vectors are deferred to block D09.5 (LogicalUnionAll)",
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.tryAggPushDownForUnion":  unionPushdown,
		"pkg/planner/core/rule_aggregation_push_down.go:appendAggPushDownAcrossUnionTraceStep":             unionPushdown,
	}
}

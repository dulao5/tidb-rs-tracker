// The D09.9 functions not covered by aggrules Part 1 (Part 2 join pushdown / multi-max-min join
// and Part 3 UNION ALL pushdown).

package domains

// aggrulesExempt: the D09.9 functions outside Part 1, with the reason.
func aggrulesExempt() map[string]string {
	part2 := "not ported: Part 2 join-pushdown / multi-max-min join path (waits for full LogicalJoin / BuildLogicalJoinSchema, D09.3; D09.9 spec §3.2)"
	part3 := "not ported: Part 3 UNION ALL pushdown path (waits for LogicalUnionAll D09.5 and BuildFinalModeAggregation D10.1; D09.9 spec §3.3)"
	return map[string]string{
		"pkg/planner/core/rule_aggregation_elimination.go:CheckCanConvertAggToProj":            part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.addGbyCol":   part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.checkAllArgsColumn": part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.checkAnyCountAndSum": part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.checkValidJoin":      part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.collectAggFuncs":     part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.collectGbyCols":      part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.decompose":           part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.getAggFuncChildIdx":  part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.getDefaultValues":    part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.isDecomposableWithJoin":  part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.isDecomposableWithUnion": part3,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.makeNewAgg":              part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.pushAggCrossUnion":       part3,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.splitAggFuncsAndGbyCols": part2,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.splitPartialAgg":         part3,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.tryAggPushDownForUnion":  part3,
		"pkg/planner/core/rule_aggregation_push_down.go:AggregationPushDownSolver.tryToPushDownAgg":        part2,
		"pkg/planner/core/rule_aggregation_push_down.go:appendAggPushDownAcrossJoinTraceStep":              part2,
		"pkg/planner/core/rule_aggregation_push_down.go:appendAggPushDownAcrossUnionTraceStep":             part3,
		"pkg/planner/core/rule_max_min_eliminate.go:MaxMinEliminator.composeAggsByInnerJoin":               part2,
		"pkg/planner/core/rule_max_min_eliminate.go:appendEliminateMultiMinMaxTraceStep":                   part2,
	}
}

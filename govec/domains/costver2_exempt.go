// The D10.5 functions the costver2 domain does not cover (from data/func_blocks.tsv and
// tidb-rs specs/VS1-vertical-slice/functions.tsv; regenerate when the coverage list changes).

package domains

// costver2Exempt: the functions of the domain's block no costver2 record covers, with the reason.
func costver2Exempt() map[string]string {
	batch := "ported with the batch point get (tidb-rs VSJ-06); no costver2 record builds one: reached by the findbest records (the cost of the batch point get task in FindBestTask) and tidb-rs unit tests"
	vsj05a := "ported (VS-Join VSJ-05a, tidb-rs specs/D10.3-physical-join spec §11): the cost of the index joins; the findbest index join records (sys/index_join) compare the root cost of every index join they plan"
	portedNoRecord := "ported (tidb-rs plan cost close-out, 2026-12-17): no costver2 record builds the operator; covered by tidb-rs unit tests and the findbest records"
	avgRowSize := "ported (tidb-rs plan cost close-out, 2026-12-17): the average row size the point get executors pass to the closest-adaptive replica read; the sum of GetTableAvgRowSize / GetIndexAvgRowSize (cardinality domain), pinned by the tidb-rs unit test avg_row_size_of_the_point_gets"
	return map[string]string{
		"pkg/planner/core/plan_cost_ver1.go:BatchPointGetPlan.GetAvgRowSize":        avgRowSize,
		"pkg/planner/core/plan_cost_ver1.go:PointGetPlan.GetAvgRowSize":             avgRowSize,
		"pkg/planner/core/plan_cost_ver2.go:BatchPointGetPlan.GetPlanCostVer2":      batch,
		"pkg/planner/core/plan_cost_ver2.go:PhysicalApply.GetPlanCostVer2":          portedNoRecord,
		"pkg/planner/core/plan_cost_ver2.go:PhysicalCTE.GetPlanCostVer2":            portedNoRecord,
		"pkg/planner/core/plan_cost_ver2.go:PhysicalIndexHashJoin.GetPlanCostVer2":  vsj05a,
		"pkg/planner/core/plan_cost_ver2.go:PhysicalIndexJoin.GetPlanCostVer2":      vsj05a,
		"pkg/planner/core/plan_cost_ver2.go:PhysicalIndexJoin.getIndexJoinCostVer2": vsj05a,
		"pkg/planner/core/plan_cost_ver2.go:PhysicalIndexMergeJoin.GetPlanCostVer2": vsj05a,
		"pkg/planner/core/plan_cost_ver2.go:PhysicalUnionAll.GetPlanCostVer2":       portedNoRecord,
		"pkg/planner/core/plan_cost_ver2.go:indexJoinSeekingCostVer2":               vsj05a,
	}
}

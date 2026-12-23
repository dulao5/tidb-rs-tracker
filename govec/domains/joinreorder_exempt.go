// The D09.10 functions not covered by the joinreorder vectors: the legacy join reorder
// framework (tidb-rs specs/D09.10-join-reorder/spec.md §3.3).

package domains

// joinreorderExempt: the D09.10 functions not covered by joinreorder vectors, with the reason.
// The 56 legacy join reorder functions (rule_join_reorder*.go) moved from D09.10 to EXC.B in
// data/func_blocks.tsv (tracker#403 Step 2 Batch 3).
func joinreorderExempt() map[string]string {
	return map[string]string{
		"pkg/planner/core/joinorder/join_order.go:summarizeEdges": "only the give-up branch of joinOrderGreedy.optimize (edges left unused after the greedy connection) calls it; every edge's TES is reachable from SQL there (a Selection-derived edge's TES is all its vertexes), so no query reaches it; tidb-rs pins the branch and its log line with a unit test (join-reorder spec §7.3)",
	}
}

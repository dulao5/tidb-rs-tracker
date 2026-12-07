package domains

// Records of domain "explain" for the binary plan of the slow log and the statements summary
// (tidb-rs spec D14.2 §5, part "binary plan"). They come after every other explain record,
// so the earlier records do not change.
//   - "binary_plan": [ddls, sql, opts(, stats)] -> optimizes the statement as the
//     "plan_encode" op does, then BinaryPlanStrFromFlatPlan(sctx, FlattenPhysicalPlan(p,
//     false)) (the executor's getBinaryPlan path): {"enc": the compressed and encoded binary
//     plan, "pb": the hex of its serialized tipb.ExplainData (decompressed)}, or {"err",
//     "code"}. Without stats the statement trackers are empty ones; with stats the statement context carries the runtime stats and trackers as in
//     the "plan_encode" records (with_runtime_stats, the exec info, act rows, memory, disk).
//   - "binary_plan_execute": the same arguments without stats; the plan is wrapped in an
//     Execute (FlatPhysicalPlan.InExecute): the binary plan is "".
//   - "binary_plan_discarded": [] -> {"enc": plancodec.BinaryPlanDiscardedEncoded}.

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/golang/snappy"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/util/memory"
	"github.com/pingcap/tidb/pkg/util/plancodec"
)

// explainBinaryCoverage: the ops of the binary plan records (merged into explainCoverage).
var explainBinaryCoverage = map[string]vec.Coverage{
	"binary_plan": {Min: 100, GoFuncs: []string{
		"BinaryPlanStrFromFlatPlan",
		"binaryDataFromFlatPlan",
		"binaryOpTreeFromFlatOps",
		"binaryOpFromFlatOp",
	}},
	"binary_plan_execute":   {Min: 5, GoFuncs: []string{"BinaryPlanStrFromFlatPlan", "binaryDataFromFlatPlan"}},
	"binary_plan_discarded": {Min: 1},
}

// exExecBinaryPlan: the "binary_plan" op, and the "binary_plan_execute" op when wrapExecute
// (see the file comment).
func exExecBinaryPlan(p []json.RawMessage, wrapExecute bool) (any, error) {
	return exExecFlatPlan(p, wrapExecute, func(sctx base.PlanContext, flat *core.FlatPhysicalPlan) (any, error) {
		// getRuntimeInfo searches the statement trackers, which a session never leaves nil
		// (ResetContextOfStmt); a record without stats gets empty ones (exExecFlatPlan
		// restores the previous trackers).
		sc := sctx.GetSessionVars().StmtCtx
		if sc.MemTracker == nil {
			sc.MemTracker = memory.NewTracker(memory.LabelForSQLText, -1)
		}
		if sc.DiskTracker == nil {
			sc.DiskTracker = memory.NewTracker(memory.LabelForSQLText, -1)
		}
		enc := core.BinaryPlanStrFromFlatPlan(sctx, flat)
		return exBinaryOut(enc)
	})
}

// exBinaryOut: the encoded binary plan and the hex of its serialized tipb.ExplainData.
func exBinaryOut(enc string) (any, error) {
	out := map[string]any{"enc": enc}
	if enc != "" {
		raw, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return nil, err
		}
		pb, err := snappy.Decode(nil, raw)
		if err != nil {
			return nil, err
		}
		out["pb"] = hex.EncodeToString(pb)
	}
	return out, nil
}

// explainBinaryGenerate appends the binary plan records (the arguments as for
// explainEncodeGenerate).
func explainBinaryGenerate(g *vec.Gen, baseQueries, joinQueries, analyzeQueries []string, genStats func() []exOpStats) {
	defJoin := &exJoinVars{InlMulti: true}
	imJoin := &exJoinVars{InlMulti: true, IndexMergeJoin: true}
	g.Add("sys/binary_plan", "tables", exDDLs)
	for _, q := range baseQueries {
		g.Add("sys/binary_plan", "binary_plan", exDDLs, q, exPlanOpts{})
	}
	for _, q := range joinQueries {
		g.Add("sys/binary_plan", "binary_plan", exDDLs, q, exPlanOpts{Join: defJoin})
	}
	for _, q := range joinQueries[15:23] {
		g.Add("sys/binary_plan", "binary_plan", exDDLs, q, exPlanOpts{Join: imJoin})
	}
	// EXPLAIN: the flattened Explain operator (not a physical plan: no cost, its estimated
	// rows come from its stats info).
	for _, q := range baseQueries[:6] {
		g.Add("sys/binary_plan", "binary_plan", exDDLs, "EXPLAIN "+q, exPlanOpts{})
		g.Add("sys/binary_plan", "binary_plan", exDDLs, "EXPLAIN FORMAT = 'brief' "+q, exPlanOpts{})
	}
	// The runtime info: the statement context's runtime stats and trackers.
	for _, q := range analyzeQueries {
		g.Add("sys/binary_plan", "binary_plan", exDDLs, q, exPlanOpts{}, genStats())
		g.Add("sys/binary_plan", "binary_plan", exDDLs, q, exPlanOpts{}, []exOpStats{})
	}
	for _, q := range joinQueries[:12] {
		g.Add("sys/binary_plan", "binary_plan", exDDLs, q, exPlanOpts{Join: defJoin}, genStats())
	}
	// The plan of an EXECUTE: not encoded (InExecute).
	for _, q := range []string{
		"SELECT a, b FROM t WHERE id = 7",
		"SELECT * FROM t WHERE id IN (1, 2, 3)",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT k FROM sbtest1 WHERE k BETWEEN 10 AND 50",
		"SELECT c FROM sbtest1 WHERE k = 5 ORDER BY id LIMIT 2, 3",
		"SELECT 1, 2 + 3",
	} {
		g.Add("sys/binary_plan_execute", "binary_plan_execute", exDDLs, q, exPlanOpts{})
	}
	g.Add("sys/binary_plan_discarded", "binary_plan_discarded")
}

// exExecBinaryPlanDiscarded: the "binary_plan_discarded" op.
func exExecBinaryPlanDiscarded() (any, error) {
	return exBinaryOut(plancodec.BinaryPlanDiscardedEncoded)
}

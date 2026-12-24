// Generated from data/func_blocks.tsv (block D08.1), then edited. The block is closed
// (data/blocks_done.tsv): each entry below is exempt for good (mapping rule, cascades, test
// or write path only), ported without a record of its own (Rust unit tests), or owned by
// another block and listed in that block's tasks.md in tidb-rs.

package domains

// exprExempt: D08.1 functions no op of any domain covers, with the reason.
func exprExempt() map[string]string {
	const (
		pool = "permanent, M-POOL: the sync.Pool column allocator of Go's vectorized evaluation; the Rust vector " +
			"driver keeps its result columns in RpnState (mappings.md M-POOL)"
		selPool = "permanent, M-POOL: the sel / isZero slice pools of VecEvalBool; tidb-rs allocates them by value " +
			"(go: VecEvalBool L2)"
		byRows = "permanent, M-EVAL: the row-by-row fallback Go's vectorized bodies call when a signature has no " +
			"vectorized form; the Rust vector driver is generated from the row body of every signature, so no " +
			"fallback helper exists (N4 §3.3)"
		vecEval = "permanent, M-EVAL: per-type vectorized evaluation of a leaf node; the Rust RPN reads the column / " +
			"constant / correlated value into the vector driver directly (N4 §3.3; column.rs ports only the " +
			"converting VecEvalInt/Real/String)"
		cascades = "permanent: cascades HashEquals only (pkg/planner/cascades/base is EXC.B)"
		portedBO = "ported (crates/expression/src/simple_rewriter.rs BuildOptions, exercised by planner govec_partition)"
	)
	m := map[string]string{
		// builtin_vectorized.go
		"GetColumn":                   pool,
		"PutColumn":                   pool,
		"localColumnPool.MemoryUsage": pool,
		"localColumnPool.get":         pool,
		"localColumnPool.put":         pool,
		"newLocalColumnPool":          pool,
		"vecEvalIntByRows":            byRows,
		"vecEvalStringByRows":         byRows,
		// chunk_executor.go
		"HasAssignSetVarFunc": "ported (chunk_executor.rs, unit test): SETVAR/GETVAR are ported and replayed in cast (uvset/uvget); no expr-domain op builds a setvar expression",
		// column.go, constant.go, scalar_function.go
		"Column.Equals":           cascades,
		"Column.Hash64":           cascades,
		"CorrelatedColumn.Equals": cascades,
		"CorrelatedColumn.Hash64": cascades,
		"Constant.Equals":         cascades,
		"Constant.Hash64":         cascades,
		"ScalarFunction.Equals":   cascades,
		"ScalarFunction.Hash64":   cascades,
		"Column.EvalVirtualColumn": "ported (column.rs, unit test expr_unit.rs eval_virtual_column_evaluates_the_expression): one line (VirtualExpr.Eval); " +
			"also exercised end-to-end via FillVirtualColumnValue in table::column::tests::fill_virtual_column_value_cases and the readexec domain (sys/table_reader/virtual, TableReaderExecutor.Next)",
		// context.go
		"checkEvalCtx": "ported (context.rs): an intest.Assert only (the context's location equals its TypeCtx's); " +
			"no output a record could compare",
		// expression.go
		"CNFExprs.Clone": "ported (expression.rs, unit test expr_unit.rs): copies the list over the shared " +
			"immutable nodes (M-EXPR); its callers are planner rules (P3)",
		"CNFExprs.Shallow": "ported (expression.rs, unit test expr_unit.rs): copies the list; its callers are planner " +
			"rules (P3)",
		"NewValuesFunc": "ported (crates/expression/src/builtin_other.rs new_values_func, exercised by builtin_unit and cast_math)",
		"StringifyExpressionsWithCtx": "ported (expression.rs, unit test): formats expressions for logs and EXPLAIN",
		"WithAllowCastArray":          portedBO,
		"WithCastExprTo":              portedBO,
		"WithInputSchemaAndNames":     portedBO,
		"WithTableInfo":               portedBO,
		"allocSelSlice":               selPool,
		"allocZeroSlice":              selPool,
		"deallocateSelSlice":          selPool,
		"deallocateZeroSlice":         selPool,
		"implicitEvalReal":            "ported (tidb-rs expression.rs): replayed by the timefuncs domain through DAYNAME (D08.7 spec §12.1)",
		"isColumnInOperand": "ported (expression.rs): the column filter of IsEQCondFromIn; no generated input sets " +
			"InOperand",
		// schema.go
		"Schema.MemoryUsage": "ported (schema.rs; unit test expr_unit.rs against Go's values): memory accounting " +
			"of plans, whose callers are the planner (P3)",
		// vectorized.go
		"genVecFromConstExpr": vecEval,
	}
	for _, t := range []string{"Column", "CorrelatedColumn", "Constant"} {
		for _, et := range []string{"Int", "Real", "String", "Decimal", "Time", "Duration", "JSON", "VectorFloat32"} {
			if t == "Column" && (et == "Int" || et == "Real" || et == "String") {
				continue // ported: the converting cases (column.rs)
			}
			m[t+".VecEval"+et] = vecEval
		}
	}
	return m
}

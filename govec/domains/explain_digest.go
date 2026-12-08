package domains

// Records of domain "explain" for the plan digest (tidb-rs issue 854: plan digest on the new
// stack, taken early from the slow log / statements summary block D14.2):
//   - "plan_digest": [ddls, sql, opts] -> optimizes a SELECT (or an EXPLAIN of one) as the
//     "plan" op does, then NormalizeFlatPlan(FlattenPhysicalPlan(p, false)) (the executor's
//     GetPlanDigest path) and NormalizePlan(p) (the plan cache path):
//     {"flat": {"norm", "digest"}, "tree": {"norm", "digest"}}, or {"err", "code"}.
//   - "plan_digest_execute": the same arguments; the optimized plan is wrapped in an Execute
//     (the plan of an EXECUTE statement, as the statement context holds it on the point get
//     fast path), then NormalizeFlatPlan(FlattenPhysicalPlan(&Execute{Plan: p}, false)):
//     {"flat": {"norm", "digest"}}, or {"err", "code"}. FlattenPhysicalPlan skips the Execute
//     itself and flattens its plan from depth 1.
//   - "sql_digest": [sql] -> parser.NormalizeDigest and parser.DigestNormalized of its result:
//     {"norm", "digest", "bytes", "dn"} ("bytes" is the hex of Digest.Bytes()).
//   - "plancodec": [planType, isRoot, storeType, depth, explainInfo] ->
//     {"id": TypeStringToPhysicalID, "back": PhysicalIDToTypeString(id),
//      "task": EncodeTaskTypeForNormalize, "node": NormalizePlanNode's output}.

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/planner"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/plancodec"
)

// The Go files whose functions the digest records cover (domain Files): the SQL digester
// (block D02.2) and the plan codec (block D14.2). Their other functions are in
// explainDigestExempt.
var explainDigestFiles = []string{
	"pkg/parser/digester.go",
	"pkg/util/plancodec/id.go",
	"pkg/util/plancodec/codec.go",
}

// explainDigestCoverage: the ops of the digest records (merged into explainCoverage).
var explainDigestCoverage = map[string]vec.Coverage{
	"plan_digest": {Min: 100, GoFuncs: []string{
		"NormalizeFlatPlan",
		"NormalizePlan",
		"planDigester.normalizePlanTree",
		"planDigester.normalizePlan",
		"getSelectPlan",
		"pkg/parser/digester.go:NewDigest",
		"pkg/parser/digester.go:Digest.String",
	}},
	"plan_digest_execute": {Min: 10, GoFuncs: []string{
		"NormalizeFlatPlan",
		"planDigester.normalizePlanTree",
		"pkg/parser/digester.go:NewDigest",
		"pkg/parser/digester.go:Digest.String",
	}},
	"sql_digest": {Min: 50, GoFuncs: []string{
		"pkg/parser/digester.go:Digest.Bytes",
		"pkg/parser/digester.go:NormalizeDigest",
		"pkg/parser/digester.go:DigestNormalized",
		"pkg/parser/digester.go:sqlDigester.doNormalizeDigest",
		"pkg/parser/digester.go:sqlDigester.doDigestNormalized",
		"pkg/parser/digester.go:sqlDigester.normalize",
		"pkg/parser/digester.go:sqlDigester.reduceOptimizerHint",
		"pkg/parser/digester.go:sqlDigester.reduceLit",
		"pkg/parser/digester.go:sqlDigester.isGenericLists",
		"pkg/parser/digester.go:sqlDigester.isGenericRowListsWithIn",
		"pkg/parser/digester.go:sqlDigester.isPrefixByUnary",
		"pkg/parser/digester.go:sqlDigester.isGenericList",
		"pkg/parser/digester.go:sqlDigester.isGenericListWithCharset",
		"pkg/parser/digester.go:sqlDigester.isOrderOrGroupBy",
		"pkg/parser/digester.go:sqlDigester.isStarParam",
		"pkg/parser/digester.go:sqlDigester.isLit",
		"pkg/parser/digester.go:sqlDigester.isNumLit",
		"pkg/parser/digester.go:sqlDigester.isComma",
		"pkg/parser/digester.go:sqlDigester.isLeftParen",
		"pkg/parser/digester.go:sqlDigester.isRightParen",
		"pkg/parser/digester.go:tokenDeque.reset",
		"pkg/parser/digester.go:tokenDeque.pushBack",
		"pkg/parser/digester.go:tokenDeque.popBack",
		"pkg/parser/digester.go:tokenDeque.back",
	}},
	"normalize_keep_hint": {Min: 40, GoFuncs: []string{
		"pkg/parser/digester.go:NormalizeKeepHint",
		"pkg/parser/digester.go:sqlDigester.doNormalize",
		"pkg/parser/digester.go:sqlDigester.normalize",
	}},
	"plancodec": {Min: 60, GoFuncs: []string{
		"pkg/util/plancodec/id.go:TypeStringToPhysicalID",
		"pkg/util/plancodec/id.go:PhysicalIDToTypeString",
		"pkg/util/plancodec/codec.go:EncodeTaskTypeForNormalize",
		"pkg/util/plancodec/codec.go:NormalizePlanNode",
	}},
}

// explainDigestExempt: the functions of explainDigestFiles no digest op covers.
func explainDigestExempt() map[string]string {
	binding := "not ported here: the SQL normalization for bindings and the plan replayer (SQL plan management, D13.x); the digest of the statements summary / slow log uses NormalizeDigest"
	return map[string]string{
		"pkg/parser/digester.go:DigestHash":                                   "deprecated in v8.5.8 (\"logically consistent with NormalizeDigest\"); no caller on the read path",
		"pkg/parser/digester.go:sqlDigester.doDigest":                         "deprecated in v8.5.8 (\"logically consistent with NormalizeDigest\"); no caller on the read path",
		"pkg/parser/digester.go:Normalize":                                    "ported earlier as tidb-rs parser normalize / normalize_bytes (log redaction); NormalizeDigest and NormalizeKeepHint call the same normalize",
		"pkg/parser/digester.go:NormalizeForBinding":                          binding,
		"pkg/parser/digester.go:NormalizeDigestForBinding":                    binding,
		"pkg/parser/digester.go:sqlDigester.doNormalizeForBinding":            binding,
		"pkg/parser/digester.go:sqlDigester.doNormalizeDigestForBinding":      binding,
		"pkg/parser/digester.go:sqlDigester.replaceSingleLiteralWithInList":   binding,
		"pkg/parser/digester.go:sqlDigester.reduceInListWithSingleLiteral":    binding,
		"pkg/parser/digester.go:sqlDigester.reduceInRowListWithSingleLiteral": binding,
		"pkg/parser/digester.go:sqlDigester.isInKeyword":                      binding,
		"pkg/parser/digester.go:sqlDigester.isRowKeyword":                     binding,
		"pkg/util/plancodec/codec.go:DecodeNormalizedPlan":                    "not ported: no caller in TiDB v8.5.8 (the plan display uses DecodePlan)",
	}
}

func exDigestOut(norm string, d *parser.Digest) map[string]any {
	return map[string]any{"norm": vec.GoString(norm), "digest": d.String()}
}

// exExecPlanDigest: the "plan_digest" op, and the "plan_digest_execute" op when wrapExecute
// (see the file comment).
func exExecPlanDigest(p []json.RawMessage, wrapExecute bool) (any, error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)

	ddls := arg[[]string](p, 0)
	sql := arg[string](p, 1)
	opts := arg[exPlanOpts](p, 2)

	is, err := rbIS(ddls)
	if err != nil {
		return sbErr(err), nil
	}
	sctx, restore := fbSession()
	defer restore()
	vars := sctx.GetSessionVars()
	if opts.IgnoreInlist != nil {
		prev := variable.IgnoreInlistPlanDigest.Swap(*opts.IgnoreInlist)
		defer func() { variable.IgnoreInlistPlanDigest.Store(prev) }()
	}
	if opts.Join != nil {
		prevMulti, prevIMJ := vars.EnableINLJoinInnerMultiPattern, vars.EnableIndexMergeJoin
		vars.EnableINLJoinInnerMultiPattern = opts.Join.InlMulti
		vars.EnableIndexMergeJoin = opts.Join.IndexMergeJoin
		defer func() {
			vars.EnableINLJoinInnerMultiPattern, vars.EnableIndexMergeJoin = prevMulti, prevIMJ
		}()
	}

	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return sbErr(err), nil
	}
	prevInExplain := vars.StmtCtx.InExplainStmt
	prevFmt := vars.StmtCtx.ExplainFormat
	prevIgnoreSuffix := vars.StmtCtx.IgnoreExplainIDSuffix
	prevVerbose := vars.StmtCtx.InVerboseExplain
	defer func() {
		vars.StmtCtx.InExplainStmt = prevInExplain
		vars.StmtCtx.ExplainFormat = prevFmt
		vars.StmtCtx.IgnoreExplainIDSuffix = prevIgnoreSuffix
		vars.StmtCtx.InVerboseExplain = prevVerbose
	}()
	if explainStmt, ok := stmt.(*ast.ExplainStmt); ok {
		// As ResetContextOfStmt (no EXPLAIN ANALYZE records).
		vars.StmtCtx.InExplainStmt = true
		vars.StmtCtx.ExplainFormat = explainStmt.Format
		fmtLower := strings.ToLower(explainStmt.Format)
		vars.StmtCtx.IgnoreExplainIDSuffix = fmtLower == types.ExplainFormatBrief
		vars.StmtCtx.InVerboseExplain = fmtLower == types.ExplainFormatVerbose
	}

	nodeW := resolve.NewNodeW(stmt)
	ret := &core.PreprocessorReturn{InfoSchema: is}
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(ret)); err != nil {
		return sbErr(err), nil
	}
	plan, _, err := planner.Optimize(context.Background(), sctx, nodeW, is)
	if err != nil {
		return sbErr(err), nil
	}
	if wrapExecute {
		execNorm, execDigest := core.NormalizeFlatPlan(core.FlattenPhysicalPlan(&core.Execute{Plan: plan}, false))
		return map[string]any{"flat": exDigestOut(execNorm, execDigest)}, nil
	}
	flatNorm, flatDigest := core.NormalizeFlatPlan(core.FlattenPhysicalPlan(plan, false))
	treeNorm, treeDigest := core.NormalizePlan(plan)
	return map[string]any{
		"flat": exDigestOut(flatNorm, flatDigest),
		"tree": exDigestOut(treeNorm, treeDigest),
	}, nil
}

// exExecSQLDigest: the "sql_digest" op.
func exExecSQLDigest(p []json.RawMessage) (any, error) {
	sql := arg[string](p, 0)
	norm, d := parser.NormalizeDigest(sql)
	return map[string]any{
		"norm":   vec.GoString(norm),
		"digest": d.String(),
		"bytes":  hex.EncodeToString(d.Bytes()),
		"dn":     parser.DigestNormalized(norm).String(),
	}, nil
}

// exExecNormalizeKeepHint: the "normalize_keep_hint" op (parser.NormalizeKeepHint, used by
// ExecStmt.GetTextToLog(true) for the slow log Query line under tidb_redact_log=ON).
func exExecNormalizeKeepHint(p []json.RawMessage) (any, error) {
	sql := arg[string](p, 0)
	return map[string]any{
		"norm": vec.GoString(parser.NormalizeKeepHint(sql)),
	}, nil
}

// exExecPlancodec: the "plancodec" op.
func exExecPlancodec(p []json.RawMessage) (any, error) {
	tp := arg[string](p, 0)
	isRoot := arg[bool](p, 1)
	store := arg[int](p, 2)
	depth := arg[int](p, 3)
	info := arg[string](p, 4)
	id := plancodec.TypeStringToPhysicalID(tp)
	task := plancodec.EncodeTaskTypeForNormalize(isRoot, kv.StoreType(store))
	var buf bytes.Buffer
	plancodec.NormalizePlanNode(depth, tp, task, info, &buf)
	return map[string]any{
		"id":   id,
		"back": plancodec.PhysicalIDToTypeString(id),
		"task": task,
		"node": vec.GoString(buf.String()),
	}, nil
}

// explainDigestGenerate appends the digest records. baseQueries and joinQueries are the
// SELECTs of the "plan" records.
func explainDigestGenerate(g *vec.Gen, baseQueries, joinQueries []string) {
	defJoin := &exJoinVars{InlMulti: true}
	imJoin := &exJoinVars{InlMulti: true, IndexMergeJoin: true}
	g.Add("sys/plan_digest", "tables", exDDLs)
	for _, q := range baseQueries {
		g.Add("sys/plan_digest", "plan_digest", exDDLs, q, exPlanOpts{})
	}
	for _, q := range joinQueries {
		g.Add("sys/plan_digest", "plan_digest", exDDLs, q, exPlanOpts{Join: defJoin})
	}
	for _, q := range joinQueries[15:23] {
		g.Add("sys/plan_digest", "plan_digest", exDDLs, q, exPlanOpts{Join: imJoin})
	}
	// The IN list flag (tidb_ignore_inlist_plan_digest): the same plan with different IN
	// lists has one digest when it is ON.
	tTrue, tFalse := true, false
	for _, q := range []string{
		"SELECT c FROM sbtest1 WHERE k IN (1, 2, 3)",
		"SELECT c FROM sbtest1 WHERE k IN (1, 2, 3, 4, 5, 6)",
		"SELECT * FROM t WHERE b IN (1, 2) AND c IN ('a', 'b', 'c')",
		"SELECT * FROM t WHERE id IN (1, 2, 3)",
		"SELECT * FROM t WHERE id IN (1, 2, 3, 4)",
		"SELECT t1.id, t2.c FROM t t1 JOIN t t2 ON t1.d = t2.d AND t1.c > t2.c AND t2.b IN (1, 2)",
	} {
		g.Add("sys/plan_digest", "plan_digest", exDDLs, q, exPlanOpts{IgnoreInlist: &tTrue, Join: defJoin})
		g.Add("sys/plan_digest", "plan_digest", exDDLs, q, exPlanOpts{IgnoreInlist: &tFalse, Join: defJoin})
	}
	// The plan of an EXECUTE (Execute{Plan: p}): point gets, a batch point get, table and
	// index readers, an index lookup, a join, a dual.
	for _, q := range []string{
		"SELECT a, b FROM t WHERE id = 7",
		"SELECT id, b FROM t WHERE a = 7",
		"SELECT v FROM tc WHERE k1 = 1 AND k2 = 'abc'",
		"SELECT v FROM tu WHERE id = 42",
		"SELECT c FROM sbtest1 WHERE id = 1",
		"SELECT * FROM t WHERE id IN (1, 2, 3)",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT SUM(k) FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT k FROM sbtest1 WHERE k BETWEEN 10 AND 50",
		"SELECT c FROM sbtest1 WHERE k = 5 ORDER BY id LIMIT 2, 3",
		"SELECT * FROM sbtest1",
		"SELECT 1, 2 + 3",
		"SELECT c FROM sbtest1 WHERE 1 = 0",
	} {
		g.Add("sys/plan_digest_execute", "plan_digest_execute", exDDLs, q, exPlanOpts{})
	}
	g.Add("sys/plan_digest_execute", "plan_digest_execute", exDDLs, joinQueries[0], exPlanOpts{Join: defJoin})
	// EXPLAIN: getSelectPlan's Explain arm and the flattened Explain.
	for _, q := range baseQueries[:12] {
		g.Add("sys/plan_digest", "plan_digest", exDDLs, "EXPLAIN "+q, exPlanOpts{})
		g.Add("sys/plan_digest", "plan_digest", exDDLs, "EXPLAIN FORMAT = 'brief' "+q, exPlanOpts{})
	}

	// SQL digests: TestNormalize / TestNormalizeDigest (pkg/parser/digester_test.go) inputs
	// and the statements of the plan records.
	for _, s := range []string{
		"select _utf8mb4'123'",
		"select * from b where id in (_utf8mb4'123')",
		"select * from b where id in (_utf8mb4'123', _binary'34')",
		"SELECT 1",
		"select null",
		"select \\N",
		"SELECT `null`",
		"select * from b where id = 1",
		"select 1 from b where id in (1, 3, '3', 1, 2, 3, 4)",
		"select 1 from b where id in (1, a, 4)",
		"select 1 from b order by 2",
		"select /*+ a hint */ 1",
		"select /* a hint */ 1",
		"select truncate(1, 2)",
		"select -1 + - 2 + b - c + 0.2 + (-2) from c where d in (1, -2, +3)",
		"select * from t where a <= -1 and b < -2 and c = -3 and c > -4 and c >= -5 and e is 1",
		"select count(a), b from t group by 2",
		"select count(a), b, c from t group by (2, 3)",
		"select a, b from t order by 1, 2",
		"select count(*) from t",
		"select * from t Force Index(kk)",
		"select * from t1 straight_join t2 on t1.id=t2.id",
		"select * from `table`",
		"select * from `30`",
		"select * from t where a in (1, 2) and b in ((1, 2), (3, 4))",
		"select * from t where (a, b) in ((1, 2), (3, 4))",
		"insert into t values (1), (2), (3)",
		"select * from t limit 10",
		"select * from t limit 10, 20",
		"SELECT * FROM t WHERE id = 1;",
		"select * from t where c = 'abc' and d = \"x\" and e = x'0A' and f = b'01'",
		"select 1.5e3, 0x10, -0.5",
		"select ?, ? from t where a = ?",
		"SELECT c FROM sbtest1 WHERE id=1",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		"SELECT DISTINCT c FROM sbtest1 WHERE id BETWEEN 1 AND 100 ORDER BY c",
		"select l_returnflag, l_linestatus, sum(l_quantity) as sum_qty from lineitem where l_shipdate <= date '1998-12-01' - interval '108' day group by l_returnflag, l_linestatus order by l_returnflag, l_linestatus",
		"select\n\tc_custkey,\n\tc_name\nfrom\n\tcustomer\nwhere c_acctbal > 0.00 -- comment\n",
		"select * from `t``q` where `a b` = 'x''y'",
		"SELECT * FROM t WHERE a = '中文'",
	} {
		g.Add("sys/sql_digest", "sql_digest", s)
	}
	for _, q := range baseQueries {
		g.Add("sys/sql_digest", "sql_digest", q)
	}
	for _, q := range joinQueries {
		g.Add("sys/sql_digest", "sql_digest", q)
	}

	// The plan codec: every type string, both task kinds, the stores, and an unknown type.
	planTypes := []string{
		plancodec.TypeSel, plancodec.TypeSet, plancodec.TypeProj, plancodec.TypeAgg,
		plancodec.TypeStreamAgg, plancodec.TypeHashAgg, plancodec.TypeShow, plancodec.TypeJoin,
		plancodec.TypeUnion, plancodec.TypePartitionUnion, plancodec.TypeTableScan,
		plancodec.TypeMemTableScan, plancodec.TypeUnionScan, plancodec.TypeIdxScan,
		plancodec.TypeSort, plancodec.TypeTopN, plancodec.TypeLimit, plancodec.TypeHashJoin,
		plancodec.TypeExchangeSender, plancodec.TypeExchangeReceiver, plancodec.TypeExpand,
		plancodec.TypeMergeJoin, plancodec.TypeIndexJoin, plancodec.TypeIndexMergeJoin,
		plancodec.TypeIndexHashJoin, plancodec.TypeApply, plancodec.TypeMaxOneRow,
		plancodec.TypeExists, plancodec.TypeDual, plancodec.TypeLock, plancodec.TypeInsert,
		plancodec.TypeUpdate, plancodec.TypeDelete, plancodec.TypeIndexLookUp,
		plancodec.TypeLocalIndexLookUp, plancodec.TypeTableReader, plancodec.TypeIndexReader,
		plancodec.TypeWindow, plancodec.TypeShuffle, plancodec.TypeShuffleReceiver,
		plancodec.TypeTiKVSingleGather, plancodec.TypeIndexMerge, plancodec.TypePointGet,
		plancodec.TypeShowDDLJobs, plancodec.TypeBatchPointGet,
		plancodec.TypeClusterMemTableReader, plancodec.TypeDataSource, plancodec.TypeLoadData,
		plancodec.TypeTableSample, plancodec.TypeTableFullScan, plancodec.TypeTableRangeScan,
		plancodec.TypeTableRowIDScan, plancodec.TypeIndexFullScan, plancodec.TypeIndexRangeScan,
		plancodec.TypeCTETable, plancodec.TypeCTE, plancodec.TypeCTEDefinition,
		plancodec.TypeForeignKeyCheck, plancodec.TypeForeignKeyCascade,
		plancodec.TypeImportInto, plancodec.TypeSequence, plancodec.TypeScalarSubQuery,
		"NoSuchOperator", "",
	}
	stores := []int{int(kv.TiKV), int(kv.TiFlash), int(kv.TiDB), int(kv.UnSpecified)}
	for i, tp := range planTypes {
		g.Add("sys/plancodec", "plancodec", tp, i%2 == 0, stores[i%len(stores)], i%5,
			fmt.Sprintf("table:t, index:idx_%d(a), range[?,?]", i))
	}
	for _, s := range stores {
		for _, root := range []bool{true, false} {
			g.Add("sys/plancodec", "plancodec", plancodec.TypeTableFullScan, root, s, 1, "keep order:false")
		}
	}
	g.Add("sys/plancodec", "plancodec", plancodec.TypeSel, false, int(kv.TiKV), 12, "eq(test.t.a, ?)\twith\ttabs\nand newline")
}

// explainNormalizeKeepHintGenerate appends the normalize_keep_hint records at the end of the
// explain domain so all earlier records stay byte-identical.
func explainNormalizeKeepHintGenerate(g *vec.Gen, baseQueries, joinQueries []string) {
	for _, s := range []string{
		"select /*+ use_index(t, primary) */ 1 from b where a = 1",
		"SELECT /*+ HASH_JOIN(t1, t2) */ t1.a, 'secret' FROM t1 JOIN t2 ON t1.id = t2.id WHERE t1.b IN (1, 2, 3);",
		"SELECT /*+ MAX_EXECUTION_TIME(1000) */ 1 FROM t WHERE x = 'abc'",
		"SELECT /*+ SET_VAR(tidb_mem_quota_query=1048576) */ a FROM t WHERE b = 42",
		"SELECT /*+ INL_JOIN(t2) */ /*+ USE_INDEX(t1, idx) */ 1 FROM t1 JOIN t2 ON t1.id = t2.id",
		"/*+ leading_hint */ SELECT 1 FROM t WHERE a = 1",
		"SELECT a FROM t WHERE /*+ mid_hint */ b = 1",
		"SELECT a FROM t FOR UPDATE /*+ after_for_update */",
		"CREATE BINDING FOR UPDATE /*+ use_index(t, idx) */ t SET a = 1",
		"SELECT 1 /*+ a ** b */ + 2",
		"SELECT /*+*/ 1",
		"SELECT /*+ UPPER_Hint(T1, IDX_1) */ 1",
		"SELECT /*+ hint */ /* normal comment */ 1 -- line comment\n FROM t WHERE a = 1",
		"SELECT /*!40001 SQL_NO_CACHE */ /*+ use_index(t, idx) */ 1 FROM t WHERE a = 1",
		"SELECT /*+ hint */ -1, +2 FROM t",
		"SELECT /*+ hint */ COUNT(*) FROM t GROUP BY 1 ORDER BY 1, 2",
		"select * from t Force Index(kk) where a = 1",
		"select * from t USE INDEX (idx_a, idx_b) where a = 'secret'",
		"select * from t IGNORE INDEX(idx_a) where a IN (1, 2, 3)",
		"select * from t1 STRAIGHT_JOIN t2 on t1.id = t2.id where t1.a = 5",
		"SELECT /*+ USE_INDEX(t1, k1) */ * FROM t1 FORCE INDEX(k1) STRAIGHT_JOIN t2 IGNORE INDEX(k2) ON t1.id = t2.id WHERE t1.a = 'x' AND t2.b IN (1, 2)",
		"SELECT /*+ hint */ '中文' FROM t WHERE a = 'x''y'",
		"SELECT /*+ 中文_HINT(t) */ 1 FROM t",
		"SELECT /*+ hint\nmultiline\t*/ 1 FROM t",
		"SELECT 1 FROM t WHERE a = 1;",
		"SELECT 1 FROM t WHERE a = 1; ",
		"SELECT _utf8mb4'123', null, \\N, `null` FROM t WHERE a IN (_utf8mb4'a', _binary'b')",
		"select /*+ a hint */ 1",
		"select /* a hint */ 1",
		"select 1 from b where id in (1, 3, '3', 1, 2, 3, 4)",
		"select -1 + - 2 + b - c + 0.2 + (-2) from c where d in (1, -2, +3)",
		"select count(a), b, c from t group by (2, 3)",
		"select * from `t``q` where `a b` = 'x''y'",
		"SELECT /*+ unclosed hint 1",
		"SELECT /* unclosed normal comment",
	} {
		g.Add("sys/normalize_keep_hint", "normalize_keep_hint", s)
	}
	for _, q := range baseQueries[:10] {
		g.Add("sys/normalize_keep_hint", "normalize_keep_hint", q)
	}
	for _, q := range joinQueries[:6] {
		g.Add("sys/normalize_keep_hint", "normalize_keep_hint", q)
	}
}

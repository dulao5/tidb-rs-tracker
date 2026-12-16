package domains

// Domain "cast", MISC5b-2 Plan Decode + TIDB_MVCC_INFO (D08.9 close-out,
// appended at the end; earlier records are unchanged):
// 10 covered D08.9 Go functions (9 in pkg/expression/builtin_info.go + 1 in builtin_info_vec.go;
// the unreachable novec builtinTiDBMVCCInfoSig.vecEvalString, the 8 write-path NEXTVAL/SETVAL
// functions, and pkg/store/helper/helper.go:Helper.GetMvccByEncodedKey are permanently exempt in
// cast_pending_d089_info.go):
//   - "misc5b2prop":
//       (a) "decode_plan": TIDB_DECODE_PLAN & TIDB_DECODE_BINARY_PLAN (NULL, empty string,
//           invalid base64/snappy -> TIDB_DECODE_PLAN returns input unchanged while
//           TIDB_DECODE_BINARY_PLAN appends warning and returns "", BinaryPlanDiscardedEncoded,
//           wrong arg count, Clone, novec, RequiredOptionalEvalProps);
//       (b) "mvcc_info": TIDB_MVCC_INFO (missing PrivilegeChecker prop, SuperPriv denied ->
//           ErrSpecificAccessDenied("SUPER") even on NULL/invalid hex, NULL arg, invalid hex
//           bytes & odd-length hex errors, missing KVStore prop, non-helper.Storage error,
//           RequiredOptionalEvalProps, Clone, novec).

import (
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/plancodec"
)

func misc5b2PropGoFuncs() []string {
	return []string{
		// TIDB_DECODE_PLAN & TIDB_DECODE_BINARY_PLAN
		"pkg/expression/builtin_info.go:tidbDecodePlanFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBDecodePlanSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodePlanSig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeBinaryPlanSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeBinaryPlanSig.evalString",
		// TIDB_MVCC_INFO
		"pkg/expression/builtin_info.go:tidbMVCCInfoFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBMVCCInfoSig.vectorized",
	}
}

func init() {
	castCoverage["misc5b2prop"] = vec.Coverage{Min: 18, GoFuncs: misc5b2PropGoFuncs()}
}

func castExecMisc5b2(op string, p []json.RawMessage) any {
	if op != "misc5b2prop" {
		return nil
	}
	kind := arg[string](p, 0)
	switch kind {
	case "decode_plan":
		return castExecMisc5b2DecodePlan(p)
	case "mvcc_info":
		return castExecMisc5b2MvccInfo(p)
	default:
		panic("misc5b2prop: unknown kind " + kind)
	}
}

type misc5b2SuperPrivChecker struct {
	allowSuper bool
}

func (c *misc5b2SuperPrivChecker) RequestVerification(_, _, _ string, priv mysql.PrivilegeType) bool {
	if priv == mysql.SuperPriv {
		return c.allowSuper
	}
	return true
}

func (c *misc5b2SuperPrivChecker) RequestDynamicVerification(_ string, _ bool) bool {
	return true
}

type misc5b2DummyKVStore struct {
	kv.Storage
}

// p: ["decode_plan", funcName, argsIn, ctxIn, colsIn, rowsIn, doClone]
func castExecMisc5b2DecodePlan(p []json.RawMessage) any {
	funcName := arg[string](p, 1)
	doClone := arg[bool](p, 6)

	ctxRow, evRow := castCtx(p[3])
	_, evVec := castCtx(p[3])
	fts, input := evInput(p[4], p[5], json.RawMessage("null"))

	m := map[string]any{}
	var args []expression.Expression
	m["args"] = exTry(func() any {
		args = evExprs(ctxRow, p[2], fts)
		evRow.TruncateWarnings(0)
		return nil
	})
	if args == nil {
		return m
	}

	var e expression.Expression
	m["res"] = exTry(func() any {
		var err error
		tp := types.NewFieldType(mysql.TypeUnspecified)
		e, err = expression.NewFunction(ctxRow, funcName, tp, args...)
		if err != nil {
			e = nil
			return exErr(err)
		}
		return sfDump(e)
	})
	m["bwarns"] = ecWarns(evRow.TruncateWarnings(0))
	if e == nil {
		return m
	}
	if sf, ok := e.(*expression.ScalarFunction); ok {
		m["props"] = uint64(sf.Function.RequiredOptionalEvalProps())
	}
	exprVec := e
	if doClone {
		exprVec = e.Clone()
		m["clone"] = sfDump(exprVec)
	}
	m["vec_flag"] = e.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, e, exprVec, input)
	return m
}

// p: ["mvcc_info", argsIn, ctxIn, colsIn, rowsIn, hasPriv, allowSuper, hasKVStore, doClone]
func castExecMisc5b2MvccInfo(p []json.RawMessage) any {
	hasPriv := arg[bool](p, 5)
	allowSuper := arg[bool](p, 6)
	hasKVStore := arg[bool](p, 7)
	doClone := arg[bool](p, 8)

	makeCtx := func() (*exprstatic.ExprContext, *exprstatic.EvalContext) {
		var opts []exprstatic.EvalCtxOption
		if hasPriv {
			pc := &misc5b2SuperPrivChecker{allowSuper: allowSuper}
			opts = append(opts, exprstatic.WithOptionalProperty(
				expropt.PrivilegeCheckerProvider(func() expropt.PrivilegeChecker { return pc }),
			))
		}
		if hasKVStore {
			st := &misc5b2DummyKVStore{}
			opts = append(opts, exprstatic.WithOptionalProperty(
				expropt.KVStorePropProvider(func() kv.Storage { return st }),
			))
		}
		return castCtx(p[2], opts...)
	}

	ctxRow, evRow := makeCtx()
	_, evVec := makeCtx()
	fts, input := evInput(p[3], p[4], json.RawMessage("null"))

	m := map[string]any{}
	var args []expression.Expression
	m["args"] = exTry(func() any {
		args = evExprs(ctxRow, p[1], fts)
		evRow.TruncateWarnings(0)
		return nil
	})
	if args == nil {
		return m
	}

	var e expression.Expression
	m["res"] = exTry(func() any {
		var err error
		tp := types.NewFieldType(mysql.TypeUnspecified)
		e, err = expression.NewFunction(ctxRow, ast.TiDBMVCCInfo, tp, args...)
		if err != nil {
			e = nil
			return exErr(err)
		}
		return sfDump(e)
	})
	m["bwarns"] = ecWarns(evRow.TruncateWarnings(0))
	if e == nil {
		return m
	}
	if sf, ok := e.(*expression.ScalarFunction); ok {
		m["props"] = uint64(sf.Function.RequiredOptionalEvalProps())
	}
	exprVec := e
	if doClone {
		exprVec = e.Clone()
		m["clone"] = sfDump(exprVec)
	}
	m["vec_flag"] = e.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, e, exprVec, input)
	return m
}

func castGenerateMisc5b2(vg *vec.Gen, _ *castGen) {
	nonStrictCtx := []any{uint16(0), []int{0, 0, 0, 0, 0, 0, 0}, uint64(1 << 20), uint64(0)}
	strFt := castFt(mysql.TypeVarchar, 0, 256, -1)
	strFt.SetCharset(charset.CharsetUTF8MB4)
	strFt.SetCollate(charset.CollationUTF8MB4)
	fts := []any{sfFtIn(strFt)}

	dNull := d2DatumInOf(types.NewDatum(nil))
	dStr := func(s string) any { return d2DatumInOf(types.NewStringDatum(s)) }
	col0 := []any{[]any{"col", 0}}
	col0Dup := []any{[]any{"col", 0}, []any{"col", 0}}

	// 1. TIDB_DECODE_PLAN (5 records)
	vg.Add("misc5b2_dp_basic", "misc5b2prop",
		"decode_plan", ast.TiDBDecodePlan, col0, nonStrictCtx, fts,
		[]any{[]any{dNull}, []any{dStr("")}, []any{dStr("not-valid-plan")}}, false)
	vg.Add("misc5b2_dp_clone", "misc5b2prop",
		"decode_plan", ast.TiDBDecodePlan, col0, nonStrictCtx, fts,
		[]any{[]any{dStr("invalid!!!")}, []any{dStr("")}, []any{dNull}}, true)
	vg.Add("misc5b2_dp_empty", "misc5b2prop",
		"decode_plan", ast.TiDBDecodePlan, col0, nonStrictCtx, fts, []any{}, false)
	vg.Add("misc5b2_dp_0args", "misc5b2prop",
		"decode_plan", ast.TiDBDecodePlan, []any{}, nonStrictCtx, fts, []any{[]any{dStr("")}}, false)
	vg.Add("misc5b2_dp_2args", "misc5b2prop",
		"decode_plan", ast.TiDBDecodePlan, col0Dup, nonStrictCtx, fts, []any{[]any{dStr("")}}, false)

	// 2. TIDB_DECODE_BINARY_PLAN (6 records)
	vg.Add("misc5b2_dbp_discarded", "misc5b2prop",
		"decode_plan", ast.TiDBDecodeBinaryPlan, col0, nonStrictCtx, fts,
		[]any{[]any{dNull}, []any{dStr(plancodec.BinaryPlanDiscardedEncoded)}}, false)
	vg.Add("misc5b2_dbp_bad_b64", "misc5b2prop",
		"decode_plan", ast.TiDBDecodeBinaryPlan, col0, nonStrictCtx, fts,
		[]any{[]any{dStr("not-valid!")}, []any{dNull}}, false)
	vg.Add("misc5b2_dbp_clone", "misc5b2prop",
		"decode_plan", ast.TiDBDecodeBinaryPlan, col0, nonStrictCtx, fts,
		[]any{[]any{dStr(plancodec.BinaryPlanDiscardedEncoded)}, []any{dStr("bad!")}}, true)
	vg.Add("misc5b2_dbp_empty", "misc5b2prop",
		"decode_plan", ast.TiDBDecodeBinaryPlan, col0, nonStrictCtx, fts, []any{}, false)
	vg.Add("misc5b2_dbp_0args", "misc5b2prop",
		"decode_plan", ast.TiDBDecodeBinaryPlan, []any{}, nonStrictCtx, fts, []any{[]any{dStr("")}}, false)
	vg.Add("misc5b2_dbp_2args", "misc5b2prop",
		"decode_plan", ast.TiDBDecodeBinaryPlan, col0Dup, nonStrictCtx, fts, []any{[]any{dStr("")}}, false)

	// 3. TIDB_MVCC_INFO (11 records)
	vg.Add("misc5b2_mvcc_nopriv", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dStr("7480")}}, false, false, false, false)
	vg.Add("misc5b2_mvcc_denied_super", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dStr("7480")}}, true, false, true, false)
	vg.Add("misc5b2_mvcc_denied_before_null", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dNull}}, true, false, true, false)
	vg.Add("misc5b2_mvcc_null_ok", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dNull}}, true, true, false, false)
	vg.Add("misc5b2_mvcc_bad_hex_char", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dStr("zz")}}, true, true, true, false)
	vg.Add("misc5b2_mvcc_bad_hex_odd", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dStr("abc")}}, true, true, true, false)
	vg.Add("misc5b2_mvcc_bad_hex_ctrl", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dStr("\x01a")}}, true, true, true, false)
	vg.Add("misc5b2_mvcc_nokvstore", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dStr("7480")}}, true, true, false, false)
	vg.Add("misc5b2_mvcc_not_helper", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dStr("7480")}}, true, true, true, false)
	vg.Add("misc5b2_mvcc_clone", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{[]any{dNull}}, true, true, true, true)
	vg.Add("misc5b2_mvcc_empty", "misc5b2prop",
		"mvcc_info", col0, nonStrictCtx, fts, []any{}, true, true, true, false)
}

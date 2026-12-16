package domains

// Domain "cast", MISC5b-1 Key Codec + LASTVAL + P1-2 PopRowFirstArg (D08.9 + D08.12,
// appended at the end; earlier records are unchanged):
// 21 covered D08.9 Go functions (17 in pkg/expression/builtin_info.go + 4 in builtin_info_vec.go;
// the 2 unreachable novec vecEvalString stubs for EncodeRecordKey/EncodeIndexKey are permanently
// exempt in cast_pending_d089_info.go) + 1 D08.12 P1-2 function (PopRowFirstArg):
//   - "misc5b1prop":
//       (a) "decode_key": TIDB_DECODE_KEY (nil hook passthrough, custom hook with MetaOnlyInfoSchema
//           version, warning hook, scalar & vectorized eval, NULL rows, 0-row chunk, missing
//           InfoSchema prop, wrong arg count, RequiredOptionalEvalProps, Clone);
//       (b) "encode_key": TIDB_ENCODE_RECORD_KEY & TIDB_ENCODE_INDEX_KEY (nil hook error, mock
//           hook lowercase hex, NULL result, ErrSpecificAccessDenied -> ErrTableaccessDenied
//           with User.AuthUsername/AuthHostname and args[1] re-eval, NULL args[1] on denied,
//           other error propagation, missing InfoSchema/PrivilegeChecker/SessionVars props,
//           wrong arg count, mixed arg EvalTypes, RequiredOptionalEvalProps, Clone, novec);
//       (c) "lastval": LASTVAL + getSchemaAndSequence (single-name using CurrentDB, db.seq,
//           a.b.c splitting to ("a","b"), NULL arg, sequence operator error, SelectPriv denied ->
//           errSequenceAccessDenied 1142, SequenceState hit & miss -> NULL, missing
//           SequenceOperator/SessionVars/PrivilegeChecker props, wrong arg count, Flen==10,
//           RequiredOptionalEvalProps, Clone);
//       (d) "pop_row": P1-2 PopRowFirstArg (non-ROW expr -> nil, 2-arg ROW -> arg[1],
//           3-arg / 4-arg ROW -> ROW(arg[1:]...)).

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	gotime "time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	infoschemactx "github.com/pingcap/tidb/pkg/infoschema/context"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/auth"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/dbterror/plannererrors"
)

func misc5b1PropGoFuncs() []string {
	return []string{
		// TIDB_DECODE_KEY
		"pkg/expression/builtin_info.go:tidbDecodeKeyFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeKeySig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeKeySig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeKeySig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBDecodeKeySig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinTiDBDecodeKeySig.vecEvalString",
		// TIDB_ENCODE_RECORD_KEY
		"pkg/expression/builtin_info.go:tidbEncodeRecordKeyClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeRecordKeySig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeRecordKeySig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeRecordKeySig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeRecordKeySig.vectorized",
		// TIDB_ENCODE_INDEX_KEY
		"pkg/expression/builtin_info.go:tidbEncodeIndexKeyClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeIndexKeySig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeIndexKeySig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeIndexKeySig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeIndexKeySig.vectorized",
		// LASTVAL + getSchemaAndSequence
		"pkg/expression/builtin_info.go:lastValFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinLastValSig.Clone",
		"pkg/expression/builtin_info.go:builtinLastValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinLastValSig.evalInt",
		"pkg/expression/builtin_info.go:getSchemaAndSequence",
		// P1-2 (D08.12): PopRowFirstArg
		"PopRowFirstArg",
	}
}

func init() {
	castCoverage["misc5b1prop"] = vec.Coverage{Min: 35, GoFuncs: misc5b1PropGoFuncs()}
}

func castExecMisc5b1(op string, p []json.RawMessage) any {
	if op != "misc5b1prop" {
		return nil
	}
	kind := arg[string](p, 0)
	switch kind {
	case "decode_key":
		return castExecMisc5b1DecodeKey(p)
	case "encode_key":
		return castExecMisc5b1EncodeKey(p)
	case "lastval":
		return castExecMisc5b1LastVal(p)
	case "pop_row":
		return castExecMisc5b1PopRow(p)
	default:
		panic("misc5b1prop: unknown kind " + kind)
	}
}

type misc5b1MetaIS struct {
	infoschemactx.MetaOnlyInfoSchema
	ver int64
}

func (m *misc5b1MetaIS) SchemaMetaVersion() int64 { return m.ver }

type misc5b1PrivChecker struct {
	allowSelect bool
}

func (c *misc5b1PrivChecker) RequestVerification(_, _, _ string, priv mysql.PrivilegeType) bool {
	if priv == mysql.SelectPriv {
		return c.allowSelect
	}
	return true
}

func (c *misc5b1PrivChecker) RequestDynamicVerification(_ string, _ bool) bool {
	return true
}

type misc5b1SeqOp struct {
	id int64
}

func (s *misc5b1SeqOp) GetSequenceID() int64               { return s.id }
func (s *misc5b1SeqOp) GetSequenceNextVal() (int64, error) { return 0, errors.New("not supported") }
func (s *misc5b1SeqOp) SetSequenceVal(_ int64) (int64, bool, error) {
	return 0, false, errors.New("not supported")
}

// p: ["decode_key", argsIn, ctxIn, colsIn, rowsIn, hookMode, hasInfoSchema, schemaVer, doClone]
func castExecMisc5b1DecodeKey(p []json.RawMessage) any {
	hookMode := arg[string](p, 5)
	hasIS := arg[bool](p, 6)
	schemaVer := arg[int64](p, 7)
	doClone := arg[bool](p, 8)

	makeCtx := func() (*exprstatic.ExprContext, *exprstatic.EvalContext) {
		var opts []exprstatic.EvalCtxOption
		if hasIS {
			metaIS := &misc5b1MetaIS{ver: schemaVer}
			opts = append(opts, exprstatic.WithOptionalProperty(
				expropt.InfoSchemaPropProvider(func(_ bool) infoschemactx.MetaOnlyInfoSchema {
					return metaIS
				}),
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
		e, err = expression.NewFunction(ctxRow, ast.TiDBDecodeKey, tp, args...)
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

	prevHook := expression.DecodeKeyFromString
	defer func() { expression.DecodeKeyFromString = prevHook }()
	switch hookMode {
	case "nil":
		expression.DecodeKeyFromString = nil
	case "prefix":
		expression.DecodeKeyFromString = func(_ types.Context, is infoschemactx.MetaOnlyInfoSchema, s string) string {
			if is != nil {
				return fmt.Sprintf("v%d:%s", is.SchemaMetaVersion(), s)
			}
			return "nil:" + s
		}
	case "warn":
		expression.DecodeKeyFromString = func(tc types.Context, _ infoschemactx.MetaOnlyInfoSchema, s string) string {
			tc.AppendWarning(errors.New("bad key: " + s))
			return s
		}
	default:
		panic("misc5b1 decode_key: unknown hookMode " + hookMode)
	}

	m["vec_flag"] = e.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, e, exprVec, input)
	return m
}

// p: ["encode_key", fnName, argsIn, ctxIn, colsIn, rowsIn, hookMode, hasProps, authUser, authHost, doClone]
func castExecMisc5b1EncodeKey(p []json.RawMessage) any {
	fnName := arg[string](p, 1)
	hookMode := arg[string](p, 6)
	hasProps := arg[string](p, 7)
	authUser := arg[string](p, 8)
	authHost := arg[string](p, 9)
	doClone := arg[bool](p, 10)

	makeCtx := func() (*exprstatic.ExprContext, *exprstatic.EvalContext) {
		sv := variable.NewSessionVars(nil)
		sv.TimeZone = gotime.UTC
		sv.User = &auth.UserIdentity{
			Username:     authUser,
			Hostname:     authHost,
			AuthUsername: authUser,
			AuthHostname: authHost,
		}
		metaIS := &misc5b1MetaIS{ver: 7}
		pc := &misc5b1PrivChecker{allowSelect: true}
		var props []expression.OptionalEvalPropProvider
		if hasProps != "no_is" && hasProps != "none" {
			props = append(props, expropt.InfoSchemaPropProvider(func(_ bool) infoschemactx.MetaOnlyInfoSchema {
				return metaIS
			}))
		}
		if hasProps != "no_priv" && hasProps != "none" {
			props = append(props, expropt.PrivilegeCheckerProvider(func() expropt.PrivilegeChecker {
				return pc
			}))
		}
		if hasProps != "no_vars" && hasProps != "none" {
			props = append(props, expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}))
		}
		var opts []exprstatic.EvalCtxOption
		if len(props) > 0 {
			opts = append(opts, exprstatic.WithOptionalProperty(props...))
		}
		return castCtx(p[3], opts...)
	}

	ctxRow, evRow := makeCtx()
	_, evVec := makeCtx()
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
		e, err = expression.NewFunction(ctxRow, fnName, tp, args...)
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

	makeMock := func(mode string) func(expression.EvalContext, expropt.PrivilegeChecker, infoschemactx.MetaOnlyInfoSchema, []expression.Expression, chunk.Row) ([]byte, bool, error) {
		switch mode {
		case "nil":
			return nil
		case "ok":
			return func(ctx expression.EvalContext, _ expropt.PrivilegeChecker, _ infoschemactx.MetaOnlyInfoSchema, args []expression.Expression, row chunk.Row) ([]byte, bool, error) {
				s0, null0, err := args[0].EvalString(ctx, row)
				if err != nil || null0 {
					return nil, null0, err
				}
				s1, null1, err := args[1].EvalString(ctx, row)
				if err != nil || null1 {
					return nil, null1, err
				}
				return []byte(s0 + "/" + s1), false, nil
			}
		case "null":
			return func(_ expression.EvalContext, _ expropt.PrivilegeChecker, _ infoschemactx.MetaOnlyInfoSchema, _ []expression.Expression, _ chunk.Row) ([]byte, bool, error) {
				return nil, true, nil
			}
		case "access_denied":
			return func(_ expression.EvalContext, _ expropt.PrivilegeChecker, _ infoschemactx.MetaOnlyInfoSchema, _ []expression.Expression, _ chunk.Row) ([]byte, bool, error) {
				return nil, false, plannererrors.ErrSpecificAccessDenied
			}
		case "other_err":
			return func(_ expression.EvalContext, _ expropt.PrivilegeChecker, _ infoschemactx.MetaOnlyInfoSchema, _ []expression.Expression, _ chunk.Row) ([]byte, bool, error) {
				return nil, false, errors.New("mock encode fail")
			}
		default:
			panic("misc5b1 encode_key: unknown hookMode " + mode)
		}
	}

	if fnName == ast.TiDBEncodeRecordKey {
		prev := expression.EncodeRecordKeyFromRow
		defer func() { expression.EncodeRecordKeyFromRow = prev }()
		expression.EncodeRecordKeyFromRow = makeMock(hookMode)
	} else {
		prev := expression.EncodeIndexKeyFromRow
		defer func() { expression.EncodeIndexKeyFromRow = prev }()
		expression.EncodeIndexKeyFromRow = makeMock(hookMode)
	}

	m["vec_flag"] = e.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, e, exprVec, input)
	return m
}

// p: ["lastval", argsIn, ctxIn, colsIn, rowsIn, currentDB, seqMap, lastVals, allowSelect, hasProps, authUser, authHost, doClone]
func castExecMisc5b1LastVal(p []json.RawMessage) any {
	currentDB := arg[string](p, 5)
	var seqMap map[string]int64
	must(json.Unmarshal(p[6], &seqMap))
	var lastVals map[string]int64
	must(json.Unmarshal(p[7], &lastVals))
	allowSelect := arg[bool](p, 8)
	hasProps := arg[string](p, 9)
	authUser := arg[string](p, 10)
	authHost := arg[string](p, 11)
	doClone := arg[bool](p, 12)

	makeCtx := func() (*exprstatic.ExprContext, *exprstatic.EvalContext) {
		sv := variable.NewSessionVars(nil)
		sv.TimeZone = gotime.UTC
		sv.User = &auth.UserIdentity{
			Username:     authUser,
			Hostname:     authHost,
			AuthUsername: authUser,
			AuthHostname: authHost,
		}
		for k, v := range lastVals {
			var id int64
			_, _ = fmt.Sscanf(k, "%d", &id)
			sv.SequenceState.UpdateState(id, v)
		}
		pc := &misc5b1PrivChecker{allowSelect: allowSelect}
		var props []expression.OptionalEvalPropProvider
		if hasProps != "no_seq" && hasProps != "none" {
			props = append(props, expropt.SequenceOperatorProvider(func(db, name string) (expropt.SequenceOperator, error) {
				key := strings.ToLower(db) + "." + strings.ToLower(name)
				if id, ok := seqMap[key]; ok {
					return &misc5b1SeqOp{id: id}, nil
				}
				return nil, fmt.Errorf("sequence %s.%s not found", db, name)
			}))
		}
		if hasProps != "no_vars" && hasProps != "none" {
			props = append(props, expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}))
		}
		if hasProps != "no_priv" && hasProps != "none" {
			props = append(props, expropt.PrivilegeCheckerProvider(func() expropt.PrivilegeChecker {
				return pc
			}))
		}
		opts := []exprstatic.EvalCtxOption{exprstatic.WithCurrentDB(currentDB)}
		if len(props) > 0 {
			opts = append(opts, exprstatic.WithOptionalProperty(props...))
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
		e, err = expression.NewFunction(ctxRow, ast.LastVal, tp, args...)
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

// p: ["pop_row", kind]
func castExecMisc5b1PopRow(p []json.RawMessage) any {
	kind := arg[string](p, 1)
	bctx := exprstatic.NewExprContext()
	cInt := func(v int64) expression.Expression {
		return &expression.Constant{Value: types.NewIntDatum(v), RetType: types.NewFieldType(mysql.TypeLonglong)}
	}
	cStr := func(v string) expression.Expression {
		ft := types.NewFieldType(mysql.TypeVarchar)
		ft.SetCharset(charset.CharsetUTF8MB4)
		ft.SetCollate(charset.CollationUTF8MB4)
		return &expression.Constant{Value: types.NewStringDatum(v), RetType: ft}
	}
	var inExpr expression.Expression
	var err error
	switch kind {
	case "const":
		inExpr = cInt(42)
	case "add":
		inExpr, err = expression.NewFunction(bctx, ast.Plus, types.NewFieldType(mysql.TypeLonglong), cInt(1), cInt(2))
	case "row2":
		inExpr, err = expression.NewFunction(bctx, ast.RowFunc, types.NewFieldType(mysql.TypeUnspecified), cInt(1), cInt(2))
	case "row3":
		inExpr, err = expression.NewFunction(bctx, ast.RowFunc, types.NewFieldType(mysql.TypeUnspecified), cInt(1), cInt(2), cInt(3))
	case "row4":
		inExpr, err = expression.NewFunction(bctx, ast.RowFunc, types.NewFieldType(mysql.TypeUnspecified), cInt(1), cStr("a"), cInt(3), cInt(4))
	default:
		panic("misc5b1 pop_row: unknown kind " + kind)
	}
	if err != nil {
		return map[string]any{"build_err": exErr(err)}
	}
	ret, err := expression.PopRowFirstArg(bctx, inExpr)
	if err != nil {
		return map[string]any{"err": exErr(err)}
	}
	if ret == nil {
		return map[string]any{"is_nil": true}
	}
	return map[string]any{
		"is_nil": false,
		"dump":   sfDump(ret),
	}
}

func castGenerateMisc5b1(vg *vec.Gen, _ *castGen) {
	nonStrictCtx := []any{uint16(0), []int{0, 0, 0, 0, 0, 0, 0}, uint64(1 << 20), uint64(0)}
	strFt := castFt(mysql.TypeVarchar, 0, 128, -1)
	strFt.SetCharset(charset.CharsetUTF8MB4)
	strFt.SetCollate(charset.CollationUTF8MB4)
	intFt := castFt(mysql.TypeLonglong, 0, 20, 0)
	realFt := castFt(mysql.TypeDouble, 0, -1, -1)

	dNull := d2DatumInOf(types.NewDatum(nil))
	dInt := func(v int64) any { return d2DatumInOf(types.NewIntDatum(v)) }
	dF64 := func(v float64) any { return d2DatumInOf(types.NewFloat64Datum(v)) }
	dStr := func(s string) any { return d2DatumInOf(types.NewStringDatum(s)) }

	// 1. TIDB_DECODE_KEY (9 records)
	decFts := []any{sfFtIn(strFt)}
	decRows := []any{
		[]any{dStr("748000000000000001")},
		[]any{dNull},
		[]any{dStr("deadbeef")},
		[]any{dStr("")},
	}
	decRowsEmpty := []any{}
	vg.Add("misc5b1_dk_nil", "misc5b1prop", "decode_key", []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows, "nil", true, int64(42), false)
	vg.Add("misc5b1_dk_prefix", "misc5b1prop", "decode_key", []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows, "prefix", true, int64(42), false)
	vg.Add("misc5b1_dk_prefix_clone", "misc5b1prop", "decode_key", []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows, "prefix", true, int64(99), true)
	vg.Add("misc5b1_dk_warn", "misc5b1prop", "decode_key", []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows, "warn", true, int64(7), false)
	vg.Add("misc5b1_dk_empty", "misc5b1prop", "decode_key", []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRowsEmpty, "prefix", true, int64(42), false)
	vg.Add("misc5b1_dk_nois", "misc5b1prop", "decode_key", []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows, "prefix", false, int64(0), false)
	vg.Add("misc5b1_dk_nois_null", "misc5b1prop", "decode_key", []any{[]any{"col", 0}}, nonStrictCtx, decFts, []any{[]any{dNull}}, "prefix", false, int64(0), false)
	vg.Add("misc5b1_dk_argerr0", "misc5b1prop", "decode_key", []any{}, nonStrictCtx, decFts, decRows[:1], "prefix", true, int64(1), false)
	vg.Add("misc5b1_dk_argerr2", "misc5b1prop", "decode_key", []any{[]any{"col", 0}, []any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], "prefix", true, int64(1), false)

	// 2. TIDB_ENCODE_RECORD_KEY (10 records)
	encFts := []any{sfFtIn(strFt), sfFtIn(strFt), sfFtIn(strFt), sfFtIn(intFt), sfFtIn(realFt)}
	encRows := []any{
		[]any{dStr("test"), dStr("t1"), dStr("idx1"), dInt(100), dF64(1.5)},
		[]any{dStr("test"), dNull, dStr("idx1"), dInt(200), dF64(2.5)},
		[]any{dNull, dStr("t1"), dStr("idx1"), dInt(300), dF64(3.5)},
	}
	recArgs3 := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 3}}
	recArgs4 := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 3}, []any{"col", 4}}
	vg.Add("misc5b1_erk_ok3", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows, "ok", "all", "alice", "127.0.0.1", false)
	vg.Add("misc5b1_erk_ok4_clone", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs4, nonStrictCtx, encFts, encRows[:1], "ok", "all", "alice", "127.0.0.1", true)
	vg.Add("misc5b1_erk_nilhook", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows[:1], "nil", "all", "alice", "127.0.0.1", false)
	vg.Add("misc5b1_erk_null", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows[:1], "null", "all", "alice", "127.0.0.1", false)
	vg.Add("misc5b1_erk_denied", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows[:2], "access_denied", "all", "bob", "10.0.0.1", false)
	vg.Add("misc5b1_erk_othererr", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows[:1], "other_err", "all", "bob", "10.0.0.1", false)
	vg.Add("misc5b1_erk_nois", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows[:1], "ok", "no_is", "bob", "10.0.0.1", false)
	vg.Add("misc5b1_erk_nopriv", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows[:1], "ok", "no_priv", "bob", "10.0.0.1", false)
	vg.Add("misc5b1_erk_novars_denied", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, recArgs3, nonStrictCtx, encFts, encRows[:1], "access_denied", "no_vars", "bob", "10.0.0.1", false)
	vg.Add("misc5b1_erk_argerr2", "misc5b1prop", "encode_key", ast.TiDBEncodeRecordKey, []any{[]any{"col", 0}, []any{"col", 1}}, nonStrictCtx, encFts, encRows[:1], "ok", "all", "bob", "10.0.0.1", false)

	// 3. TIDB_ENCODE_INDEX_KEY (10 records)
	idxArgs4 := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}, []any{"col", 3}}
	idxArgs5 := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}, []any{"col", 3}, []any{"col", 4}}
	vg.Add("misc5b1_eik_ok4", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows, "ok", "all", "alice", "127.0.0.1", false)
	vg.Add("misc5b1_eik_ok5_clone", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs5, nonStrictCtx, encFts, encRows[:1], "ok", "all", "alice", "127.0.0.1", true)
	vg.Add("misc5b1_eik_nilhook", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows[:1], "nil", "all", "alice", "127.0.0.1", false)
	vg.Add("misc5b1_eik_null", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows[:1], "null", "all", "alice", "127.0.0.1", false)
	vg.Add("misc5b1_eik_denied", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows[:2], "access_denied", "all", "carol", "%", false)
	vg.Add("misc5b1_eik_othererr", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows[:1], "other_err", "all", "carol", "%", false)
	vg.Add("misc5b1_eik_nois", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows[:1], "ok", "no_is", "carol", "%", false)
	vg.Add("misc5b1_eik_nopriv", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows[:1], "ok", "no_priv", "carol", "%", false)
	vg.Add("misc5b1_eik_novars_denied", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, idxArgs4, nonStrictCtx, encFts, encRows[:1], "access_denied", "no_vars", "carol", "%", false)
	vg.Add("misc5b1_eik_argerr3", "misc5b1prop", "encode_key", ast.TiDBEncodeIndexKey, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, nonStrictCtx, encFts, encRows[:1], "ok", "all", "carol", "%", false)

	// 4. LASTVAL + getSchemaAndSequence (10 records)
	seqFts := []any{sfFtIn(strFt)}
	seqRows := []any{
		[]any{dStr("s1")},
		[]any{dStr("db2.s2")},
		[]any{dStr("a.b.c")},
		[]any{dStr("s_unset")},
		[]any{dNull},
	}
	seqMap := map[string]int64{
		"test.s1":      101,
		"db2.s2":       102,
		"a.b":          103,
		"test.s_unset": 104,
	}
	lastVals := map[string]int64{
		"101": 42,
		"102": -7,
		"103": 999,
	}
	lvArg := []any{[]any{"col", 0}}
	vg.Add("misc5b1_lv_ok", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, seqRows, "test", seqMap, lastVals, true, "all", "alice", "localhost", false)
	vg.Add("misc5b1_lv_clone", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, seqRows[:2], "test", seqMap, lastVals, true, "all", "alice", "localhost", true)
	vg.Add("misc5b1_lv_missing", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, []any{[]any{dStr("no_such_seq")}}, "test", seqMap, lastVals, true, "all", "alice", "localhost", false)
	vg.Add("misc5b1_lv_nopriv", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, seqRows[:1], "test", seqMap, lastVals, false, "all", "dan", "10.0.0.2", false)
	vg.Add("misc5b1_lv_noseqprop", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, seqRows[:1], "test", seqMap, lastVals, true, "no_seq", "dan", "10.0.0.2", false)
	vg.Add("misc5b1_lv_novarsprop", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, seqRows[:1], "test", seqMap, lastVals, true, "no_vars", "dan", "10.0.0.2", false)
	vg.Add("misc5b1_lv_noprivprop", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, seqRows[:1], "test", seqMap, lastVals, true, "no_priv", "dan", "10.0.0.2", false)
	vg.Add("misc5b1_lv_emptydb", "misc5b1prop", "lastval", lvArg, nonStrictCtx, seqFts, []any{[]any{dStr("db2.s2")}}, "", seqMap, lastVals, true, "all", "alice", "localhost", false)
	vg.Add("misc5b1_lv_argerr0", "misc5b1prop", "lastval", []any{}, nonStrictCtx, seqFts, seqRows[:1], "test", seqMap, lastVals, true, "all", "alice", "localhost", false)
	vg.Add("misc5b1_lv_argerr2", "misc5b1prop", "lastval", []any{[]any{"col", 0}, []any{"col", 0}}, nonStrictCtx, seqFts, seqRows[:1], "test", seqMap, lastVals, true, "all", "alice", "localhost", false)

	// 5. P1-2 PopRowFirstArg (5 records)
	for _, kind := range []string{"const", "add", "row2", "row3", "row4"} {
		vg.Add("misc5b1_pop_"+kind, "misc5b1prop", "pop_row", kind)
	}
}

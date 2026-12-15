package domains

// Domain "cast", MISC4 remaining builtin_other + builtin_grouping functions (D08.9, appended at the end;
// earlier records are unchanged):
// 72 D08.9 Go functions completing pkg/expression/builtin_other.go, builtin_other_vec.go,
// builtin_other_vec_generated.go, and builtin_grouping.go:
// IN(JSON), IN(VECTOR), BIT_COUNT, GETPARAM, VALUES (8 EvalTypes), and GROUPING.
//   - "misc4build": the "arbuild" op for BIT_COUNT (including strict/non-strict overflow -> 64 in both
//     row and vector modes, wrong arg counts) and directed IN(JSON) / IN(VECTOR) edge cases.
//   - "misc4prop": builds & evaluates:
//       (a) GETPARAM(idx) with WithParamList across all Datum kinds (int/uint/float/decimal/string/
//           bytes/time/duration/json/vector/null), out-of-range & negative index errors, NULL idx,
//           and Clone (both row and vector modes);
//       (b) VALUES(col) via expression.NewValuesFunc across all 8 EvalTypes (Int incl. normal int64,
//           short <8-byte BinaryLiteral, and >8-byte raw error; Real Float32 & Float64; Decimal;
//           String plain & hybrid ENUM/SET/BIT; Time; Duration with fsp; JSON; VectorFloat32),
//           empty CurrInsertValues, NULL cell, offset >= row.Len() error, missing OptPropSessionVars,
//           RequiredOptionalEvalProps, vectorized() == false, and Clone;
//       (c) GROUPING(gid) via NewFunction (uninitialized metadata error), NewFunctionBase + SetMetadata
//           across all 3 GroupingModes (ModeBitAnd, ModeNumericCmp, ModeNumericSet), multi-arg marks,
//           invalid mode & invalid mark count errors, GetGroupingMode, GetMetaGroupingMarks,
//           metadata() pushdown encoding (valid & invalid), HashCode / ReHashCode, Clone, and row/vec
//           EvalExpr with valid, NULL, and uninitialized metadata.
//   - source "misc4clone" (op "mathclone"): BIT_COUNT cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	gotime "time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/gogo/protobuf/proto"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tipb/go-tipb"
)

var misc4Files = []string{
	"pkg/expression/builtin_grouping.go",
}

func misc4BuildGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_other.go:bitCountFunctionClass.getFunction",
		"pkg/expression/builtin_other.go:builtinBitCountSig.evalInt",
		"pkg/expression/builtin_other_vec.go:bitCount",
		"pkg/expression/builtin_other_vec.go:builtinBitCountSig.vectorized",
		"pkg/expression/builtin_other_vec.go:builtinBitCountSig.vecEvalInt",
	}
}

func misc4PropGoFuncs() []string {
	out := []string{
		// GETPARAM
		"pkg/expression/builtin_other.go:getParamFunctionClass.getFunction",
		"pkg/expression/builtin_other.go:builtinGetParamStringSig.Clone",
		"pkg/expression/builtin_other.go:builtinGetParamStringSig.evalString",
		"pkg/expression/builtin_other_vec.go:builtinGetParamStringSig.vectorized",
		"pkg/expression/builtin_other_vec.go:builtinGetParamStringSig.vecEvalString",
		// VALUES
		"pkg/expression/builtin_other.go:valuesFunctionClass.getFunction",
		// GROUPING
		"pkg/expression/builtin_grouping.go:groupingImplFunctionClass.getFunction",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.SetMetadata",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.setGroupingMode",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.setMetaGroupingMarks",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.GetGroupingMode",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.GetMetaGroupingMarks",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.metadata",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.Clone",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.checkMetadata",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.groupingImplBitAnd",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.groupingImplNumericCmp",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.groupingImplNumericSet",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.grouping",
		"pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.evalInt",
	}
	for _, et := range []struct {
		sig, eval string
		hasVec    bool
	}{
		{"Int", "Int", true},
		{"Real", "Real", true},
		{"Decimal", "Decimal", true},
		{"String", "String", true},
		{"Time", "Time", true},
		{"Duration", "Duration", true},
		{"JSON", "JSON", true},
		{"VectorFloat32", "VectorFloat32", false},
	} {
		out = append(out,
			"pkg/expression/builtin_other.go:builtinValues"+et.sig+"Sig.Clone",
			"pkg/expression/builtin_other.go:builtinValues"+et.sig+"Sig.eval"+et.eval,
			"pkg/expression/builtin_other.go:builtinValues"+et.sig+"Sig.RequiredOptionalEvalProps",
		)
		if et.hasVec {
			out = append(out, "pkg/expression/builtin_other_vec.go:builtinValues"+et.sig+"Sig.vectorized")
		}
	}
	return out
}

func misc4CloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_other.go:builtinBitCountSig.Clone",
	}
}

// misc4Exempt: permanent unreachable novec vector methods in builtin_other_vec.go and
// builtin_grouping.go (same class as builtinConvSig.vecEvalString in cast_pending_d085.go).
func misc4Exempt() map[string]string {
	m := map[string]string{}
	const valVecWhy = "unreachable in v8.5.8: builtinValues*Sig.vectorized() returns false and " +
		"vecEval* returns errors.Errorf(\"not implemented\"); tidb-rs ports them as novec"
	for _, et := range []struct{ sig, eval string }{
		{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"}, {"String", "String"},
		{"Time", "Time"}, {"Duration", "Duration"}, {"JSON", "JSON"},
	} {
		m["pkg/expression/builtin_other_vec.go:builtinValues"+et.sig+"Sig.vecEval"+et.eval] = valVecWhy
	}
	const grpVecWhy = "unreachable in v8.5.8: BuiltinGroupingImplSig inherits baseBuiltinFunc.vectorized() == false, " +
		"so ScalarFunction.Vectorized() never initializes bufAllocator and direct VecEvalInt nil-dereferences it " +
		"(same class as builtinConvSig.vecEvalString); tidb-rs ports BuiltinGroupingImplSig as novec and unit-tests groupingVec/vecEvalInt"
	m["pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.groupingVec"] = grpVecWhy
	m["pkg/expression/builtin_grouping.go:BuiltinGroupingImplSig.vecEvalInt"] = grpVecWhy
	return m
}

func init() {
	castCoverage["misc4build"] = vec.Coverage{Min: 40, GoFuncs: misc4BuildGoFuncs()}
	castCoverage["misc4prop"] = vec.Coverage{Min: 40, GoFuncs: misc4PropGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, misc4CloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecMisc4(op string, p []json.RawMessage) any {
	switch op {
	case "misc4build":
		return castExecD085("arbuild", p)
	case "misc4prop":
		return castExecMisc4Prop(p)
	default:
		return nil
	}
}

func castExecMisc4Prop(p []json.RawMessage) any {
	kind := arg[string](p, 0)
	switch kind {
	case "getparam":
		return castExecMisc4GetParam(p)
	case "values":
		return castExecMisc4Values(p)
	case "grouping":
		return castExecMisc4Grouping(p)
	default:
		panic("misc4prop: unknown kind " + kind)
	}
}

func misc4EvalBoth(evRow, evVec *exprstatic.EvalContext, exprRow, exprVec expression.Expression, input *chunk.Chunk) (any, any) {
	tp := exprRow.GetType(evRow)
	run := func(ev *exprstatic.EvalContext, expr expression.Expression, on bool) any {
		return exTry(func() any {
			col := chunk.NewColumn(tp, input.NumRows())
			err := expression.EvalExpr(ev, on, expr, tp.EvalType(), input, col)
			o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(ev.TruncateWarnings(0))}
			if err == nil {
				o["v"] = evColumn(col, tp, col.Rows())
			}
			return o
		})
	}
	return run(evRow, exprRow, false), run(evVec, exprVec, true)
}

// "getparam": ["getparam", variant, paramsIn, colsIn, argsIn, ctxIn, rowsIn, doClone]
func castExecMisc4GetParam(p []json.RawMessage) any {
	variant := arg[int](p, 1)
	var rawParams [][]json.RawMessage
	must(json.Unmarshal(p[2], &rawParams))
	pl := &variable.PlanCacheParamList{}
	for _, rp := range rawParams {
		pl.Append(d2DatumIn(rp))
	}
	ctxRow, evRow := castCtx(p[5], exprstatic.WithParamList(pl))
	_, evVec := castCtx(p[5], exprstatic.WithParamList(pl))
	fts, input := evInput(p[3], p[6], json.RawMessage("null"))
	doClone := arg[bool](p, 7)

	m := map[string]any{}
	var args []expression.Expression
	m["args"] = exTry(func() any {
		args = evExprs(ctxRow, p[4], fts)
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
		switch variant {
		case 0:
			e, err = expression.NewFunctionBase(ctxRow, ast.GetParam, tp, args...)
		case 1:
			e, err = expression.NewFunction(ctxRow, ast.GetParam, tp, args...)
		default:
			e, err = expression.NewFunctionTryFold(ctxRow, ast.GetParam, tp, args...)
		}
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
	exprVec := e
	if doClone {
		exprVec = e.Clone()
		m["clone"] = sfDump(exprVec)
	}
	m["vec_flag"] = e.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, e, exprVec, input)
	return m
}

// "values": ["values", offset, retFtIn, withProps, currFtsIn, currRowIn, ctxIn, doClone]
func castExecMisc4Values(p []json.RawMessage) any {
	offset := arg[int](p, 1)
	retFt := d2FtIn(exArr(p[2]))
	withProps := arg[bool](p, 3)

	makeCtx := func() (*exprstatic.ExprContext, *exprstatic.EvalContext) {
		var extra []exprstatic.EvalCtxOption
		if withProps {
			sv := variable.NewSessionVars(nil)
			sv.TimeZone = gotime.UTC
			_ = sv.SetSystemVar(variable.CharacterSetConnection, charset.CharsetUTF8MB4)
			_ = sv.SetSystemVar(variable.CollationConnection, charset.CollationUTF8MB4)
			if string(p[4]) != "null" {
				var rawFts [][]json.RawMessage
				must(json.Unmarshal(p[4], &rawFts))
				currFts := make([]*types.FieldType, len(rawFts))
				for i, rf := range rawFts {
					currFts[i] = d2FtIn(rf)
				}
				var currRow [][]json.RawMessage
				must(json.Unmarshal(p[5], &currRow))
				chk := chunk.NewChunkWithCapacity(currFts, 1)
				for ci := range currFts {
					d := d2DatumIn(currRow[ci])
					chk.AppendDatum(ci, &d)
				}
				sv.CurrInsertValues = chk.GetRow(0)
			}
			extra = append(extra, exprstatic.WithOptionalProperty(
				expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}),
			))
		}
		return castCtx(p[6], extra...)
	}
	ctxRow, evRow := makeCtx()
	_, evVec := makeCtx()
	doClone := arg[bool](p, 7)

	m := map[string]any{}
	sf := expression.NewValuesFunc(ctxRow, offset, retFt)
	var exprRow expression.Expression = sf
	m["res"] = sfDump(exprRow)
	m["props"] = uint64(sf.Function.RequiredOptionalEvalProps())
	m["vec_flag"] = exprRow.Vectorized()
	m["bwarns"] = ecWarns(evRow.TruncateWarnings(0))
	exprVec := exprRow
	if doClone {
		exprVec = exprRow.Clone()
		m["clone"] = sfDump(exprVec)
	}
	input := chunk.NewChunkWithCapacity(nil, 2)
	input.SetNumVirtualRows(2)
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, exprRow, exprVec, input)
	return m
}

// "grouping": ["grouping", variant, setMeta, grpMode, marksIn, colsIn, argsIn, ctxIn, rowsIn, doClone]
func castExecMisc4Grouping(p []json.RawMessage) any {
	variant := arg[int](p, 1)
	setMeta := arg[bool](p, 2)
	grpMode := tipb.GroupingMode(arg[int32](p, 3))
	var marksIn [][]uint64
	if string(p[4]) != "null" {
		must(json.Unmarshal(p[4], &marksIn))
	}
	ctxRow, evRow := castCtx(p[7])
	_, evVec := castCtx(p[7])
	fts, input := evInput(p[5], p[8], json.RawMessage("null"))
	doClone := arg[bool](p, 9)

	m := map[string]any{}
	var args []expression.Expression
	m["args"] = exTry(func() any {
		args = evExprs(ctxRow, p[6], fts)
		evRow.TruncateWarnings(0)
		return nil
	})
	if args == nil {
		return m
	}
	var sf *expression.ScalarFunction
	m["res"] = exTry(func() any {
		var r expression.Expression
		var err error
		tp := types.NewFieldType(mysql.TypeUnspecified)
		switch variant {
		case 0:
			r, err = expression.NewFunctionWithInit(ctxRow, ast.Grouping, tp, nil, args...)
		case 1:
			r, err = expression.NewFunction(ctxRow, ast.Grouping, tp, args...)
		default:
			r, err = expression.NewFunctionBase(ctxRow, ast.Grouping, tp, args...)
		}
		if err != nil {
			return exErr(err)
		}
		if s, ok := r.(*expression.ScalarFunction); ok {
			sf = s
		}
		return sfDump(r)
	})
	m["bwarns"] = ecWarns(evRow.TruncateWarnings(0))
	if sf == nil {
		return m
	}

	sig := sf.Function.(*expression.BuiltinGroupingImplSig)
	if setMeta {
		marks := make([]map[uint64]struct{}, 0, len(marksIn))
		for _, nums := range marksIn {
			set := make(map[uint64]struct{}, len(nums))
			for _, num := range nums {
				set[num] = struct{}{}
			}
			marks = append(marks, set)
		}
		if err := sig.SetMetadata(grpMode, marks); err != nil {
			m["set_meta_err"] = exErr(err)
		} else {
			m["set_meta_err"] = nil
		}
	}

	m["get_mode"] = int32(sig.GetGroupingMode())
	gotMarks := sig.GetMetaGroupingMarks()
	sortedMarks := make([][]uint64, 0, len(gotMarks))
	for _, gm := range gotMarks {
		nums := make([]uint64, 0, len(gm))
		for k := range gm {
			nums = append(nums, k)
		}
		slices.Sort(nums)
		sortedMarks = append(sortedMarks, nums)
	}
	m["get_marks"] = sortedMarks

	m["hash_hex"] = hex.EncodeToString(sf.HashCode())

	// metadata() via ExprToPB (validates checkMetadata + proto.Marshal)
	pb := expression.NewPBConverter(&pdClient{mode: 0}, evRow).ExprToPB(sf)
	if pb == nil {
		m["meta_pb"] = nil
	} else {
		var gm tipb.GroupingFunctionMetadata
		must(proto.Unmarshal(pb.Val, &gm))
		pbMarks := make([][]uint64, 0, len(gm.GroupingMarks))
		for _, gmk := range gm.GroupingMarks {
			nums := make([]uint64, 0, len(gmk.GroupingNums))
			nums = append(nums, gmk.GroupingNums...)
			slices.Sort(nums)
			pbMarks = append(pbMarks, nums)
		}
		m["meta_pb"] = []any{int32(gm.GetMode()), pbMarks}
	}

	var exprRow expression.Expression = sf
	exprVec := exprRow
	if doClone {
		exprVec = sf.Clone()
		m["clone_hash_hex"] = hex.EncodeToString(exprVec.HashCode())
	}
	m["vec_flag"] = exprRow.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, exprRow, exprVec, input)
	return m
}

func castGenerateMisc4(vg *vec.Gen, g *castGen) {
	// 1. BIT_COUNT (misc4build + misc4clone)
	intFt := castFt(mysql.TypeLonglong, 0, 20, 0)
	uintFt := castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)
	strFt := castFt(mysql.TypeVarchar, 0, 64, 0)
	strFt.SetCharset(charset.CharsetUTF8MB4)
	strFt.SetCollate(charset.CollationUTF8MB4)
	dblFt := castFt(mysql.TypeDouble, 0, 22, -1)
	decFt := castFt(mysql.TypeNewDecimal, 0, 30, 4)

	bitCountFts := []any{sfFtIn(intFt), sfFtIn(uintFt), sfFtIn(strFt), sfFtIn(dblFt), sfFtIn(decFt)}
	bitCountRows := [][]any{
		{[]any{types.KindInt64, int64(0)}, []any{types.KindUint64, uint64(0)}, []any{types.KindString, vec.GoString("0"), charset.CollationUTF8MB4}, []any{types.KindFloat64, uint64(0)}, []any{types.KindMysqlDecimal, "0"}},
		{[]any{types.KindInt64, int64(1)}, []any{types.KindUint64, uint64(1)}, []any{types.KindString, vec.GoString("29"), charset.CollationUTF8MB4}, []any{types.KindFloat64, uint64(0x403d000000000000)}, []any{types.KindMysqlDecimal, "29.4"}},
		{[]any{types.KindInt64, int64(-1)}, []any{types.KindUint64, ^uint64(0)}, []any{types.KindString, vec.GoString("-1"), charset.CollationUTF8MB4}, []any{types.KindFloat64, uint64(0xbff0000000000000)}, []any{types.KindMysqlDecimal, "-1"}},
		{[]any{types.KindInt64, int64(-9223372036854775808)}, []any{types.KindUint64, uint64(0x5555555555555555)}, []any{types.KindString, vec.GoString("18446744073709551615"), charset.CollationUTF8MB4}, []any{types.KindFloat64, uint64(0x54b249ad2594c37d)}, []any{types.KindMysqlDecimal, "99999999999999999999999.0000"}},
		{[]any{types.KindNull}, []any{types.KindNull}, []any{types.KindString, vec.GoString("999999999999999999999999"), charset.CollationUTF8MB4}, []any{types.KindNull}, []any{types.KindNull}},
		{[]any{types.KindInt64, int64(9223372036854775807)}, []any{types.KindUint64, uint64(0x8000000000000000)}, []any{types.KindString, vec.GoString("-999999999999999999999999"), charset.CollationUTF8MB4}, []any{types.KindFloat64, uint64(0x4050000000000000)}, []any{types.KindMysqlDecimal, "-99999999999999999999999.0000"}},
	}
	nonStrictCtx := []any{uint16(0), []int{1, 1, 1, 1, 1, 1, 1}, uint64(67108864), uint64(0)}
	strictCtx := []any{uint16(0), []int{0, 0, 0, 0, 0, 0, 0}, uint64(67108864), uint64(mysql.ModeStrictTransTables)}
	for _, ctx := range []any{nonStrictCtx, strictCtx} {
		for _, variant := range []int{0, 1, 2} {
			for colIdx := 0; colIdx < 5; colIdx++ {
				vg.Add("misc4_bitcount", "misc4build", variant, ast.BitCount, []any{[]any{"col", colIdx}}, ctx, bitCountFts, bitCountRows, nil)
			}
			for _, argVal := range []any{
				[]any{"const", []any{types.KindInt64, int64(29)}, sfFtIn(intFt)},
				[]any{"const", []any{types.KindInt64, int64(-1)}, sfFtIn(intFt)},
				[]any{"const", []any{types.KindUint64, ^uint64(0)}, sfFtIn(uintFt)},
				[]any{"const", []any{types.KindString, vec.GoString("999999999999999999999999"), charset.CollationUTF8MB4}, sfFtIn(strFt)},
				likeInNull(),
			} {
				vg.Add("misc4_bitcount_const", "misc4build", variant, ast.BitCount, []any{argVal}, ctx, bitCountFts, bitCountRows, nil)
			}
		}
	}
	vg.Add("misc4_bitcount_err", "misc4build", 1, ast.BitCount, []any{}, nonStrictCtx, bitCountFts, bitCountRows, nil)
	vg.Add("misc4_bitcount_err", "misc4build", 1, ast.BitCount, []any{[]any{"col", 0}, []any{"col", 1}}, nonStrictCtx, bitCountFts, bitCountRows, nil)
	cloneSteps := []int{0, 1, 0, 1}
	cloneIdx := 0
	for _, ctx := range []any{nonStrictCtx, strictCtx} {
		for colIdx := 0; colIdx < 5; colIdx++ {
			vg.Add("misc4clone", "mathclone", cloneIdx%2, ast.BitCount, []any{[]any{"col", colIdx}}, ctx, bitCountFts, bitCountRows, nil, cloneSteps)
			cloneIdx++
		}
	}

	// 2. Directed IN(JSON) & IN(VECTOR) cases (on top of existing 281 inbuild + 50 mathclone records)
	jsonFt := castFt(mysql.TypeJSON, mysql.BinaryFlag, mysql.MaxBlobWidth, 0)
	jsonFt.SetCharset(charset.CharsetBin)
	jsonFt.SetCollate(charset.CollationBin)
	vecFt := castFt(mysql.TypeTiDBVectorFloat32, mysql.BinaryFlag, -1, 0)
	vecFt.SetCharset(charset.CharsetBin)
	vecFt.SetCollate(charset.CollationBin)

	mustJSON := func(s string) []any {
		bj, err := types.ParseBinaryJSONFromString(s)
		must(err)
		return []any{types.KindMysqlJSON, int(bj.TypeCode), hex.EncodeToString(bj.Value)}
	}
	mustVec := func(s string) []any {
		v, err := types.ParseVectorFloat32(s)
		must(err)
		return []any{types.KindVectorFloat32, v.String()}
	}

	inJVCols := []any{sfFtIn(jsonFt), sfFtIn(jsonFt), sfFtIn(vecFt), sfFtIn(vecFt)}
	inJVRows := [][]any{
		{mustJSON(`1`), mustJSON(`1.0`), mustVec(`[1,2,3]`), mustVec(`[1,2,3]`)},
		{mustJSON(`{"a":1,"b":[2,3]}`), mustJSON(`{"b":[2,3],"a":1}`), mustVec(`[0,0]`), mustVec(`[1,0]`)},
		{mustJSON(`"abc"`), []any{types.KindNull}, []any{types.KindNull}, mustVec(`[1,2,3]`)},
		{[]any{types.KindNull}, mustJSON(`1`), mustVec(`[1,2]`), []any{types.KindNull}},
		{mustJSON(`null`), mustJSON(`false`), mustVec(`[]`), mustVec(`[]`)},
	}
	for _, variant := range []int{0, 1} {
		vg.Add("misc4_in_json", "misc4build", variant, ast.In, []any{
			[]any{"col", 0},
			[]any{"col", 1},
			[]any{"const", mustJSON(`"abc"`), sfFtIn(jsonFt)},
			[]any{"const", mustJSON(`null`), sfFtIn(jsonFt)},
		}, nonStrictCtx, inJVCols, inJVRows, nil)
		vg.Add("misc4_in_json_null", "misc4build", variant, ast.In, []any{
			[]any{"col", 0},
			likeInNull(),
			[]any{"const", mustJSON(`999`), sfFtIn(jsonFt)},
		}, nonStrictCtx, inJVCols, inJVRows, nil)
		vg.Add("misc4_in_vec", "misc4build", variant, ast.In, []any{
			[]any{"col", 2},
			[]any{"col", 3},
			[]any{"const", mustVec(`[1,2]`), sfFtIn(vecFt)},
		}, nonStrictCtx, inJVCols, inJVRows, nil)
		vg.Add("misc4_in_vec_null", "misc4build", variant, ast.In, []any{
			[]any{"col", 2},
			likeInNull(),
			[]any{"const", mustVec(`[9,9]`), sfFtIn(vecFt)},
		}, nonStrictCtx, inJVCols, inJVRows, nil)
	}

	// 3. GETPARAM (misc4prop "getparam")
	tVal, err := types.ParseDatetime(types.DefaultStmtNoWarningContext, "2024-05-06 07:08:09.123456")
	must(err)
	dVal, _, err := types.ParseDuration(types.DefaultStmtNoWarningContext, "12:34:56.5", 1)
	must(err)
	allParams := []any{
		[]any{types.KindInt64, int64(-42)},
		[]any{types.KindUint64, uint64(18446744073709551615)},
		[]any{types.KindFloat64, uint64(0x400921fb54442d18)},
		[]any{types.KindMysqlDecimal, "123.4500"},
		[]any{types.KindString, vec.GoString("hello world"), charset.CollationUTF8MB4},
		[]any{types.KindBytes, hex.EncodeToString([]byte("raw\x00bytes"))},
		[]any{types.KindMysqlTime, rawOfTime(tVal)},
		[]any{types.KindMysqlDuration, int64(dVal.Duration), int(dVal.Fsp)},
		mustJSON(`{"k":1}`),
		mustVec(`[1.5,-2.5]`),
		[]any{types.KindNull},
	}
	idxFts := []any{sfFtIn(intFt)}
	idxRowsValid := [][]any{
		{[]any{types.KindInt64, int64(0)}},
		{[]any{types.KindInt64, int64(1)}},
		{[]any{types.KindInt64, int64(2)}},
		{[]any{types.KindInt64, int64(3)}},
		{[]any{types.KindInt64, int64(4)}},
		{[]any{types.KindInt64, int64(5)}},
		{[]any{types.KindInt64, int64(6)}},
		{[]any{types.KindInt64, int64(7)}},
		{[]any{types.KindInt64, int64(8)}},
		{[]any{types.KindInt64, int64(9)}},
		{[]any{types.KindInt64, int64(10)}},
		{[]any{types.KindNull}},
	}
	idxRowsOOB := [][]any{
		{[]any{types.KindInt64, int64(0)}},
		{[]any{types.KindInt64, int64(99)}},
	}
	idxRowsNeg := [][]any{
		{[]any{types.KindInt64, int64(-1)}},
	}
	for _, variant := range []int{0, 1, 2} {
		for _, doClone := range []bool{false, true} {
			vg.Add("misc4_getparam", "misc4prop", "getparam", variant, allParams, idxFts, []any{[]any{"col", 0}}, nonStrictCtx, idxRowsValid, doClone)
		}
		vg.Add("misc4_getparam_const", "misc4prop", "getparam", variant, allParams, idxFts, []any{[]any{"const", []any{types.KindInt64, int64(4)}, sfFtIn(intFt)}}, nonStrictCtx, idxRowsValid, false)
	}
	vg.Add("misc4_getparam_oob", "misc4prop", "getparam", 1, allParams, idxFts, []any{[]any{"col", 0}}, nonStrictCtx, idxRowsOOB, false)
	vg.Add("misc4_getparam_neg", "misc4prop", "getparam", 1, allParams, idxFts, []any{[]any{"col", 0}}, nonStrictCtx, idxRowsNeg, false)
	vg.Add("misc4_getparam_err", "misc4prop", "getparam", 1, allParams, idxFts, []any{}, nonStrictCtx, idxRowsValid, false)

	// 4. VALUES() across all 8 EvalTypes (misc4prop "values")
	fltFt := castFt(mysql.TypeFloat, 0, 12, -1)
	dtFt := castFt(mysql.TypeDatetime, 0, 26, 6)
	durFt := castFt(mysql.TypeDuration, 0, 12, 1)
	enumFt := castFt(mysql.TypeEnum, 0, -1, 0)
	enumFt.SetCharset(charset.CharsetUTF8MB4)
	enumFt.SetCollate(charset.CollationUTF8MB4)
	enumFt.SetElems([]string{"alpha", "beta"})
	setFt := castFt(mysql.TypeSet, 0, -1, 0)
	setFt.SetCharset(charset.CharsetUTF8MB4)
	setFt.SetCollate(charset.CollationUTF8MB4)
	setFt.SetElems([]string{"x", "y", "z"})
	bitFt := castFt(mysql.TypeBit, mysql.UnsignedFlag, 16, 0)
	varBinFt := castFt(mysql.TypeVarchar, mysql.BinaryFlag, 64, 0)
	varBinFt.SetCharset(charset.CharsetBin)
	varBinFt.SetCollate(charset.CollationBin)

	currFts := []any{
		sfFtIn(intFt),    // 0: Int (8-byte)
		sfFtIn(fltFt),    // 1: Float32
		sfFtIn(dblFt),    // 2: Float64
		sfFtIn(decFt),    // 3: Decimal
		sfFtIn(strFt),    // 4: String (plain)
		sfFtIn(dtFt),     // 5: Time
		sfFtIn(durFt),    // 6: Duration
		sfFtIn(jsonFt),   // 7: JSON
		sfFtIn(vecFt),    // 8: VectorFloat32
		sfFtIn(enumFt),   // 9: Enum (hybrid String)
		sfFtIn(setFt),    // 10: Set (hybrid String)
		sfFtIn(bitFt),    // 11: Bit (hybrid String / <8-byte Int raw)
		sfFtIn(varBinFt), // 12: >8-byte raw for Int error test
		sfFtIn(intFt),    // 13: NULL cell
	}
	currRow := []any{
		[]any{types.KindInt64, int64(-12345)},
		[]any{types.KindFloat32, uint64(0x3ff8000000000000)},
		[]any{types.KindFloat64, uint64(0x400921fb54442d18)},
		[]any{types.KindMysqlDecimal, "9876.5432"},
		[]any{types.KindString, vec.GoString("inserted-str"), charset.CollationUTF8MB4},
		[]any{types.KindMysqlTime, rawOfTime(tVal)},
		[]any{types.KindMysqlDuration, int64(dVal.Duration), int(dVal.Fsp)},
		mustJSON(`{"v":[1,2]}`),
		mustVec(`[3.25,-1.5]`),
		[]any{types.KindMysqlEnum, uint64(2), vec.GoString("beta"), charset.CollationUTF8MB4},
		[]any{types.KindMysqlSet, uint64(5), vec.GoString("x,z"), charset.CollationUTF8MB4},
		[]any{types.KindMysqlBit, "0102"},
		[]any{types.KindBytes, "010203040506070809"},
		[]any{types.KindNull},
	}
	valRetFts := []struct {
		offset int
		ft     any
	}{
		{0, sfFtIn(intFt)},
		{1, sfFtIn(fltFt)},
		{2, sfFtIn(dblFt)},
		{3, sfFtIn(decFt)},
		{4, sfFtIn(strFt)},
		{5, sfFtIn(dtFt)},
		{6, sfFtIn(durFt)},
		{7, sfFtIn(jsonFt)},
		{8, sfFtIn(vecFt)},
		{9, sfFtIn(enumFt)},
		{10, sfFtIn(setFt)},
		{11, sfFtIn(bitFt)},
		{11, sfFtIn(intFt)}, // <8-byte BinaryLiteral -> Int
		{12, sfFtIn(intFt)}, // >8-byte raw -> error
	}
	for _, tc := range valRetFts {
		vg.Add("misc4_values", "misc4prop", "values", tc.offset, tc.ft, true, currFts, currRow, nonStrictCtx, false)
		vg.Add("misc4_values_clone", "misc4prop", "values", tc.offset, tc.ft, true, currFts, currRow, nonStrictCtx, true)
	}
	for _, ft := range []any{sfFtIn(intFt), sfFtIn(dblFt), sfFtIn(decFt), sfFtIn(strFt), sfFtIn(dtFt), sfFtIn(durFt), sfFtIn(jsonFt), sfFtIn(vecFt)} {
		vg.Add("misc4_values_empty", "misc4prop", "values", 0, ft, true, nil, nil, nonStrictCtx, false)
		vg.Add("misc4_values_null", "misc4prop", "values", 13, ft, true, currFts, currRow, nonStrictCtx, false)
		vg.Add("misc4_values_oob", "misc4prop", "values", 20, ft, true, currFts, currRow, nonStrictCtx, false)
		vg.Add("misc4_values_noprop", "misc4prop", "values", 0, ft, false, nil, nil, nonStrictCtx, false)
	}

	// 5. GROUPING() (misc4prop "grouping")
	gidFts := []any{sfFtIn(uintFt)}
	gidRows := [][]any{
		{[]any{types.KindUint64, uint64(0)}},
		{[]any{types.KindUint64, uint64(1)}},
		{[]any{types.KindUint64, uint64(2)}},
		{[]any{types.KindUint64, uint64(3)}},
		{[]any{types.KindUint64, uint64(4)}},
		{[]any{types.KindUint64, uint64(6)}},
		{[]any{types.KindNull}},
	}
	// Uninitialized NewFunction error (defaultScalarFunctionCheck)
	vg.Add("misc4_grouping_uninit_fn", "misc4prop", "grouping", 1, false, int32(0), nil, gidFts, []any{[]any{"col", 0}}, nonStrictCtx, gidRows, false)
	// Wrong arg count error
	vg.Add("misc4_grouping_argerr", "misc4prop", "grouping", 0, false, int32(0), nil, gidFts, []any{}, nonStrictCtx, gidRows, false)
	// NewFunctionBase without SetMetadata (eval returns "Meta data is not initialized", metadata() fails)
	vg.Add("misc4_grouping_uninit_base", "misc4prop", "grouping", 0, false, int32(0), nil, gidFts, []any{[]any{"col", 0}}, nonStrictCtx, gidRows, false)
	// Invalid mode & invalid mark count errors
	vg.Add("misc4_grouping_badmode", "misc4prop", "grouping", 0, true, int32(99), [][]uint64{{1}}, gidFts, []any{[]any{"col", 0}}, nonStrictCtx, gidRows, false)
	vg.Add("misc4_grouping_badmarks", "misc4prop", "grouping", 0, true, int32(tipb.GroupingMode_ModeBitAnd), [][]uint64{{1, 2}}, gidFts, []any{[]any{"col", 0}}, nonStrictCtx, gidRows, false)
	vg.Add("misc4_grouping_badmarks_cmp", "misc4prop", "grouping", 0, true, int32(tipb.GroupingMode_ModeNumericCmp), [][]uint64{{}}, gidFts, []any{[]any{"col", 0}}, nonStrictCtx, gidRows, false)
	// All 3 valid GroupingModes (single-arg and multi-arg marks, original + cloned)
	validGroupings := []struct {
		mode  tipb.GroupingMode
		marks [][]uint64
	}{
		{tipb.GroupingMode_ModeBitAnd, [][]uint64{{1}}},
		{tipb.GroupingMode_ModeBitAnd, [][]uint64{{2}, {1}}},
		{tipb.GroupingMode_ModeBitAnd, [][]uint64{{4}, {2}, {1}}},
		{tipb.GroupingMode_ModeNumericCmp, [][]uint64{{0}}},
		{tipb.GroupingMode_ModeNumericCmp, [][]uint64{{2}, {1}}},
		{tipb.GroupingMode_ModeNumericSet, [][]uint64{{1, 2}}},
		{tipb.GroupingMode_ModeNumericSet, [][]uint64{{1, 3}, {2, 3}, {}}},
	}
	for _, tc := range validGroupings {
		vg.Add("misc4_grouping", "misc4prop", "grouping", 0, true, int32(tc.mode), tc.marks, gidFts, []any{[]any{"col", 0}}, nonStrictCtx, gidRows, false)
		vg.Add("misc4_grouping_clone", "misc4prop", "grouping", 0, true, int32(tc.mode), tc.marks, gidFts, []any{[]any{"col", 0}}, nonStrictCtx, gidRows, true)
	}
}

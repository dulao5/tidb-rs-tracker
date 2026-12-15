package domains

// Domain "jsonfuncs", block D08.10 (JSON Functions, specs/exceptions/A4-json/spec.md).
// Separate from the "json" (D01.5 types) and "cast" (D08.8 casts) domains.
//
// JSON1: JSON_EXTRACT, JSON_ARRAY, JSON_MEMBER_OF, JSON_CONTAINS, JSON_OVERLAPS,
// and shared helper verifyJSONArgsType.
//   - "jsonbuild": [variant, name, args, ctx, cols, rows, sel] -> NewFunctionBase (0),
//     NewFunction (1), or NewFunctionTryFold (2) of name(args...), then EvalExpr with
//     vectorization off ("row") and on ("vec").
//   - "jsonclone": [variant, name, args, ctx, cols, rows, sel, steps] -> NewFunctionBase (0)
//     or NewFunction (1), e.Clone(), then EvalExpr alternating original/clone (bit 0)
//     and row/vec (bit 1).

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
)

const jsonfuncsSeed = 20261214

func init() {
	vec.Register(&vec.Domain{
		Name:     "jsonfuncs",
		Seed:     jsonfuncsSeed,
		Coverage: jsonfuncsCoverage,
		Blocks:   []string{"D08.10"},
		Exempt:   jsonfuncsExemptAll(),
		Gzip:     true,
		Generate: jsonfuncsGenerate,
		Exec:     jsonfuncsExec,
	})
}

func json1BuildGoFuncs() []string {
	const j = "pkg/expression/builtin_json.go:"
	const v = "pkg/expression/builtin_json_vec.go:"
	return []string{
		j + "verifyJSONArgsType",
		j + "jsonExtractFunctionClass.verifyArgs",
		j + "jsonExtractFunctionClass.getFunction",
		j + "builtinJSONExtractSig.evalJSON",
		v + "builtinJSONExtractSig.vectorized",
		v + "builtinJSONExtractSig.vecEvalJSON",
		j + "jsonArrayFunctionClass.getFunction",
		j + "builtinJSONArraySig.evalJSON",
		v + "builtinJSONArraySig.vectorized",
		v + "builtinJSONArraySig.vecEvalJSON",
		j + "jsonMemberOfFunctionClass.verifyArgs",
		j + "jsonMemberOfFunctionClass.getFunction",
		j + "builtinJSONMemberOfSig.evalInt",
		v + "builtinJSONMemberOfSig.vectorized",
		v + "builtinJSONMemberOfSig.vecEvalInt",
		j + "jsonContainsFunctionClass.verifyArgs",
		j + "jsonContainsFunctionClass.getFunction",
		j + "builtinJSONContainsSig.evalInt",
		v + "builtinJSONContainsSig.vectorized",
		v + "builtinJSONContainsSig.vecEvalInt",
		j + "jsonOverlapsFunctionClass.verifyArgs",
		j + "jsonOverlapsFunctionClass.getFunction",
		j + "builtinJSONOverlapsSig.evalInt",
		v + "builtinJSONOverlapsSig.vectorized",
		v + "builtinJSONOverlapsSig.vecEvalInt",
		// JSON2
		j + "jsonTypeFunctionClass.verifyArgs",
		j + "jsonTypeFunctionClass.getFunction",
		j + "builtinJSONTypeSig.evalString",
		v + "builtinJSONTypeSig.vectorized",
		v + "builtinJSONTypeSig.vecEvalString",
		j + "jsonUnquoteFunctionClass.verifyArgs",
		j + "jsonUnquoteFunctionClass.getFunction",
		j + "builtinJSONUnquoteSig.evalString",
		v + "builtinJSONUnquoteSig.vectorized",
		v + "builtinJSONUnquoteSig.vecEvalString",
		j + "jsonObjectFunctionClass.getFunction",
		j + "builtinJSONObjectSig.evalJSON",
		v + "builtinJSONObjectSig.vectorized",
		v + "builtinJSONObjectSig.vecEvalJSON",
		j + "jsonValidFunctionClass.getFunction",
		j + "builtinJSONValidJSONSig.evalInt",
		j + "builtinJSONValidStringSig.evalInt",
		j + "builtinJSONValidOthersSig.evalInt",
		j + "jsonPrettyFunctionClass.getFunction",
		j + "builtinJSONSPrettySig.evalString",
		v + "builtinJSONSPrettySig.vectorized",
		v + "builtinJSONSPrettySig.vecEvalString",
		j + "jsonQuoteFunctionClass.verifyArgs",
		j + "jsonQuoteFunctionClass.getFunction",
		j + "builtinJSONQuoteSig.evalString",
		v + "builtinJSONQuoteSig.vectorized",
		v + "builtinJSONQuoteSig.vecEvalString",
		j + "jsonStorageFreeFunctionClass.getFunction",
		j + "builtinJSONStorageFreeSig.evalInt",
		v + "builtinJSONStorageFreeSig.vectorized",
		v + "builtinJSONStorageFreeSig.vecEvalInt",
		j + "jsonStorageSizeFunctionClass.getFunction",
		j + "builtinJSONStorageSizeSig.evalInt",
		v + "builtinJSONStorageSizeSig.vectorized",
		v + "builtinJSONStorageSizeSig.vecEvalInt",
		j + "jsonDepthFunctionClass.getFunction",
		j + "builtinJSONDepthSig.evalInt",
		v + "builtinJSONDepthSig.vectorized",
		v + "builtinJSONDepthSig.vecEvalInt",
		// JSON3
		j + "jsonMergeFunctionClass.verifyArgs",
		j + "jsonMergeFunctionClass.getFunction",
		j + "jsonMergePreserveFunctionClass.verifyArgs",
		j + "jsonMergePreserveFunctionClass.getFunction",
		j + "builtinJSONMergeSig.evalJSON",
		v + "builtinJSONMergeSig.vectorized",
		v + "builtinJSONMergeSig.vecEvalJSON",
		j + "jsonMergePatchFunctionClass.verifyArgs",
		j + "jsonMergePatchFunctionClass.getFunction",
		j + "builtinJSONMergePatchSig.evalJSON",
		v + "builtinJSONMergePatchSig.vectorized",
		v + "builtinJSONMergePatchSig.vecEvalJSON",
		j + "jsonContainsPathFunctionClass.verifyArgs",
		j + "jsonContainsPathFunctionClass.getFunction",
		j + "builtinJSONContainsPathSig.evalInt",
		v + "builtinJSONContainsPathSig.vectorized",
		v + "builtinJSONContainsPathSig.vecEvalInt",
		j + "jsonSearchFunctionClass.verifyArgs",
		j + "jsonSearchFunctionClass.getFunction",
		j + "builtinJSONSearchSig.evalJSON",
		v + "builtinJSONSearchSig.vectorized",
		v + "builtinJSONSearchSig.vecEvalJSON",
		j + "jsonKeysFunctionClass.verifyArgs",
		j + "jsonKeysFunctionClass.getFunction",
		j + "builtinJSONKeysSig.evalJSON",
		v + "builtinJSONKeysSig.vectorized",
		v + "builtinJSONKeysSig.vecEvalJSON",
		j + "builtinJSONKeys2ArgsSig.evalJSON",
		v + "builtinJSONKeys2ArgsSig.vectorized",
		v + "builtinJSONKeys2ArgsSig.vecEvalJSON",
		j + "jsonLengthFunctionClass.getFunction",
		j + "builtinJSONLengthSig.evalInt",
		v + "builtinJSONLengthSig.vectorized",
		v + "builtinJSONLengthSig.vecEvalInt",
		// JSON4
		j + "jsonModify",
		v + "vecJSONModify",
		j + "jsonSetFunctionClass.getFunction",
		j + "builtinJSONSetSig.evalJSON",
		v + "builtinJSONSetSig.vectorized",
		v + "builtinJSONSetSig.vecEvalJSON",
		j + "jsonInsertFunctionClass.getFunction",
		j + "builtinJSONInsertSig.evalJSON",
		v + "builtinJSONInsertSig.vectorized",
		v + "builtinJSONInsertSig.vecEvalJSON",
		j + "jsonReplaceFunctionClass.getFunction",
		j + "builtinJSONReplaceSig.evalJSON",
		v + "builtinJSONReplaceSig.vectorized",
		v + "builtinJSONReplaceSig.vecEvalJSON",
		j + "jsonRemoveFunctionClass.getFunction",
		j + "builtinJSONRemoveSig.evalJSON",
		v + "builtinJSONRemoveSig.vectorized",
		v + "builtinJSONRemoveSig.vecEvalJSON",
		j + "jsonArrayAppendFunctionClass.verifyArgs",
		j + "jsonArrayAppendFunctionClass.getFunction",
		j + "builtinJSONArrayAppendSig.appendJSONArray",
		j + "builtinJSONArrayAppendSig.evalJSON",
		v + "builtinJSONArrayAppendSig.vectorized",
		v + "builtinJSONArrayAppendSig.vecEvalJSON",
		j + "jsonArrayInsertFunctionClass.getFunction",
		j + "builtinJSONArrayInsertSig.evalJSON",
		v + "builtinJSONArrayInsertSig.vectorized",
		v + "builtinJSONArrayInsertSig.vecEvalJSON",
	}
}

func json1CloneGoFuncs() []string {
	const j = "pkg/expression/builtin_json.go:"
	return []string{
		j + "builtinJSONExtractSig.Clone",
		j + "builtinJSONArraySig.Clone",
		j + "builtinJSONMemberOfSig.Clone",
		j + "builtinJSONContainsSig.Clone",
		j + "builtinJSONOverlapsSig.Clone",
		// JSON2
		j + "builtinJSONTypeSig.Clone",
		j + "builtinJSONUnquoteSig.Clone",
		j + "builtinJSONObjectSig.Clone",
		j + "builtinJSONValidJSONSig.Clone",
		j + "builtinJSONValidStringSig.Clone",
		j + "builtinJSONValidOthersSig.Clone",
		j + "builtinJSONSPrettySig.Clone",
		j + "builtinJSONQuoteSig.Clone",
		j + "builtinJSONStorageFreeSig.Clone",
		j + "builtinJSONStorageSizeSig.Clone",
		j + "builtinJSONDepthSig.Clone",
		// JSON3
		j + "builtinJSONMergeSig.Clone",
		j + "builtinJSONMergePatchSig.Clone",
		j + "builtinJSONContainsPathSig.Clone",
		j + "builtinJSONSearchSig.Clone",
		j + "builtinJSONKeysSig.Clone",
		j + "builtinJSONKeys2ArgsSig.Clone",
		j + "builtinJSONLengthSig.Clone",
		// JSON4
		j + "builtinJSONSetSig.Clone",
		j + "builtinJSONInsertSig.Clone",
		j + "builtinJSONReplaceSig.Clone",
		j + "builtinJSONRemoveSig.Clone",
		j + "builtinJSONArrayAppendSig.Clone",
		j + "builtinJSONArrayInsertSig.Clone",
	}
}

var jsonfuncsCoverage = map[string]vec.Coverage{
	"jsonbuild": {Min: 120, GoFuncs: json1BuildGoFuncs()},
	"jsonclone": {Min: 15, GoFuncs: json1CloneGoFuncs()},
}

// ---------------------------------------------------------------- execution

func jsonfuncsExec(op string, p []json.RawMessage) (any, error) {
	switch op {
	case "jsonbuild":
		return jsonfuncsBuild(p), nil
	case "jsonclone":
		return jsonfuncsClone(p), nil
	}
	panic("jsonfuncs: unknown op " + op)
}

func jsonfuncsBuild(p []json.RawMessage) any {
	ctx, ev := timefuncsCtx(p[3])
	fts, input := evInput(p[4], p[5], p[6])
	m := map[string]any{}
	var args []expression.Expression
	m["args"] = exTry(func() any {
		args = evExprs(ctx, p[2], fts)
		ev.TruncateWarnings(0)
		return nil
	})
	if args == nil {
		return m
	}
	var e expression.Expression
	m["res"] = exTry(func() any {
		var err error
		tp := types.NewFieldType(mysql.TypeUnspecified)
		switch arg[int](p, 0) {
		case 0:
			e, err = expression.NewFunctionBase(ctx, arg[string](p, 1), tp, args...)
		case 1:
			e, err = expression.NewFunction(ctx, arg[string](p, 1), tp, args...)
		default:
			e, err = expression.NewFunctionTryFold(ctx, arg[string](p, 1), tp, args...)
		}
		if err != nil {
			e = nil
			return exErr(err)
		}
		return sfDump(e)
	})
	m["bwarns"] = ecWarns(ev.TruncateWarnings(0))
	if e != nil {
		tp := e.GetType(ev)
		for _, mode := range []struct {
			key string
			on  bool
		}{{"row", false}, {"vec", true}} {
			m[mode.key] = exTry(func() any {
				col := chunk.NewColumn(tp, input.NumRows())
				err := expression.EvalExpr(ev, mode.on, e, tp.EvalType(), input, col)
				o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(ev.TruncateWarnings(0))}
				if err == nil {
					o["v"] = evColumn(col, tp, col.Rows())
				}
				return o
			})
		}
	}
	return m
}

func jsonfuncsClone(p []json.RawMessage) any {
	ctx, ev := timefuncsCtx(p[3])
	fts, input := evInput(p[4], p[5], p[6])
	m := map[string]any{}
	var e, c expression.Expression
	m["res"] = exTry(func() any {
		args := evExprs(ctx, p[2], fts)
		ev.TruncateWarnings(0)
		var err error
		tp := types.NewFieldType(mysql.TypeUnspecified)
		if arg[int](p, 0) == 0 {
			e, err = expression.NewFunctionBase(ctx, arg[string](p, 1), tp, args...)
		} else {
			e, err = expression.NewFunction(ctx, arg[string](p, 1), tp, args...)
		}
		if err != nil {
			e = nil
			return exErr(err)
		}
		c = e.Clone()
		return sfDump(c)
	})
	ev.TruncateWarnings(0)
	if e == nil {
		return m
	}
	tp := e.GetType(ev)
	var steps []int
	must(json.Unmarshal(p[7], &steps))
	out := []any{}
	for _, s := range steps {
		expr := e
		if s&1 != 0 {
			expr = c
		}
		vecOn := s&2 != 0
		out = append(out, exTry(func() any {
			col := chunk.NewColumn(tp, input.NumRows())
			err := expression.EvalExpr(ev, vecOn, expr, tp.EvalType(), input, col)
			o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(ev.TruncateWarnings(0))}
			if err == nil {
				o["v"] = evColumn(col, tp, col.Rows())
			}
			return o
		}))
	}
	m["steps"] = out
	return m
}

// ---------------------------------------------------------------- generation

func jfBinStrConst(b []byte) any {
	ft := types.NewFieldType(mysql.TypeVarString)
	ft.SetCharset(charset.CharsetBin)
	ft.SetCollate(charset.CollationBin)
	ft.AddFlag(mysql.BinaryFlag)
	return []any{"const", []any{types.KindBytes, hex.EncodeToString(b)}, sfFtIn(ft)}
}

func jfJSONDatum(raw string) []any {
	bj, err := types.ParseBinaryJSONFromString(raw)
	must(err)
	return []any{types.KindMysqlJSON, uint8(bj.TypeCode), hex.EncodeToString(bj.Value)}
}

func jfJSONConst(raw string) any {
	ft := types.NewFieldType(mysql.TypeJSON)
	return []any{"const", jfJSONDatum(raw), sfFtIn(ft)}
}

func jfCol(idx int) any {
	return []any{"col", idx}
}

func jfFloatConst(v float64) any {
	ft := types.NewFieldType(mysql.TypeDouble)
	return []any{"const", []any{types.KindFloat64, math.Float64bits(v)}, sfFtIn(ft)}
}

func jfUintConst(v uint64) any {
	ft := types.NewFieldType(mysql.TypeLonglong)
	ft.AddFlag(mysql.UnsignedFlag)
	return []any{"const", []any{types.KindUint64, v}, sfFtIn(ft)}
}

func jfBoolConst(v int64) any {
	ft := types.NewFieldType(mysql.TypeTiny)
	ft.AddFlag(mysql.IsBooleanFlag)
	return []any{"const", []any{types.KindInt64, v}, sfFtIn(ft)}
}

func jfDecConst(s string) any {
	ft := types.NewFieldType(mysql.TypeNewDecimal)
	return []any{"const", []any{types.KindMysqlDecimal, s}, sfFtIn(ft)}
}

func jfJSONChunk() ([]any, [][]any) {
	jFt := sfFtIn(types.NewFieldType(mysql.TypeJSON))
	sFt := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	iFt := sfFtIn(types.NewFieldType(mysql.TypeLonglong))
	null := []any{types.KindNull}
	s := func(v string) []any { return []any{types.KindString, vec.GoString(v), charset.CollationUTF8MB4} }
	i := func(v int64) []any { return []any{types.KindInt64, v} }
	rows := [][]any{
		{jfJSONDatum(`{"a":1,"b":[1,2,3],"c":{"d":"hi"}}`), jfJSONDatum(`[1,2,"a",null]`), s(`$.a`), s(`$.b[1]`), i(1)},
		{null, jfJSONDatum(`{"a":1}`), s(`$.a`), s(`$[0]`), null},
		{jfJSONDatum(`[10,20,30]`), jfJSONDatum(`20`), s(`$[1]`), null, i(20)},
		{jfJSONDatum(`{"a":[1,{"k":"v"}],"x":true}`), jfJSONDatum(`{"k":"v"}`), s(`$.a[1]`), s(`$.missing`), i(2)},
		{jfJSONDatum(`"hello"`), jfJSONDatum(`"hello"`), s(`$`), s(`$.*`), i(0)},
		{jfJSONDatum(`{"a":1}`), null, null, s(`$.a`), i(3)},
	}
	return []any{jFt, jFt, sFt, sFt, iFt}, rows
}

func jsonfuncsGenerate(vg *vec.Gen, r *rand.Rand) {
	defaultLevels := [7]int{}
	ctx0 := tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels)
	baseCols, baseRows := tfRows(3)
	jCols, jRows := jfJSONChunk()

	// 1. verifyJSONArgsType & arg-count errors across JSON1 functions.
	errCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"extract_int_arg0", ast.JSONExtract, []any{tfIntConst(1), tfStrConst("$.a")}},
		{"extract_bin_arg0", ast.JSONExtract, []any{jfBinStrConst([]byte(`{"a":1}`)), tfStrConst("$.a")}},
		{"extract_few_args", ast.JSONExtract, []any{tfStrConst(`{"a":1}`)}},
		{"member_int_arg1", ast.JSONMemberOf, []any{tfIntConst(1), tfIntConst(1)}},
		{"member_bin_arg1", ast.JSONMemberOf, []any{tfIntConst(1), jfBinStrConst([]byte(`[1]`))}},
		{"member_few_args", ast.JSONMemberOf, []any{tfIntConst(1)}},
		{"contains_int_arg0", ast.JSONContains, []any{tfIntConst(1), tfStrConst(`1`)}},
		{"contains_int_arg1", ast.JSONContains, []any{tfStrConst(`[1]`), tfIntConst(1)}},
		{"contains_bin_arg0", ast.JSONContains, []any{jfBinStrConst([]byte(`[1]`)), tfStrConst(`1`)}},
		{"contains_bin_arg1", ast.JSONContains, []any{tfStrConst(`[1]`), jfBinStrConst([]byte(`1`))}},
		{"contains_many_args", ast.JSONContains, []any{tfStrConst(`[1]`), tfStrConst(`1`), tfStrConst(`$`), tfStrConst(`$`)}},
		{"overlaps_int_arg0", ast.JSONOverlaps, []any{tfIntConst(1), tfStrConst(`[1]`)}},
		{"overlaps_int_arg1", ast.JSONOverlaps, []any{tfStrConst(`[1]`), tfIntConst(1)}},
		{"overlaps_bin_arg0", ast.JSONOverlaps, []any{jfBinStrConst([]byte(`[1]`)), tfStrConst(`[1]`)}},
		{"overlaps_few_args", ast.JSONOverlaps, []any{tfStrConst(`[1]`)}},
	}
	for i, c := range errCases {
		vg.Add(c.tag, "jsonbuild", i%3, c.name, c.args, ctx0, baseCols, baseRows, nil)
	}

	// 2. JSON_EXTRACT: constants, multi-path, NULL-vs-invalid-path order, column + const/dynamic paths.
	extractConst := [][]any{
		{tfStrConst(`{"a":1,"b":[10,20,30]}`), tfStrConst(`$.a`)},
		{tfStrConst(`{"a":1,"b":[10,20,30]}`), tfStrConst(`$.b[1]`)},
		{tfStrConst(`{"a":1,"b":[10,20,30]}`), tfStrConst(`$.b[last]`)},
		{tfStrConst(`{"a":1,"b":[10,20,30]}`), tfStrConst(`$.b[0 to 1]`)},
		{tfStrConst(`{"a":1,"b":[10,20,30]}`), tfStrConst(`$.a`), tfStrConst(`$.b[2]`)},
		{tfStrConst(`{"a":1,"b":[10,20,30]}`), tfStrConst(`$.missing`)},
		{tfStrConst(`{"a":1,"b":[10,20,30]}`), tfStrConst(`$.a`), tfStrConst(`$.missing`)},
		{tfStrConst(`{"a":1,"b":{"a":2}}`), tfStrConst(`$**.a`)},
		{tfStrConst(`{"a":1,"b":2}`), tfStrConst(`$.*`)},
		{jfJSONConst(`{"a":1,"b":null}`), tfStrConst(`$.b`)},
		{tfNullConst(), tfStrConst(`$.a`)},
		{tfNullConst(), tfStrConst(`bad_path`)},
		{tfStrConst(`{"a":1}`), tfNullConst()},
		{tfStrConst(`{"a":1}`), tfNullConst(), tfStrConst(`bad_path`)},
		{tfStrConst(`{"a":1}`), tfStrConst(`bad_path`), tfNullConst()},
		{tfStrConst(`{"a":1}`), tfStrConst(`bad_path`)},
		{tfStrConst(`not json`), tfStrConst(`$.a`)},
		{tfStrConst(`not json`), tfNullConst()},
	}
	for i, args := range extractConst {
		vg.Add("extract_const", "jsonbuild", i%3, ast.JSONExtract, args, ctx0, baseCols, baseRows, nil)
	}
	extractCol := []struct {
		args []any
		sel  any
	}{
		{[]any{jfCol(0), tfStrConst(`$.a`)}, nil},
		{[]any{jfCol(0), tfStrConst(`$.a`)}, []int{0, 2, 3, 5}},
		{[]any{jfCol(0), tfStrConst(`$.a`), tfStrConst(`$.b[0]`)}, nil},
		{[]any{jfCol(0), jfCol(2)}, nil},
		{[]any{jfCol(0), jfCol(2), jfCol(3)}, nil},
		{[]any{jfCol(0), jfCol(2), jfCol(3)}, []int{0, 1, 3, 4}},
		{[]any{jfCol(0), tfStrConst(`bad_path`)}, []int{1}},
		{[]any{jfCol(0), tfStrConst(`bad_path`)}, []int{0, 1}},
		{[]any{jfCol(0), tfNullConst(), tfStrConst(`bad_path`)}, nil},
		{[]any{jfCol(0), tfStrConst(`bad_path`), tfNullConst()}, []int{0}},
	}
	for i, c := range extractCol {
		vg.Add("extract_col", "jsonbuild", i%2, ast.JSONExtract, c.args, ctx0, jCols, jRows, c.sel)
	}

	// 3. JSON_ARRAY: 0-arg, mixed scalars, string ParseToJSONFlag disabled, BinaryJSON, NULLs, depth.
	arrayCases := [][]any{
		{},
		{tfIntConst(1), tfStrConst("abc"), tfNullConst(), jfFloatConst(1.5), jfUintConst(18446744073709551615)},
		{jfBoolConst(1), jfBoolConst(0), jfDecConst("12.34")},
		// String looking like JSON must stay a JSON string (DisableParseJSONFlag4Expr).
		{tfStrConst(`{"a":1}`), tfStrConst(`[1,2]`), tfStrConst(`null`), tfStrConst(`true`)},
		{jfJSONConst(`{"a":1}`), jfJSONConst(`[1,2]`), jfBinStrConst([]byte{0x00, 0x01, 0xff})},
		{jfCol(0), jfCol(2), jfCol(4), tfNullConst()},
		{jfCol(1), tfStrConst(`{"literal":true}`), jfCol(4)},
	}
	for i, args := range arrayCases {
		cols, rows := jCols, jRows
		var sel any
		if i%2 == 1 {
			sel = []int{0, 1, 2, 5}
		}
		vg.Add("array_basic", "jsonbuild", i%3, ast.JSONArray, args, ctx0, cols, rows, sel)
	}
	// Depth boundary: 99 nested arrays (valid) vs 100 nested arrays (too deep).
	deep99 := "["
	for range 98 {
		deep99 += "["
	}
	deep99 += "1"
	for range 99 {
		deep99 += "]"
	}
	vg.Add("array_depth_ok", "jsonbuild", 0, ast.JSONArray, []any{jfJSONConst(deep99)}, ctx0, baseCols, baseRows, nil)
	deep100 := "[" + deep99 + "]"
	vg.Add("array_depth_err", "jsonbuild", 0, ast.JSONArray, []any{jfJSONConst(deep100)}, ctx0, baseCols, baseRows, nil)

	// 4. JSON_MEMBER_OF (MEMBER OF): arrays, non-arrays, DisableParseJSONFlag4Expr on arg 0, NULLs, columns.
	memberCases := [][]any{
		{tfIntConst(1), tfStrConst(`[1, 2, 3]`)},
		{tfIntConst(4), tfStrConst(`[1, 2, 3]`)},
		{jfFloatConst(1.0), tfStrConst(`[1, 2, 3]`)},
		{tfStrConst("1"), tfStrConst(`[1, 2, 3]`)},
		{tfStrConst("a"), tfStrConst(`["a", "b"]`)},
		// Arg 0 string "[1]" is NOT parsed as JSON array; must not match [[1]] but matches ["[1]"].
		{tfStrConst(`[1]`), tfStrConst(`[[1]]`)},
		{tfStrConst(`[1]`), tfStrConst(`["[1]"]`)},
		// Arg 0 BinaryJSON [1] matches [[1]].
		{jfJSONConst(`[1]`), tfStrConst(`[[1]]`)},
		{jfJSONConst(`{"a":1}`), tfStrConst(`[{"a":1}, 2]`)},
		{jfJSONConst(`null`), tfStrConst(`[null, 1]`)},
		// Non-array arg 1 compares directly.
		{tfIntConst(1), tfStrConst(`1`)},
		{tfIntConst(2), tfStrConst(`1`)},
		{tfStrConst("hi"), tfStrConst(`"hi"`)},
		{jfJSONConst(`{"a":1}`), tfStrConst(`{"a":1}`)},
		{jfJSONConst(`{"a":1}`), tfStrConst(`{"a":2}`)},
		// NULL handling & invalid JSON in arg 1.
		{tfNullConst(), tfStrConst(`[1,2]`)},
		{tfIntConst(1), tfNullConst()},
		{tfNullConst(), tfStrConst(`not json`)},
		{tfIntConst(1), tfStrConst(`not json`)},
		// Column inputs.
		{jfCol(4), jfCol(1)},
		{jfCol(1), jfCol(0)},
		{jfCol(2), jfCol(1)},
		{tfIntConst(20), jfCol(0)},
	}
	for i, args := range memberCases {
		var sel any
		if i >= 19 && i%2 == 0 {
			sel = []int{0, 2, 4, 5}
		}
		vg.Add("member_of", "jsonbuild", i%3, ast.JSONMemberOf, args, ctx0, jCols, jRows, sel)
	}

	// 5. JSON_CONTAINS: 2-arg, 3-arg, missing path -> NULL, wildcard -> ErrInvalidJSONPathMultipleSelection, NULLs, cols.
	containsCases := [][]any{
		{tfStrConst(`{"a":1,"b":2,"c":{"d":4}}`), tfStrConst(`1`)},
		{tfStrConst(`{"a":1,"b":2,"c":{"d":4}}`), tfStrConst(`{"a":1}`)},
		{tfStrConst(`{"a":1,"b":2,"c":{"d":4}}`), tfStrConst(`{"c":{"d":4}}`)},
		{tfStrConst(`{"a":1,"b":2,"c":{"d":4}}`), tfStrConst(`{"c":{"d":5}}`)},
		{tfStrConst(`[1,2,[3,4]]`), tfStrConst(`[3]`)},
		{tfStrConst(`[1,2,[3,4]]`), tfStrConst(`[1,3]`)},
		{tfStrConst(`[1,2,[3,4]]`), tfStrConst(`4`)},
		{tfStrConst(`1`), tfStrConst(`1`)},
		{tfStrConst(`1`), tfStrConst(`1.0`)},
		// 3-arg path
		{tfStrConst(`{"a":1,"b":2,"c":{"d":4}}`), tfStrConst(`1`), tfStrConst(`$.a`)},
		{tfStrConst(`{"a":1,"b":2,"c":{"d":4}}`), tfStrConst(`4`), tfStrConst(`$.c.d`)},
		{tfStrConst(`{"a":1,"b":2,"c":{"d":4}}`), tfStrConst(`1`), tfStrConst(`$.missing`)},
		{tfStrConst(`{"a":1,"b":2}`), tfStrConst(`1`), tfStrConst(`$.*`)},
		{tfStrConst(`[1,2,3]`), tfStrConst(`1`), tfStrConst(`$[0 to 1]`)},
		{tfStrConst(`{"a":1}`), tfStrConst(`1`), tfStrConst(`bad_path`)},
		// NULL short-circuiting before path parsing / wildcard check.
		{tfNullConst(), tfStrConst(`1`), tfStrConst(`$.*`)},
		{tfStrConst(`{"a":1}`), tfNullConst(), tfStrConst(`bad_path`)},
		{tfStrConst(`{"a":1}`), tfStrConst(`1`), tfNullConst()},
		{tfNullConst(), tfStrConst(`1`)},
		{tfStrConst(`{"a":1}`), tfNullConst()},
		// Column inputs (const path & dynamic path).
		{jfCol(0), jfCol(1)},
		{jfCol(0), tfStrConst(`1`), tfStrConst(`$.a`)},
		{jfCol(0), jfCol(1), jfCol(2)},
		{jfCol(0), jfCol(1), tfStrConst(`$.*`)},
	}
	for i, args := range containsCases {
		var sel any
		if i == 23 {
			// Only rows with NULL so wildcard path is not reached vs row 0 where it is.
			sel = []int{1, 5}
		} else if i >= 20 && i%2 == 1 {
			sel = []int{0, 1, 3, 4}
		}
		vg.Add("contains", "jsonbuild", i%3, ast.JSONContains, args, ctx0, jCols, jRows, sel)
	}
	// Wildcard path on non-NULL column row -> error.
	vg.Add("contains_wildcard_col", "jsonbuild", 0, ast.JSONContains,
		[]any{jfCol(0), jfCol(1), tfStrConst(`$.*`)}, ctx0, jCols, jRows, []int{0, 1})

	// 6. JSON_OVERLAPS: arrays, objects, scalars, NULLs, columns.
	overlapsCases := [][]any{
		{tfStrConst(`[1,3,5,7]`), tfStrConst(`[2,5,7]`)},
		{tfStrConst(`[1,3,5,7]`), tfStrConst(`[2,6,7]`)},
		{tfStrConst(`[1,3,5,7]`), tfStrConst(`[2,6,8]`)},
		{tfStrConst(`[[1,2],[3,4],5]`), tfStrConst(`[1,[2,3],[4,5]]`)},
		{tfStrConst(`{"a":1,"b":10,"d":10}`), tfStrConst(`{"c":1,"e":10,"f":1,"d":10}`)},
		{tfStrConst(`{"a":1,"b":10,"d":10}`), tfStrConst(`{"a":5,"e":10,"f":1,"d":20}`)},
		{tfStrConst(`5`), tfStrConst(`5`)},
		{tfStrConst(`5`), tfStrConst(`6`)},
		{tfStrConst(`[4,5,6,7]`), tfStrConst(`6`)},
		{tfStrConst(`6`), tfStrConst(`[4,5,6,7]`)},
		{tfStrConst(`"6"`), tfStrConst(`[4,5,6,7]`)},
		{tfStrConst(`[]`), tfStrConst(`[]`)},
		{tfStrConst(`{}`), tfStrConst(`{}`)},
		{tfNullConst(), tfStrConst(`[1]`)},
		{tfStrConst(`[1]`), tfNullConst()},
		{tfStrConst(`not json`), tfStrConst(`[1]`)},
		{jfCol(0), jfCol(1)},
		{jfCol(0), jfJSONConst(`{"a":1}`)},
		{jfCol(1), tfStrConst(`[2, 99]`)},
	}
	for i, args := range overlapsCases {
		var sel any
		if i >= 16 && i%2 == 0 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("overlaps", "jsonbuild", i%3, ast.JSONOverlaps, args, ctx0, jCols, jRows, sel)
	}

	// 7. Clone tests across all 5 JSON1 signatures (original/clone x row/vec).
	cloneCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"clone_extract_const", ast.JSONExtract, []any{jfCol(0), tfStrConst(`$.a`), tfStrConst(`$.b[1]`)}},
		{"clone_extract_dyn", ast.JSONExtract, []any{jfCol(0), jfCol(2)}},
		{"clone_extract_err", ast.JSONExtract, []any{jfCol(0), tfStrConst(`bad_path`)}},
		{"clone_array", ast.JSONArray, []any{jfCol(0), jfCol(4), tfStrConst(`{"s":1}`), tfNullConst()}},
		{"clone_array_empty", ast.JSONArray, []any{}},
		{"clone_member_of", ast.JSONMemberOf, []any{jfCol(4), jfCol(1)}},
		{"clone_member_str", ast.JSONMemberOf, []any{tfStrConst("a"), jfCol(1)}},
		{"clone_contains_2", ast.JSONContains, []any{jfCol(0), jfCol(1)}},
		{"clone_contains_3", ast.JSONContains, []any{jfCol(0), tfStrConst(`1`), tfStrConst(`$.a`)}},
		{"clone_contains_dyn", ast.JSONContains, []any{jfCol(0), jfCol(1), jfCol(2)}},
		{"clone_overlaps", ast.JSONOverlaps, []any{jfCol(0), jfCol(1)}},
		{"clone_overlaps_const", ast.JSONOverlaps, []any{jfCol(1), tfStrConst(`[2, "a"]`)}},
	}
	for i, c := range cloneCases {
		vg.Add(c.tag, "jsonclone", i%2, c.name, c.args, ctx0, jCols, jRows, nil, []int{0, 1, 2, 3, 1, 0})
		vg.Add(c.tag+"_sel", "jsonclone", (i+1)%2, c.name, c.args, ctx0, jCols, jRows, []int{0, 2, 3, 5}, []int{2, 3, 0, 1})
	}

	// 8. Seeded randomized JSON1 cases over varied JSON docs, paths, and chunk subsets.
	docs := []string{
		`null`, `true`, `false`, `0`, `1`, `-1`, `1.5`, `"a"`, `""`,
		`[]`, `[1,2,3]`, `["a",null,true]`, `[[1,2],{"k":3}]`,
		`{}`, `{"a":1,"b":2}`, `{"a":[1,2],"c":{"d":"x"}}`,
	}
	paths := []string{`$`, `$.a`, `$.b`, `$.c.d`, `$[0]`, `$[1]`, `$[last]`, `$.*`, `$.missing`}
	for range 30 {
		d1 := docs[r.IntN(len(docs))]
		d2 := docs[r.IntN(len(docs))]
		p1 := paths[r.IntN(len(paths))]
		switch r.IntN(5) {
		case 0:
			vg.Add("rand_extract", "jsonbuild", r.IntN(3), ast.JSONExtract,
				[]any{tfStrConst(d1), tfStrConst(p1)}, ctx0, baseCols, baseRows, nil)
		case 1:
			vg.Add("rand_array", "jsonbuild", r.IntN(3), ast.JSONArray,
				[]any{jfJSONConst(d1), tfStrConst(d2), tfIntConst(int64(r.IntN(5)))}, ctx0, baseCols, baseRows, nil)
		case 2:
			vg.Add("rand_member", "jsonbuild", r.IntN(3), ast.JSONMemberOf,
				[]any{jfJSONConst(d1), tfStrConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 3:
			args := []any{tfStrConst(d1), tfStrConst(d2)}
			if r.IntN(2) == 1 {
				args = append(args, tfStrConst(p1))
			}
			vg.Add("rand_contains", "jsonbuild", r.IntN(3), ast.JSONContains,
				args, ctx0, baseCols, baseRows, nil)
		case 4:
			vg.Add("rand_overlaps", "jsonbuild", r.IntN(3), ast.JSONOverlaps,
				[]any{tfStrConst(d1), tfStrConst(d2)}, ctx0, baseCols, baseRows, nil)
		}
	}

	// ---------------------------------------------------------------- JSON2 (appended after JSON1)
	json2Generate(vg, r, ctx0, baseCols, baseRows, jCols, jRows, docs)
}

func json2Generate(vg *vec.Gen, r *rand.Rand, ctx0 any, baseCols []any, baseRows [][]any, jCols []any, jRows [][]any, docs []string) {
	// 1. JSON2 verifyArgs & arg-count errors.
	errCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"type_int", ast.JSONType, []any{tfIntConst(1)}},
		{"type_bin", ast.JSONType, []any{jfBinStrConst([]byte(`1`))}},
		{"type_few", ast.JSONType, []any{}},
		{"unquote_int", ast.JSONUnquote, []any{tfIntConst(1)}},
		{"unquote_bin", ast.JSONUnquote, []any{jfBinStrConst([]byte(`"a"`))}},
		{"unquote_few", ast.JSONUnquote, []any{}},
		{"object_odd_1", ast.JSONObject, []any{tfStrConst("k")}},
		{"object_odd_3", ast.JSONObject, []any{tfStrConst("k1"), tfIntConst(1), tfStrConst("k2")}},
		{"object_bin_key", ast.JSONObject, []any{jfBinStrConst([]byte("k")), tfIntConst(1)}},
		{"quote_int", ast.JSONQuote, []any{tfIntConst(1)}},
		{"quote_json", ast.JSONQuote, []any{jfJSONConst(`"a"`)}},
		{"quote_few", ast.JSONQuote, []any{}},
		{"valid_few", ast.JSONValid, []any{}},
		{"pretty_few", ast.JSONPretty, []any{}},
		{"depth_few", ast.JSONDepth, []any{}},
		{"storage_size_few", ast.JSONStorageSize, []any{}},
		{"storage_free_few", ast.JSONStorageFree, []any{}},
	}
	for i, c := range errCases {
		vg.Add(c.tag, "jsonbuild", i%3, c.name, c.args, ctx0, baseCols, baseRows, nil)
	}

	// 2. JSON_TYPE: every JSON type code (NULL, BOOLEAN, INTEGER, UNSIGNED INTEGER, DOUBLE, STRING, ARRAY, OBJECT), NULLs, invalid JSON, columns.
	typeCases := [][]any{
		{tfStrConst(`null`)},
		{tfStrConst(`true`)},
		{tfStrConst(`false`)},
		{tfStrConst(`1`)},
		{tfStrConst(`-1`)},
		{tfStrConst(`18446744073709551615`)},
		{tfStrConst(`1.5`)},
		{tfStrConst(`"abc"`)},
		{tfStrConst(`[1,2]`)},
		{tfStrConst(`{"a":1}`)},
		{jfJSONConst(`{"a":1}`)},
		{tfNullConst()},
		{tfStrConst(`not json`)},
		{jfCol(0)},
		{jfCol(1)},
	}
	for i, args := range typeCases {
		var sel any
		if i >= 13 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_type", "jsonbuild", i%3, ast.JSONType, args, ctx0, jCols, jRows, sel)
	}

	// 3. JSON_UNQUOTE: quoted strings, escapes, unquoted strings, invalid double-quoted string, JSON arg, NULLs, columns.
	unquoteCases := [][]any{
		{tfStrConst(`"abc"`)},
		{tfStrConst(`"hello\n\t\"world\\\/"`)},
		{tfStrConst(`"\u0041\u4e2d"`)},
		{tfStrConst(`abc`)},
		{tfStrConst(`"abc`)},
		{tfStrConst(`abc"`)},
		{tfStrConst(`""`)},
		{tfStrConst(`"a" "b"`)}, // invalid JSON starting & ending with '"' -> ErrInvalidJSONText
		{tfStrConst(`"a\q"`)},   // invalid escape
		{jfJSONConst(`"quoted"`)},
		{jfJSONConst(`{"a":1}`)},
		{jfJSONConst(`null`)},
		{tfNullConst()},
		{jfCol(0)},
		{jfCol(2)},
	}
	for i, args := range unquoteCases {
		var sel any
		if i == 14 {
			sel = []int{0, 1, 3, 5}
		}
		vg.Add("json_unquote", "jsonbuild", i%3, ast.JSONUnquote, args, ctx0, jCols, jRows, sel)
	}

	// 4. JSON_OBJECT: 0-arg, mixed types, duplicate keys (last wins), NULL value -> JSON null, NULL key -> ErrJSONDocumentNULLKey, string not parsed, columns.
	objectCases := [][]any{
		{},
		{tfStrConst("a"), tfIntConst(1), tfStrConst("b"), tfStrConst("hello"), tfStrConst("c"), tfNullConst()},
		{tfStrConst("k"), tfIntConst(1), tfStrConst("k"), tfIntConst(2)},
		{tfStrConst("s"), tfStrConst(`{"raw":true}`), tfStrConst("j"), jfJSONConst(`{"raw":true}`)},
		{tfStrConst("b"), jfBoolConst(1), tfStrConst("f"), jfFloatConst(2.5), tfStrConst("d"), jfDecConst("9.99"), tfStrConst("u"), jfUintConst(42)},
		{tfNullConst(), tfIntConst(1)},
		{tfStrConst("ok"), tfIntConst(1), tfNullConst(), tfIntConst(2)},
		{jfCol(2), jfCol(0)}, // col 2 has NULL at row 5 -> ErrJSONDocumentNULLKey
		{tfStrConst("x"), jfCol(0), tfStrConst("y"), jfCol(4)},
	}
	for i, args := range objectCases {
		var sel any
		if i == 7 {
			// Test both valid subset (no NULL keys) and full chunk (hits NULL key at row 5).
			vg.Add("json_object_col_ok", "jsonbuild", 0, ast.JSONObject, args, ctx0, jCols, jRows, []int{0, 1, 2, 3, 4})
		} else if i == 8 {
			sel = []int{0, 1, 3, 5}
		}
		vg.Add("json_object", "jsonbuild", i%3, ast.JSONObject, args, ctx0, jCols, jRows, sel)
	}

	// 5. JSON_VALID: JSON, String (valid/invalid/NULL), Others (int/float/decimal/bool/col).
	validCases := [][]any{
		{jfJSONConst(`{"a":1}`)},
		{jfJSONConst(`null`)},
		{jfCol(0)},
		{tfStrConst(`{"a":1}`)},
		{tfStrConst(`[1, 2, 3]`)},
		{tfStrConst(`"hello"`)},
		{tfStrConst(`123`)},
		{tfStrConst(`true`)},
		{tfStrConst(`null`)},
		{tfStrConst(`not json`)},
		{tfStrConst(``)},
		{tfStrConst(`{"a":1,}`)},
		{tfStrConst(`01`)},
		{tfNullConst()},
		{jfCol(2)},
		{tfIntConst(1)},
		{tfIntConst(0)},
		{jfFloatConst(1.5)},
		{jfDecConst("12.34")},
		{jfBoolConst(1)},
		{jfCol(4)},
	}
	for i, args := range validCases {
		var sel any
		if i == 2 || i == 14 || i == 20 {
			sel = []int{0, 1, 2, 5}
		}
		vg.Add("json_valid", "jsonbuild", i%3, ast.JSONValid, args, ctx0, jCols, jRows, sel)
	}

	// 6. JSON_PRETTY: empty {}, [], nested objects/arrays, scalars, strings containing punctuation, NULLs, columns.
	prettyCases := [][]any{
		{tfStrConst(`{}`)},
		{tfStrConst(`[]`)},
		{tfStrConst(`{"a":1,"b":[2,3,{"c":[],"d":{}}],"s":"a,b:c{d}[e]\"f\""}`)},
		{tfStrConst(`123`)},
		{tfStrConst(`"plain"`)},
		{tfStrConst(`null`)},
		{tfNullConst()},
		{tfStrConst(`bad`)},
		{jfCol(0)},
		{jfCol(1)},
	}
	for i, args := range prettyCases {
		var sel any
		if i >= 8 {
			sel = []int{0, 1, 3, 4}
		}
		vg.Add("json_pretty", "jsonbuild", i%3, ast.JSONPretty, args, ctx0, jCols, jRows, sel)
	}

	// 7. JSON_QUOTE: plain, quotes/backslashes/control chars (\b\f\n\r\t\x00\x1f), HTML chars (<>&), U+2028/U+2029, invalid UTF-8, NULL, columns.
	quoteCases := [][]any{
		{tfStrConst(`hello`)},
		{tfStrConst(`"quoted"`)},
		{tfStrConst("a\nb\rc\td\be\ff\\g\"h\x00\x1f")},
		{tfStrConst(`<script>&"test"</script>`)},
		{tfStrConst("line\u2028para\u2029end")},
		{tfStrConst("a\xff\xc3(中\x80\xfe")},
		{tfStrConst("\x80\xff\xc2")},
		{tfStrConst(``)},
		{tfNullConst()},
		{jfCol(2)},
		{jfCol(3)},
	}
	for i, args := range quoteCases {
		var sel any
		if i >= 9 {
			sel = []int{0, 1, 2, 5}
		}
		vg.Add("json_quote", "jsonbuild", i%3, ast.JSONQuote, args, ctx0, jCols, jRows, sel)
	}

	// 8. JSON_STORAGE_FREE, JSON_STORAGE_SIZE, JSON_DEPTH: scalars, empty/nested containers, NULLs, invalid JSON, columns.
	attrDocs := []any{
		tfStrConst(`null`),
		tfStrConst(`1`),
		tfStrConst(`"abc"`),
		tfStrConst(`[]`),
		tfStrConst(`{}`),
		tfStrConst(`[10, [20, 30]]`),
		tfStrConst(`{"a":1,"b":{"c":[1,2,{"d":3}]}}`),
		tfNullConst(),
		tfStrConst(`invalid`),
		jfCol(0),
		jfCol(1),
	}
	for _, fn := range []string{ast.JSONStorageFree, ast.JSONStorageSize, ast.JSONDepth} {
		for i, arg0 := range attrDocs {
			var sel any
			if i >= 9 {
				sel = []int{0, 1, 3, 5}
			}
			vg.Add("json2_"+fn, "jsonbuild", i%3, fn, []any{arg0}, ctx0, jCols, jRows, sel)
		}
	}

	// 9. Clone tests for all 11 JSON2 signatures.
	cloneCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"clone_type", ast.JSONType, []any{jfCol(0)}},
		{"clone_unquote", ast.JSONUnquote, []any{jfCol(0)}},
		{"clone_object", ast.JSONObject, []any{tfStrConst("a"), jfCol(0), tfStrConst("b"), jfCol(4)}},
		{"clone_valid_json", ast.JSONValid, []any{jfCol(0)}},
		{"clone_valid_str", ast.JSONValid, []any{jfCol(2)}},
		{"clone_valid_others", ast.JSONValid, []any{jfCol(4)}},
		{"clone_pretty", ast.JSONPretty, []any{jfCol(0)}},
		{"clone_quote", ast.JSONQuote, []any{jfCol(2)}},
		{"clone_storage_free", ast.JSONStorageFree, []any{jfCol(0)}},
		{"clone_storage_size", ast.JSONStorageSize, []any{jfCol(0)}},
		{"clone_depth", ast.JSONDepth, []any{jfCol(0)}},
	}
	for i, c := range cloneCases {
		vg.Add(c.tag, "jsonclone", i%2, c.name, c.args, ctx0, jCols, jRows, nil, []int{0, 1, 2, 3, 1, 0})
		vg.Add(c.tag+"_sel", "jsonclone", (i+1)%2, c.name, c.args, ctx0, jCols, jRows, []int{0, 1, 3, 5}, []int{2, 3, 0, 1})
	}

	// 10. Seeded randomized JSON2 cases.
	for range 30 {
		d1 := docs[r.IntN(len(docs))]
		d2 := docs[r.IntN(len(docs))]
		switch r.IntN(9) {
		case 0:
			vg.Add("rand_type", "jsonbuild", r.IntN(3), ast.JSONType, []any{tfStrConst(d1)}, ctx0, baseCols, baseRows, nil)
		case 1:
			vg.Add("rand_unquote", "jsonbuild", r.IntN(3), ast.JSONUnquote, []any{tfStrConst(d1)}, ctx0, baseCols, baseRows, nil)
		case 2:
			vg.Add("rand_object", "jsonbuild", r.IntN(3), ast.JSONObject,
				[]any{tfStrConst("k1"), jfJSONConst(d1), tfStrConst("k2"), tfStrConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 3:
			vg.Add("rand_valid", "jsonbuild", r.IntN(3), ast.JSONValid, []any{tfStrConst(d1)}, ctx0, baseCols, baseRows, nil)
		case 4:
			vg.Add("rand_pretty", "jsonbuild", r.IntN(3), ast.JSONPretty, []any{jfJSONConst(d1)}, ctx0, baseCols, baseRows, nil)
		case 5:
			vg.Add("rand_quote", "jsonbuild", r.IntN(3), ast.JSONQuote, []any{tfStrConst(d1)}, ctx0, baseCols, baseRows, nil)
		case 6:
			vg.Add("rand_storage_free", "jsonbuild", r.IntN(3), ast.JSONStorageFree, []any{jfJSONConst(d1)}, ctx0, baseCols, baseRows, nil)
		case 7:
			vg.Add("rand_storage_size", "jsonbuild", r.IntN(3), ast.JSONStorageSize, []any{jfJSONConst(d1)}, ctx0, baseCols, baseRows, nil)
		case 8:
			vg.Add("rand_depth", "jsonbuild", r.IntN(3), ast.JSONDepth, []any{jfJSONConst(d1)}, ctx0, baseCols, baseRows, nil)
		}
	}

	json3Cases(vg, r, ctx0, baseCols, baseRows, jCols, jRows, docs)
}

func json3Cases(
	vg *vec.Gen,
	r *rand.Rand,
	ctx0 any,
	baseCols []any,
	baseRows [][]any,
	jCols []any,
	jRows [][]any,
	docs []string,
) {
	paths := []string{`$`, `$.a`, `$.b`, `$.c.d`, `$[0]`, `$[1]`, `$[last]`, `$.*`, `$.missing`}
	// 1. Build-time verification & arg-count errors across all 7 JSON3 classes.
	errCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"merge_few", ast.JSONMerge, []any{jfJSONConst(`1`)}},
		{"merge_int", ast.JSONMerge, []any{jfJSONConst(`1`), tfIntConst(2)}},
		{"merge_bin", ast.JSONMerge, []any{jfBinStrConst([]byte(`1`)), jfJSONConst(`2`)}},
		{"merge_preserve_few", ast.JSONMergePreserve, []any{jfJSONConst(`1`)}},
		{"merge_preserve_int", ast.JSONMergePreserve, []any{tfIntConst(1), jfJSONConst(`2`)}},
		{"merge_patch_few", ast.JSONMergePatch, []any{jfJSONConst(`1`)}},
		{"merge_patch_int", ast.JSONMergePatch, []any{jfJSONConst(`{}`), tfIntConst(1)}},
		{"contains_path_few", ast.JSONContainsPath, []any{jfJSONConst(`{}`), tfStrConst(`one`)}},
		{"contains_path_int", ast.JSONContainsPath, []any{tfIntConst(1), tfStrConst(`one`), tfStrConst(`$.a`)}},
		{"search_few", ast.JSONSearch, []any{jfJSONConst(`{}`), tfStrConst(`one`)}},
		{"search_int", ast.JSONSearch, []any{tfIntConst(1), tfStrConst(`one`), tfStrConst(`a`)}},
		{"keys_few", ast.JSONKeys, []any{}},
		{"keys_many", ast.JSONKeys, []any{jfJSONConst(`{}`), tfStrConst(`$`), tfStrConst(`$`)}},
		{"keys_int", ast.JSONKeys, []any{tfIntConst(1)}},
		{"length_few", ast.JSONLength, []any{}},
		{"length_many", ast.JSONLength, []any{jfJSONConst(`{}`), tfStrConst(`$`), tfStrConst(`$`)}},
	}
	for i, c := range errCases {
		vg.Add(c.tag, "jsonbuild", i%3, c.name, c.args, ctx0, baseCols, baseRows, nil)
	}

	// 2. JSON_MERGE (emits deprecation warning on non-NULL rows) & JSON_MERGE_PRESERVE (no warning).
	mergeCases := [][]any{
		{tfStrConst(`[1, 2]`), tfStrConst(`[true, false]`)},
		{tfStrConst(`{"name": "x"}`), tfStrConst(`{"id": 47}`)},
		{tfStrConst(`{"a": 1, "b": 2}`), tfStrConst(`{"a": 3, "c": 4}`)},
		{tfStrConst(`1`), tfStrConst(`true`), tfStrConst(`"abc"`)},
		{tfStrConst(`{"a": 1}`), tfNullConst()},
		{tfNullConst(), tfStrConst(`{"a": 1}`)},
		{tfStrConst(`invalid`), tfStrConst(`{}`)},
		{jfCol(0), jfCol(1)},
		{jfCol(0), jfCol(1), jfJSONConst(`{"extra": [1]}`)},
	}
	for _, fn := range []string{ast.JSONMerge, ast.JSONMergePreserve} {
		for i, args := range mergeCases {
			var sel any
			if i >= 7 {
				sel = []int{0, 1, 2, 4, 5}
			}
			vg.Add("json3_"+fn, "jsonbuild", i%3, fn, args, ctx0, jCols, jRows, sel)
		}
	}

	// 3. JSON_MERGE_PATCH (RFC 7396: NULL key deletion, non-object overwrite, NULL doc handling).
	mergePatchCases := [][]any{
		{tfStrConst(`[1, 2]`), tfStrConst(`[true, false]`)},
		{tfStrConst(`{"name": "x"}`), tfStrConst(`{"id": 47}`)},
		{tfStrConst(`{"a": 1, "b": 2}`), tfStrConst(`{"a": 3, "b": null, "c": 4}`)},
		{tfStrConst(`{"a": {"x": 1, "y": 2}}`), tfStrConst(`{"a": {"y": null, "z": 3}}`)},
		{tfNullConst(), tfStrConst(`{"a": 1}`)},
		{tfNullConst(), tfStrConst(`[1, 2]`)},
		{tfStrConst(`{"a": 1}`), tfNullConst()},
		{tfStrConst(`{"a": 1}`), tfNullConst(), tfStrConst(`{"b": 2}`)},
		{tfStrConst(`{"a": 1}`), tfNullConst(), tfStrConst(`42`)},
		{tfStrConst(`invalid`), tfStrConst(`{}`)},
		{jfCol(0), jfCol(1)},
		{jfCol(0), jfCol(1), jfJSONConst(`{"a": null, "z": 9}`)},
	}
	for i, args := range mergePatchCases {
		var sel any
		if i >= 10 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_merge_patch", "jsonbuild", i%3, ast.JSONMergePatch, args, ctx0, jCols, jRows, sel)
	}

	// 4. JSON_CONTAINS_PATH: one/all (case-insensitive), invalid mode, wildcards, short-circuit, NULLs, invalid paths, columns.
	cpDoc := tfStrConst(`{"a": 1, "b": 2, "c": {"d": 4}}`)
	cpCases := [][]any{
		{cpDoc, tfStrConst(`one`), tfStrConst(`$.a`), tfStrConst(`$.e`)},
		{cpDoc, tfStrConst(`ALL`), tfStrConst(`$.a`), tfStrConst(`$.e`)},
		{cpDoc, tfStrConst(`One`), tfStrConst(`$.a`), tfStrConst(`$.c.d`)},
		{cpDoc, tfStrConst(`all`), tfStrConst(`$.a`), tfStrConst(`$.c.d`)},
		{cpDoc, tfStrConst(`one`), tfStrConst(`$.c.*`)},
		{cpDoc, tfStrConst(`all`), tfStrConst(`$.e`), tfStrConst(`bad_path`)},
		{cpDoc, tfStrConst(`one`), tfStrConst(`$.a`), tfStrConst(`bad_path`)},
		{cpDoc, tfStrConst(`one`), tfStrConst(`$.a`), tfNullConst()},
		{cpDoc, tfStrConst(`all`), tfStrConst(`$.a`), tfNullConst()},
		{cpDoc, tfStrConst(`bad_mode`), tfStrConst(`$.a`)},
		{tfNullConst(), tfStrConst(`bad_mode`), tfStrConst(`bad_path`)},
		{cpDoc, tfNullConst(), tfStrConst(`bad_path`)},
		{cpDoc, tfStrConst(`one`), tfStrConst(`bad_path`)},
		{jfCol(0), tfStrConst(`one`), jfCol(2), jfCol(3)},
		{jfCol(0), tfStrConst(`all`), jfCol(2), jfCol(3)},
	}
	for i, args := range cpCases {
		var sel any
		if i >= 13 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_contains_path", "jsonbuild", i%3, ast.JSONContainsPath, args, ctx0, jCols, jRows, sel)
	}

	// 5. JSON_SEARCH: one/all, wildcards (%, _), escape chars, explicit paths, NULLs, errors (row & vec parity), columns.
	sDoc := tfStrConst(`["abc", [{"k": "10"}, "def"], {"x": "abc"}, {"y": "bcd"}, {"z": "10%"}]`)
	searchCases := [][]any{
		{sDoc, tfStrConst(`one`), tfStrConst(`abc`)},
		{sDoc, tfStrConst(`ALL`), tfStrConst(`abc`)},
		{sDoc, tfStrConst(`one`), tfStrConst(`ghi`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`%a%`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`_bc`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`10\%`), tfStrConst(`\`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`10!%`), tfStrConst(`!`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`10\%`), tfStrConst(``)},
		{sDoc, tfStrConst(`all`), tfStrConst(`10\%`), tfNullConst()},
		{sDoc, tfStrConst(`all`), tfStrConst(`abc`), tfNullConst(), tfStrConst(`$[2]`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`abc`), tfNullConst(), tfStrConst(`$[0]`), tfStrConst(`$[2]`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`abc`), tfNullConst(), tfStrConst(`$[0]`), tfNullConst()},
		{sDoc, tfStrConst(`bad_mode`), tfStrConst(`abc`)},
		{sDoc, tfStrConst(`bad_mode`), tfNullConst()},
		{sDoc, tfStrConst(`all`), tfStrConst(`abc`), tfStrConst(`too_long`)},
		{sDoc, tfStrConst(`all`), tfStrConst(`abc`), tfNullConst(), tfStrConst(`bad_path`)},
		{tfNullConst(), tfStrConst(`bad_mode`), tfStrConst(`abc`)},
		{sDoc, tfNullConst(), tfStrConst(`abc`)},
		{sDoc, tfStrConst(`one`), tfNullConst()},
		{jfCol(0), tfStrConst(`one`), tfStrConst(`%`)},
		{jfCol(0), tfStrConst(`all`), tfStrConst(`%`), tfNullConst(), jfCol(2)},
	}
	for i, args := range searchCases {
		var sel any
		if i >= 19 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_search", "jsonbuild", i%3, ast.JSONSearch, args, ctx0, jCols, jRows, sel)
	}

	// 6. JSON_KEYS (1-arg and 2-arg, including top-level array + path to object for row/vec parity).
	keysCases := [][]any{
		{tfStrConst(`{"a": 1, "b": {"c": 30}}`)},
		{tfStrConst(`{}`)},
		{tfStrConst(`[1, 2]`)},
		{tfStrConst(`"scalar"`)},
		{tfNullConst()},
		{tfStrConst(`invalid`)},
		{jfCol(0)},
		{jfCol(1)},
		// 2-arg cases
		{tfStrConst(`{"a": 1, "b": {"c": 30, "d": 40}}`), tfStrConst(`$.b`)},
		{tfStrConst(`{"a": 1, "b": [1, 2]}`), tfStrConst(`$.b`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.missing`)},
		{tfStrConst(`[{"k": 1, "m": 2}]`), tfStrConst(`$[0]`)},
		{tfStrConst(`{"a": {"x": 1}}`), tfStrConst(`$.*`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`bad_path`)},
		{tfNullConst(), tfStrConst(`bad_path`)},
		{tfStrConst(`{"a": 1}`), tfNullConst()},
		{jfCol(0), jfCol(2)},
		{jfCol(0), tfStrConst(`$.c`)},
	}
	for i, args := range keysCases {
		var sel any
		if i == 6 || i == 7 || i >= 16 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_keys", "jsonbuild", i%3, ast.JSONKeys, args, ctx0, jCols, jRows, sel)
	}

	// 7. JSON_LENGTH (1-arg and 2-arg, objects, arrays, scalars, non-JSON types, paths, wildcards, NULLs).
	lenCases := [][]any{
		{tfStrConst(`[1, 2, {"a": 3}]`)},
		{tfStrConst(`{"a": 1, "b": {"c": 30}}`)},
		{tfStrConst(`{}`)},
		{tfStrConst(`[]`)},
		{tfStrConst(`null`)},
		{tfStrConst(`true`)},
		{tfStrConst(`42`)},
		{tfStrConst(`"abc"`)},
		{tfNullConst()},
		{tfStrConst(`invalid`)},
		{jfCol(0)},
		{jfCol(1)},
		// 2-arg cases
		{tfStrConst(`{"a": 1, "b": {"c": 30}}`), tfStrConst(`$.b`)},
		{tfStrConst(`{"a": 1, "b": [1, 2, 3]}`), tfStrConst(`$.b`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.a`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.missing`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.*`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`bad_path`)},
		{tfNullConst(), tfStrConst(`bad_path`)},
		{tfStrConst(`{"a": 1}`), tfNullConst()},
		{jfCol(0), jfCol(2)},
		{jfCol(0), tfStrConst(`$.a`)},
	}
	for i, args := range lenCases {
		var sel any
		if i == 10 || i == 11 || i >= 20 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_length", "jsonbuild", i%3, ast.JSONLength, args, ctx0, jCols, jRows, sel)
	}

	// 8. Clone tests for all 7 JSON3 signatures (plus JSON_MERGE_PRESERVE sharing builtinJSONMergeSig).
	cloneCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"clone_merge", ast.JSONMerge, []any{jfCol(0), jfCol(1)}},
		{"clone_merge_preserve", ast.JSONMergePreserve, []any{jfCol(0), jfCol(1)}},
		{"clone_merge_patch", ast.JSONMergePatch, []any{jfCol(0), jfCol(1)}},
		{"clone_contains_path", ast.JSONContainsPath, []any{jfCol(0), tfStrConst(`one`), jfCol(2)}},
		{"clone_search", ast.JSONSearch, []any{jfCol(0), tfStrConst(`all`), tfStrConst(`%`), tfNullConst(), jfCol(2)}},
		{"clone_keys", ast.JSONKeys, []any{jfCol(0)}},
		{"clone_keys_2args", ast.JSONKeys, []any{jfCol(0), jfCol(2)}},
		{"clone_length_1", ast.JSONLength, []any{jfCol(0)}},
		{"clone_length_2", ast.JSONLength, []any{jfCol(0), jfCol(2)}},
	}
	for i, c := range cloneCases {
		vg.Add(c.tag, "jsonclone", i%2, c.name, c.args, ctx0, jCols, jRows, nil, []int{0, 1, 2, 3, 1, 0})
		vg.Add(c.tag+"_sel", "jsonclone", (i+1)%2, c.name, c.args, ctx0, jCols, jRows, []int{0, 1, 3, 5}, []int{2, 3, 0, 1})
	}

	// 9. Seeded randomized JSON3 cases.
	modes := []string{"one", "all", "ONE", "ALL"}
	for range 35 {
		d1 := docs[r.IntN(len(docs))]
		d2 := docs[r.IntN(len(docs))]
		p1 := paths[r.IntN(len(paths))]
		p2 := paths[r.IntN(len(paths))]
		m := modes[r.IntN(len(modes))]
		switch r.IntN(7) {
		case 0:
			vg.Add("rand_merge", "jsonbuild", r.IntN(3), ast.JSONMerge, []any{jfJSONConst(d1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 1:
			vg.Add("rand_merge_preserve", "jsonbuild", r.IntN(3), ast.JSONMergePreserve, []any{jfJSONConst(d1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 2:
			vg.Add("rand_merge_patch", "jsonbuild", r.IntN(3), ast.JSONMergePatch, []any{jfJSONConst(d1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 3:
			vg.Add("rand_contains_path", "jsonbuild", r.IntN(3), ast.JSONContainsPath, []any{jfJSONConst(d1), tfStrConst(m), tfStrConst(p1), tfStrConst(p2)}, ctx0, baseCols, baseRows, nil)
		case 4:
			vg.Add("rand_search", "jsonbuild", r.IntN(3), ast.JSONSearch, []any{jfJSONConst(d1), tfStrConst(m), tfStrConst("%a%")}, ctx0, baseCols, baseRows, nil)
		case 5:
			vg.Add("rand_keys", "jsonbuild", r.IntN(3), ast.JSONKeys, []any{jfJSONConst(d1), tfStrConst(p1)}, ctx0, baseCols, baseRows, nil)
		case 6:
			vg.Add("rand_length", "jsonbuild", r.IntN(3), ast.JSONLength, []any{jfJSONConst(d1), tfStrConst(p1)}, ctx0, baseCols, baseRows, nil)
		}
	}

	json4Cases(vg, r, ctx0, baseCols, baseRows, jCols, jRows, docs)
}

func json4Cases(
	vg *vec.Gen,
	r *rand.Rand,
	ctx0 any,
	baseCols []any,
	baseRows [][]any,
	jCols []any,
	jRows [][]any,
	docs []string,
) {
	// 1. Build-time arg-count errors across all 6 JSON4 mutation classes.
	errCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"set_few", ast.JSONSet, []any{jfJSONConst(`{}`), tfStrConst(`$.a`)}},
		{"set_even", ast.JSONSet, []any{jfJSONConst(`{}`), tfStrConst(`$.a`), tfIntConst(1), tfStrConst(`$.b`)}},
		{"insert_few", ast.JSONInsert, []any{jfJSONConst(`{}`), tfStrConst(`$.a`)}},
		{"insert_even", ast.JSONInsert, []any{jfJSONConst(`{}`), tfStrConst(`$.a`), tfIntConst(1), tfStrConst(`$.b`)}},
		{"replace_few", ast.JSONReplace, []any{jfJSONConst(`{}`), tfStrConst(`$.a`)}},
		{"replace_even", ast.JSONReplace, []any{jfJSONConst(`{}`), tfStrConst(`$.a`), tfIntConst(1), tfStrConst(`$.b`)}},
		{"remove_few", ast.JSONRemove, []any{jfJSONConst(`{}`)}},
		{"array_append_few", ast.JSONArrayAppend, []any{jfJSONConst(`[]`), tfStrConst(`$`)}},
		{"array_append_even", ast.JSONArrayAppend, []any{jfJSONConst(`[]`), tfStrConst(`$`), tfIntConst(1), tfStrConst(`$`)}},
		{"array_insert_few", ast.JSONArrayInsert, []any{jfJSONConst(`[]`), tfStrConst(`$[0]`)}},
		{"array_insert_even", ast.JSONArrayInsert, []any{jfJSONConst(`[]`), tfStrConst(`$[0]`), tfIntConst(1), tfStrConst(`$[1]`)}},
	}
	for i, c := range errCases {
		vg.Add(c.tag, "jsonbuild", i%3, c.name, c.args, ctx0, baseCols, baseRows, nil)
	}

	// 2. JSON_SET / JSON_INSERT / JSON_REPLACE: existing/new paths, DisableParseJSONFlag4Expr on string vals,
	//    SQL NULL -> JSON null, $[last]/$[last-1], multiple pairs, range/wildcard/invalid path errors, NULLs, columns.
	baseDoc := tfStrConst(`{"a": 1, "b": [2, 3]}`)
	modifyCases := [][]any{
		{baseDoc, tfStrConst(`$.a`), tfIntConst(10), tfStrConst(`$.c`), tfStrConst(`{"raw":true}`)},
		{baseDoc, tfStrConst(`$.a`), jfJSONConst(`{"nested": 1}`), tfStrConst(`$.b[last]`), tfIntConst(99)},
		{baseDoc, tfStrConst(`$.b[last-1]`), tfNullConst(), tfStrConst(`$.b[5]`), tfStrConst(`tail`)},
		{tfStrConst(`[]`), tfStrConst(`$[last]`), tfIntConst(1)},
		{tfStrConst(`[1, 2, 3]`), tfStrConst(`$[0 to 1]`), tfIntConst(9)},
		{tfStrConst(`[]`), tfStrConst(`$[0 to 1]`), tfIntConst(9)},
		{baseDoc, tfStrConst(`$.*`), tfIntConst(1)},
		{baseDoc, tfStrConst(`bad_path`), tfIntConst(1)},
		{tfNullConst(), tfStrConst(`bad_path`), tfIntConst(1)},
		{baseDoc, tfNullConst(), tfIntConst(1)},
		{baseDoc, tfStrConst(`$.a`), tfIntConst(1), tfNullConst(), tfIntConst(2)},
		{jfCol(0), jfCol(2), jfCol(4)},
		{jfCol(0), tfStrConst(`$.a`), jfCol(1), tfStrConst(`$.z`), jfCol(3)},
	}
	for _, fn := range []string{ast.JSONSet, ast.JSONInsert, ast.JSONReplace} {
		for i, args := range modifyCases {
			var sel any
			if i >= 11 {
				sel = []int{0, 1, 2, 4, 5}
			}
			vg.Add("json4_"+fn, "jsonbuild", i%3, fn, args, ctx0, jCols, jRows, sel)
		}
	}

	// 3. JSON_REMOVE: object key, array index, $[last], multi-path index shift, missing path, root $ error, range/wildcard, NULLs, columns.
	removeCases := [][]any{
		{tfStrConst(`["a", ["b", "c"], "d"]`), tfStrConst(`$[1]`)},
		{tfStrConst(`["a", ["b", "c"], "d"]`), tfStrConst(`$[1]`), tfStrConst(`$[1]`)},
		{tfStrConst(`["a", "b", "c"]`), tfStrConst(`$[last]`)},
		{tfStrConst(`[]`), tfStrConst(`$[last]`)},
		{tfStrConst(`{"a": 1, "b": 2}`), tfStrConst(`$.a`), tfStrConst(`$.missing`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$`)},
		{tfStrConst(`[1, 2, 3]`), tfStrConst(`$[0 to 1]`)},
		{tfStrConst(`[]`), tfStrConst(`$[0 to 1]`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.*`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`bad_path`)},
		{tfNullConst(), tfStrConst(`bad_path`)},
		{tfStrConst(`{"a": 1}`), tfNullConst()},
		{jfCol(0), jfCol(2)},
		{jfCol(0), tfStrConst(`$.a`), tfStrConst(`$[0]`)},
	}
	for i, args := range removeCases {
		var sel any
		if i >= 12 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_remove", "jsonbuild", i%3, ast.JSONRemove, args, ctx0, jCols, jRows, sel)
	}

	// 4. JSON_ARRAY_APPEND: array append, scalar/object auto-wrap, root $, missing path no-op,
	//    multiple pairs, NULL value -> JSON null, DisableParseJSONFlag4Expr, $[last], range/wildcard, NULLs, columns.
	appendCases := [][]any{
		{tfStrConst(`["a", ["b", "c"], "d"]`), tfStrConst(`$[1]`), tfIntConst(1)},
		{tfStrConst(`["a", ["b", "c"], "d"]`), tfStrConst(`$[0]`), tfIntConst(2)},
		{tfStrConst(`["a", ["b", "c"], "d"]`), tfStrConst(`$[1][0]`), tfIntConst(3)},
		{tfStrConst(`{"a": 1, "b": [2, 3], "c": 4}`), tfStrConst(`$.b`), tfStrConst(`x`), tfStrConst(`$.c`), tfStrConst(`{"raw":1}`)},
		{tfStrConst(`{"a": "b"}`), tfStrConst(`$`), jfJSONConst(`{"b": "c"}`)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.missing`), tfIntConst(5)},
		{tfStrConst(`[1, 2]`), tfStrConst(`$[last]`), tfNullConst()},
		{tfStrConst(`[]`), tfStrConst(`$[last]`), tfIntConst(1)},
		{tfStrConst(`[1, 2, 3]`), tfStrConst(`$[0 to 1]`), tfIntConst(1)},
		{tfStrConst(`[]`), tfStrConst(`$[0 to 1]`), tfIntConst(1)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.*`), tfIntConst(1)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`bad_path`), tfIntConst(1)},
		{tfNullConst(), tfStrConst(`bad_path`), tfIntConst(1)},
		{tfStrConst(`[]`), tfNullConst(), tfIntConst(1)},
		{jfCol(0), tfStrConst(`$`), jfCol(4)},
		{jfCol(0), jfCol(2), jfCol(1)},
	}
	for i, args := range appendCases {
		var sel any
		if i >= 14 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_array_append", "jsonbuild", i%3, ast.JSONArrayAppend, args, ctx0, jCols, jRows, sel)
	}

	// 5. JSON_ARRAY_INSERT: head/middle/past-end/$[last], nested, non-array parent no-op, missing parent no-op,
	//    non-array-cell path error, range/wildcard error, multi-pair, NULL value -> JSON null, NULLs, columns.
	insertCases := [][]any{
		{tfStrConst(`["a", {"b": [1, 2]}, [3, 4]]`), tfStrConst(`$[1]`), tfStrConst(`x`)},
		{tfStrConst(`["a", {"b": [1, 2]}, [3, 4]]`), tfStrConst(`$[100]`), tfStrConst(`x`)},
		{tfStrConst(`["a", {"b": [1, 2]}, [3, 4]]`), tfStrConst(`$[1].b[0]`), tfStrConst(`{"raw":1}`)},
		{tfStrConst(`["a", {"b": [1, 2]}, [3, 4]]`), tfStrConst(`$[2][1]`), jfJSONConst(`{"k":1}`), tfStrConst(`$[0]`), tfNullConst()},
		{tfStrConst(`[1, 2, 3]`), tfStrConst(`$[last]`), tfIntConst(99)},
		{tfStrConst(`[]`), tfStrConst(`$[last]`), tfIntConst(99)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.a[0]`), tfIntConst(5)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.missing[0]`), tfIntConst(5)},
		{tfStrConst(`[1, 2]`), tfStrConst(`$`), tfIntConst(5)},
		{tfStrConst(`{"a": 1}`), tfStrConst(`$.a`), tfIntConst(5)},
		{tfStrConst(`[1, 2, 3]`), tfStrConst(`$[0 to 1]`), tfIntConst(5)},
		{tfStrConst(`[]`), tfStrConst(`$[0 to 1]`), tfIntConst(5)},
		{tfStrConst(`[1, 2]`), tfStrConst(`$[*]`), tfIntConst(5)},
		{tfStrConst(`[1, 2]`), tfStrConst(`bad_path`), tfIntConst(5)},
		{tfNullConst(), tfStrConst(`bad_path`), tfIntConst(5)},
		{tfStrConst(`[1, 2]`), tfNullConst(), tfIntConst(5)},
		{jfCol(1), tfStrConst(`$[0]`), jfCol(4)},
		{jfCol(0), jfCol(2), jfCol(4)},
	}
	for i, args := range insertCases {
		var sel any
		if i >= 16 {
			sel = []int{0, 1, 2, 4, 5}
		}
		vg.Add("json_array_insert", "jsonbuild", i%3, ast.JSONArrayInsert, args, ctx0, jCols, jRows, sel)
	}

	// 6. Range ($[0 to 1], incl. on []) and $[last] path vectors across JSON1/JSON3 path functions (Lydia JSON3 nit).
	rangeAndLastDocs := []string{`[10, 20, {"k": "abc"}]`, `[]`, `{"a": "abc"}`}
	rangeAndLastPaths := []string{`$[0 to 1]`, `$[last]`, `$[last-1]`}
	idx := 0
	for _, d := range rangeAndLastDocs {
		for _, p := range rangeAndLastPaths {
			vg.Add("path_rl_extract", "jsonbuild", idx%3, ast.JSONExtract, []any{tfStrConst(d), tfStrConst(p)}, ctx0, baseCols, baseRows, nil)
			vg.Add("path_rl_cpath_one", "jsonbuild", idx%3, ast.JSONContainsPath, []any{tfStrConst(d), tfStrConst(`one`), tfStrConst(p)}, ctx0, baseCols, baseRows, nil)
			vg.Add("path_rl_cpath_all", "jsonbuild", idx%3, ast.JSONContainsPath, []any{tfStrConst(d), tfStrConst(`all`), tfStrConst(p)}, ctx0, baseCols, baseRows, nil)
			vg.Add("path_rl_search", "jsonbuild", idx%3, ast.JSONSearch, []any{tfStrConst(d), tfStrConst(`all`), tfStrConst(`abc`), tfNullConst(), tfStrConst(p)}, ctx0, baseCols, baseRows, nil)
			vg.Add("path_rl_keys", "jsonbuild", idx%3, ast.JSONKeys, []any{tfStrConst(d), tfStrConst(p)}, ctx0, baseCols, baseRows, nil)
			vg.Add("path_rl_length", "jsonbuild", idx%3, ast.JSONLength, []any{tfStrConst(d), tfStrConst(p)}, ctx0, baseCols, baseRows, nil)
			idx++
		}
	}

	// 7. Clone tests for all 6 JSON4 signatures.
	cloneCases := []struct {
		tag  string
		name string
		args []any
	}{
		{"clone_set", ast.JSONSet, []any{jfCol(0), tfStrConst(`$.a`), jfCol(4)}},
		{"clone_insert", ast.JSONInsert, []any{jfCol(0), tfStrConst(`$.z`), jfCol(4)}},
		{"clone_replace", ast.JSONReplace, []any{jfCol(0), tfStrConst(`$.a`), jfCol(4)}},
		{"clone_remove", ast.JSONRemove, []any{jfCol(0), tfStrConst(`$.a`)}},
		{"clone_array_append", ast.JSONArrayAppend, []any{jfCol(1), tfStrConst(`$`), jfCol(4)}},
		{"clone_array_insert", ast.JSONArrayInsert, []any{jfCol(1), tfStrConst(`$[0]`), jfCol(4)}},
	}
	for i, c := range cloneCases {
		vg.Add(c.tag, "jsonclone", i%2, c.name, c.args, ctx0, jCols, jRows, nil, []int{0, 1, 2, 3, 1, 0})
		vg.Add(c.tag+"_sel", "jsonclone", (i+1)%2, c.name, c.args, ctx0, jCols, jRows, []int{0, 1, 3, 5}, []int{2, 3, 0, 1})
	}

	// 8. Seeded randomized JSON4 cases.
	modPaths := []string{`$.a`, `$.z`, `$[0]`, `$[1]`, `$[last]`, `$.c.d`, `$[0 to 1]`}
	for range 30 {
		d1 := docs[r.IntN(len(docs))]
		d2 := docs[r.IntN(len(docs))]
		p1 := modPaths[r.IntN(len(modPaths))]
		switch r.IntN(6) {
		case 0:
			vg.Add("rand_set", "jsonbuild", r.IntN(3), ast.JSONSet, []any{jfJSONConst(d1), tfStrConst(p1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 1:
			vg.Add("rand_insert", "jsonbuild", r.IntN(3), ast.JSONInsert, []any{jfJSONConst(d1), tfStrConst(p1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 2:
			vg.Add("rand_replace", "jsonbuild", r.IntN(3), ast.JSONReplace, []any{jfJSONConst(d1), tfStrConst(p1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 3:
			vg.Add("rand_remove", "jsonbuild", r.IntN(3), ast.JSONRemove, []any{jfJSONConst(d1), tfStrConst(p1)}, ctx0, baseCols, baseRows, nil)
		case 4:
			vg.Add("rand_array_append", "jsonbuild", r.IntN(3), ast.JSONArrayAppend, []any{jfJSONConst(d1), tfStrConst(p1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		case 5:
			vg.Add("rand_array_insert", "jsonbuild", r.IntN(3), ast.JSONArrayInsert, []any{jfJSONConst(d1), tfStrConst(p1), jfJSONConst(d2)}, ctx0, baseCols, baseRows, nil)
		}
	}
}

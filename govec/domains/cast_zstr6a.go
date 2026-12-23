package domains

// Domain "cast", STR6a string functions (D08.6, appended at the end; earlier records unchanged):
// ILIKE (builtin_ilike.go + builtin_ilike_vec.go, 16 Go funcs), builtin_regexp_util.go (7 funcs),
// REGEXP / REGEXP_LIKE, REGEXP_SUBSTR, REGEXP_INSTR (builtin_regexp.go, 26 funcs; 49 D08.6 funcs
// total) plus exercising inherited D08.2 builtin_func_param.go (8 funcs, P1-1) and
// builtinFuncCache (P1-4).
//   - "str6abuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold, then EvalExpr with vectorization off and on), with new-collations pinned on.
//   - source "str6aclone" (op "mathclone"): all 4 STR6a signatures cloned and evaluated (incl. cache).

import (
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
)

func str6aGoFuncs() []string {
	const il = "pkg/expression/builtin_ilike.go:"
	const ilv = "pkg/expression/builtin_ilike_vec.go:"
	const ru = "pkg/expression/builtin_regexp_util.go:"
	const rg = "pkg/expression/builtin_regexp.go:"
	return []string{
		// ILIKE (15 non-Clone)
		il + "ilikeFunctionClass.getFunction",
		il + "builtinIlikeSig.evalInt",
		ilv + "LowerAlphaASCII",
		ilv + "LowerAlphaASCIIExcludeEscapeChar",
		ilv + "builtinIlikeSig.vectorized",
		ilv + "builtinIlikeSig.canMemorize",
		ilv + "builtinIlikeSig.tryToVecMemorize",
		ilv + "builtinIlikeSig.getEscape",
		ilv + "builtinIlikeSig.lowerExpr",
		ilv + "builtinIlikeSig.lowerPattern",
		ilv + "builtinIlikeSig.vecVec",
		ilv + "builtinIlikeSig.constVec",
		ilv + "builtinIlikeSig.ilikeWithMemorization",
		ilv + "builtinIlikeSig.ilikeWithoutMemorization",
		ilv + "builtinIlikeSig.vecEvalInt",
		// builtin_regexp_util.go (7)
		ru + "regexpMemorizedSig.isMemorizedRegexpInitialized",
		ru + "regexpMemorizedSig.memorize",
		ru + "releaseBuffers",
		ru + "getBuffers",
		ru + "isResultNull",
		ru + "fillNullStringIntoResult",
		ru + "checkOutRangePos",
		// builtin_regexp.go shared + REGEXP_LIKE + REGEXP_SUBSTR + REGEXP_INSTR (23 non-Clone)
		rg + "regexpBaseFuncSig.isBinaryCollation",
		rg + "regexpBaseFuncSig.clone",
		rg + "regexpBaseFuncSig.canMemorizeRegexp",
		rg + "regexpBaseFuncSig.buildRegexp",
		rg + "regexpBaseFuncSig.getRegexp",
		rg + "regexpBaseFuncSig.tryVecMemorizedRegexp",
		rg + "getRegexpMatchType",
		rg + "regexpLikeFunctionClass.getFunction",
		rg + "builtinRegexpLikeFuncSig.vectorized",
		rg + "builtinRegexpLikeFuncSig.evalInt",
		rg + "builtinRegexpLikeFuncSig.vecEvalInt",
		rg + "regexpSubstrFunctionClass.getFunction",
		rg + "builtinRegexpSubstrFuncSig.vectorized",
		rg + "builtinRegexpSubstrFuncSig.findString",
		rg + "builtinRegexpSubstrFuncSig.findBinString",
		rg + "builtinRegexpSubstrFuncSig.evalString",
		rg + "builtinRegexpSubstrFuncSig.vecEvalString",
		rg + "regexpInStrFunctionClass.getFunction",
		rg + "builtinRegexpInStrFuncSig.vectorized",
		rg + "builtinRegexpInStrFuncSig.findBinIndex",
		rg + "builtinRegexpInStrFuncSig.findIndex",
		rg + "builtinRegexpInStrFuncSig.evalInt",
		rg + "builtinRegexpInStrFuncSig.vecEvalInt",
	}
}

func str6aCloneGoFuncs() []string {
	const il = "pkg/expression/builtin_ilike.go:"
	const rg = "pkg/expression/builtin_regexp.go:"
	return []string{
		il + "builtinIlikeSig.Clone",
		rg + "builtinRegexpLikeFuncSig.Clone",
		rg + "builtinRegexpSubstrFuncSig.Clone",
		rg + "builtinRegexpInStrFuncSig.Clone",
	}
}

var str6aFiles = []string{
	"pkg/expression/builtin_ilike.go",
	"pkg/expression/builtin_ilike_vec.go",
	"pkg/expression/builtin_regexp_util.go",
	"pkg/expression/builtin_regexp.go",
}

func init() {
	castCoverage["str6abuild"] = vec.Coverage{Min: 900, GoFuncs: str6aGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, str6aCloneGoFuncs()...)
	castCoverage["mathclone"] = c
	d := vec.Lookup("cast")
	d.Files = append(append([]string{}, d.Files...), str6aFiles...)
}

func castExecStr6a(op string, p []json.RawMessage) any {
	if op != "str6abuild" {
		return nil
	}
	prev := collate.NewCollationEnabled()
	collate.SetNewCollationEnabledForTest(true)
	defer collate.SetNewCollationEnabledForTest(prev)
	return castExecD085("arbuild", p)
}

func castGenerateStr6a(vg *vec.Gen, g *castGen) {
	variant := func() int { return g.pick(3) }

	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)

	ftStrCI := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrCI.SetCharset(charset.CharsetUTF8MB4)
	ftStrCI.SetCollate("utf8mb4_general_ci")

	ftStrUniCI := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrUniCI.SetCharset(charset.CharsetUTF8MB4)
	ftStrUniCI.SetCollate("utf8mb4_unicode_ci")

	ftStrBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
	ftStrBin.SetCharset(charset.CharsetBin)
	ftStrBin.SetCollate(charset.CollationBin)

	ftStrLatin := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrLatin.SetCharset(charset.CharsetLatin1)
	ftStrLatin.SetCollate(charset.CollationLatin1)

	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)

	strFts := []*types.FieldType{ftStr, ftStrCI, ftStrUniCI, ftStrLatin}
	allStrFts := []*types.FieldType{ftStr, ftStrCI, ftStrUniCI, ftStrLatin, ftStrBin}

	strD := func(s string) []any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	intD := func(v int64) []any { return []any{types.KindInt64, v} }
	nullD := []any{types.KindNull}

	mkStrConst := func(s string, ft *types.FieldType) any {
		return []any{"const", []any{types.KindString, vec.GoString(s), ft.GetCollate()}, sfFtIn(ft)}
	}
	mkNullConst := func(ft *types.FieldType) any {
		return []any{"const", nullD, sfFtIn(ft)}
	}
	mkIntConst := func(v int64) any {
		return []any{"const", intD(v), sfFtIn(ftInt)}
	}

	dummyCols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftInt)}
	dummyRows := [][]any{{strD("abc"), strD("a"), intD('\\')}}

	// 1. Wrong argument counts for all 5 STR6a function entries.
	badArity := []struct {
		name string
		n    int
	}{
		{ast.Ilike, 2}, {ast.Ilike, 4},
		{ast.Regexp, 1}, {ast.Regexp, 3},
		{ast.RegexpLike, 1}, {ast.RegexpLike, 4},
		{ast.RegexpSubstr, 1}, {ast.RegexpSubstr, 6},
		{ast.RegexpInStr, 1}, {ast.RegexpInStr, 7},
	}
	for _, tc := range badArity {
		args := make([]any, tc.n)
		for i := range args {
			args[i] = mkStrConst("a", ftStr)
		}
		vg.Add("str6a_err", "str6abuild", variant(), tc.name, args, g.mathCtx(), dummyCols, dummyRows, nil)
	}

	// Binary collation rejection on REGEXP_SUBSTR and REGEXP_INSTR.
	binCols := []any{sfFtIn(ftStrBin), sfFtIn(ftStrBin)}
	binRows := [][]any{{strD("abc"), strD("a")}}
	vg.Add("str6a_err", "str6abuild", 1, ast.RegexpSubstr,
		[]any{[]any{"col", 0}, []any{"col", 1}}, g.mathCtx(), binCols, binRows, nil)
	vg.Add("str6a_err", "str6abuild", 1, ast.RegexpInStr,
		[]any{[]any{"col", 0}, []any{"col", 1}}, g.mathCtx(), binCols, binRows, nil)

	// 2. ILIKE (evalInt + vecEvalInt: memorized/constVec/vecVec, escapes, NULLs, empty chunk, non-ASCII).
	ilikeExprs := []string{
		"", "abc", "ABC", "AbC_123", "a%b_c", "AAAA", "aaaa", "ÜüÄä", "你好AbC", "foo\\bar",
		"hello_world", "100%",
	}
	ilikePats := []string{
		"", "abc", "ABC", "a%c", "A_C%", "a\\%b\\_c", "AAAA", "AaAa", "ü%", "Ü%", "%abc%",
		"你好abc", "foo\\\\bar", "100!%", "a%b", "%", "_",
	}
	ilikeEscapes := []int64{'\\', 'a', 'A', '!', 0}
	ilikeStrGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return strD(ilikeExprs[g.pick(len(ilikeExprs))])
	}
	ilikePatGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return strD(ilikePats[g.pick(len(ilikePats))])
	}
	ilikeEscGen := func() []any {
		if g.pick(5) == 0 {
			return nullD
		}
		return intD(ilikeEscapes[g.pick(len(ilikeEscapes))])
	}

	// Deterministic ILIKE edge cases: const-const, col-const, const-col, col-col, const NULLs,
	// non-const escape (errors in vecEvalInt), empty chunk, alpha escapes ('a', 'A').
	ilikeFixed := []struct {
		ft   *types.FieldType
		args []any
		rows [][]any
	}{
		{ftStr, []any{mkStrConst("aaaa", ftStr), mkStrConst("AAAA", ftStr), mkIntConst('A')}, dummyRows},
		{ftStr, []any{mkStrConst("aaaa", ftStr), mkStrConst("aAaA", ftStr), mkIntConst('a')}, dummyRows},
		{ftStr, []any{mkStrConst("Übc", ftStr), mkStrConst("übc", ftStr), mkIntConst('\\')}, dummyRows},
		{ftStrCI, []any{mkStrConst("Übc", ftStrCI), mkStrConst("übc", ftStrCI), mkIntConst('\\')}, dummyRows},
		{ftStr, []any{mkNullConst(ftStr), mkStrConst("a%", ftStr), mkIntConst('\\')}, dummyRows},
		{ftStr, []any{mkStrConst("abc", ftStr), mkNullConst(ftStr), mkIntConst('\\')}, dummyRows},
		{ftStr, []any{mkStrConst("abc", ftStr), mkStrConst("a%", ftStr), mkNullConst(ftInt)}, dummyRows},
		{ftStr, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, dummyRows},          // non-const escape
		{ftStr, []any{[]any{"col", 0}, mkStrConst("a%", ftStr), mkIntConst('\\')}, [][]any{}}, // empty chunk
		{ftStr, []any{mkStrConst("ABC", ftStr), []any{"col", 1}, mkIntConst('a')}, dummyRows}, // constVec
	}
	for _, tc := range ilikeFixed {
		cols := []any{sfFtIn(tc.ft), sfFtIn(tc.ft), sfFtIn(ftInt)}
		vg.Add("str6a_ilike", "str6abuild", 1, ast.Ilike, tc.args, g.mathCtx(), cols, tc.rows, nil)
	}

	for i := 0; i < 200; i++ {
		ft := allStrFts[g.pick(len(allStrFts))]
		cols := []any{sfFtIn(ft), sfFtIn(ft), sfFtIn(ftInt)}
		gens := []func() []any{ilikeStrGen, ilikePatGen, ilikeEscGen}
		n := 1 + g.pick(6)
		v := variant()
		var a0, a1, a2 any
		switch g.pick(4) {
		case 0: // col, const, const (memorized)
			a0 = []any{"col", 0}
			a1 = mkStrConst(ilikePats[g.pick(len(ilikePats))], ft)
			a2 = mkIntConst(ilikeEscapes[g.pick(len(ilikeEscapes))])
		case 1: // const, col, const (constVec)
			a0 = mkStrConst(ilikeExprs[g.pick(len(ilikeExprs))], ft)
			a1 = []any{"col", 1}
			a2 = mkIntConst(ilikeEscapes[g.pick(len(ilikeEscapes))])
		case 2: // col, col, const (vecVec)
			a0 = []any{"col", 0}
			a1 = []any{"col", 1}
			a2 = mkIntConst(ilikeEscapes[g.pick(len(ilikeEscapes))])
		default: // const, const, const (folded via NewFunction / NewFunctionTryFold; unfolded v=0 hits Go panic #1139 isolated below)
			if v == 0 {
				v = 1
			}
			a0 = mkStrConst(ilikeExprs[g.pick(len(ilikeExprs))], ft)
			a1 = mkStrConst(ilikePats[g.pick(len(ilikePats))], ft)
			a2 = mkIntConst(ilikeEscapes[g.pick(len(ilikeEscapes))])
		}
		vg.Add("str6a_ilike", "str6abuild", v, ast.Ilike, []any{a0, a1, a2}, g.mathCtx(),
			cols, g.arRows(gens, n), g.arSel(n))
	}

	// Directed R81 (#1139) vectors: ILIKE with unfolded const expr + const pattern (v=0 NewFunctionBase).
	// Go v8.5.8 builtinIlikeSig.ilikeWithMemorization panics in result.MergeNulls(nil);
	// tidb-rs guards expr_param.get_col().is_some() and matches Go's row-eval path.
	{
		cols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftInt)}
		rows3 := [][]any{
			{strD("x"), strD("y"), intD('\\')},
			{strD("z"), strD("w"), intD('\\')},
			{nullD, strD("q"), intD('\\')},
		}
		vg.Add("str6a_ilike_r81", "str6abuild", 0, ast.Ilike,
			[]any{mkStrConst("AbC", ftStr), mkStrConst("a%c", ftStr), mkIntConst('\\')}, g.mathCtx(), cols, dummyRows, nil)
		vg.Add("str6a_ilike_r81", "str6abuild", 0, ast.Ilike,
			[]any{mkStrConst("AAAA", ftStr), mkStrConst("AaAa", ftStr), mkIntConst('A')}, g.mathCtx(), cols, rows3, nil)
	}

	// 3. REGEXP / REGEXP_LIKE.
	reExprs := []string{
		"", "abc", "ABC", "abcb", "a\nb\nc", "123_abc", "你好世界abc", "ſKsSkK",
		"foo bar baz", "hello\nworld", "a\xffb", "aaabbb",
	}
	rePatsValid := []string{
		"a", "^a", "c$", "a.b", `a.*?c|a.*?b`, `.*?c|.*?b`, `a(?:.*c|.*b)`,
		`\w+`, `\d+`, `\s+`, `\ba\b`, `[[:alpha:]]+`, `\p{Han}+`, `(?i)abc`, `(?ii)a`,
		`\Qa.b\E`, `(a)(b)`, `(?P<x>a)(?P<x>b)`, `^$`, `a+`,
	}
	// Single-flag-safe invalid patterns (only paired with "" / "c" / "i" / "m" / "s" so Go's
	// map iteration in getRegexpMatchType never introduces non-determinism in error text).
	rePatsInvalid := []string{"", "[", "(a", `(?x)a`, `\p{NoSuch}`, `a{2,1}`}
	reMatchTypes := []string{"", "i", "c", "ci", "ic", "m", "s", "im", "ms", "ims"}
	reMatchTypesBad := []string{"n", "u", "x", "in"}

	reExprGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return strD(reExprs[g.pick(len(reExprs))])
	}
	reMtGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		if g.pick(12) == 0 {
			return strD(reMatchTypesBad[g.pick(len(reMatchTypesBad))])
		}
		return strD(reMatchTypes[g.pick(len(reMatchTypes))])
	}

	// Deterministic REGEXP_LIKE error/NULL/empty-chunk/match_type cases.
	for _, pat := range rePatsInvalid {
		cols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftStr)}
		rows := [][]any{{strD("abc"), strD(pat), strD("c")}}
		vg.Add("str6a_regexp_like", "str6abuild", 1, ast.RegexpLike,
			[]any{[]any{"col", 0}, mkStrConst(pat, ftStr), mkStrConst("c", ftStr)}, g.mathCtx(), cols, rows, nil)
	}
	for _, mt := range reMatchTypesBad {
		cols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftStr)}
		rows := [][]any{{strD("abc"), strD("a"), strD(mt)}}
		vg.Add("str6a_regexp_like", "str6abuild", 1, ast.RegexpLike,
			[]any{[]any{"col", 0}, mkStrConst("a", ftStr), mkStrConst(mt, ftStr)}, g.mathCtx(), cols, rows, nil)
	}
	// Const NULLs & empty chunk for REGEXP_LIKE.
	{
		cols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftStr)}
		rows := [][]any{{strD("abc"), strD("a"), strD("i")}}
		vg.Add("str6a_regexp_like", "str6abuild", 1, ast.RegexpLike,
			[]any{mkNullConst(ftStr), mkStrConst("a", ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_like", "str6abuild", 1, ast.RegexpLike,
			[]any{mkStrConst("abc", ftStr), mkNullConst(ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_like", "str6abuild", 1, ast.RegexpLike,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkNullConst(ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_like", "str6abuild", 1, ast.RegexpLike,
			[]any{[]any{"col", 0}, mkStrConst("a", ftStr)}, g.mathCtx(), cols, [][]any{}, nil)
	}

	safePatGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return strD(rePatsValid[g.pick(len(rePatsValid))])
	}

	for i := 0; i < 240; i++ {
		ft := allStrFts[g.pick(len(allStrFts))]
		cols := []any{sfFtIn(ft), sfFtIn(ft), sfFtIn(ft)}
		gens := []func() []any{reExprGen, safePatGen, reMtGen}
		n := 1 + g.pick(6)
		fn := ast.RegexpLike
		nArgs := 2 + g.pick(2)
		if g.pick(3) == 0 {
			fn = ast.Regexp
			nArgs = 2
		}
		a0 := any([]any{"col", 0})
		if g.pick(4) == 0 {
			a0 = mkStrConst(reExprs[g.pick(len(reExprs))], ft)
		}
		a1 := mkStrConst(rePatsValid[g.pick(len(rePatsValid))], ft)
		if g.pick(2) == 0 {
			a1 = []any{"col", 1}
		}
		args := []any{a0, a1}
		if nArgs == 3 {
			a2 := mkStrConst(reMatchTypes[g.pick(len(reMatchTypes))], ft)
			if g.pick(2) == 0 {
				a2 = []any{"col", 2}
			}
			args = append(args, a2)
		}
		vg.Add("str6a_regexp_like", "str6abuild", variant(), fn, args, g.mathCtx(),
			cols, g.arRows(gens, n), g.arSel(n))
	}

	// 4. REGEXP_SUBSTR (2..5 args).
	reUtf8Exprs := []string{
		"", "abc", "ABC", "abcb", "a\nb\nc", "123_abc_456", "你好世界abc你好",
		"ſKsSkK", "foo bar baz", "hello\nworld", "aaabbbccc",
	}
	rePosVals := []int64{-1, 0, 1, 2, 3, 5, 20}
	reOccVals := []int64{-2, 0, 1, 2, 3, 10}
	reUtf8Gen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return strD(reUtf8Exprs[g.pick(len(reUtf8Exprs))])
	}
	rePosGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return intD(rePosVals[g.pick(len(rePosVals))])
	}
	reOccGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return intD(reOccVals[g.pick(len(reOccVals))])
	}

	// Deterministic REGEXP_SUBSTR edge cases.
	{
		cols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftInt), sfFtIn(ftInt), sfFtIn(ftStr)}
		rows := [][]any{{strD("abc"), strD("a.*?c|a.*?b"), intD(1), intD(1), strD("c")}}
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("", ftStr), mkStrConst("^$", ftStr), mkIntConst(1)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("", ftStr), mkStrConst("^$", ftStr), mkIntConst(2)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}, []any{"col", 3}, []any{"col", 4}}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("abcb", ftStr), mkStrConst(`a(?:.*c|.*b)`, ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("你好世界", ftStr), mkStrConst(`\p{Han}`, ftStr), mkIntConst(2), mkIntConst(2)}, g.mathCtx(), cols, rows, nil)
		// Const NULLs for each arg position & empty chunk.
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkNullConst(ftStr), mkStrConst("a", ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("abc", ftStr), mkNullConst(ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkNullConst(ftInt)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkIntConst(1), mkNullConst(ftInt)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkIntConst(1), mkIntConst(1), mkNullConst(ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{[]any{"col", 0}, mkStrConst("a", ftStr)}, g.mathCtx(), cols, [][]any{}, nil)
		// Invalid pattern (single-flag safe)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{[]any{"col", 0}, mkStrConst("[", ftStr), mkIntConst(1), mkIntConst(1), mkStrConst("c", ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_substr", "str6abuild", 1, ast.RegexpSubstr,
			[]any{[]any{"col", 0}, mkStrConst("", ftStr)}, g.mathCtx(), cols, rows, nil)
	}

	for i := 0; i < 240; i++ {
		ft := strFts[g.pick(len(strFts))]
		cols := []any{sfFtIn(ft), sfFtIn(ft), sfFtIn(ftInt), sfFtIn(ftInt), sfFtIn(ft)}
		gens := []func() []any{reUtf8Gen, safePatGen, rePosGen, reOccGen, reMtGen}
		n := 1 + g.pick(6)
		nArgs := 2 + g.pick(4) // 2..5
		a0 := any([]any{"col", 0})
		if g.pick(4) == 0 {
			a0 = mkStrConst(reUtf8Exprs[g.pick(len(reUtf8Exprs))], ft)
		}
		a1 := mkStrConst(rePatsValid[g.pick(len(rePatsValid))], ft)
		if g.pick(2) == 0 {
			a1 = []any{"col", 1}
		}
		args := []any{a0, a1}
		if nArgs >= 3 {
			if g.pick(2) == 0 {
				args = append(args, []any{"col", 2})
			} else {
				args = append(args, mkIntConst(rePosVals[g.pick(len(rePosVals))]))
			}
		}
		if nArgs >= 4 {
			if g.pick(2) == 0 {
				args = append(args, []any{"col", 3})
			} else {
				args = append(args, mkIntConst(reOccVals[g.pick(len(reOccVals))]))
			}
		}
		if nArgs == 5 {
			if g.pick(2) == 0 {
				args = append(args, []any{"col", 4})
			} else {
				args = append(args, mkStrConst(reMatchTypes[g.pick(len(reMatchTypes))], ft))
			}
		}
		vg.Add("str6a_regexp_substr", "str6abuild", variant(), ast.RegexpSubstr, args, g.mathCtx(),
			cols, g.arRows(gens, n), g.arSel(n))
	}

	// 5. REGEXP_INSTR (2..6 args; non-empty strings here, empty-string R80 isolated below).
	reNonEmptyExprs := reUtf8Exprs[1:]
	reNonEmptyGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return strD(reNonEmptyExprs[g.pick(len(reNonEmptyExprs))])
	}
	reRetOpts := []int64{-1, 0, 1, 2}
	reRetOptGen := func() []any {
		if g.pick(6) == 0 {
			return nullD
		}
		return intD(reRetOpts[g.pick(len(reRetOpts))])
	}

	// Deterministic REGEXP_INSTR edge cases.
	{
		cols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftInt), sfFtIn(ftInt), sfFtIn(ftInt), sfFtIn(ftStr)}
		rows := [][]any{{strD("你好abc世界"), strD("abc"), intD(2), intD(1), intD(1), strD("c")}}
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}, []any{"col", 3}, []any{"col", 4}, []any{"col", 5}}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("你好abc世界", ftStr), mkStrConst("abc", ftStr), mkIntConst(2), mkIntConst(1), mkIntConst(0)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("你好abc世界", ftStr), mkStrConst("abc", ftStr), mkIntConst(2), mkIntConst(1), mkIntConst(1)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkIntConst(1), mkIntConst(1), mkIntConst(2)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("abc", ftStr), mkStrConst(`a.*?c|a.*?b`, ftStr), mkIntConst(1), mkIntConst(1), mkIntConst(1)}, g.mathCtx(), cols, rows, nil)
		// Const NULLs for each arg position & empty chunk.
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkNullConst(ftStr), mkStrConst("a", ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("abc", ftStr), mkNullConst(ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkNullConst(ftInt)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkIntConst(1), mkNullConst(ftInt)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkIntConst(1), mkIntConst(1), mkNullConst(ftInt)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{mkStrConst("abc", ftStr), mkStrConst("a", ftStr), mkIntConst(1), mkIntConst(1), mkIntConst(0), mkNullConst(ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{[]any{"col", 0}, mkStrConst("a", ftStr)}, g.mathCtx(), cols, [][]any{}, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{[]any{"col", 0}, mkStrConst("[", ftStr), mkIntConst(1), mkIntConst(1), mkIntConst(0), mkStrConst("c", ftStr)}, g.mathCtx(), cols, rows, nil)
		vg.Add("str6a_regexp_instr", "str6abuild", 1, ast.RegexpInStr,
			[]any{[]any{"col", 0}, mkStrConst("", ftStr)}, g.mathCtx(), cols, rows, nil)
	}

	for i := 0; i < 240; i++ {
		ft := strFts[g.pick(len(strFts))]
		cols := []any{sfFtIn(ft), sfFtIn(ft), sfFtIn(ftInt), sfFtIn(ftInt), sfFtIn(ftInt), sfFtIn(ft)}
		gens := []func() []any{reNonEmptyGen, safePatGen, rePosGen, reOccGen, reRetOptGen, reMtGen}
		n := 1 + g.pick(6)
		nArgs := 2 + g.pick(5) // 2..6
		a0 := any([]any{"col", 0})
		if g.pick(4) == 0 {
			a0 = mkStrConst(reNonEmptyExprs[g.pick(len(reNonEmptyExprs))], ft)
		}
		a1 := mkStrConst(rePatsValid[g.pick(len(rePatsValid))], ft)
		if g.pick(2) == 0 {
			a1 = []any{"col", 1}
		}
		args := []any{a0, a1}
		if nArgs >= 3 {
			if g.pick(2) == 0 {
				args = append(args, []any{"col", 2})
			} else {
				args = append(args, mkIntConst(rePosVals[g.pick(len(rePosVals))]))
			}
		}
		if nArgs >= 4 {
			if g.pick(2) == 0 {
				args = append(args, []any{"col", 3})
			} else {
				args = append(args, mkIntConst(reOccVals[g.pick(len(reOccVals))]))
			}
		}
		if nArgs >= 5 {
			if g.pick(2) == 0 {
				args = append(args, []any{"col", 4})
			} else {
				args = append(args, mkIntConst(reRetOpts[g.pick(len(reRetOpts))]))
			}
		}
		if nArgs == 6 {
			if g.pick(2) == 0 {
				args = append(args, []any{"col", 5})
			} else {
				args = append(args, mkStrConst(reMatchTypes[g.pick(len(reMatchTypes))], ft))
			}
		}
		vg.Add("str6a_regexp_instr", "str6abuild", variant(), ast.RegexpInStr, args, g.mathCtx(),
			cols, g.arRows(gens, n), g.arSel(n))
	}

	// 6. Directed R80 (#1136) vectors: REGEXP_INSTR on empty string "" with pos=1 (Go vec bug)
	// and pos=2 (Go row precedence bug), isolated under src "str6a_regexp_instr_r80".
	{
		cols := []any{sfFtIn(ftStr), sfFtIn(ftInt)}
		r80RowPos1 := [][]any{{strD(""), intD(1)}}
		r80RowPos2 := [][]any{{strD(""), intD(2)}}
		vg.Add("str6a_regexp_instr_r80", "str6abuild", 1, ast.RegexpInStr,
			[]any{[]any{"col", 0}, mkStrConst("^$", ftStr), []any{"col", 1}}, g.mathCtx(), cols, r80RowPos1, nil)
		vg.Add("str6a_regexp_instr_r80", "str6abuild", 1, ast.RegexpInStr,
			[]any{[]any{"col", 0}, mkStrConst("^$", ftStr)}, g.mathCtx(), cols, r80RowPos1, nil)
		vg.Add("str6a_regexp_instr_r80", "str6abuild", 1, ast.RegexpInStr,
			[]any{[]any{"col", 0}, mkStrConst("^$", ftStr), []any{"col", 1}}, g.mathCtx(), cols, r80RowPos2, nil)
	}

	// 7. Clone coverage (op "mathclone", src "str6aclone") for all 4 STR6a signatures,
	// exercising BuiltinFuncCache across cloned signatures (P1-4).
	{
		cols := []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftInt)}
		rows := [][]any{
			{strD("AbC"), strD("a%c"), intD(1)},
			{strD("xyz"), strD("x.z"), intD(1)},
			{nullD, strD("a"), intD(1)},
		}
		steps := []int{0, 1, 0, 1}
		for i := 0; i < 6; i++ {
			vg.Add("str6aclone", "mathclone", g.pick(2), ast.Ilike,
				[]any{[]any{"col", 0}, mkStrConst("a%c", ftStr), mkIntConst('\\')}, g.mathCtx(), cols, rows, nil, steps)
			vg.Add("str6aclone", "mathclone", g.pick(2), ast.Regexp,
				[]any{[]any{"col", 0}, mkStrConst("a.c", ftStr)}, g.mathCtx(), cols, rows, nil, steps)
			vg.Add("str6aclone", "mathclone", g.pick(2), ast.RegexpLike,
				[]any{[]any{"col", 0}, mkStrConst("a.c", ftStr), mkStrConst("i", ftStr)}, g.mathCtx(), cols, rows, nil, steps)
			vg.Add("str6aclone", "mathclone", g.pick(2), ast.RegexpSubstr,
				[]any{[]any{"col", 0}, mkStrConst("a.c", ftStr), mkIntConst(1), mkIntConst(1), mkStrConst("i", ftStr)}, g.mathCtx(), cols, rows, nil, steps)
			vg.Add("str6aclone", "mathclone", g.pick(2), ast.RegexpInStr,
				[]any{[]any{"col", 0}, mkStrConst("a.c", ftStr), mkIntConst(1), mkIntConst(1), mkIntConst(0), mkStrConst("i", ftStr)}, g.mathCtx(), cols, rows, nil, steps)
		}
	}
}

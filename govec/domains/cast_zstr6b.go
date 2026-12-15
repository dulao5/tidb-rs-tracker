package domains

// Domain "cast", STR6b string functions (D08.6 close-out, appended at the end; earlier records unchanged):
// REGEXP_REPLACE (builtin_regexp.go, 16 Go funcs).
//   - "str6bbuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold, then EvalExpr with vectorization off and on), with new-collations pinned on.
//   - source "str6bclone" (op "mathclone"): builtinRegexpReplaceFuncSig cloned and evaluated (both
//     memorized regexp cache and instCache).

import (
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
)

func str6bGoFuncs() []string {
	const rg = "pkg/expression/builtin_regexp.go:"
	return []string{
		rg + "regexpReplaceFunctionClass.getFunction",
		rg + "Instruction.getCaptureGroupStr",
		rg + "builtinRegexpReplaceFuncSig.copyReplacement",
		rg + "builtinRegexpReplaceFuncSig.vectorized",
		rg + "builtinRegexpReplaceFuncSig.replaceAllMatchedBinStr",
		rg + "builtinRegexpReplaceFuncSig.replaceOneMatchedBinStr",
		rg + "builtinRegexpReplaceFuncSig.replaceAllMatchedStr",
		rg + "builtinRegexpReplaceFuncSig.replaceOneMatchedStr",
		rg + "builtinRegexpReplaceFuncSig.getReplacedBinStr",
		rg + "builtinRegexpReplaceFuncSig.getReplacedStr",
		rg + "getInstructions",
		rg + "builtinRegexpReplaceFuncSig.canInstructionsMemorized",
		rg + "builtinRegexpReplaceFuncSig.getInstructions",
		rg + "builtinRegexpReplaceFuncSig.evalString",
		rg + "builtinRegexpReplaceFuncSig.vecEvalString",
	}
}

func str6bCloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_regexp.go:builtinRegexpReplaceFuncSig.Clone",
	}
}

func init() {
	castCoverage["str6bbuild"] = vec.Coverage{Min: 300, GoFuncs: str6bGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, str6bCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecStr6b(op string, p []json.RawMessage) any {
	if op != "str6bbuild" {
		return nil
	}
	prev := collate.NewCollationEnabled()
	collate.SetNewCollationEnabledForTest(true)
	defer collate.SetNewCollationEnabledForTest(prev)
	return castExecD085("arbuild", p)
}

func castGenerateStr6b(vg *vec.Gen, g *castGen) {
	variant := func() int { return g.pick(3) }

	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)

	ftStrCI := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrCI.SetCharset(charset.CharsetUTF8MB4)
	ftStrCI.SetCollate("utf8mb4_general_ci")

	ftStr0900 := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr0900.SetCharset(charset.CharsetUTF8MB4)
	ftStr0900.SetCollate("utf8mb4_0900_ai_ci")

	ftStrLatin := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrLatin.SetCharset(charset.CharsetLatin1)
	ftStrLatin.SetCollate(charset.CollationLatin1)

	ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
	ftBin.SetCharset(charset.CharsetBin)
	ftBin.SetCollate(charset.CollationBin)

	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)

	strD := func(s string) []any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	intD := func(v int64) []any { return []any{types.KindInt64, v} }
	nullD := []any{types.KindNull}

	cStr := func(s string, ft *types.FieldType) any {
		return []any{"const", []any{types.KindString, vec.GoString(s), ft.GetCollate()}, sfFtIn(ft)}
	}
	cInt := func(v int64) any {
		return []any{"const", intD(v), sfFtIn(ftInt)}
	}
	cNull := func(ft *types.FieldType) any {
		return []any{"const", nullD, sfFtIn(ft)}
	}
	colArg := func(idx int) any { return []any{"col", idx} }

	colsOf := func(fts ...*types.FieldType) []any {
		out := make([]any, len(fts))
		for i, ft := range fts {
			out[i] = sfFtIn(ft)
		}
		return out
	}

	emit := func(src string, v int, args []any, cols []any, rows [][]any) {
		vg.Add(src, "str6bbuild", v, ast.RegexpReplace, args, g.mathCtx(), cols, rows, nil)
	}

	dummyCols := colsOf(ftStr)
	dummyRows := [][]any{{strD("abc")}}

	// ------------------------------------------------------------------ 1. Build & eval errors
	// Arity errors (0, 1, 2, 7 args) + binary collation rejection
	emit("str6b_err", 0, []any{}, dummyCols, dummyRows)
	emit("str6b_err", 0, []any{cStr("abc", ftStr)}, dummyCols, dummyRows)
	emit("str6b_err", 0, []any{cStr("abc", ftStr), cStr("a", ftStr)}, dummyCols, dummyRows)
	emit("str6b_err", 0, []any{
		cStr("abc", ftStr), cStr("a", ftStr), cStr("b", ftStr),
		cInt(1), cInt(0), cStr("c", ftStr), cStr("extra", ftStr),
	}, dummyCols, dummyRows)
	// Binary charset + binary collation rejected at build time
	emit("str6b_err", 0, []any{cStr("abc", ftBin), cStr("a", ftBin), cStr("b", ftBin)}, dummyCols, dummyRows)
	emit("str6b_err", 1, []any{colArg(0), cStr("a", ftBin), cStr("b", ftBin)},
		colsOf(ftBin), [][]any{{strD("abc")}})

	// Invalid regex syntax (0 or 1 active flag to stay deterministic across Go map order)
	for _, tc := range []struct {
		pat string
		mt  string
	}{
		{"[unclosed", ""},
		{"(abc", "i"},
		{"*bad", "c"},
		{"\\p{NoSuchClass}", "m"},
		{"(?x)abc", "s"},
		{"", ""},
		{"a", "x"},
		{"a", "iq"},
		{"a", "日"},
	} {
		args := []any{colArg(0), cStr(tc.pat, ftStr), cStr("X", ftStr)}
		if tc.mt != "" {
			args = append(args, cInt(1), cInt(0), cStr(tc.mt, ftStr))
		}
		emit("str6b_err", 0, args, colsOf(ftStr), [][]any{{strD("abc")}, {nullD}})
		// Non-const pattern column
		args2 := []any{colArg(0), colArg(1), cStr("X", ftStr)}
		if tc.mt != "" {
			args2 = append(args2, cInt(1), cInt(0), cStr(tc.mt, ftStr))
		}
		emit("str6b_err", 0, args2, colsOf(ftStr, ftStr), [][]any{{strD("abc"), strD(tc.pat)}})
	}

	// Out-of-range position (<= 0, > byte len, empty string with pos != 1)
	for _, tc := range []struct {
		s   string
		pos int64
	}{
		{"abc", 0},
		{"abc", -1},
		{"abc", 4},
		{"abc", -9223372036854775808},
		{"abc", 9223372036854775807},
		{"", 0},
		{"", 2},
		{"日本", 7}, // 2 runes, 6 bytes -> > 6 errors
	} {
		emit("str6b_err", 0,
			[]any{colArg(0), cStr("a", ftStr), cStr("X", ftStr), cInt(tc.pos)},
			colsOf(ftStr), [][]any{{strD(tc.s)}})
	}

	// Substitution number out of range (\1 with 0 groups, \2 with 1 group, \9) - occurrence=0 and occurrence=1
	for _, tc := range []struct {
		pat  string
		repl string
		occ  int64
	}{
		{"abc", `\1`, 0},
		{"(a)b", `\2`, 0},
		{"(a)(b)", `\9`, 1},
		{"(a)b", `[\1-\2]`, 1},
	} {
		emit("str6b_err", 0,
			[]any{colArg(0), cStr(tc.pat, ftStr), cStr(tc.repl, ftStr), cInt(1), cInt(tc.occ)},
			colsOf(ftStr), [][]any{{strD("ab abc")}})
	}

	// ------------------------------------------------------------------ 2. Ruling R82 (#1141) directed cases
	// Unmatched optional/alternation capture group: Go panics with slice bounds out of range [:-1];
	// tidb-rs returns ErrRegexp(1139) matching TiKV impl_regexp.rs:402-409.
	emit("str6b_r82", 0,
		[]any{colArg(0), cStr("(a)?(b)", ftStr), cStr(`\1`, ftStr)},
		colsOf(ftStr), [][]any{{strD("b")}, {strD("ab")}, {nullD}})
	emit("str6b_r82", 0,
		[]any{colArg(0), cStr("(a)|(b)", ftStr), cStr(`\1-\2`, ftStr)},
		colsOf(ftStr), [][]any{{strD("b")}})
	emit("str6b_r82", 0,
		[]any{colArg(0), cStr("(x)?(y)", ftStr), cStr(`\1`, ftStr), cInt(1), cInt(1)},
		colsOf(ftStr), [][]any{{strD("yy")}})

	// ------------------------------------------------------------------ 3. Comprehensive valid cases
	// Const-null early return on each of the 6 positions
	emit("str6b_replace", 0, []any{cNull(ftStr), cStr("a", ftStr), cStr("b", ftStr)}, dummyCols, dummyRows)
	emit("str6b_replace", 0, []any{colArg(0), cNull(ftStr), cStr("b", ftStr)}, colsOf(ftStr), [][]any{{strD("a")}, {strD("b")}})
	emit("str6b_replace", 0, []any{colArg(0), cStr("a", ftStr), cNull(ftStr)}, colsOf(ftStr), [][]any{{strD("a")}, {strD("b")}})
	emit("str6b_replace", 0, []any{colArg(0), cStr("a", ftStr), cStr("b", ftStr), cNull(ftInt)}, colsOf(ftStr), [][]any{{strD("a")}, {strD("b")}})
	emit("str6b_replace", 0, []any{colArg(0), cStr("a", ftStr), cStr("b", ftStr), cInt(1), cNull(ftInt)}, colsOf(ftStr), [][]any{{strD("a")}, {strD("b")}})
	emit("str6b_replace", 0, []any{colArg(0), cStr("a", ftStr), cStr("b", ftStr), cInt(1), cInt(0), cNull(ftStr)}, colsOf(ftStr), [][]any{{strD("a")}, {strD("b")}})

	// Empty chunk (0 rows) and all-NULL chunk
	emit("str6b_replace", 0, []any{colArg(0), cStr("a", ftStr), cStr("b", ftStr)}, colsOf(ftStr), [][]any{})
	emit("str6b_replace", 0, []any{colArg(0), cStr("a", ftStr), cStr("b", ftStr)}, colsOf(ftStr), [][]any{{nullD}, {nullD}})

	// Backslash escapes, capture groups, trailing backslash, empty replacement, UTF-8 multi-byte pos > runeCount && <= byteLen
	fixedCases := []struct {
		expr string
		pat  string
		repl string
		pos  int64
		occ  int64
		mt   string
		ft   *types.FieldType
	}{
		{"abc def ghi", "[a-z]+", "X", 1, 0, "", ftStr},
		{"abc def ghi", "[a-z]+", "X", 1, 1, "", ftStr},
		{"abc def ghi", "[a-z]+", "X", 1, 2, "", ftStr},
		{"abc def ghi", "[a-z]+", "X", 1, 5, "", ftStr},
		{"abc def ghi", "[a-z]+", "X", 1, -3, "", ftStr},
		{"abc def ghi", "[a-z]+", "X", 1, 9223372036854775807, "", ftStr},
		{"abc def ghi", "[a-z]+", "X", 5, 0, "", ftStr},
		{"abc def ghi", "[a-z]+", "X", 5, 1, "", ftStr},
		{"abc def ghi", "([a-z]+)", `[\1:\0]`, 1, 0, "", ftStr},
		{"a1 b2 c3", "([a-z])([0-9])", `\2\1`, 1, 0, "", ftStr},
		{"a1 b2 c3", "([a-z])([0-9])", `\2\1`, 1, 2, "", ftStr},
		{"abc", "b", `\\1\a\`, 1, 0, "", ftStr},
		{"abc", "b", `\`, 1, 0, "", ftStr},
		{"abc", "b", "", 1, 0, "", ftStr},
		{"", "^$", "EMPTY", 1, 0, "", ftStr},
		{"", "^$", "EMPTY", 1, 1, "", ftStr},
		{"café 日本語 123", "[\\p{Han}]+", "<CJK:\\0>", 1, 0, "", ftStr},
		{"café 日本語 123", "日", "X", 5, 0, "", ftStr},
		{"日本", "日", "X", 3, 0, "", ftStr}, // pos=3 > runeCount(2) -> checkOutRangePos(6, 3) returns 1139 Index out of bounds
		{"AbC aBc", "abc", "Z", 1, 0, "", ftStr},
		{"AbC aBc", "abc", "Z", 1, 0, "", ftStrCI},
		{"AbC aBc", "abc", "Z", 1, 0, "", ftStr0900},
		{"AbC aBc", "abc", "Z", 1, 0, "i", ftStr},
		{"AbC aBc", "abc", "Z", 1, 0, "c", ftStrCI},
		{"AbC aBc", "abc", "Z", 1, 0, "ic", ftStrCI},
		{"AbC aBc", "abc", "Z", 1, 0, "ci", ftStr},
		{"a\nb\nc", "^b", "B", 1, 0, "m", ftStr},
		{"a\nb\nc", "^b", "B", 1, 0, "", ftStr},
		{"a\nb", "a.b", "X", 1, 0, "s", ftStr},
		{"a\nb", "a.b", "X", 1, 0, "", ftStr},
		{"a\nB", "a.b", "X", 1, 0, "is", ftStr},
		{"abc123日本語", `\w+`, "W", 1, 0, "", ftStr},
		{"abc\xffdef", "def", "DEF", 1, 0, "", ftStr},
		{"abc\xffdef", "\xff", "X", 1, 0, "", ftStr},
		{"aaa", "a*", "X", 1, 0, "", ftStr}, // zero-width matches
		{"aaa", "a*", "X", 1, 2, "", ftStr},
		{"hello", "l", "L", 1, 0, "", ftStrLatin},
	}

	for _, tc := range fixedCases {
		if tc.pos == 1 && tc.occ == 0 && tc.mt == "" {
			emit("str6b_replace", variant(),
				[]any{cStr(tc.expr, tc.ft), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft)},
				dummyCols, dummyRows)
			emit("str6b_replace", 0,
				[]any{colArg(0), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft)},
				colsOf(tc.ft), [][]any{{strD(tc.expr)}, {nullD}})
		} else if tc.occ == 0 && tc.mt == "" {
			emit("str6b_replace", variant(),
				[]any{cStr(tc.expr, tc.ft), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft), cInt(tc.pos)},
				dummyCols, dummyRows)
			emit("str6b_replace", 0,
				[]any{colArg(0), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft), cInt(tc.pos)},
				colsOf(tc.ft), [][]any{{strD(tc.expr)}, {nullD}})
		} else if tc.mt == "" {
			emit("str6b_replace", variant(),
				[]any{cStr(tc.expr, tc.ft), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft), cInt(tc.pos), cInt(tc.occ)},
				dummyCols, dummyRows)
			emit("str6b_replace", 0,
				[]any{colArg(0), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft), cInt(tc.pos), cInt(tc.occ)},
				colsOf(tc.ft), [][]any{{strD(tc.expr)}, {nullD}})
		} else {
			emit("str6b_replace", variant(),
				[]any{cStr(tc.expr, tc.ft), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft), cInt(tc.pos), cInt(tc.occ), cStr(tc.mt, tc.ft)},
				dummyCols, dummyRows)
			emit("str6b_replace", 0,
				[]any{colArg(0), cStr(tc.pat, tc.ft), cStr(tc.repl, tc.ft), cInt(tc.pos), cInt(tc.occ), cStr(tc.mt, tc.ft)},
				colsOf(tc.ft), [][]any{{strD(tc.expr)}, {nullD}})
		}
	}

	// Non-const columns for repl, pat, pos, occ, match_type (unmemorized regexp + unmemorized instructions)
	emit("str6b_replace", 0,
		[]any{colArg(0), colArg(1), colArg(2)},
		colsOf(ftStr, ftStr, ftStr),
		[][]any{
			{strD("foo bar"), strD("([a-z]+)"), strD(`<\1>`)},
			{strD("123-456"), strD("[0-9]+"), strD(`#\0`)},
			{strD("AbC"), strD("abc"), strD("Z")},
			{nullD, strD("a"), strD("b")},
			{strD("a"), nullD, strD("b")},
			{strD("a"), strD("a"), nullD},
		})

	emit("str6b_replace", 0,
		[]any{colArg(0), colArg(1), colArg(2), colArg(3), colArg(4), colArg(5)},
		colsOf(ftStr, ftStr, ftStr, ftInt, ftInt, ftStr),
		[][]any{
			{strD("AbC aBc"), strD("abc"), strD("X"), intD(1), intD(0), strD("i")},
			{strD("AbC aBc"), strD("abc"), strD("X"), intD(1), intD(2), strD("i")},
			{strD("AbC aBc"), strD("abc"), strD("X"), intD(2), intD(1), strD("i")},
			{strD("a\nb"), strD("a.b"), strD(`[\0]`), intD(1), intD(0), strD("s")},
			{strD("a\nb"), strD("^b"), strD("B"), intD(1), intD(-1), strD("m")},
			{strD("a"), strD("a"), strD("b"), nullD, intD(0), strD("")},
			{strD("a"), strD("a"), strD("b"), intD(1), nullD, strD("")},
			{strD("a"), strD("a"), strD("b"), intD(1), intD(0), nullD},
		})

	// Randomized multi-row coverage across collations, arg counts, and memoization combinations (240 records)
	exprPool := []string{"", "a", "abc", "AbC aBc", "abc123def456", "café 日本語 123", "a\nb\nc", "foo_bar-baz", "aaa", "hello world hello"}
	patPool := []string{"a", "[a-z]+", "([a-z]+)([0-9]+)", "abc", "^b", "a.b", `\w+`, `\d+`, "[\\p{Han}]+", "l+"}
	replPool := []string{"X", "", `\0`, `[\0]`, `\\`, `\a`, `trail\`, "日本語", "A_B"}
	mtPool := []string{"", "c", "i", "m", "s", "ic", "ci", "im", "is", "ms"}
	fts := []*types.FieldType{ftStr, ftStrCI, ftStr0900, ftStrLatin}

	for r := 0; r < 240; r++ {
		ft := fts[g.pick(len(fts))]
		nArgs := 3 + g.pick(4) // 3..6
		patConst := g.pick(2) == 0
		replConst := g.pick(2) == 0
		mtConst := g.pick(2) == 0

		pat := patPool[g.pick(len(patPool))]
		repl := replPool[g.pick(len(replPool))]
		if pat == "([a-z]+)([0-9]+)" && g.pick(2) == 0 {
			repl = `\2-\1(\0)`
		}
		mt := mtPool[g.pick(len(mtPool))]
		occ := []int64{0, 1, 2, 3, -1}[g.pick(5)]

		colList := []*types.FieldType{ft}
		args := []any{colArg(0)}
		patColIdx, replColIdx, mtColIdx := -1, -1, -1
		if patConst {
			args = append(args, cStr(pat, ft))
		} else {
			patColIdx = len(colList)
			colList = append(colList, ft)
			args = append(args, colArg(patColIdx))
		}
		if replConst {
			args = append(args, cStr(repl, ft))
		} else {
			replColIdx = len(colList)
			colList = append(colList, ft)
			args = append(args, colArg(replColIdx))
		}
		if nArgs >= 4 {
			args = append(args, cInt(1))
		}
		if nArgs >= 5 {
			args = append(args, cInt(occ))
		}
		if nArgs == 6 {
			if mtConst {
				args = append(args, cStr(mt, ft))
			} else {
				mtColIdx = len(colList)
				colList = append(colList, ft)
				args = append(args, colArg(mtColIdx))
			}
		}

		nRows := 1 + g.pick(4)
		rows := make([][]any, nRows)
		for rowIdx := 0; rowIdx < nRows; rowIdx++ {
			row := make([]any, len(colList))
			if g.pick(7) == 0 {
				row[0] = nullD
			} else {
				row[0] = strD(exprPool[g.pick(len(exprPool))])
			}
			if patColIdx >= 0 {
				if g.pick(7) == 0 {
					row[patColIdx] = nullD
				} else {
					row[patColIdx] = strD(pat)
				}
			}
			if replColIdx >= 0 {
				if g.pick(7) == 0 {
					row[replColIdx] = nullD
				} else {
					row[replColIdx] = strD(repl)
				}
			}
			if mtColIdx >= 0 {
				if g.pick(7) == 0 {
					row[mtColIdx] = nullD
				} else {
					row[mtColIdx] = strD(mt)
				}
			}
			rows[rowIdx] = row
		}
		emit("str6b_replace", 0, args, colsOf(colList...), rows)
	}

	// ------------------------------------------------------------------ 4. Clone isolation ("str6bclone")
	// Exercises builtinRegexpReplaceFuncSig.Clone (resets both regexp cache and instCache).
	steps := []int{0, 1, 0, 1}
	for i := 0; i < 10; i++ {
		ft := fts[i%len(fts)]
		pat := patPool[i%len(patPool)]
		repl := replPool[i%len(replPool)]
		if pat == "([a-z]+)([0-9]+)" {
			repl = `\2:\1`
		}
		mt := mtPool[i%len(mtPool)]
		var args []any
		if i%2 == 0 {
			args = []any{colArg(0), cStr(pat, ft), cStr(repl, ft)}
		} else {
			args = []any{colArg(0), cStr(pat, ft), cStr(repl, ft), cInt(1), cInt(int64(i % 3)), cStr(mt, ft)}
		}
		rows := [][]any{
			{strD(exprPool[i%len(exprPool)])},
			{strD(exprPool[(i+3)%len(exprPool)])},
			{nullD},
		}
		vg.Add("str6bclone", "mathclone", g.pick(2), ast.RegexpReplace, args, g.mathCtx(), colsOf(ft), rows, nil, steps)
	}
}

package domains

// Domain "cast", STR5b string functions (D08.6, appended at the end; earlier records unchanged):
// INSERT (binary + UTF8), EXPORT_SET (3/4/5-arg + exportSet), MAKE_SET (+ getFlen), STRCMP,
// TRANSLATE (binary + UTF8 + buildTranslateMap4{Binary,UTF8}), CONVERT (+ vecEvalStringConvertBinary),
// LOAD_FILE (54 Go functions across builtin_string.go and builtin_string_vec.go), plus
// builtinStringIsNullSig.{vecEvalInt,vectorized} (2 functions in builtin_string_vec.go whose
// evalInt/Clone are already covered in cast_d082c.go).
//   - "str5bbuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold, then EvalExpr with vectorization off and on).
//   - source "str5bclone" (op "mathclone"): all 12 STR5b signatures cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"
	"math"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
)

func str5bGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const sv = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "insertFunctionClass.getFunction",
		sg + "builtinInsertSig.evalString",
		sv + "builtinInsertSig.vectorized",
		sv + "builtinInsertSig.vecEvalString",
		sg + "builtinInsertUTF8Sig.evalString",
		sv + "builtinInsertUTF8Sig.vectorized",
		sv + "builtinInsertUTF8Sig.vecEvalString",
		sg + "exportSetFunctionClass.getFunction",
		sg + "exportSet",
		sg + "builtinExportSet3ArgSig.evalString",
		sv + "builtinExportSet3ArgSig.vectorized",
		sv + "builtinExportSet3ArgSig.vecEvalString",
		sg + "builtinExportSet4ArgSig.evalString",
		sv + "builtinExportSet4ArgSig.vectorized",
		sv + "builtinExportSet4ArgSig.vecEvalString",
		sg + "builtinExportSet5ArgSig.evalString",
		sv + "builtinExportSet5ArgSig.vectorized",
		sv + "builtinExportSet5ArgSig.vecEvalString",
		sg + "makeSetFunctionClass.getFlen",
		sg + "makeSetFunctionClass.getFunction",
		sg + "builtinMakeSetSig.evalString",
		sv + "builtinMakeSetSig.vectorized",
		sv + "builtinMakeSetSig.vecEvalString",
		sg + "strcmpFunctionClass.getFunction",
		sg + "builtinStrcmpSig.evalInt",
		sv + "builtinStrcmpSig.vectorized",
		sv + "builtinStrcmpSig.vecEvalInt",
		sg + "translateFunctionClass.getFunction",
		sg + "buildTranslateMap4Binary",
		sg + "buildTranslateMap4UTF8",
		sg + "builtinTranslateBinarySig.evalString",
		sv + "builtinTranslateBinarySig.vectorized",
		sv + "builtinTranslateBinarySig.vecEvalString",
		sg + "builtinTranslateUTF8Sig.evalString",
		sv + "builtinTranslateUTF8Sig.vectorized",
		sv + "builtinTranslateUTF8Sig.vecEvalString",
		sg + "convertFunctionClass.getFunction",
		sg + "builtinConvertSig.evalString",
		sv + "builtinConvertSig.vectorized",
		sv + "builtinConvertSig.vecEvalString",
		sv + "vecEvalStringConvertBinary",
		sg + "loadFileFunctionClass.getFunction",
		sg + "builtinLoadFileSig.evalString",
		sv + "builtinStringIsNullSig.vectorized",
		sv + "builtinStringIsNullSig.vecEvalInt",
	}
}

func str5bCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinInsertSig.Clone",
		sg + "builtinInsertUTF8Sig.Clone",
		sg + "builtinExportSet3ArgSig.Clone",
		sg + "builtinExportSet4ArgSig.Clone",
		sg + "builtinExportSet5ArgSig.Clone",
		sg + "builtinMakeSetSig.Clone",
		sg + "builtinStrcmpSig.Clone",
		sg + "builtinTranslateBinarySig.Clone",
		sg + "builtinTranslateUTF8Sig.Clone",
		sg + "builtinConvertSig.Clone",
		sg + "builtinLoadFileSig.Clone",
	}
}

func init() {
	castCoverage["str5bbuild"] = vec.Coverage{Min: 1200, GoFuncs: str5bGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, str5bCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecStr5b(op string, p []json.RawMessage) any {
	if op != "str5bbuild" {
		return nil
	}
	// Pin new-collations ON (matching production TiDB and Rust `govec_cast` `"str5bbuild"`):
	// STRCMP exercises real collators (utf8mb4_general_ci, utf8mb4_unicode_ci, utf8mb4_0900_ai_ci,
	// gbk_bin, etc.) and CONVERT(... USING gbk) uses the deterministic `gbk_chinese_ci` default
	// regardless of whether earlier domains (e.g., aggdesc) toggled SetNewCollationEnabledForTest.
	prev := collate.NewCollationEnabled()
	collate.SetNewCollationEnabledForTest(true)
	defer collate.SetNewCollationEnabledForTest(prev)
	return castExecD085("arbuild", p)
}

func castGenerateStr5b(vg *vec.Gen, g *castGen) {
	variant := func() int { return g.pick(3) }

	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)
	ftStrCi := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrCi.SetCharset(charset.CharsetUTF8MB4)
	ftStrCi.SetCollate("utf8mb4_general_ci")
	ftStrUni := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrUni.SetCharset(charset.CharsetUTF8MB4)
	ftStrUni.SetCollate("utf8mb4_unicode_ci")
	ftStr0900 := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr0900.SetCharset(charset.CharsetUTF8MB4)
	ftStr0900.SetCollate("utf8mb4_0900_ai_ci")
	ftGbk := castFt(mysql.TypeVarString, 0, 64, 0)
	ftGbk.SetCharset(charset.CharsetGBK)
	ftGbk.SetCollate(charset.CollationGBKBin)
	ftAscii := castFt(mysql.TypeVarString, 0, 64, 0)
	ftAscii.SetCharset(charset.CharsetASCII)
	ftAscii.SetCollate(charset.CollationASCII)
	ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
	ftBin.SetCharset(charset.CharsetBin)
	ftBin.SetCollate(charset.CollationBin)
	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)
	ftUint := castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)

	strD := func(s string) []any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	binD := func(s string) []any { return []any{types.KindBytes, hex.EncodeToString([]byte(s))} }
	intD := func(v int64) []any { return []any{types.KindInt64, v} }
	uintD := func(v uint64) []any { return []any{types.KindUint64, v} }
	nullD := []any{types.KindNull}

	dummyCols := []any{sfFtIn(ftStr), sfFtIn(ftInt), sfFtIn(ftStr)}
	dummyRows := [][]any{{strD("abc"), intD(2), strD("x")}}

	// 1. Wrong argument counts for all 7 STR5b function classes.
	wrongArgCounts := []struct {
		name   string
		counts []int
	}{
		{ast.InsertFunc, []int{0, 1, 3, 5}},
		{ast.ExportSet, []int{0, 1, 2, 6}},
		{ast.MakeSet, []int{0, 1}},
		{ast.Strcmp, []int{0, 1, 3}},
		{ast.Translate, []int{0, 1, 2, 4}},
		{ast.Convert, []int{0, 1, 3}},
		{ast.LoadFile, []int{0, 2}},
	}
	for _, tc := range wrongArgCounts {
		for _, argc := range tc.counts {
			args := make([]any, argc)
			for k := range args {
				args[k] = []any{"col", k % 3}
			}
			vg.Add("str5b_err", "str5bbuild", variant(), tc.name, args, g.mathCtx(), dummyCols, dummyRows, nil)
		}
	}

	// 2. INSERT (250 records across binary + UTF-8, pos/len edges, max_allowed_packet warning/strict, invalid UTF-8).
	insPosVals := []int64{-5, -1, 0, 1, 2, 3, 5, 10, 100}
	insLenVals := []int64{-5, -1, 0, 1, 2, 4, 10, 100}
	for i := 0; i < 250; i++ {
		ft0, gen0 := g.str5aStrCol(i % 2)
		ft1, gen1 := g.str5aIntCol(false, insPosVals)
		ft2, gen2 := g.str5aIntCol(false, insLenVals)
		ft3, gen3 := g.str5aStrCol((i + 1) % 3)
		ctx := g.mathCtx()
		switch i % 4 {
		case 0:
			ctx[2] = uint64(16)
			ctx[0] = uint16(types.FlagTruncateAsWarning)
		case 1:
			ctx[2] = uint64(16)
			ctx[0] = uint16(0)
		default:
			ctx[2] = uint64(67108864)
			ctx[0] = uint16(types.FlagTruncateAsWarning)
		}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0, gen1, gen2, gen3}, n)
		var a0, a1, a2, a3 any = []any{"col", 0}, []any{"col", 1}, []any{"col", 2}, []any{"col", 3}
		if g.pick(5) == 0 {
			a0 = []any{"const", gen0(), sfFtIn(ft0)}
		}
		if g.pick(5) == 0 {
			a3 = []any{"const", gen3(), sfFtIn(ft3)}
		}
		vg.Add("str5b_insert", "str5bbuild", variant(), ast.InsertFunc, []any{a0, a1, a2, a3}, ctx,
			[]any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2), sfFtIn(ft3)}, rows, g.arSel(n))
	}

	// 3. EXPORT_SET (240 records covering 3/4/5 args; non-negative bits for exact Go parity, plus
	// directed bit-63 records pinned by ruling R78 / #1130).
	posBits := []int64{0, 1, 2, 5, 6, 42, 255, 1 << 31, math.MaxInt64}
	nbitsVals := []int64{-5, -1, 0, 1, 4, 8, 63, 64, 65, 100}
	esTokens := []string{"", "Y", "N", "1", "0", "on", "off", "中", ",", "|"}
	genTok := func(ft *types.FieldType) func() []any {
		return func() []any {
			if g.pick(7) == 0 {
				return nullD
			}
			s := esTokens[g.pick(len(esTokens))]
			if ft.GetCharset() == charset.CharsetBin {
				return binD(s)
			}
			return []any{types.KindString, vec.GoString(s), ft.GetCollate()}
		}
	}
	for i := 0; i < 240; i++ {
		argc := 3 + (i % 3)
		ft0, gen0 := g.str5aIntCol(false, posBits)
		ft1 := ftStr
		if i%4 == 0 {
			ft1 = ftBin
		}
		gen1 := genTok(ft1)
		gen2 := genTok(ftStr)
		cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ftStr)}
		gens := []func() []any{gen0, gen1, gen2}
		args := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}
		if argc >= 4 {
			cols = append(cols, sfFtIn(ftStr))
			gens = append(gens, genTok(ftStr))
			args = append(args, []any{"col", 3})
		}
		if argc >= 5 {
			ft4, gen4 := g.str5aIntCol(false, nbitsVals)
			cols = append(cols, sfFtIn(ft4))
			gens = append(gens, gen4)
			args = append(args, []any{"col", 4})
		}
		if g.pick(4) == 0 {
			args[0] = []any{"const", gen0(), sfFtIn(ft0)}
		}
		n := 1 + g.pick(4)
		vg.Add("str5b_export_set", "str5bbuild", variant(), ast.ExportSet, args, g.mathCtx(), cols, g.arRows(gens, n), g.arSel(n))
	}
	// Directed R78 (#1130) records: bit 63 set (-1, math.MinInt64, math.MaxUint64) with 3/4/5-arg EXPORT_SET.
	vg.Add("str5b_export_set_r78", "str5bbuild", 1, ast.ExportSet,
		[]any{[]any{"col", 0}, []any{"const", strD("Y"), sfFtIn(ftStr)}, []any{"const", strD("N"), sfFtIn(ftStr)}},
		g.mathCtx(), []any{sfFtIn(ftInt)}, [][]any{{intD(-1)}, {intD(math.MinInt64)}, {intD(5)}}, nil)
	vg.Add("str5b_export_set_r78", "str5bbuild", 1, ast.ExportSet,
		[]any{[]any{"col", 0}, []any{"const", strD("Y"), sfFtIn(ftStr)}, []any{"const", strD("N"), sfFtIn(ftStr)}, []any{"const", strD("|"), sfFtIn(ftStr)}, []any{"const", intD(64), sfFtIn(ftInt)}},
		g.mathCtx(), []any{sfFtIn(ftUint)}, [][]any{{uintD(math.MaxUint64)}, {uintD(1 << 63)}, {uintD(1)}}, nil)

	// 4. MAKE_SET (200 records across 2..6 args, const & col bits, NULLs, negative bits, binary & UTF-8).
	msBits := []int64{0, 1, 2, 3, 5, 7, 15, -1, math.MinInt64, math.MaxInt64}
	for i := 0; i < 200; i++ {
		nStrs := 1 + g.pick(5)
		ft0, gen0 := g.str5aIntCol(i%4 == 0, msBits)
		cols := make([]any, 0, nStrs+1)
		gens := make([]func() []any, 0, nStrs+1)
		args := make([]any, 0, nStrs+1)
		cols = append(cols, sfFtIn(ft0))
		gens = append(gens, gen0)
		if i%3 == 0 {
			args = append(args, []any{"const", gen0(), sfFtIn(ft0)})
		} else {
			args = append(args, []any{"col", 0})
		}
		for k := 0; k < nStrs; k++ {
			ftk, genk := g.str5aStrCol((i + k) % 3)
			cols = append(cols, sfFtIn(ftk))
			gens = append(gens, genk)
			if g.pick(5) == 0 {
				args = append(args, []any{"const", genk(), sfFtIn(ftk)})
			} else {
				args = append(args, []any{"col", k + 1})
			}
		}
		n := 1 + g.pick(5)
		vg.Add("str5b_make_set", "str5bbuild", variant(), ast.MakeSet, args, g.mathCtx(), cols, g.arRows(gens, n), g.arSel(n))
	}

	// 5. STRCMP (180 records across utf8mb4_bin, general_ci, unicode_ci, 0900_ai_ci, gbk_bin, binary, int).
	cmpFts := []*types.FieldType{ftStr, ftStrCi, ftStrUni, ftStr0900, ftGbk, ftBin}
	cmpPool := []string{"", "a", "A", "a ", "ab", "b", "abc", "ABC", "中文", "中", "café", "cafe", "\x00", "\xff"}
	for i := 0; i < 180; i++ {
		ft := cmpFts[i%len(cmpFts)]
		gen := func() []any {
			if g.pick(7) == 0 {
				return nullD
			}
			s := cmpPool[g.pick(len(cmpPool))]
			if ft.GetCharset() == charset.CharsetBin {
				return binD(s)
			}
			return []any{types.KindString, vec.GoString(s), ft.GetCollate()}
		}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen, gen}, n)
		var a0, a1 any = []any{"col", 0}, []any{"col", 1}
		if g.pick(5) == 0 {
			a0 = []any{"const", gen(), sfFtIn(ft)}
		}
		vg.Add("str5b_strcmp", "str5bbuild", variant(), ast.Strcmp, []any{a0, a1}, g.mathCtx(),
			[]any{sfFtIn(ft), sfFtIn(ft)}, rows, g.arSel(n))
	}

	// 6. TRANSLATE (200 records across binary + UTF-8, deletions, duplicates in `from`, multibyte, invalid UTF-8).
	trPool := []string{"", "a", "abc", "abac", "aabbcc", "xyz", "12", "1234", "中文字符", "中😀a", "\x00\x61\xff", "\xc3\x28"}
	for i := 0; i < 200; i++ {
		ft0 := ftStr
		ft1 := ftStr
		ft2 := ftStr
		switch i % 4 {
		case 0:
			ft0 = ftBin
		case 1:
			ft1 = ftBin
		case 2:
			ft2 = ftBin
		}
		genOf := func(ft *types.FieldType) func() []any {
			return func() []any {
				if g.pick(7) == 0 {
					return nullD
				}
				s := trPool[g.pick(len(trPool))]
				if ft.GetCharset() == charset.CharsetBin {
					return binD(s)
				}
				return []any{types.KindString, vec.GoString(s), ft.GetCollate()}
			}
		}
		g0, g1, g2 := genOf(ft0), genOf(ft1), genOf(ft2)
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{g0, g1, g2}, n)
		var a1, a2 any = []any{"col", 1}, []any{"col", 2}
		if g.pick(3) == 0 {
			a1 = []any{"const", g1(), sfFtIn(ft1)}
			a2 = []any{"const", g2(), sfFtIn(ft2)}
		}
		vg.Add("str5b_translate", "str5bbuild", variant(), ast.Translate, []any{[]any{"col", 0}, a1, a2}, g.mathCtx(),
			[]any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}, rows, g.arSel(n))
	}

	// 7. CONVERT (200 records across utf8mb4, utf8, utf8mb3, gbk, latin1, ascii, binary, unknown charset, non-const).
	convTargets := []string{"utf8mb4", "utf8", "utf8mb3", "gbk", "latin1", "ascii", "binary", "UTF8MB4", "unknown_cs_xyz"}
	convSrcFts := []*types.FieldType{ftStr, ftGbk, ftAscii, ftBin}
	convPool := []string{"", "abc", "A1", "中文", "😀", "\xd6\xd0", "\xe4\xb8\xad", "\x80\x81", "\xc3\x28"}
	for i := 0; i < 200; i++ {
		srcFt := convSrcFts[i%len(convSrcFts)]
		target := convTargets[i%len(convTargets)]
		gen0 := func() []any {
			if g.pick(7) == 0 {
				return nullD
			}
			s := convPool[g.pick(len(convPool))]
			if srcFt.GetCharset() == charset.CharsetBin {
				return binD(s)
			}
			return []any{types.KindString, vec.GoString(s), srcFt.GetCollate()}
		}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0}, n)
		var a0 any = []any{"col", 0}
		if g.pick(5) == 0 {
			a0 = []any{"const", gen0(), sfFtIn(srcFt)}
		}
		a1 := []any{"const", strD(target), sfFtIn(ftStr)}
		vg.Add("str5b_convert", "str5bbuild", variant(), ast.Convert, []any{a0, a1}, g.mathCtx(),
			[]any{sfFtIn(srcFt)}, rows, g.arSel(n))
	}
	// Directed CONVERT error: non-constant charset argument -> errIncorrectArgs.
	vg.Add("str5b_edge", "str5bbuild", 1, ast.Convert, []any{[]any{"col", 0}, []any{"col", 2}}, g.mathCtx(), dummyCols, dummyRows, nil)

	// 8. LOAD_FILE (40 records across strings, NULLs, int cast to string; non-vectorized).
	for i := 0; i < 40; i++ {
		ft0, gen0 := g.str5aStrCol(i % 3)
		n := 1 + g.pick(4)
		rows := g.arRows([]func() []any{gen0}, n)
		var a0 any = []any{"col", 0}
		if i%3 == 0 {
			a0 = []any{"const", strD("/etc/passwd"), sfFtIn(ftStr)}
		}
		vg.Add("str5b_load_file", "str5bbuild", variant(), ast.LoadFile, []any{a0}, g.mathCtx(),
			[]any{sfFtIn(ft0)}, rows, g.arSel(n))
	}

	// 9. builtinStringIsNullSig vectorized coverage (closes the last 2 D08.6 entries in cast_pending_d086.go).
	for i := 0; i < 10; i++ {
		ft0, gen0 := g.str5aStrCol(i % 2)
		n := 1 + g.pick(5)
		vg.Add("str5b_str_isnull", "str5bbuild", 1, ast.IsNull, []any{[]any{"col", 0}}, g.mathCtx(),
			[]any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, n), g.arSel(n))
	}

	// 10. Clone coverage for all 11 STR5b signatures (note: non-negative bits for EXPORT_SET clones).
	steps := []int{0, 1, 2, 3}
	cloneCtx := func() []any {
		c := g.mathCtx()
		c[2] = uint64(67108864)
		return c
	}
	for i := 0; i < 110; i++ {
		switch i % 11 {
		case 0: // builtinInsertSig
			ft0, gen0 := g.str5aStrCol(0)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.InsertFunc,
				[]any{[]any{"col", 0}, []any{"const", intD(2), sfFtIn(ftInt)}, []any{"const", intD(2), sfFtIn(ftInt)}, []any{"const", binD("ZZ"), sfFtIn(ftBin)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 1: // builtinInsertUTF8Sig
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.InsertFunc,
				[]any{[]any{"col", 0}, []any{"const", intD(2), sfFtIn(ftInt)}, []any{"const", intD(1), sfFtIn(ftInt)}, []any{"const", strD("中"), sfFtIn(ftStr)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 2: // builtinExportSet3ArgSig
			ft0, gen0 := g.str5aIntCol(false, posBits)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.ExportSet,
				[]any{[]any{"col", 0}, []any{"const", strD("Y"), sfFtIn(ftStr)}, []any{"const", strD("N"), sfFtIn(ftStr)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 3: // builtinExportSet4ArgSig
			ft0, gen0 := g.str5aIntCol(false, posBits)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.ExportSet,
				[]any{[]any{"col", 0}, []any{"const", strD("Y"), sfFtIn(ftStr)}, []any{"const", strD("N"), sfFtIn(ftStr)}, []any{"const", strD("|"), sfFtIn(ftStr)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 4: // builtinExportSet5ArgSig
			ft0, gen0 := g.str5aIntCol(false, posBits)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.ExportSet,
				[]any{[]any{"col", 0}, []any{"const", strD("Y"), sfFtIn(ftStr)}, []any{"const", strD("N"), sfFtIn(ftStr)}, []any{"const", strD("|"), sfFtIn(ftStr)}, []any{"const", intD(8), sfFtIn(ftInt)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 5: // builtinMakeSetSig
			ft0, gen0 := g.str5aIntCol(false, msBits)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.MakeSet,
				[]any{[]any{"col", 0}, []any{"const", strD("a"), sfFtIn(ftStr)}, []any{"const", strD("b"), sfFtIn(ftStr)}, []any{"const", strD("c"), sfFtIn(ftStr)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 6: // builtinStrcmpSig
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.Strcmp,
				[]any{[]any{"col", 0}, []any{"const", strD("ab"), sfFtIn(ftStr)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 7: // builtinTranslateBinarySig
			ft0, gen0 := g.str5aStrCol(0)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.Translate,
				[]any{[]any{"col", 0}, []any{"const", binD("ab"), sfFtIn(ftBin)}, []any{"const", binD("Z"), sfFtIn(ftBin)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 8: // builtinTranslateUTF8Sig
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.Translate,
				[]any{[]any{"col", 0}, []any{"const", strD("a中"), sfFtIn(ftStr)}, []any{"const", strD("Z"), sfFtIn(ftStr)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 9: // builtinConvertSig
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.Convert,
				[]any{[]any{"col", 0}, []any{"const", strD("utf8mb4"), sfFtIn(ftStr)}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		default: // builtinLoadFileSig
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5bclone", "mathclone", g.pick(2), ast.LoadFile,
				[]any{[]any{"col", 0}},
				cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		}
	}
}

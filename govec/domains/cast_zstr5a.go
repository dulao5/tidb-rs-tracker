package domains

// Domain "cast", STR5a string functions (D08.6, appended at the end; earlier records unchanged):
// ASCII, ORD (+ calcOrd), BIN, OCT (OctInt + OctString), CHAR (+ convertToBytes), SPACE,
// REPEAT (+ fixLength), REPLACE, SUBSTRING_INDEX (52 Go functions across builtin_string.go and
// builtin_string_vec.go).
//   - "str5abuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold, then EvalExpr with vectorization off and on).
//   - source "str5aclone" (op "mathclone"): all 10 signatures cloned and evaluated.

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

func str5aGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const sv = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "asciiFunctionClass.getFunction",
		sg + "builtinASCIISig.evalInt",
		sv + "builtinASCIISig.vectorized",
		sv + "builtinASCIISig.vecEvalInt",
		sg + "ordFunctionClass.getFunction",
		sg + "calcOrd",
		sg + "builtinOrdSig.evalInt",
		sv + "builtinOrdSig.vectorized",
		sv + "builtinOrdSig.vecEvalInt",
		sg + "binFunctionClass.getFunction",
		sg + "builtinBinSig.evalString",
		sv + "builtinBinSig.vectorized",
		sv + "builtinBinSig.vecEvalString",
		sg + "octFunctionClass.getFunction",
		sg + "builtinOctIntSig.evalString",
		sv + "builtinOctIntSig.vectorized",
		sv + "builtinOctIntSig.vecEvalString",
		sg + "builtinOctStringSig.evalString",
		sv + "builtinOctStringSig.vectorized",
		sv + "builtinOctStringSig.vecEvalString",
		sg + "charFunctionClass.getFunction",
		sg + "builtinCharSig.convertToBytes",
		sg + "builtinCharSig.evalString",
		sv + "builtinCharSig.vectorized",
		sv + "builtinCharSig.vecEvalString",
		sg + "spaceFunctionClass.getFunction",
		sg + "builtinSpaceSig.evalString",
		sv + "builtinSpaceSig.vectorized",
		sv + "builtinSpaceSig.vecEvalString",
		sg + "repeatFunctionClass.getFunction",
		sg + "builtinRepeatSig.evalString",
		sv + "builtinRepeatSig.vectorized",
		sv + "builtinRepeatSig.vecEvalString",
		sg + "replaceFunctionClass.getFunction",
		sg + "replaceFunctionClass.fixLength",
		sg + "builtinReplaceSig.evalString",
		sv + "builtinReplaceSig.vectorized",
		sv + "builtinReplaceSig.vecEvalString",
		sg + "substringIndexFunctionClass.getFunction",
		sg + "builtinSubstringIndexSig.evalString",
		sv + "builtinSubstringIndexSig.vectorized",
		sv + "builtinSubstringIndexSig.vecEvalString",
	}
}

func str5aCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinASCIISig.Clone",
		sg + "builtinOrdSig.Clone",
		sg + "builtinBinSig.Clone",
		sg + "builtinOctIntSig.Clone",
		sg + "builtinOctStringSig.Clone",
		sg + "builtinCharSig.Clone",
		sg + "builtinSpaceSig.Clone",
		sg + "builtinRepeatSig.Clone",
		sg + "builtinReplaceSig.Clone",
		sg + "builtinSubstringIndexSig.Clone",
	}
}

func init() {
	castCoverage["str5abuild"] = vec.Coverage{Min: 1400, GoFuncs: str5aGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, str5aCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecStr5a(op string, p []json.RawMessage) any {
	if op != "str5abuild" {
		return nil
	}
	// Pin new-collations off to match standalone `govec cast` and tidb-rs `govec_cast`
	// (earlier domains such as aggdesc leave SetNewCollationEnabledForTest(true), which
	// switches gbk's default collation from gbk_bin to gbk_chinese_ci in CHAR(... USING gbk)).
	prev := collate.NewCollationEnabled()
	collate.SetNewCollationEnabledForTest(false)
	defer collate.SetNewCollationEnabledForTest(prev)
	return castExecD085("arbuild", p)
}

var str5aStrPool = []string{
	"", "a", "A", "ab", "aaa", "a.b.c.d", ".a..b.", "www.mysql.com",
	"中文", "字符", "😀🎉", "a中b", "café",
	"\x00\x61", "\x61\x62\xff", "\x80\x81", "\xc3\x28",
	"0", "-0", "12", "-1", "+12", "  -42abc", "   ", "-", "+",
	"18446744073709551615", "-18446744073709551615",
	"18446744073709551616", "-18446744073709551616",
	"99999999999999999999999", "-99999999999999999999999",
	"\u3000 15 ",
}

var str5aDelimPool = []string{
	"", ".", "a", "aa", "中", "\x00", "\xff", "xyz",
}

func (g *castGen) str5aStrCol(kind int) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary
		ft := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			s := str5aStrPool[g.pick(len(str5aStrPool))]
			return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
		}
	case 1: // utf8mb4 / gbk / latin1 / ascii
		cs := castCharsets[g.pick(len(castCharsets))]
		ft := castFt(mysql.TypeVarString, 0, 64, 0)
		ft.SetCharset(cs[0])
		ft.SetCollate(cs[1])
		return ft, func() []any {
			if g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			s := str5aStrPool[g.pick(len(str5aStrPool))]
			return []any{types.KindString, vec.GoString(s), cs[1]}
		}
	default: // int cast to string
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			vals := []int64{0, 1, -1, 8, 64, 12345, math.MinInt64, math.MaxInt64}
			return []any{types.KindInt64, vals[g.pick(len(vals))]}
		}
	}
}

func (g *castGen) str5aIntCol(unsigned bool, vals []int64) (*types.FieldType, func() []any) {
	flag := uint(0)
	if unsigned {
		flag = mysql.UnsignedFlag
	}
	ft := castFt(mysql.TypeLonglong, flag, 20, 0)
	return ft, func() []any {
		if g.pick(7) == 0 {
			return []any{types.KindNull}
		}
		v := vals[g.pick(len(vals))]
		if unsigned {
			return []any{types.KindUint64, uint64(v)}
		}
		return []any{types.KindInt64, v}
	}
}

func castGenerateStr5a(vg *vec.Gen, g *castGen) {
	variant := func() int { return g.pick(3) }

	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)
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
	ftDouble := castFt(mysql.TypeDouble, 0, 22, -1)

	strD := func(s string) []any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	binD := func(s string) []any { return []any{types.KindBytes, hex.EncodeToString([]byte(s))} }
	intD := func(v int64) []any { return []any{types.KindInt64, v} }
	uintD := func(v uint64) []any { return []any{types.KindUint64, v} }
	nullD := []any{types.KindNull}

	dummyCols := []any{sfFtIn(ftStr), sfFtIn(ftInt), sfFtIn(ftStr)}
	dummyRows := [][]any{{strD("abc"), intD(2), strD("x")}}

	// 1. Wrong argument counts for all 9 function classes.
	wrongArgCounts := []struct {
		name   string
		counts []int
	}{
		{ast.ASCII, []int{0, 2}},
		{ast.Ord, []int{0, 2}},
		{ast.Bin, []int{0, 2}},
		{ast.Oct, []int{0, 2}},
		{ast.CharFunc, []int{0, 1}},
		{ast.Space, []int{0, 2}},
		{ast.Repeat, []int{0, 1, 3}},
		{ast.Replace, []int{0, 1, 2, 4}},
		{ast.SubstringIndex, []int{0, 1, 2, 4}},
	}
	for _, tc := range wrongArgCounts {
		for _, argc := range tc.counts {
			args := make([]any, argc)
			for k := range args {
				args[k] = []any{"col", k % 3}
			}
			vg.Add("str5a_err", "str5abuild", variant(), tc.name, args, g.mathCtx(), dummyCols, dummyRows, nil)
		}
	}

	// 2. ASCII & ORD (300 records across charsets, binary, int, invalid UTF-8, GBK, ASCII).
	for i := 0; i < 300; i++ {
		name := ast.ASCII
		if i%2 == 1 {
			name = ast.Ord
		}
		ft0, gen0 := g.str5aStrCol(i % 3)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen0}, n)
		var a0 any = []any{"col", 0}
		if g.pick(4) == 0 {
			a0 = []any{"const", gen0(), sfFtIn(ft0)}
		}
		vg.Add("str5a_ascii_ord", "str5abuild", variant(), name, []any{a0}, g.mathCtx(), cols, rows, g.arSel(n))
	}
	// Directed ORD across utf8mb4, gbk, ascii, binary (multibyte, invalid UTF-8, unencodable emoji in gbk/ascii, empty).
	ordRows := [][]any{
		{strD("")}, {strD("A")}, {strD("中文")}, {strD("😀🎉")}, {strD("\x80\x81")}, {strD("\xc3\x28")}, {nullD},
	}
	for _, ft := range []*types.FieldType{ftStr, ftGbk, ftAscii} {
		vg.Add("str5a_edge", "str5abuild", 1, ast.Ord, []any{[]any{"col", 0}}, g.mathCtx(), []any{sfFtIn(ft)}, ordRows, nil)
	}
	vg.Add("str5a_edge", "str5abuild", 1, ast.Ord, []any{[]any{"col", 0}}, g.mathCtx(), []any{sfFtIn(ftBin)}, [][]any{
		{binD("")}, {binD("A")}, {binD("\xe4\xb8\xad")}, {binD("\x80\x81")}, {nullD},
	}, nil)

	// 3. BIN & OCT (300 records covering OctInt, OctString, binary literal, signed/unsigned, float, overflow).
	intVals := []int64{0, 1, -1, 7, 8, -8, 12, 64, 255, -255, math.MaxInt32, math.MinInt32, math.MaxInt64, math.MinInt64}
	for i := 0; i < 300; i++ {
		switch i % 3 {
		case 0: // BIN
			ft0, gen0 := g.str5aIntCol(i%2 == 0, intVals)
			n := 1 + g.pick(6)
			rows := g.arRows([]func() []any{gen0}, n)
			var a0 any = []any{"col", 0}
			if g.pick(4) == 0 {
				a0 = []any{"const", gen0(), sfFtIn(ft0)}
			}
			vg.Add("str5a_bin_oct", "str5abuild", variant(), ast.Bin, []any{a0}, g.mathCtx(), []any{sfFtIn(ft0)}, rows, g.arSel(n))
		case 1: // OCT(int)
			ft0, gen0 := g.str5aIntCol(i%2 == 0, intVals)
			n := 1 + g.pick(6)
			rows := g.arRows([]func() []any{gen0}, n)
			var a0 any = []any{"col", 0}
			if g.pick(4) == 0 {
				a0 = []any{"const", gen0(), sfFtIn(ft0)}
			}
			vg.Add("str5a_bin_oct", "str5abuild", variant(), ast.Oct, []any{a0}, g.mathCtx(), []any{sfFtIn(ft0)}, rows, g.arSel(n))
		default: // OCT(string / double)
			if i%6 == 5 {
				vals := []float64{0, 12.7, -12.7, 1e20, -1e20}
				gen0 := func() []any {
					if g.pick(6) == 0 {
						return nullD
					}
					return []any{types.KindFloat64, math.Float64bits(vals[g.pick(len(vals))])}
				}
				n := 1 + g.pick(5)
				vg.Add("str5a_bin_oct", "str5abuild", variant(), ast.Oct, []any{[]any{"col", 0}}, g.mathCtx(), []any{sfFtIn(ftDouble)}, g.arRows([]func() []any{gen0}, n), g.arSel(n))
			} else {
				ft0, gen0 := g.str5aStrCol(i % 2)
				n := 1 + g.pick(6)
				rows := g.arRows([]func() []any{gen0}, n)
				var a0 any = []any{"col", 0}
				if g.pick(4) == 0 {
					a0 = []any{"const", gen0(), sfFtIn(ft0)}
				}
				vg.Add("str5a_bin_oct", "str5abuild", variant(), ast.Oct, []any{a0}, g.mathCtx(), []any{sfFtIn(ft0)}, rows, g.arSel(n))
			}
		}
	}
	// Directed OCT(binary literal) -> OctInt dispatch + OCT(string) exact u64 boundary.
	ftBinLit := castFt(mysql.TypeVarString, mysql.BinaryFlag, 2, 0)
	ftBinLit.SetCharset(charset.CharsetBin)
	ftBinLit.SetCollate(charset.CollationBin)
	binLitCon := []any{"const", []any{types.KindBinaryLiteral, hex.EncodeToString([]byte{0x01, 0x02})}, sfFtIn(ftBinLit)}
	vg.Add("str5a_edge", "str5abuild", 1, ast.Oct, []any{binLitCon}, g.mathCtx(), dummyCols, dummyRows, nil)

	// 4. CHAR (250 records across charsets, NULL charset, invalid charset, non-const last arg, strict/non-strict decode errors).
	ftNull := types.NewFieldType(mysql.TypeNull)
	charVals := []int64{0, 1, 65, 66, 77, 128, 255, 256, 257, 0x4e2d, 0xe4b8ad, 0xd6d0, -1, -256, 1 << 32, math.MaxInt64, math.MinInt64}
	charCharsets := []any{
		nullD, strD("utf8mb4"), strD("utf8"), strD("gbk"), strD("ascii"), strD("latin1"), strD("binary"), strD("UTF8MB4"), strD("unknown_charset_xyz"),
	}
	for i := 0; i < 250; i++ {
		nInts := 1 + g.pick(4)
		cols := make([]any, nInts)
		gens := make([]func() []any, nInts)
		args := make([]any, nInts+1)
		for k := 0; k < nInts; k++ {
			ftk, genk := g.str5aIntCol(false, charVals)
			cols[k] = sfFtIn(ftk)
			gens[k] = genk
			if g.pick(4) == 0 {
				args[k] = []any{"const", genk(), sfFtIn(ftk)}
			} else {
				args[k] = []any{"col", k}
			}
		}
		csIdx := i % len(charCharsets)
		csFt := ftStr
		if csIdx == 0 {
			csFt = ftNull
		}
		args[nInts] = []any{"const", charCharsets[csIdx], sfFtIn(csFt)}
		ctx := g.mathCtx()
		if i%2 == 0 {
			ctx[3] = uint64(mysql.ModeStrictTransTables)
		} else {
			ctx[3] = uint64(0)
		}
		n := 1 + g.pick(5)
		vg.Add("str5a_char", "str5abuild", variant(), ast.CharFunc, args, ctx, cols, g.arRows(gens, n), g.arSel(n))
	}
	// Directed CHAR error: non-constant last argument (column instead of constant) -> errIncorrectArgs.
	vg.Add("str5a_edge", "str5abuild", 1, ast.CharFunc, []any{[]any{"col", 1}, []any{"col", 0}}, g.mathCtx(), dummyCols, dummyRows, nil)

	// 5. SPACE & REPEAT (300 records covering negative, 0, normal, small max_allowed_packet warning/strict, > MaxBlobWidth for SPACE).
	spaceVals := []int64{-5, -1, 0, 1, 2, 5, 16, 32, 33, 64, 200, int64(mysql.MaxBlobWidth) + 1}
	repeatVals := []int64{-5, -1, 0, 1, 2, 3, 5, 10, 40, int64(math.MaxInt32) + 100}
	for i := 0; i < 300; i++ {
		ctx := g.mathCtx()
		switch i % 4 {
		case 0:
			ctx[2] = uint64(32)
			ctx[0] = uint16(types.FlagTruncateAsWarning)
		case 1:
			ctx[2] = uint64(32)
			ctx[0] = uint16(0)
		case 2:
			ctx[2] = uint64(1024)
			ctx[0] = uint16(types.FlagTruncateAsWarning)
		default:
			ctx[2] = uint64(67108864)
			ctx[0] = uint16(types.FlagTruncateAsWarning)
		}
		if i%2 == 0 { // SPACE
			ft0, gen0 := g.str5aIntCol(false, spaceVals)
			n := 1 + g.pick(6)
			rows := g.arRows([]func() []any{gen0}, n)
			var a0 any = []any{"col", 0}
			if g.pick(4) == 0 {
				a0 = []any{"const", gen0(), sfFtIn(ft0)}
			}
			vg.Add("str5a_space_repeat", "str5abuild", variant(), ast.Space, []any{a0}, ctx, []any{sfFtIn(ft0)}, rows, g.arSel(n))
		} else { // REPEAT
			ft0, gen0 := g.str5aStrCol(i % 3)
			ft1, gen1 := g.str5aIntCol(false, repeatVals)
			n := 1 + g.pick(6)
			rows := g.arRows([]func() []any{gen0, gen1}, n)
			var a0, a1 any = []any{"col", 0}, []any{"col", 1}
			if g.pick(4) == 0 {
				a0 = []any{"const", gen0(), sfFtIn(ft0)}
			}
			if g.pick(4) == 0 {
				a1 = []any{"const", gen1(), sfFtIn(ft1)}
			}
			vg.Add("str5a_space_repeat", "str5abuild", variant(), ast.Repeat, []any{a0, a1}, ctx, []any{sfFtIn(ft0), sfFtIn(ft1)}, rows, g.arSel(n))
		}
	}

	// 6. REPLACE & SUBSTRING_INDEX (300 records across binary, UTF-8, empty delim/oldStr, negative/0/i64::MIN/unsigned counts).
	subIdxCounts := []int64{math.MinInt64, -10, -2, -1, 0, 1, 2, 10, math.MaxInt64}
	for i := 0; i < 300; i++ {
		if i%2 == 0 { // REPLACE
			ft0, gen0 := g.str5aStrCol(i % 3)
			ft1, _ := g.str5aStrCol((i + 1) % 2)
			ft2, gen2 := g.str5aStrCol((i + 2) % 3)
			gen1 := func() []any {
				if g.pick(7) == 0 {
					return nullD
				}
				s := str5aDelimPool[g.pick(len(str5aDelimPool))]
				if ft1.GetCharset() == charset.CharsetBin {
					return binD(s)
				}
				return []any{types.KindString, vec.GoString(s), ft1.GetCollate()}
			}
			n := 1 + g.pick(6)
			rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
			vg.Add("str5a_replace_subidx", "str5abuild", variant(), ast.Replace, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, g.mathCtx(), []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}, rows, g.arSel(n))
		} else { // SUBSTRING_INDEX
			ft0, gen0 := g.str5aStrCol(i % 3)
			ft1, _ := g.str5aStrCol((i + 1) % 2)
			gen1 := func() []any {
				if g.pick(7) == 0 {
					return nullD
				}
				s := str5aDelimPool[g.pick(len(str5aDelimPool))]
				if ft1.GetCharset() == charset.CharsetBin {
					return binD(s)
				}
				return []any{types.KindString, vec.GoString(s), ft1.GetCollate()}
			}
			ft2, gen2 := g.str5aIntCol(i%4 == 3, subIdxCounts)
			n := 1 + g.pick(6)
			rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
			vg.Add("str5a_replace_subidx", "str5abuild", variant(), ast.SubstringIndex, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, g.mathCtx(), []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}, rows, g.arSel(n))
		}
	}
	// Directed SUBSTRING_INDEX unsigned > i64::MAX and signed i64::MIN.
	vg.Add("str5a_edge", "str5abuild", 1, ast.SubstringIndex, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, g.mathCtx(), []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftUint)}, [][]any{
		{strD("www.mysql.com"), strD("."), uintD(uint64(math.MaxInt64) + 1)},
		{strD("www.mysql.com"), strD("."), uintD(math.MaxUint64)},
		{strD("www.mysql.com"), strD("."), uintD(0)},
		{strD("www.mysql.com"), strD("."), uintD(2)},
	}, nil)
	vg.Add("str5a_edge", "str5abuild", 1, ast.SubstringIndex, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, g.mathCtx(), []any{sfFtIn(ftStr), sfFtIn(ftStr), sfFtIn(ftInt)}, [][]any{
		{strD("www.mysql.com"), strD("."), intD(math.MinInt64)},
		{strD("www.mysql.com"), strD("."), intD(0)},
		{strD("www.mysql.com"), strD(""), intD(1)},
		{strD("aaa"), strD("aa"), intD(1)},
		{strD("aaa"), strD("aa"), intD(-1)},
	}, nil)

	// 7. Clone coverage for all 10 signatures.
	steps := []int{0, 1, 2, 3}
	cloneCtx := func() []any {
		c := g.mathCtx()
		c[2] = uint64(67108864)
		return c
	}
	for i := 0; i < 100; i++ {
		switch i % 10 {
		case 0:
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.ASCII, []any{[]any{"col", 0}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 1:
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.Ord, []any{[]any{"col", 0}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 2:
			ft0, gen0 := g.str5aIntCol(false, intVals)
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.Bin, []any{[]any{"col", 0}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 3:
			ft0, gen0 := g.str5aIntCol(false, intVals)
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.Oct, []any{[]any{"col", 0}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 4:
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.Oct, []any{[]any{"col", 0}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 5:
			ft0, gen0 := g.str5aIntCol(false, charVals)
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.CharFunc, []any{[]any{"col", 0}, []any{"const", strD("utf8mb4"), sfFtIn(ftStr)}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 6:
			ft0, gen0 := g.str5aIntCol(false, []int64{-1, 0, 3, 10})
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.Space, []any{[]any{"col", 0}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		case 7:
			ft0, gen0 := g.str5aStrCol(1)
			ft1, gen1 := g.str5aIntCol(false, []int64{-1, 0, 2, 4})
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.Repeat, []any{[]any{"col", 0}, []any{"col", 1}}, cloneCtx(), []any{sfFtIn(ft0), sfFtIn(ft1)}, g.arRows([]func() []any{gen0, gen1}, 3), nil, steps)
		case 8:
			ft0, gen0 := g.str5aStrCol(1)
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.Replace, []any{[]any{"col", 0}, []any{"const", strD("a"), sfFtIn(ftStr)}, []any{"const", strD("Z"), sfFtIn(ftStr)}}, cloneCtx(), []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, 3), nil, steps)
		default:
			ft0, gen0 := g.str5aStrCol(1)
			ft1, gen1 := g.str5aIntCol(false, []int64{-1, 0, 1, 2})
			vg.Add("str5aclone", "mathclone", g.pick(2), ast.SubstringIndex, []any{[]any{"col", 0}, []any{"const", strD("."), sfFtIn(ftStr)}, []any{"col", 1}}, cloneCtx(), []any{sfFtIn(ft0), sfFtIn(ft1)}, g.arRows([]func() []any{gen0, gen1}, 3), nil, steps)
		}
	}
}

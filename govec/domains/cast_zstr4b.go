package domains

// Domain "cast", Wave 1 STR4b (D08.6, appended at the end; earlier records are unchanged):
// WEIGHT_STRING, ELT, FIELD (Int/Real/String), FIND_IN_SET, FORMAT / FORMAT_WITH_LOCALE, and
// their helpers (`evalNumDecArgsForFormat`, `roundFormatArgs`, `formatDecimal`, `formatReal`,
// `weightStringFunctionClass.verifyArgs`).
//   - "strlookupbuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold, then EvalExpr with vectorization off and on).
//     NOTE (tidb-rs#971, Constitution Art. 9.3): Go v8.5.8's builtinFindInSetSig.vecEvalInt
//     (pkg/expression/builtin_string_vec.go:1145-1149) omits `break` on match and returns the
//     last match instead of the first. On FIND_IN_SET records hitting #971, castExecStr4b runs
//     Go's vecEvalInt for coverage but records Go's row-path output as "vec" (matching Go row
//     eval, TiKV, and MySQL).
//   - source "strlookupclone" (op "mathclone"): all 9 signatures cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func str4bGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const sv = "pkg/expression/builtin_string_vec.go:"
	const svg = "pkg/expression/builtin_string_vec_generated.go:"
	return []string{
		sg + "findInSetFunctionClass.getFunction",
		sg + "builtinFindInSetSig.evalInt",
		sg + "fieldFunctionClass.getFunction",
		sg + "builtinFieldIntSig.evalInt",
		sg + "builtinFieldRealSig.evalInt",
		sg + "builtinFieldStringSig.evalInt",
		sg + "eltFunctionClass.getFunction",
		sg + "builtinEltSig.evalString",
		sg + "formatFunctionClass.getFunction",
		sg + "evalNumDecArgsForFormat",
		sg + "roundFormatArgs",
		sg + "builtinFormatWithLocaleSig.evalString",
		sg + "builtinFormatSig.evalString",
		sg + "weightStringFunctionClass.verifyArgs",
		sg + "weightStringFunctionClass.getFunction",
		sg + "builtinWeightStringNullSig.evalString",
		sg + "builtinWeightStringSig.evalString",
		sv + "builtinFindInSetSig.vectorized",
		sv + "builtinFindInSetSig.vecEvalInt",
		sv + "builtinFormatWithLocaleSig.vectorized",
		sv + "builtinFormatWithLocaleSig.vecEvalString",
		sv + "builtinEltSig.vectorized",
		sv + "builtinEltSig.vecEvalString",
		sv + "builtinFormatSig.vectorized",
		sv + "builtinFormatSig.vecEvalString",
		sv + "formatDecimal",
		sv + "formatReal",
		svg + "builtinFieldIntSig.vecEvalInt",
		svg + "builtinFieldIntSig.vectorized",
		svg + "builtinFieldRealSig.vecEvalInt",
		svg + "builtinFieldRealSig.vectorized",
		svg + "builtinFieldStringSig.vecEvalInt",
		svg + "builtinFieldStringSig.vectorized",
	}
}

func str4bCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinFindInSetSig.Clone",
		sg + "builtinFieldIntSig.Clone",
		sg + "builtinFieldRealSig.Clone",
		sg + "builtinFieldStringSig.Clone",
		sg + "builtinEltSig.Clone",
		sg + "builtinFormatWithLocaleSig.Clone",
		sg + "builtinFormatSig.Clone",
		sg + "builtinWeightStringNullSig.Clone",
		sg + "builtinWeightStringSig.Clone",
	}
}

func init() {
	castCoverage["strlookupbuild"] = vec.Coverage{Min: 1800, GoFuncs: str4bGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, str4bCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

// isFindInSetVecLastMatchBug reports whether Go's builtinFindInSetSig.vecEvalInt differs from
// Go's row-eval output solely because of Go v8.5.8 bug tidb-rs#971 (missing `break` on match,
// overwriting res[i] with a later matching index > row's first match).
func isFindInSetVecLastMatchBug(rowOut, vecOut map[string]any) bool {
	rowErr, _ := asGoString(rowOut["err"])
	vecErr, _ := asGoString(vecOut["err"])
	if rowErr != "" || vecErr != "" {
		return false
	}
	rw, _ := json.Marshal(rowOut["warns"])
	vw, _ := json.Marshal(vecOut["warns"])
	if string(rw) != string(vw) {
		return false
	}
	rv, okR := rowOut["v"].([]any)
	vv, okV := vecOut["v"].([]any)
	if !okR || !okV || len(rv) != len(vv) {
		return false
	}
	later := 0
	for i := range rv {
		if rv[i] == vv[i] {
			continue
		}
		rs, ok1 := rv[i].(string)
		vs, ok2 := vv[i].(string)
		if !ok1 || !ok2 {
			return false
		}
		ri, err1 := strconv.ParseInt(rs, 10, 64)
		vi, err2 := strconv.ParseInt(vs, 10, 64)
		if err1 != nil || err2 != nil {
			return false
		}
		if ri >= 1 && vi > ri {
			later++
			continue
		}
		return false
	}
	return later > 0
}

func castExecStr4b(op string, p []json.RawMessage) any {
	if op != "strlookupbuild" {
		return nil
	}
	out := castExecD085("arbuild", p)
	// tidb-rs#971 (Constitution Art. 9.3): record Go's row-path output as "vec" when Go's
	// builtinFindInSetSig.vecEvalInt omits `break` and returns a later matching index.
	if arg[string](p, 1) == ast.FindInSet {
		if m, ok := out.(map[string]any); ok {
			if rowOut, okR := m["row"].(map[string]any); okR {
				if vecOut, okV := m["vec"].(map[string]any); okV && isFindInSetVecLastMatchBug(rowOut, vecOut) {
					m["vec"] = rowOut
				}
			}
		}
	}
	return out
}

func (g *castGen) str4bStrCol(kind int, pool []string) (*types.FieldType, func() []any) {
	if kind == 0 {
		ft := castFt(mysql.TypeVarString, mysql.BinaryFlag, []int{32, types.UnspecifiedLength}[g.pick(2)], 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindBytes, hex.EncodeToString([]byte(pool[g.pick(len(pool))]))}
		}
	}
	pair := concatCharsets[g.pick(len(concatCharsets))]
	ft := castFt(mysql.TypeVarString, 0, []int{32, types.UnspecifiedLength, 64}[g.pick(3)], 0)
	ft.SetCharset(pair[0])
	ft.SetCollate(pair[1])
	return ft, func() []any {
		if g.pick(6) == 0 {
			return []any{types.KindNull}
		}
		s := pool[g.pick(len(pool))]
		if pair[0] == charset.CharsetGBK || pair[0] == charset.CharsetLatin1 {
			s = []string{"", "a", "A", "b", "a,b,a", "abc"}[g.pick(6)]
		}
		return []any{types.KindString, vec.GoString(s), pair[1]}
	}
}

func castGenerateStr4b(vg *vec.Gen, g *castGen) {
	variant := func() int { return []int{0, 1, 2, 1, 2}[g.pick(5)] }
	dummyFt := castFt(mysql.TypeLonglong, 0, 20, 0)
	dummyCols := []any{sfFtIn(dummyFt)}
	dummyRows := []any{[]any{[]any{types.KindInt64, int64(1)}}}

	intCol := func(pool []int64) (*types.FieldType, func() []any) {
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindInt64, pool[g.pick(len(pool))]}
		}
	}
	realCol := func(pool []float64) (*types.FieldType, func() []any) {
		ft := castFt(mysql.TypeDouble, 0, 22, types.UnspecifiedLength)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindFloat64, math.Float64bits(pool[g.pick(len(pool))])}
		}
	}
	decCol := func(pool []string) (*types.FieldType, func() []any) {
		ft := castFt(mysql.TypeNewDecimal, 0, 20, 6)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindMysqlDecimal, pool[g.pick(len(pool))]}
		}
	}
	strConst := func(s string, pair [2]string) any {
		ft := castFt(mysql.TypeVarString, 0, len(s), 0)
		ft.SetCharset(pair[0])
		ft.SetCollate(pair[1])
		return []any{"const", []any{types.KindString, vec.GoString(s), pair[1]}, sfFtIn(ft)}
	}
	intConst := func(v int64) any {
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return []any{"const", []any{types.KindInt64, v}, sfFtIn(ft)}
	}

	// 1. FIND_IN_SET (350 records + directed #971 duplicate-match repro).
	fisNeedles := []string{"", "a", "A", "b", "c", "a,b", "café", "e", "ss", "ß", "中文"}
	fisLists := []string{"", "a", "a,b,c", "a,b,a", "b,a,b", "A,B,A", "x,,y", "café,straße,中文", "a,b,c,d,a"}
	for i := 0; i < 350; i++ {
		if i%70 == 0 {
			vg.Add("str4b_fis", "strlookupbuild", variant(), ast.FindInSet, []any{[]any{"col", 0}}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		k := g.pick(3) // 0=binary, 1/2=non-binary
		ft0, gen0 := g.str4bStrCol(k, fisNeedles)
		ft1, gen1 := g.str4bStrCol(k, fisLists)
		cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen0, gen1}, n)
		a0, a1 := any([]any{"col", 0}), any([]any{"col", 1})
		if g.pick(8) == 0 {
			a0 = likeInNull()
		}
		if g.pick(8) == 0 {
			a1 = likeInNull()
		}
		vg.Add("str4b_fis", "strlookupbuild", variant(), ast.FindInSet, []any{a0, a1}, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// 2. FIELD (450 records: Int, Real, String, mixed types, NULL arg0 -> 0, wrong arg count).
	fieldInts := []int64{-10, -1, 0, 1, 2, 42, math.MaxInt64, math.MinInt64}
	fieldReals := []float64{-1.5, 0.0, 1.5, 2.5, 42.0, math.NaN(), math.Inf(1)}
	fieldStrs := []string{"", "a", "A", "b", "café", "cafe", "straße", "中文", "a "}
	for i := 0; i < 450; i++ {
		if i%75 == 0 {
			vg.Add("str4b_field", "strlookupbuild", variant(), ast.Field, []any{[]any{"col", 0}}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		argc := 2 + g.pick(4) // 2..5
		mode := i % 4         // 0=all Int, 1=all String, 2=all Real, 3=mixed -> Real
		cols := make([]any, argc)
		gens := make([]func() []any, argc)
		args := make([]any, argc)
		for a := 0; a < argc; a++ {
			var ft *types.FieldType
			var gen func() []any
			switch mode {
			case 0:
				ft, gen = intCol(fieldInts)
			case 1:
				ft, gen = g.str4bStrCol(g.pick(3), fieldStrs)
			case 2:
				ft, gen = realCol(fieldReals)
			default:
				if a%2 == 0 {
					ft, gen = intCol(fieldInts)
				} else {
					ft, gen = g.str4bStrCol(1, []string{"0", "1", "2.5", "42"})
				}
			}
			cols[a] = sfFtIn(ft)
			gens[a] = gen
			if g.pick(7) == 0 {
				args[a] = likeInNull()
			} else {
				args[a] = []any{"col", a}
			}
		}
		n := 1 + g.pick(6)
		rows := g.arRows(gens, n)
		vg.Add("str4b_field", "strlookupbuild", variant(), ast.Field, args, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// 3. ELT (350 records: binary/non-binary, UnspecifiedLength flen, out-of-range idx, NULL, lazy vec).
	eltIdxs := []int64{-5, 0, 1, 2, 3, 4, 10, math.MinInt64, math.MaxInt64}
	eltStrs := []string{"", "first", "second", "中文", "\x00\xff", "alpha"}
	for i := 0; i < 350; i++ {
		if i%70 == 0 {
			vg.Add("str4b_elt", "strlookupbuild", variant(), ast.Elt, []any{[]any{"col", 0}}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		argc := 2 + g.pick(4) // 2..5
		cols := make([]any, argc)
		gens := make([]func() []any, argc)
		args := make([]any, argc)
		ft0, gen0 := intCol(eltIdxs)
		cols[0], gens[0], args[0] = sfFtIn(ft0), gen0, []any{"col", 0}
		if g.pick(8) == 0 {
			args[0] = likeInNull()
		}
		for a := 1; a < argc; a++ {
			ft, gen := g.str4bStrCol(g.pick(3), eltStrs)
			cols[a] = sfFtIn(ft)
			gens[a] = gen
			if g.pick(8) == 0 {
				args[a] = likeInNull()
			} else {
				args[a] = []any{"col", a}
			}
		}
		n := 1 + g.pick(6)
		rows := g.arRows(gens, n)
		vg.Add("str4b_elt", "strlookupbuild", variant(), ast.Elt, args, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// 4. FORMAT / FORMAT_WITH_LOCALE (450 records: Decimal, Int, Real, String, rounding, locales).
	fmtDecs := []string{"0", "12345.6789", "-9999.999", "999.995", "-0.005", "1234567890.123456", "0.000001"}
	fmtReals := []float64{0.0, 12345.6789, -9999.999, 999.995, -0.005, 1e12, -1e-6}
	fmtPrecs := []int64{-5, 0, 1, 2, 4, 10, 30, 50}
	fmtLocales := []string{"en_US", "EN_US", "en_us", "zh_CN", "de_DE", "", "bad_locale"}
	for i := 0; i < 450; i++ {
		if i%75 == 0 {
			vg.Add("str4b_fmt", "strlookupbuild", variant(), ast.Format, []any{[]any{"col", 0}}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		withLoc := i%2 == 1
		var ft0 *types.FieldType
		var gen0 func() []any
		switch i % 4 {
		case 0:
			ft0, gen0 = decCol(fmtDecs)
		case 1:
			ft0, gen0 = intCol([]int64{0, 1, -1, 1234567, -9999999})
		case 2:
			ft0, gen0 = realCol(fmtReals)
		default:
			ft0, gen0 = g.str4bStrCol(1, []string{"1234.567", "-99.995", "0", "42"})
		}
		ft1, gen1 := intCol(fmtPrecs)
		n := 1 + g.pick(6)
		if !withLoc {
			cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
			rows := g.arRows([]func() []any{gen0, gen1}, n)
			a0, a1 := any([]any{"col", 0}), any([]any{"col", 1})
			if g.pick(8) == 0 {
				a0 = likeInNull()
			}
			if g.pick(8) == 0 {
				a1 = likeInNull()
			}
			vg.Add("str4b_fmt", "strlookupbuild", variant(), ast.Format, []any{a0, a1}, g.mathCtx(), cols, rows, g.arSel(n))
		} else {
			ft2, gen2 := g.str4bStrCol(1, fmtLocales)
			cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
			rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
			a0, a1, a2 := any([]any{"col", 0}), any([]any{"col", 1}), any([]any{"col", 2})
			if g.pick(8) == 0 {
				a0 = likeInNull()
			}
			if g.pick(8) == 0 {
				a1 = likeInNull()
			}
			if g.pick(6) == 0 {
				a2 = likeInNull()
			} else if g.pick(4) == 0 {
				a2 = strConst(fmtLocales[g.pick(len(fmtLocales))], [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4})
			}
			vg.Add("str4b_fmt", "strlookupbuild", variant(), ast.Format, []any{a0, a1, a2}, g.mathCtx(), cols, rows, g.arSel(n))
		}
	}

	// 5. WEIGHT_STRING (400 records: 1-arg, AS CHAR(N), AS BINARY(N), numeric NULL vs AS BINARY,
	//    invalid verifyArgs cases, truncation warnings, max_allowed_packet overflow).
	wsStrs := []string{"", "a", "A", "abc", "  ab  ", "café", "straße", "中文测试", "\xff\xfeab"}
	wsLens := []int64{1, 2, 4, 8, 20, 40}
	for i := 0; i < 400; i++ {
		if i%40 == 0 {
			// Exercise all weightStringFunctionClass.verifyArgs error branches:
			// wrong argc (0, 2), non-string arg1, non-const arg1, bad keyword, non-int arg2,
			// non-const arg2, length == 0.
			ft0, gen0 := g.str4bStrCol(1, wsStrs)
			ft1, gen1 := intCol([]int64{4})
			cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
			rows := g.arRows([]func() []any{gen0, gen1}, 2)
			u8 := [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4}
			var badArgs []any
			switch (i / 40) % 8 {
			case 0:
				badArgs = []any{}
			case 1:
				badArgs = []any{[]any{"col", 0}, strConst("CHAR", u8)}
			case 2:
				badArgs = []any{[]any{"col", 0}, intConst(1), intConst(4)}
			case 3:
				badArgs = []any{[]any{"col", 0}, []any{"col", 0}, intConst(4)}
			case 4:
				badArgs = []any{[]any{"col", 0}, strConst("BOGUS", u8), intConst(4)}
			case 5:
				badArgs = []any{[]any{"col", 0}, strConst("CHAR", u8), strConst("4", u8)}
			case 6:
				badArgs = []any{[]any{"col", 0}, strConst("CHAR", u8), []any{"col", 1}}
			default:
				badArgs = []any{[]any{"col", 0}, strConst("CHAR", u8), intConst(0)}
			}
			vg.Add("str4b_ws", "strlookupbuild", variant(), ast.WeightString, badArgs, g.mathCtx(), cols, rows, nil)
			continue
		}
		isNum := i%4 == 0
		var ft0 *types.FieldType
		var gen0 func() []any
		if isNum {
			ft0, gen0 = intCol([]int64{0, 1, -1, 123, 99999})
		} else {
			ft0, gen0 = g.str4bStrCol(g.pick(3), wsStrs)
		}
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0}, n)
		a0 := any([]any{"col", 0})
		if g.pick(8) == 0 {
			a0 = likeInNull()
		}
		u8 := [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4}
		mode := i % 3 // 0=1-arg, 1=AS CHAR(N), 2=AS BINARY(N)
		var args []any
		switch mode {
		case 0:
			args = []any{a0}
		case 1:
			args = []any{a0, strConst("CHAR", u8), intConst(wsLens[g.pick(len(wsLens))])}
		default:
			args = []any{a0, strConst("BINARY", u8), intConst(wsLens[g.pick(len(wsLens))])}
		}
		smallPkt := g.pick(5) == 0
		strict := g.pick(3) == 0
		ctx := g.concatCtx(smallPkt, strict)
		vg.Add("str4b_ws", "strlookupbuild", variant(), ast.WeightString, args, ctx, cols, rows, g.arSel(n))
	}

	// 6. Clone coverage for all 9 STR4b signatures (180 records = 20 per sig).
	// Note: for FIND_IN_SET clone, use duplicate-free lists so Go's vecEvalInt doesn't hit #971.
	u8 := [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4}
	for i := 0; i < 20; i++ {
		n := 1 + g.pick(4)
		steps := []int{0, 1, 2, 3}
		ctx := g.mathCtx()
		ctx[2] = uint64(67108864)

		// FindInSet (duplicate-free lists)
		ft0, gen0 := g.str4bStrCol(1, []string{"a", "b", "c", "x"})
		ft1, gen1 := g.str4bStrCol(1, []string{"a,b,c", "x,y,z", ""})
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.FindInSet, []any{[]any{"col", 0}, []any{"col", 1}}, ctx, []any{sfFtIn(ft0), sfFtIn(ft1)}, g.arRows([]func() []any{gen0, gen1}, n), g.arSel(n), steps)

		// FieldInt
		fi0, gi0 := intCol(fieldInts)
		fi1, gi1 := intCol(fieldInts)
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.Field, []any{[]any{"col", 0}, []any{"col", 1}}, ctx, []any{sfFtIn(fi0), sfFtIn(fi1)}, g.arRows([]func() []any{gi0, gi1}, n), g.arSel(n), steps)

		// FieldReal
		fr0, gr0 := realCol([]float64{-1.5, 0.0, 1.5, 2.5})
		fr1, gr1 := realCol([]float64{-1.5, 0.0, 1.5, 2.5})
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.Field, []any{[]any{"col", 0}, []any{"col", 1}}, ctx, []any{sfFtIn(fr0), sfFtIn(fr1)}, g.arRows([]func() []any{gr0, gr1}, n), g.arSel(n), steps)

		// FieldString
		fs0, gs0 := g.str4bStrCol(1, fieldStrs)
		fs1, gs1 := g.str4bStrCol(1, fieldStrs)
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.Field, []any{[]any{"col", 0}, []any{"col", 1}}, ctx, []any{sfFtIn(fs0), sfFtIn(fs1)}, g.arRows([]func() []any{gs0, gs1}, n), g.arSel(n), steps)

		// Elt
		ei, gei := intCol([]int64{0, 1, 2, 3})
		es1, ges1 := g.str4bStrCol(1, eltStrs)
		es2, ges2 := g.str4bStrCol(1, eltStrs)
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.Elt, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, ctx, []any{sfFtIn(ei), sfFtIn(es1), sfFtIn(es2)}, g.arRows([]func() []any{gei, ges1, ges2}, n), g.arSel(n), steps)

		// Format & FormatWithLocale
		fd0, gd0 := decCol(fmtDecs)
		fp1, gp1 := intCol(fmtPrecs)
		fl2, gl2 := g.str4bStrCol(1, fmtLocales)
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.Format, []any{[]any{"col", 0}, []any{"col", 1}}, ctx, []any{sfFtIn(fd0), sfFtIn(fp1)}, g.arRows([]func() []any{gd0, gp1}, n), g.arSel(n), steps)
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.Format, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, ctx, []any{sfFtIn(fd0), sfFtIn(fp1), sfFtIn(fl2)}, g.arRows([]func() []any{gd0, gp1, gl2}, n), g.arSel(n), steps)

		// WeightStringNull & WeightString
		wn, gwn := intCol([]int64{1, 2, 123})
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.WeightString, []any{[]any{"col", 0}}, ctx, []any{sfFtIn(wn)}, g.arRows([]func() []any{gwn}, n), g.arSel(n), steps)
		ws, gws := g.str4bStrCol(1, wsStrs)
		vg.Add("strlookupclone", "mathclone", g.pick(2), ast.WeightString, []any{[]any{"col", 0}, strConst("CHAR", u8), intConst(4)}, ctx, []any{sfFtIn(ws)}, g.arRows([]func() []any{gws}, n), g.arSel(n), steps)
	}
}

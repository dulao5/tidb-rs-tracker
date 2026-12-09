package domains

// Domain "cast", LENGTH / OCTET_LENGTH / BIT_LENGTH / CHAR_LENGTH / CHARACTER_LENGTH / HEX / UNHEX
// (D08.6 STR2, appended at the end; earlier records are unchanged):
//   - "lenhexbuild": the "arbuild" op under its own op name covering all 5 classes and 7 signatures
//     (33 Go functions across builtin_string.go and builtin_string_vec.go).
//   - source "lenhexclone" (op "mathclone"): all 7 signatures cloned and evaluated.
//   - source "len53730" (op "cprop"): exercises ColumnSubstituteImpl's #53730 LENGTH branch
//     (P1-3 in specs/D08.6-string-funcs/tasks.md).

import (
	"encoding/hex"
	"encoding/json"
	"math"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func lenHexGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const vg = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "lengthFunctionClass.getFunction",
		sg + "builtinLengthSig.evalInt",
		vg + "builtinLengthSig.vecEvalInt",
		vg + "builtinLengthSig.vectorized",
		sg + "bitLengthFunctionClass.getFunction",
		sg + "builtinBitLengthSig.evalInt",
		vg + "builtinBitLengthSig.vecEvalInt",
		vg + "builtinBitLengthSig.vectorized",
		sg + "charLengthFunctionClass.getFunction",
		sg + "builtinCharLengthBinarySig.evalInt",
		vg + "builtinCharLengthBinarySig.vecEvalInt",
		vg + "builtinCharLengthBinarySig.vectorized",
		sg + "builtinCharLengthUTF8Sig.evalInt",
		vg + "builtinCharLengthUTF8Sig.vecEvalInt",
		vg + "builtinCharLengthUTF8Sig.vectorized",
		sg + "hexFunctionClass.getFunction",
		sg + "builtinHexStrArgSig.evalString",
		vg + "builtinHexStrArgSig.vecEvalString",
		vg + "builtinHexStrArgSig.vectorized",
		sg + "builtinHexIntArgSig.evalString",
		vg + "builtinHexIntArgSig.vecEvalString",
		vg + "builtinHexIntArgSig.vectorized",
		sg + "unhexFunctionClass.getFunction",
		sg + "builtinUnHexSig.evalString",
		vg + "builtinUnHexSig.vecEvalString",
		vg + "builtinUnHexSig.vectorized",
	}
}

func lenHexCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinLengthSig.Clone",
		sg + "builtinBitLengthSig.Clone",
		sg + "builtinCharLengthBinarySig.Clone",
		sg + "builtinCharLengthUTF8Sig.Clone",
		sg + "builtinHexStrArgSig.Clone",
		sg + "builtinHexIntArgSig.Clone",
		sg + "builtinUnHexSig.Clone",
	}
}

func init() {
	castCoverage["lenhexbuild"] = vec.Coverage{Min: 900, GoFuncs: lenHexGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, lenHexCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecLenHex(op string, p []json.RawMessage) any {
	if op != "lenhexbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

var lenHexStrs = []string{
	"",
	"a",
	"0",
	"f",
	"F",
	"00",
	"4d7953514c",
	"4D7953514C",
	"123",
	"abc",
	"zz",
	"1g",
	"12 34",
	"中文",
	"café",
	"a😀b",
	"\x00\x01\x02",
	"\xff\xfe",
	"a\x80\xc0\xffb",
}

var lenHexCharsets = [][2]string{
	{charset.CharsetUTF8MB4, charset.CollationUTF8MB4},
	{charset.CharsetUTF8MB4, "utf8mb4_general_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_0900_ai_ci"},
	{charset.CharsetUTF8, charset.CollationUTF8},
	{charset.CharsetLatin1, charset.CollationLatin1},
	{charset.CharsetGBK, charset.CollationGBKChineseCI},
}

func (g *castGen) lenHexCol(kind int) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary string
		flen := []int{16, types.UnspecifiedLength}[g.pick(2)]
		ft := castFt(mysql.TypeVarString, mysql.BinaryFlag, flen, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := lenHexStrs[g.pick(len(lenHexStrs))]
			return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
		}
	case 1: // non-binary string (diverse charsets & invalid UTF-8)
		pair := lenHexCharsets[g.pick(len(lenHexCharsets))]
		flen := []int{16, types.UnspecifiedLength}[g.pick(2)]
		ft := castFt(mysql.TypeVarString, 0, flen, 0)
		ft.SetCharset(pair[0])
		ft.SetCollate(pair[1])
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := lenHexStrs[g.pick(len(lenHexStrs))]
			if pair[0] == charset.CharsetGBK || pair[0] == charset.CharsetLatin1 {
				s = []string{"", "a", "123", "4d7953514c", "zz", "abc"}[g.pick(6)]
			}
			return []any{types.KindString, vec.GoString(s), pair[1]}
		}
	case 2: // int (signed & unsigned boundary values)
		flen := []int{20, types.UnspecifiedLength}[g.pick(2)]
		ft := castFt(mysql.TypeLonglong, 0, flen, 0)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			v := []int64{0, 1, -1, 15, 16, 255, 256, 4096, math.MaxInt64, math.MinInt64}[g.pick(10)]
			return []any{types.KindInt64, v}
		}
	case 3: // double
		ft := castFt(mysql.TypeDouble, 0, 22, -1)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			v := []float64{0, 1.5, -1.5, 255.4, 255.6, -255.6}[g.pick(6)]
			return []any{types.KindFloat64, math.Float64bits(v)}
		}
	case 4: // decimal
		ft := castFt(mysql.TypeNewDecimal, 0, 10, 2)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			v := []string{"0.00", "12.34", "-12.34", "255.50", "99999999.99"}[g.pick(5)]
			return []any{types.KindMysqlDecimal, v}
		}
	case 5: // ENUM / SET
		var tp byte = mysql.TypeEnum
		if g.pick(2) == 1 {
			tp = mysql.TypeSet
		}
		ft := castFt(tp, 0, 8, 0)
		ft.SetCharset(charset.CharsetUTF8MB4)
		ft.SetCollate(charset.CollationUTF8MB4)
		ft.SetElems([]string{"a", "ff", "中文"})
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			if tp == mysql.TypeEnum {
				idx := uint64(1 + g.pick(3))
				name := []string{"a", "ff", "中文"}[idx-1]
				return []any{types.KindMysqlEnum, idx, vec.GoString(name), charset.CollationUTF8MB4}
			}
			mask := uint64(1 + g.pick(3))
			name := []string{"a", "ff", "a,ff"}[mask-1]
			return []any{types.KindMysqlSet, mask, vec.GoString(name), charset.CollationUTF8MB4}
		}
	default: // VectorFloat32 (triggers default error branch in HEX / UNHEX)
		ft := castFt(mysql.TypeTiDBVectorFloat32, 0, types.UnspecifiedLength, 0)
		return ft, func() []any {
			return []any{types.KindNull}
		}
	}
}

func castGenerateLenHex(vg *vec.Gen, g *castGen) {
	names := []string{
		ast.Length,
		ast.OctetLength,
		ast.BitLength,
		ast.CharLength,
		ast.CharacterLength,
		ast.Hex,
		ast.Unhex,
	}
	variant := func() int { return []int{0, 1, 2, 1, 2}[g.pick(5)] }

	// 1,050 randomized records across all 7 function names, binary/non-binary/int/double/decimal/
	// enum/set/vector/NULL inputs, constants, and wrong arg counts (0, 2).
	for i := 0; i < 1050; i++ {
		name := names[i%len(names)]
		kind := g.pick(6)
		if (name == ast.Hex || name == ast.Unhex) && i%35 == 0 {
			kind = 6 // VectorFloat32 default error branch
		}
		ft0, gen0 := g.lenHexCol(kind)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0}, n)

		var args []any
		switch {
		case i%41 == 0:
			if g.pick(2) == 0 {
				args = []any{}
			} else {
				args = []any{[]any{"col", 0}, []any{"col", 0}}
			}
		case kind != 6 && g.pick(7) == 0:
			args = []any{likeInNull()}
		case kind == 1 && g.pick(4) == 0:
			s := lenHexStrs[g.pick(len(lenHexStrs))]
			cft := castFt(mysql.TypeVarString, 0, len(s), 0)
			cft.SetCharset(charset.CharsetUTF8MB4)
			cft.SetCollate(charset.CollationUTF8MB4)
			args = []any{[]any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, sfFtIn(cft)}}
		case kind == 2 && g.pick(4) == 0:
			v := []int64{0, 1, -1, 255, math.MinInt64}[g.pick(5)]
			cft := castFt(mysql.TypeLonglong, 0, 20, 0)
			args = []any{[]any{"const", []any{types.KindInt64, v}, sfFtIn(cft)}}
		default:
			args = []any{[]any{"col", 0}}
		}
		vg.Add("lenhex", "lenhexbuild", variant(), name, args, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// Clone coverage for all 7 signatures.
	cloneSpecs := []struct {
		name string
		kind int
	}{
		{ast.Length, 1},
		{ast.BitLength, 1},
		{ast.CharLength, 0},
		{ast.CharLength, 1},
		{ast.Hex, 1},
		{ast.Hex, 2},
		{ast.Unhex, 1},
	}
	for i := 0; i < 140; i++ {
		sp := cloneSpecs[i%len(cloneSpecs)]
		ft0, gen0 := g.lenHexCol(sp.kind)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(4)
		rows := g.arRows([]func() []any{gen0}, n)
		args := []any{[]any{"col", 0}}
		steps := []int{0, 1, 2, 3}
		vg.Add("lenhexclone", "mathclone", g.pick(2), sp.name, args, g.mathCtx(), cols, rows, g.arSel(n), steps)
	}

	// P1-3 (#53730): ColumnSubstituteImpl LENGTH branch during constant propagation.
	// CollationUTF8MB4 ("utf8mb4_bin") and CollationUTF8 ("utf8_bin") block substituting
	// a constant into LENGTH(col); other collations (e.g. utf8mb4_general_ci, binary, latin1_bin)
	// and non-constant column substitutions proceed.
	p13Colls := [][2]string{
		{charset.CharsetUTF8MB4, charset.CollationUTF8MB4},
		{charset.CharsetUTF8, charset.CollationUTF8},
		{charset.CharsetUTF8MB4, "utf8mb4_general_ci"},
		{charset.CharsetLatin1, charset.CollationLatin1},
		{charset.CharsetBin, charset.CollationBin},
	}
	for i := 0; i < 60; i++ {
		c0 := p13Colls[i%len(p13Colls)]
		ft0 := castFt(mysql.TypeVarchar, 0, 32, 0)
		ft0.SetCharset(c0[0])
		ft0.SetCollate(c0[1])
		if c0[0] == charset.CharsetBin {
			ft0.AddFlag(mysql.BinaryFlag)
		}
		ft1 := ft0.Clone()
		cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
		s := []string{"a", "a ", "ab", "中文"}[g.pick(4)]
		cft := ft0.Clone()
		var con any
		if c0[0] == charset.CharsetBin {
			con = []any{"const", []any{types.KindBytes, hex.EncodeToString([]byte(s))}, sfFtIn(cft)}
		} else {
			con = []any{"const", []any{types.KindString, vec.GoString(s), c0[1]}, sfFtIn(cft)}
		}
		oneFt := castFt(mysql.TypeLonglong, 0, 1, 0)
		one := []any{"const", []any{types.KindInt64, int64(1)}, sfFtIn(oneFt)}
		lenCond := []any{"fn", ast.EQ, []any{[]any{"fn", ast.Length, []any{[]any{"col", 0}}}, one}}
		var eqCond any
		if i%5 == 4 {
			// Column-to-column equality (non-constant substitution into LENGTH)
			eqCond = []any{"fn", ast.EQ, []any{[]any{"col", 0}, []any{"col", 1}}}
		} else {
			eqCond = []any{"fn", ast.EQ, []any{[]any{"col", 0}, con}}
		}
		conds := []any{eqCond, lenCond}
		vg.Add("len53730", "cprop", 0, conds, []any{}, g.timeCtx(), cols, 0, false)
	}
}

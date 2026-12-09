package domains

// Domain "cast", CHARSET / COLLATION / COERCIBILITY (D08.9 MISC1a, appended at the end;
// earlier records are unchanged): charsetFunctionClass, coercibilityFunctionClass,
// collationFunctionClass, and their signatures builtinCharsetSig, builtinCoercibilitySig,
// builtinCollationSig (pkg/expression/builtin_info.go:756-861).
//   - "charsetinfobuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold of charset/collation/coercibility, then EvalExpr with vectorization
//     off and on — all three are non-vectorized and never evaluate args[0]).
//     Covers diverse charsets/collations (utf8mb4_general_ci, utf8mb4_unicode_ci,
//     utf8mb4_0900_ai_ci, utf8mb4_bin, utf8mb4_0900_bin, latin1_bin, gbk_chinese_ci, binary),
//     NULL, numeric/decimal/real/time/duration/ENUM/SET/binary columns & constants,
//     non-evaluated 1/0 expressions, constant folding, and wrong arg counts (0, 2).
//   - source "charsetinfoclone" (op "mathclone"): all 3 signatures cloned and evaluated.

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

func charsetInfoGoFuncs() []string {
	const ig = "pkg/expression/builtin_info.go:"
	return []string{
		ig + "charsetFunctionClass.getFunction",
		ig + "builtinCharsetSig.evalString",
		ig + "coercibilityFunctionClass.getFunction",
		ig + "builtinCoercibilitySig.evalInt",
		ig + "collationFunctionClass.getFunction",
		ig + "builtinCollationSig.evalString",
	}
}

func charsetInfoCloneGoFuncs() []string {
	const ig = "pkg/expression/builtin_info.go:"
	return []string{
		ig + "builtinCharsetSig.Clone",
		ig + "builtinCoercibilitySig.Clone",
		ig + "builtinCollationSig.Clone",
	}
}

func init() {
	castCoverage["charsetinfobuild"] = vec.Coverage{Min: 600, GoFuncs: charsetInfoGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, charsetInfoCloneGoFuncs()...)
	castCoverage["mathclone"] = c
	d := vec.Lookup("cast")
	d.Files = append(append([]string{}, d.Files...), "pkg/expression/builtin_info.go")
	for k, v := range castExemptD089Info() {
		d.Exempt[k] = v
	}
}

func castExecCharsetInfo(op string, p []json.RawMessage) any {
	if op != "charsetinfobuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

var charsetInfoPairs = [][2]string{
	{charset.CharsetUTF8MB4, "utf8mb4_general_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_unicode_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_0900_ai_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_bin"},
	{charset.CharsetUTF8MB4, "utf8mb4_0900_bin"},
	{charset.CharsetUTF8, charset.CollationUTF8},
	{charset.CharsetLatin1, charset.CollationLatin1},
	{charset.CharsetASCII, charset.CollationASCII},
	{charset.CharsetGBK, charset.CollationGBKChineseCI},
}

func (g *castGen) charsetInfoCol(kind int) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary string
		ft := castFt(mysql.TypeVarString, mysql.BinaryFlag, 32, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindBytes, hex.EncodeToString([]byte("abc"))}
		}
	case 1: // non-binary string with diverse charsets/collations
		pair := charsetInfoPairs[g.pick(len(charsetInfoPairs))]
		ft := castFt(mysql.TypeVarString, 0, 32, 0)
		ft.SetCharset(pair[0])
		ft.SetCollate(pair[1])
		return ft, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindString, vec.GoString("abc"), pair[1]}
		}
	case 2: // int
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindInt64, int64(42)}
		}
	case 3: // double
		ft := castFt(mysql.TypeDouble, 0, 22, -1)
		return ft, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindFloat64, math.Float64bits(3.14)}
		}
	case 4: // decimal
		ft := castFt(mysql.TypeNewDecimal, 0, 10, 2)
		return ft, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindMysqlDecimal, "12.34"}
		}
	case 5: // NULL column
		ft := castFt(mysql.TypeNull, 0, 0, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			return []any{types.KindNull}
		}
	default: // ENUM / SET
		var tp byte = mysql.TypeEnum
		if g.pick(2) == 1 {
			tp = mysql.TypeSet
		}
		pair := charsetInfoPairs[g.pick(4)]
		ft := castFt(tp, 0, 8, 0)
		ft.SetCharset(pair[0])
		ft.SetCollate(pair[1])
		ft.SetElems([]string{"a", "b"})
		return ft, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			if tp == mysql.TypeEnum {
				return []any{types.KindMysqlEnum, uint64(1), vec.GoString("a"), pair[1]}
			}
			return []any{types.KindMysqlSet, uint64(1), vec.GoString("a"), pair[1]}
		}
	}
}

func castGenerateCharsetInfo(vg *vec.Gen, g *castGen) {
	names := []string{ast.Charset, ast.Collation, ast.Coercibility}
	variant := func() int { return []int{0, 1, 2, 1, 2}[g.pick(5)] }

	// 720 randomized records across all 3 functions, column/constant/NULL/numeric/binary/charset
	// inputs, and wrong arg counts (0, 2).
	for i := 0; i < 720; i++ {
		name := names[i%3]
		ft0, gen0 := g.charsetInfoCol(g.pick(7))
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(4)
		rows := g.arRows([]func() []any{gen0}, n)

		var args []any
		switch {
		case i%31 == 0:
			// Wrong arg count: 0 or 2 args.
			if g.pick(2) == 0 {
				args = []any{}
			} else {
				args = []any{[]any{"col", 0}, []any{"col", 0}}
			}
		case g.pick(6) == 0:
			args = []any{likeInNull()}
		case g.pick(4) == 0:
			pair := charsetInfoPairs[g.pick(len(charsetInfoPairs))]
			cft := castFt(mysql.TypeVarString, 0, 3, 0)
			cft.SetCharset(pair[0])
			cft.SetCollate(pair[1])
			args = []any{[]any{"const", []any{types.KindString, vec.GoString("abc"), pair[1]}, sfFtIn(cft)}}
		case g.pick(5) == 0:
			cft := castFt(mysql.TypeLonglong, 0, 1, 0)
			args = []any{[]any{"const", []any{types.KindInt64, int64(1)}, sfFtIn(cft)}}
		default:
			args = []any{[]any{"col", 0}}
		}
		vg.Add("charsetinfo", "charsetinfobuild", variant(), name, args, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// Clone coverage for all 3 signatures.
	for i := 0; i < 90; i++ {
		name := names[i%3]
		ft0, gen0 := g.charsetInfoCol(i % 7)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(3)
		rows := g.arRows([]func() []any{gen0}, n)
		args := []any{[]any{"col", 0}}
		steps := []int{0, 1, 2, 3}
		vg.Add("charsetinfoclone", "mathclone", g.pick(2), name, args, g.mathCtx(), cols, rows, g.arSel(n), steps)
	}
}

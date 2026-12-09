package domains

// Domain "cast", UPPER / UCASE / LOWER / LCASE (D08.6 STR3a, appended at the end;
// earlier records are unchanged):
//   - "casefoldbuild": the "arbuild" op under its own op name covering lowerFunctionClass,
//     upperFunctionClass, builtinLower{,UTF8}Sig, builtinUpper{,UTF8}Sig (18 Go functions
//     across builtin_string.go and builtin_string_vec.go).
//   - source "casefoldclone" (op "mathclone"): all 4 signatures cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func caseFoldGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const vg = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "lowerFunctionClass.getFunction",
		sg + "builtinLowerSig.evalString",
		vg + "builtinLowerSig.vecEvalString",
		vg + "builtinLowerSig.vectorized",
		sg + "builtinLowerUTF8Sig.evalString",
		vg + "builtinLowerUTF8Sig.vecEvalString",
		vg + "builtinLowerUTF8Sig.vectorized",
		sg + "upperFunctionClass.getFunction",
		sg + "builtinUpperSig.evalString",
		vg + "builtinUpperSig.vecEvalString",
		vg + "builtinUpperSig.vectorized",
		sg + "builtinUpperUTF8Sig.evalString",
		vg + "builtinUpperUTF8Sig.vecEvalString",
		vg + "builtinUpperUTF8Sig.vectorized",
	}
}

func caseFoldCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinLowerSig.Clone",
		sg + "builtinLowerUTF8Sig.Clone",
		sg + "builtinUpperSig.Clone",
		sg + "builtinUpperUTF8Sig.Clone",
	}
}

func init() {
	castCoverage["casefoldbuild"] = vec.Coverage{Min: 600, GoFuncs: caseFoldGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, caseFoldCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecCaseFold(op string, p []json.RawMessage) any {
	if op != "casefoldbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

var caseFoldStrs = []string{
	"",
	"a",
	"Z",
	"AbCdEf",
	"hello WORLD 123",
	"café CAFÉ",
	"Ωω Σςσ",
	"ßİı",
	"中文AbC",
	"a😀B",
	"a\xff\xfeB",
	"\x80\xc0aZ",
}

var caseFoldGBKStrs = []string{
	"",
	"AbC",
	"hello WORLD",
	"ａｂｃＡＢＣ",
	"\x81\x41\x81\x61",
	"123xYz",
	"中文AbC",
}

var caseFoldCharsets = [][2]string{
	{charset.CharsetUTF8MB4, charset.CollationUTF8MB4},
	{charset.CharsetUTF8MB4, "utf8mb4_general_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_unicode_ci"},
	{charset.CharsetUTF8, charset.CollationUTF8},
	{charset.CharsetLatin1, charset.CollationLatin1},
	{charset.CharsetASCII, charset.CollationASCII},
	{charset.CharsetGBK, charset.CollationGBKChineseCI},
}

func (g *castGen) caseFoldCol(kind int) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary string
		flen := []int{32, types.UnspecifiedLength}[g.pick(2)]
		ft := castFt(mysql.TypeVarString, mysql.BinaryFlag, flen, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := caseFoldStrs[g.pick(len(caseFoldStrs))]
			return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
		}
	case 1: // non-binary string across UTF8MB4, UTF8, Latin1, ASCII, GBK
		pair := caseFoldCharsets[g.pick(len(caseFoldCharsets))]
		flen := []int{32, types.UnspecifiedLength}[g.pick(2)]
		ft := castFt(mysql.TypeVarString, 0, flen, 0)
		ft.SetCharset(pair[0])
		ft.SetCollate(pair[1])
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			if pair[0] == charset.CharsetGBK {
				s := caseFoldGBKStrs[g.pick(len(caseFoldGBKStrs))]
				return []any{types.KindString, vec.GoString(s), pair[1]}
			}
			if pair[0] == charset.CharsetLatin1 || pair[0] == charset.CharsetASCII {
				s := []string{"", "a", "Z", "AbCdEf", "hello WORLD 123"}[g.pick(5)]
				return []any{types.KindString, vec.GoString(s), pair[1]}
			}
			s := caseFoldStrs[g.pick(len(caseFoldStrs))]
			return []any{types.KindString, vec.GoString(s), pair[1]}
		}
	case 2: // int (exercises WrapWithCastAsString + SetBinFlagOrBinStr)
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindInt64, []int64{0, 1, -42, 12345}[g.pick(4)]}
		}
	default: // ENUM / SET
		var tp byte = mysql.TypeEnum
		if g.pick(2) == 1 {
			tp = mysql.TypeSet
		}
		ft := castFt(tp, 0, 8, 0)
		ft.SetCharset(charset.CharsetUTF8MB4)
		ft.SetCollate(charset.CollationUTF8MB4)
		ft.SetElems([]string{"AbC", "cafÉ", "Ωω"})
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			if tp == mysql.TypeEnum {
				idx := uint64(1 + g.pick(3))
				name := []string{"AbC", "cafÉ", "Ωω"}[idx-1]
				return []any{types.KindMysqlEnum, idx, vec.GoString(name), charset.CollationUTF8MB4}
			}
			mask := uint64(1 + g.pick(3))
			name := []string{"AbC", "cafÉ", "AbC,cafÉ"}[mask-1]
			return []any{types.KindMysqlSet, mask, vec.GoString(name), charset.CollationUTF8MB4}
		}
	}
}

func castGenerateCaseFold(vg *vec.Gen, g *castGen) {
	names := []string{ast.Lower, ast.Lcase, ast.Upper, ast.Ucase}
	variant := func() int { return []int{0, 1, 2, 1, 2}[g.pick(5)] }

	for i := 0; i < 720; i++ {
		name := names[i%len(names)]
		kind := []int{0, 1, 1, 1, 2, 3}[g.pick(6)]
		ft0, gen0 := g.caseFoldCol(kind)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0}, n)

		var args []any
		switch {
		case i%37 == 0:
			if g.pick(2) == 0 {
				args = []any{}
			} else {
				args = []any{[]any{"col", 0}, []any{"col", 0}}
			}
		case g.pick(7) == 0:
			args = []any{likeInNull()}
		case kind == 1 && g.pick(4) == 0:
			s := caseFoldStrs[g.pick(len(caseFoldStrs))]
			cft := castFt(mysql.TypeVarString, 0, len(s), 0)
			cft.SetCharset(charset.CharsetUTF8MB4)
			cft.SetCollate(charset.CollationUTF8MB4)
			args = []any{[]any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, sfFtIn(cft)}}
		default:
			args = []any{[]any{"col", 0}}
		}
		vg.Add("casefold", "casefoldbuild", variant(), name, args, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// Clone coverage for all 4 signatures.
	cloneSpecs := []struct {
		name string
		kind int
	}{
		{ast.Lower, 0},
		{ast.Lower, 1},
		{ast.Upper, 0},
		{ast.Upper, 1},
	}
	for i := 0; i < 80; i++ {
		sp := cloneSpecs[i%len(cloneSpecs)]
		ft0, gen0 := g.caseFoldCol(sp.kind)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(4)
		rows := g.arRows([]func() []any{gen0}, n)
		args := []any{[]any{"col", 0}}
		steps := []int{0, 1, 2, 3}
		vg.Add("casefoldclone", "mathclone", g.pick(2), sp.name, args, g.mathCtx(), cols, rows, g.arSel(n), steps)
	}
}

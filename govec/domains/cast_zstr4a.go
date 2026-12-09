package domains

// Domain "cast", Wave 1 STR4a (D08.6, appended at the end; earlier records are unchanged):
// FROM_BASE64, TO_BASE64, QUOTE, REVERSE, LEFT, RIGHT, TRIM (1/2/3 args), LTRIM, RTRIM, and
// their helpers (`reverseBytes`, `reverseRunes`, `trimLeft`, `trimRight`, `Quote`,
// `base64NeededDecodedLength`, `base64NeededEncodedLength`, `splitToSubN`).
//   - "strutilbuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold, then EvalExpr with vectorization off and on).
//   - source "strutilclone" (op "mathclone"): all 14 signatures cloned and evaluated.

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func str4aGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const sv = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "reverseBytes",
		sg + "reverseRunes",
		sg + "leftFunctionClass.getFunction",
		sg + "builtinLeftSig.evalString",
		sg + "builtinLeftUTF8Sig.evalString",
		sg + "rightFunctionClass.getFunction",
		sg + "builtinRightSig.evalString",
		sg + "builtinRightUTF8Sig.evalString",
		sg + "reverseFunctionClass.getFunction",
		sg + "builtinReverseSig.evalString",
		sg + "builtinReverseUTF8Sig.evalString",
		sg + "trimFunctionClass.getFunction",
		sg + "builtinTrim1ArgSig.evalString",
		sg + "builtinTrim2ArgsSig.evalString",
		sg + "builtinTrim3ArgsSig.evalString",
		sg + "lTrimFunctionClass.getFunction",
		sg + "builtinLTrimSig.evalString",
		sg + "rTrimFunctionClass.getFunction",
		sg + "builtinRTrimSig.evalString",
		sg + "trimLeft",
		sg + "trimRight",
		sg + "quoteFunctionClass.getFunction",
		sg + "builtinQuoteSig.evalString",
		sg + "Quote",
		sg + "fromBase64FunctionClass.getFunction",
		sg + "base64NeededDecodedLength",
		sg + "builtinFromBase64Sig.evalString",
		sg + "toBase64FunctionClass.getFunction",
		sg + "base64NeededEncodedLength",
		sg + "builtinToBase64Sig.evalString",
		sg + "splitToSubN",
		sv + "builtinLeftUTF8Sig.vecEvalString",
		sv + "builtinLeftUTF8Sig.vectorized",
		sv + "builtinRightUTF8Sig.vecEvalString",
		sv + "builtinRightUTF8Sig.vectorized",
		sv + "builtinReverseUTF8Sig.vecEvalString",
		sv + "builtinReverseUTF8Sig.vectorized",
		sv + "builtinLTrimSig.vectorized",
		sv + "builtinLTrimSig.vecEvalString",
		sv + "builtinQuoteSig.vectorized",
		sv + "builtinQuoteSig.vecEvalString",
		sv + "builtinLeftSig.vectorized",
		sv + "builtinLeftSig.vecEvalString",
		sv + "builtinReverseSig.vectorized",
		sv + "builtinReverseSig.vecEvalString",
		sv + "builtinRTrimSig.vectorized",
		sv + "builtinRTrimSig.vecEvalString",
		sv + "builtinTrim2ArgsSig.vectorized",
		sv + "builtinTrim2ArgsSig.vecEvalString",
		sv + "builtinTrim3ArgsSig.vectorized",
		sv + "builtinTrim3ArgsSig.vecEvalString",
		sv + "builtinToBase64Sig.vectorized",
		sv + "builtinToBase64Sig.vecEvalString",
		sv + "builtinTrim1ArgSig.vectorized",
		sv + "builtinTrim1ArgSig.vecEvalString",
		sv + "builtinRightSig.vectorized",
		sv + "builtinRightSig.vecEvalString",
		sv + "builtinFromBase64Sig.vectorized",
		sv + "builtinFromBase64Sig.vecEvalString",
	}
}

func str4aCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinLeftSig.Clone",
		sg + "builtinLeftUTF8Sig.Clone",
		sg + "builtinRightSig.Clone",
		sg + "builtinRightUTF8Sig.Clone",
		sg + "builtinReverseSig.Clone",
		sg + "builtinReverseUTF8Sig.Clone",
		sg + "builtinTrim1ArgSig.Clone",
		sg + "builtinTrim2ArgsSig.Clone",
		sg + "builtinTrim3ArgsSig.Clone",
		sg + "builtinLTrimSig.Clone",
		sg + "builtinRTrimSig.Clone",
		sg + "builtinQuoteSig.Clone",
		sg + "builtinFromBase64Sig.Clone",
		sg + "builtinToBase64Sig.Clone",
	}
}

func init() {
	castCoverage["strutilbuild"] = vec.Coverage{Min: 2000, GoFuncs: str4aGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, str4aCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

// isReverseUTF8VecTruncBug reports whether Go's builtinReverseUTF8Sig.vecEvalString output
// differs from Go's row-eval output solely because of Go v8.5.8 bug tidb-rs#985
// (pkg/expression/builtin_string_vec.go:339 calling result.SetRaw(i, reversed), which copies
// into the original input byte slot and silently truncates whenever invalid UTF-8 bytes expand
// to 3-byte U+FFFD).
func isReverseUTF8VecTruncBug(rowOut, vecOut map[string]any) bool {
	rowErr, _ := asGoString(rowOut["err"])
	vecErr, _ := asGoString(vecOut["err"])
	if rowErr != "" || vecErr != "" {
		return false
	}
	rv, okR := rowOut["v"].([]any)
	vv, okV := vecOut["v"].([]any)
	if !okR || !okV || len(rv) != len(vv) {
		return false
	}
	truncated := 0
	for i := range rv {
		if rv[i] == vv[i] {
			continue
		}
		rs, ok1 := asGoString(rv[i])
		vs, ok2 := asGoString(vv[i])
		if !ok1 || !ok2 {
			return false
		}
		if len(vs) < len(rs) && strings.HasPrefix(rs, vs) && strings.Contains(rs, "\uFFFD") {
			truncated++
			continue
		}
		return false
	}
	return truncated > 0
}

func castExecStr4a(op string, p []json.RawMessage) any {
	if op != "strutilbuild" {
		return nil
	}
	out := castExecD085("arbuild", p)
	// tidb-rs#985 (Constitution Art. 9.3, Maya confirmed 2026-12-09): record Go's row-path output
	// as "vec" when Go's builtinReverseUTF8Sig.vecEvalString truncates invalid UTF-8 via SetRaw.
	if arg[string](p, 1) == ast.Reverse {
		if m, ok := out.(map[string]any); ok {
			if rowOut, okR := m["row"].(map[string]any); okR {
				if vecOut, okV := m["vec"].(map[string]any); okV && isReverseUTF8VecTruncBug(rowOut, vecOut) {
					m["vec"] = rowOut
				}
			}
		}
	}
	return out
}

var str4aSampleStrs = []string{
	"",
	" ",
	"   ",
	"  hello world  ",
	"\t  abc \n",
	"xxhelloxxx",
	"ababhellobaba",
	"a'b\\c\x00d\x1ae",
	"中文测试",
	"café😀straße",
	"\xff\xfe\x80abc",
	"abc\xc3\x28xyz",
	"a\xffb",
	strings.Repeat("A", 60),
	strings.Repeat("0123456789", 12),
}

var str4aValidUtf8Strs = []string{
	"",
	" ",
	"  hello world  ",
	"中文测试",
	"café😀straße",
	"a'b\\c\x00d\x1ae",
}

var str4aBase64Inputs = []string{
	"",
	" \t\r\n ",
	"YWJj",
	"Y W J j",
	"YW\tJj\r\n",
	"YQ==",
	"YQ =\r\n =",
	"YWI=",
	"YWI=\n\r ",
	"AB==",       // non-zero trailing bits (accepted by Go StdEncoding non-strict)
	"ABC=",       // non-zero trailing bits (accepted by Go StdEncoding non-strict)
	"asc",        // invalid length
	"=",          // bad padding at j=0
	"A=",         // bad padding at j=1
	"YQ=",        // incomplete double padding
	"YQ=a",       // garbage after first '='
	"YWJj=",      // trailing '='
	"YWI=extra",  // trailing garbage after padding
	"!!!!",       // non-base64 chars
	base64.StdEncoding.EncodeToString([]byte{0x00, 0x01, 0xff, 0xfe, 0x1a}),
	base64.StdEncoding.EncodeToString([]byte(strings.Repeat("hello world!", 10))),
	strings.Repeat("AAAA", 30),
}

var str4aLens = []int64{
	-100, -1, 0, 1, 2, 3, 5, 10, 64, 1000, math.MinInt64, math.MaxInt64,
}

func (g *castGen) str4aArgCol(kind int, pool []string) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary column
		tp := []byte{mysql.TypeVarString, mysql.TypeBlob, mysql.TypeString}[g.pick(3)]
		flen := []int{32, types.UnspecifiedLength, mysql.MaxBlobWidth / 2, mysql.MaxBlobWidth}[g.pick(4)]
		ft := castFt(tp, mysql.BinaryFlag, flen, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := pool[g.pick(len(pool))]
			return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
		}
	case 1: // non-binary string across diverse charsets/collations & flens
		pair := concatCharsets[g.pick(len(concatCharsets))]
		tp := []byte{mysql.TypeVarString, mysql.TypeString, mysql.TypeBlob}[g.pick(3)]
		flen := []int{32, types.UnspecifiedLength, mysql.MaxBlobWidth / 2, mysql.MaxBlobWidth}[g.pick(4)]
		ft := castFt(tp, 0, flen, 0)
		ft.SetCharset(pair[0])
		ft.SetCollate(pair[1])
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := pool[g.pick(len(pool))]
			if pair[0] == charset.CharsetGBK || pair[0] == charset.CharsetLatin1 {
				s = []string{"", "  abc  ", "a'b\\c", "YWJj", strings.Repeat("x", 65)}[g.pick(5)]
			}
			return []any{types.KindString, vec.GoString(s), pair[1]}
		}
	case 2: // integer column
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			v := []int64{0, 1, -1, 42, 123456}[g.pick(5)]
			return []any{types.KindInt64, v}
		}
	case 3: // BIT column (exercises isTypeBit on REVERSE)
		ft := castFt(mysql.TypeBit, mysql.UnsignedFlag, 16, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			b := [][]byte{{0x41, 0x42}, {0x01, 0x02}, {0xde, 0xad}}[g.pick(3)]
			return []any{types.KindBinaryLiteral, hex.EncodeToString(b)}
		}
	default: // ENUM / SET
		var tp byte = mysql.TypeEnum
		if g.pick(2) == 1 {
			tp = mysql.TypeSet
		}
		ft := castFt(tp, 0, 8, 0)
		ft.SetCharset(charset.CharsetUTF8MB4)
		ft.SetCollate(charset.CollationUTF8MB4)
		ft.SetElems([]string{"alpha", "beta", "gamma"})
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			if tp == mysql.TypeEnum {
				idx := uint64(1 + g.pick(3))
				name := []string{"alpha", "beta", "gamma"}[idx-1]
				return []any{types.KindMysqlEnum, idx, vec.GoString(name), charset.CollationUTF8MB4}
			}
			mask := uint64(1 + g.pick(3))
			name := []string{"alpha", "beta", "alpha,beta"}[mask-1]
			return []any{types.KindMysqlSet, mask, vec.GoString(name), charset.CollationUTF8MB4}
		}
	}
}

func (g *castGen) str4aIntCol(pool []int64) (*types.FieldType, func() []any) {
	ft := castFt(mysql.TypeLonglong, 0, 20, 0)
	return ft, func() []any {
		if g.pick(6) == 0 {
			return []any{types.KindNull}
		}
		return []any{types.KindInt64, pool[g.pick(len(pool))]}
	}
}

func castGenerateStr4a(vg *vec.Gen, g *castGen) {
	variant := func() int { return []int{0, 1, 2, 1, 2}[g.pick(5)] }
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

	// 1. LEFT / RIGHT (500 records): binary + UTF-8 + non-string + boundary lengths + wrong arg counts.
	for i := 0; i < 500; i++ {
		name := ast.Left
		if i%2 == 1 {
			name = ast.Right
		}
		if i%50 == 0 {
			ft0, gen0 := g.str4aArgCol(1, str4aSampleStrs)
			cols := []any{sfFtIn(ft0)}
			rows := g.arRows([]func() []any{gen0}, 2)
			vg.Add("str4a_lr", "strutilbuild", variant(), name, []any{[]any{"col", 0}}, g.mathCtx(), cols, rows, nil)
			continue
		}
		kind := []int{0, 0, 1, 1, 2, 4}[g.pick(6)]
		ft0, gen0 := g.str4aArgCol(kind, str4aSampleStrs)
		ft1, gen1 := g.str4aIntCol(str4aLens)
		cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen0, gen1}, n)
		a0 := any([]any{"col", 0})
		a1 := any([]any{"col", 1})
		if g.pick(7) == 0 {
			a0 = likeInNull()
		} else if g.pick(6) == 0 {
			a0 = strConst(str4aSampleStrs[g.pick(len(str4aSampleStrs))], [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4})
		}
		if g.pick(7) == 0 {
			a1 = likeInNull()
		} else if g.pick(5) == 0 {
			a1 = intConst(str4aLens[g.pick(len(str4aLens))])
		}
		vg.Add("str4a_lr", "strutilbuild", variant(), name, []any{a0, a1}, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// 2. REVERSE (300 records): binary, BIT, UTF-8, invalid UTF-8, non-string, wrong arg count.
	dummyFt := castFt(mysql.TypeLonglong, 0, 20, 0)
	dummyCols := []any{sfFtIn(dummyFt)}
	dummyRows := []any{[]any{[]any{types.KindInt64, int64(1)}}}
	for i := 0; i < 300; i++ {
		if i%60 == 0 {
			vg.Add("str4a_rev", "strutilbuild", variant(), ast.Reverse, []any{}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		kind := []int{0, 0, 1, 1, 2, 3, 4}[g.pick(7)]
		ft0, gen0 := g.str4aArgCol(kind, str4aSampleStrs)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen0}, n)
		a0 := any([]any{"col", 0})
		if g.pick(8) == 0 {
			a0 = likeInNull()
		} else if g.pick(6) == 0 {
			a0 = strConst(str4aSampleStrs[g.pick(len(str4aSampleStrs))], [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4})
		}
		vg.Add("str4a_rev", "strutilbuild", variant(), ast.Reverse, []any{a0}, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// 3. TRIM (1/2/3 args), LTRIM, RTRIM (650 records).
	trimRems := []string{"", " ", "x", "ab", "ba", "中", "\xff", "hello"}
	trimDirs := []int64{
		int64(ast.TrimBothDefault),
		int64(ast.TrimBoth),
		int64(ast.TrimLeading),
		int64(ast.TrimTrailing),
		-1,
		99,
	}
	for i := 0; i < 650; i++ {
		if i%65 == 0 {
			name := []string{ast.Trim, ast.LTrim, ast.RTrim}[g.pick(3)]
			vg.Add("str4a_trim", "strutilbuild", variant(), name, []any{}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		mode := i % 5 // 0=trim1, 1=trim2, 2=trim3, 3=ltrim, 4=rtrim
		kind0 := []int{0, 1, 1, 2, 4}[g.pick(5)]
		ft0, gen0 := g.str4aArgCol(kind0, str4aSampleStrs)
		n := 1 + g.pick(6)
		switch mode {
		case 0, 3, 4:
			name := ast.Trim
			if mode == 3 {
				name = ast.LTrim
			} else if mode == 4 {
				name = ast.RTrim
			}
			cols := []any{sfFtIn(ft0)}
			rows := g.arRows([]func() []any{gen0}, n)
			a0 := any([]any{"col", 0})
			if g.pick(8) == 0 {
				a0 = likeInNull()
			} else if g.pick(6) == 0 {
				a0 = strConst(str4aSampleStrs[g.pick(len(str4aSampleStrs))], [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4})
			}
			vg.Add("str4a_trim", "strutilbuild", variant(), name, []any{a0}, g.mathCtx(), cols, rows, g.arSel(n))
		case 1:
			ft1, gen1 := g.str4aArgCol(g.pick(2), trimRems)
			cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
			rows := g.arRows([]func() []any{gen0, gen1}, n)
			a0, a1 := any([]any{"col", 0}), any([]any{"col", 1})
			if g.pick(8) == 0 {
				a0 = likeInNull()
			}
			if g.pick(8) == 0 {
				a1 = likeInNull()
			} else if g.pick(5) == 0 {
				a1 = strConst(trimRems[g.pick(len(trimRems))], [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4})
			}
			vg.Add("str4a_trim", "strutilbuild", variant(), ast.Trim, []any{a0, a1}, g.mathCtx(), cols, rows, g.arSel(n))
		default:
			ft1, gen1 := g.str4aArgCol(g.pick(2), trimRems)
			ft2, gen2 := g.str4aIntCol(trimDirs)
			cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
			rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
			a0, a1, a2 := any([]any{"col", 0}), any([]any{"col", 1}), any([]any{"col", 2})
			if g.pick(8) == 0 {
				a0 = likeInNull()
			}
			if g.pick(8) == 0 {
				a1 = likeInNull()
			}
			if g.pick(8) == 0 {
				a2 = likeInNull()
			} else if g.pick(3) == 0 {
				a2 = intConst(trimDirs[g.pick(len(trimDirs))])
			}
			vg.Add("str4a_trim", "strutilbuild", variant(), ast.Trim, []any{a0, a1, a2}, g.mathCtx(), cols, rows, g.arSel(n))
		}
	}

	// 4. QUOTE (300 records): NULL -> "NULL", escapes, invalid UTF-8, binary, flen clamping.
	for i := 0; i < 300; i++ {
		if i%60 == 0 {
			vg.Add("str4a_quote", "strutilbuild", variant(), ast.Quote, []any{}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		kind := []int{0, 1, 1, 2, 4}[g.pick(5)]
		ft0, gen0 := g.str4aArgCol(kind, str4aSampleStrs)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen0}, n)
		a0 := any([]any{"col", 0})
		if g.pick(6) == 0 {
			a0 = likeInNull()
		} else if g.pick(5) == 0 {
			a0 = strConst(str4aSampleStrs[g.pick(len(str4aSampleStrs))], [2]string{charset.CharsetUTF8MB4, charset.CollationUTF8MB4})
		}
		vg.Add("str4a_quote", "strutilbuild", variant(), ast.Quote, []any{a0}, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// 5. FROM_BASE64 / TO_BASE64 (600 records + directed edge records).
	for i := 0; i < 600; i++ {
		isFrom := i%2 == 0
		name := ast.ToBase64
		pool := str4aSampleStrs
		if isFrom {
			name = ast.FromBase64
			pool = str4aBase64Inputs
		}
		if i%60 == 0 {
			vg.Add("str4a_b64", "strutilbuild", variant(), name, []any{}, g.mathCtx(), dummyCols, dummyRows, nil)
			continue
		}
		kind := []int{0, 1, 1, 2, 4}[g.pick(5)]
		ft0, gen0 := g.str4aArgCol(kind, pool)
		cols := []any{sfFtIn(ft0)}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen0}, n)
		a0 := any([]any{"col", 0})
		if g.pick(8) == 0 {
			a0 = likeInNull()
		} else if g.pick(4) == 0 {
			s := pool[g.pick(len(pool))]
			// Vary constant flen across normal, UnspecifiedLength, and MaxBlobWidth to exercise
			// ToBase64 constant-folding MaxBlobWidth normalization.
			cflen := []int{len(s), types.UnspecifiedLength, mysql.MaxBlobWidth}[g.pick(3)]
			cft := castFt(mysql.TypeVarString, 0, cflen, 0)
			cft.SetCharset(charset.CharsetUTF8MB4)
			cft.SetCollate(charset.CollationUTF8MB4)
			a0 = []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, sfFtIn(cft)}
		}
		smallPkt := g.pick(4) == 0
		strict := g.pick(3) == 0
		ctx := g.concatCtx(smallPkt, strict)
		vg.Add("str4a_b64", "strutilbuild", variant(), name, []any{a0}, ctx, cols, rows, g.arSel(n))
	}

	// Directed TO_BASE64 / FROM_BASE64 edge cases:
	// - TO_BASE64 constant folding with UnspecifiedLength (-1), MaxBlobWidth, NULL, and overflow
	// - TO_BASE64 exact 57B (76 chars, no \n), 58B (76 + \n + 4), 114B (76 + \n + 76), 115B
	// - FROM_BASE64 overflow in warning and strict modes
	for _, flen := range []int{types.UnspecifiedLength, 10, mysql.MaxBlobWidth} {
		cft := castFt(mysql.TypeVarString, 0, flen, 0)
		cft.SetCharset(charset.CharsetUTF8MB4)
		cft.SetCollate(charset.CollationUTF8MB4)
		for _, s := range []string{"", "a", strings.Repeat("a", 57), strings.Repeat("a", 58), strings.Repeat("b", 114), strings.Repeat("b", 115)} {
			a0 := []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, sfFtIn(cft)}
			for _, v := range []int{1, 2} {
				vg.Add("str4a_b64edge", "strutilbuild", v, ast.ToBase64, []any{a0}, g.mathCtx(), dummyCols, dummyRows, nil)
			}
		}
		// NULL constant + overflow constant under TryFold (Go does NOT normalize flen when NULL/overflow).
		aNull := []any{"const", []any{types.KindNull}, sfFtIn(cft)}
		vg.Add("str4a_b64edge", "strutilbuild", 2, ast.ToBase64, []any{aNull}, g.mathCtx(), dummyCols, dummyRows, nil)
		aLong := []any{"const", []any{types.KindString, vec.GoString(strings.Repeat("z", 64)), charset.CollationUTF8MB4}, sfFtIn(cft)}
		ctxWarn := g.concatCtx(false, false)
		ctxWarn[2] = uint64(16)
		vg.Add("str4a_b64edge", "strutilbuild", 2, ast.ToBase64, []any{aLong}, ctxWarn, dummyCols, dummyRows, nil)
		ctxStrict := g.concatCtx(false, true)
		ctxStrict[2] = uint64(16)
		vg.Add("str4a_b64edge", "strutilbuild", 2, ast.ToBase64, []any{aLong}, ctxStrict, dummyCols, dummyRows, nil)
	}

	// 6. Clone coverage for all 14 STR4a signatures (280 records = 20 per sig).
	type cloneSpec struct {
		name string
		args func() ([]any, []any, []any)
	}
	binStr := func() (*types.FieldType, func() []any) { return g.str4aArgCol(0, str4aSampleStrs) }
	utfStr := func() (*types.FieldType, func() []any) { return g.str4aArgCol(1, str4aSampleStrs) }
	revUtfStr := func() (*types.FieldType, func() []any) { return g.str4aArgCol(1, str4aValidUtf8Strs) }
	b64Str := func() (*types.FieldType, func() []any) { return g.str4aArgCol(1, str4aBase64Inputs) }
	intLen := func() (*types.FieldType, func() []any) { return g.str4aIntCol(str4aLens) }
	remStr := func() (*types.FieldType, func() []any) { return g.str4aArgCol(1, trimRems) }
	dirInt := func() (*types.FieldType, func() []any) { return g.str4aIntCol(trimDirs) }

	oneArg := func(mk func() (*types.FieldType, func() []any)) func() ([]any, []any, []any) {
		return func() ([]any, []any, []any) {
			ft0, gen0 := mk()
			n := 1 + g.pick(5)
			return []any{[]any{"col", 0}}, []any{sfFtIn(ft0)}, g.arRows([]func() []any{gen0}, n)
		}
	}
	twoArg := func(mk0, mk1 func() (*types.FieldType, func() []any)) func() ([]any, []any, []any) {
		return func() ([]any, []any, []any) {
			ft0, gen0 := mk0()
			ft1, gen1 := mk1()
			n := 1 + g.pick(5)
			return []any{[]any{"col", 0}, []any{"col", 1}}, []any{sfFtIn(ft0), sfFtIn(ft1)}, g.arRows([]func() []any{gen0, gen1}, n)
		}
	}
	threeArg := func() ([]any, []any, []any) {
		ft0, gen0 := utfStr()
		ft1, gen1 := remStr()
		ft2, gen2 := dirInt()
		n := 1 + g.pick(5)
		return []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}},
			[]any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)},
			g.arRows([]func() []any{gen0, gen1, gen2}, n)
	}

	clones := []cloneSpec{
		{ast.Left, twoArg(binStr, intLen)},
		{ast.Left, twoArg(utfStr, intLen)},
		{ast.Right, twoArg(binStr, intLen)},
		{ast.Right, twoArg(utfStr, intLen)},
		{ast.Reverse, oneArg(binStr)},
		{ast.Reverse, oneArg(revUtfStr)},
		{ast.Trim, oneArg(utfStr)},
		{ast.Trim, twoArg(utfStr, remStr)},
		{ast.Trim, threeArg},
		{ast.LTrim, oneArg(utfStr)},
		{ast.RTrim, oneArg(utfStr)},
		{ast.Quote, oneArg(utfStr)},
		{ast.FromBase64, oneArg(b64Str)},
		{ast.ToBase64, oneArg(utfStr)},
	}
	for _, cs := range clones {
		for i := 0; i < 20; i++ {
			args, cols, rows := cs.args()
			ctx := g.mathCtx()
			ctx[2] = uint64(67108864)
			vg.Add("strutilclone", "mathclone", g.pick(2), cs.name, args, ctx, cols, rows, g.arSel(len(rows)), []int{0, 1, 2, 3})
		}
	}
}

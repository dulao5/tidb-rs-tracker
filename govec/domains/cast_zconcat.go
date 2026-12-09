package domains

// Domain "cast", CONCAT / CONCAT_WS (D08.6 STR1, appended at the end; earlier records are
// unchanged): concatFunctionClass, concatWSFunctionClass, addBinFlag, builtinConcatSig, and
// builtinConcatWSSig (pkg/expression/builtin_string.go:185, 272-438 and
// pkg/expression/builtin_string_vec.go:348-398, 622-690).
//   - "concatbuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold of concat/concat_ws, then EvalExpr with vectorization off and on).
//     Covers 1..4 args for CONCAT and 2..5 args for CONCAT_WS, multiple charsets/collations
//     (utf8mb4_general_ci, utf8mb4_unicode_ci, utf8mb4_0900_ai_ci, utf8mb4_bin,
//     utf8mb4_0900_bin, latin1_bin, gbk_chinese_ci, binary), non-string / ENUM / SET / NULL
//     args, UnspecifiedLength (-1) and MaxBlobWidth flen clamping, empty strings vs NULLs,
//     multibyte/invalid UTF-8 bytes, max_allowed_packet overflow in warning and strict modes,
//     and wrong arg counts (0 for CONCAT; 0, 1 for CONCAT_WS).
//     NOTE (Ruling R65, tidb-rs#969, Constitution Art. 9.3): Go v8.5.8's
//     builtinConcatWSSig.vecEvalString (builtin_string_vec.go:670) checks row index `i > 1`
//     instead of arg index `j > 1` for max_allowed_packet, causing both under-counting on rows
//     0..1 (bypassing the limit) and over-counting on rows >= 2 (false NULL + spurious 1301 on
//     j == 1). On records hitting either direction of #969, castExecConcat still runs Go's
//     vecEvalString for coverage but records Go's row-path output as "vec" (matching Go
//     row-eval and MySQL) so replay pins the correct behavior rather than Go's bug.
//   - source "concatclone" (op "mathclone"): both signatures cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func concatGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const sv = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "addBinFlag",
		sg + "concatFunctionClass.getFunction",
		sg + "concatWSFunctionClass.getFunction",
		sg + "builtinConcatSig.evalString",
		sg + "builtinConcatWSSig.evalString",
		sv + "builtinConcatSig.vectorized",
		sv + "builtinConcatSig.vecEvalString",
		sv + "builtinConcatWSSig.vectorized",
		sv + "builtinConcatWSSig.vecEvalString",
	}
}

func concatCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinConcatSig.Clone",
		sg + "builtinConcatWSSig.Clone",
	}
}

func init() {
	castCoverage["concatbuild"] = vec.Coverage{Min: 1000, GoFuncs: concatGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, concatCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func asGoString(v any) (string, bool) {
	switch s := v.(type) {
	case string:
		return s, true
	case vec.GoString:
		return string(s), true
	default:
		return "", false
	}
}

func isConcatWSPacketOverflowMsg(s string) bool {
	return strings.Contains(s, "1301") && strings.Contains(s, "concat_ws()")
}

// isConcatWSVecPacketBug reports whether Go's vecEvalString output differs from Go's row-eval
// output solely because of Go v8.5.8 bug tidb-rs#969 (builtin_string_vec.go:670 checking row
// index `i > 1` instead of arg index `j > 1` for max_allowed_packet):
//   - Direction 1 (under-count on rows i < 2): Go vec skips separator length even for j > 1,
//     returning non-NULL instead of NULL (fewer 1301 warnings, or no strict 1301 error).
//   - Direction 2 (over-count on rows i >= 2): Go vec adds separator length even for j == 1,
//     returning false NULL instead of non-NULL (extra 1301 warnings, or strict 1301 error).
func isConcatWSVecPacketBug(rowOut, vecOut map[string]any) bool {
	rowErr, _ := asGoString(rowOut["err"])
	vecErr, _ := asGoString(vecOut["err"])
	// Strict mode: either row failed with Error 1301 while vec bypassed (direction 1),
	// or vec falsely failed with Error 1301 while row succeeded (direction 2).
	if rowErr != "" && vecErr == "" && isConcatWSPacketOverflowMsg(rowErr) {
		return true
	}
	if rowErr == "" && vecErr != "" && isConcatWSPacketOverflowMsg(vecErr) {
		return true
	}
	if rowErr != "" || vecErr != "" {
		return false
	}
	rv, okR := rowOut["v"].([]any)
	vv, okV := vecOut["v"].([]any)
	if !okR || !okV || len(rv) != len(vv) {
		return false
	}
	undercount, overcount := 0, 0
	for i := range rv {
		if i < 2 && rv[i] == nil && vv[i] != nil {
			undercount++
			continue
		}
		if i >= 2 && rv[i] != nil && vv[i] == nil {
			overcount++
			continue
		}
		if rv[i] != vv[i] {
			return false
		}
	}
	if undercount == 0 && overcount == 0 {
		return false
	}
	// Verify warning delta matches exactly `undercount - overcount` 1301 concat_ws warnings.
	rw, _ := rowOut["warns"].([]any)
	vw, _ := vecOut["warns"].([]any)
	if len(rw)-len(vw) != undercount-overcount {
		return false
	}
	row1301, vec1301 := 0, 0
	for _, w := range rw {
		if pair, ok := w.([]any); ok && len(pair) == 2 {
			if msg, ok := asGoString(pair[1]); ok && isConcatWSPacketOverflowMsg(msg) {
				row1301++
			}
		}
	}
	for _, w := range vw {
		if pair, ok := w.([]any); ok && len(pair) == 2 {
			if msg, ok := asGoString(pair[1]); ok && isConcatWSPacketOverflowMsg(msg) {
				vec1301++
			}
		}
	}
	return row1301-vec1301 == undercount-overcount
}

func castExecConcat(op string, p []json.RawMessage) any {
	if op != "concatbuild" {
		return nil
	}
	out := castExecD085("arbuild", p)
	// Ruling R65 (tidb-rs#969, Constitution Art. 9.3): record Go's row-path output as "vec"
	// when Go's vecEvalString hits the row-index `i > 1` max_allowed_packet bug.
	if arg[string](p, 1) == ast.ConcatWS {
		if m, ok := out.(map[string]any); ok {
			if rowOut, okR := m["row"].(map[string]any); okR {
				if vecOut, okV := m["vec"].(map[string]any); okV && isConcatWSVecPacketBug(rowOut, vecOut) {
					m["vec"] = rowOut
				}
			}
		}
	}
	return out
}

var concatCharsets = [][2]string{
	{charset.CharsetUTF8MB4, "utf8mb4_general_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_unicode_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_0900_ai_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_bin"},
	{charset.CharsetUTF8MB4, "utf8mb4_0900_bin"},
	{charset.CharsetLatin1, charset.CollationLatin1},
	{charset.CharsetGBK, charset.CollationGBKChineseCI},
}

var concatStrs = []string{
	"",
	"a",
	",",
	"-",
	"hello",
	"world",
	"中文",
	"café",
	"a😀b",
	"\x00\x01\x02",
	"\xff\xfe",
	"0123456789abcdef",
	strings.Repeat("x", 16),
}

func (g *castGen) concatStrCol(kind int) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary column
		tp := []byte{mysql.TypeVarString, mysql.TypeBlob, mysql.TypeString}[g.pick(3)]
		flen := []int{32, types.UnspecifiedLength, mysql.MaxBlobWidth}[g.pick(3)]
		ft := castFt(tp, mysql.BinaryFlag, flen, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := concatStrs[g.pick(len(concatStrs))]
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
			s := concatStrs[g.pick(len(concatStrs))]
			if pair[0] == charset.CharsetGBK || pair[0] == charset.CharsetLatin1 {
				// Keep ASCII/valid bytes for GBK/Latin1 column values.
				s = []string{"", "a", ",", "hello", "123", strings.Repeat("x", 12)}[g.pick(6)]
			}
			return []any{types.KindString, vec.GoString(s), pair[1]}
		}
	case 2: // integer column (exercises WrapWithCastAsString + addBinFlag)
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			v := []int64{0, 1, -1, 42, 123456789}[g.pick(5)]
			return []any{types.KindInt64, v}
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

func (g *castGen) concatCtx(smallPacket bool, strict bool) []any {
	c := g.mathCtx()
	if smallPacket {
		c[2] = uint64([]int{8, 16, 24, 32, 64}[g.pick(5)])
	}
	if strict {
		c[0] = uint16(0)
	} else {
		c[0] = uint16(types.FlagTruncateAsWarning)
	}
	return c
}

func castGenerateConcat(vg *vec.Gen, g *castGen) {
	variant := func() int { return []int{0, 1, 2, 1, 2}[g.pick(5)] }

	// 1,200 randomized CONCAT and CONCAT_WS records across charsets, binary/non-binary,
	// non-string types, UnspecifiedLength/MaxBlobWidth, NULLs, and max_allowed_packet limits.
	for i := 0; i < 1200; i++ {
		isWS := i%2 == 1
		name := ast.Concat
		if isWS {
			name = ast.ConcatWS
		}
		// Wrong arg counts (~3%).
		if i%37 == 0 {
			ft0, gen0 := g.concatStrCol(1)
			cols := []any{sfFtIn(ft0)}
			rows := g.arRows([]func() []any{gen0}, 2)
			args := []any{}
			if isWS && g.pick(2) == 1 {
				args = []any{[]any{"col", 0}}
			}
			vg.Add("concat", "concatbuild", variant(), name, args, g.mathCtx(), cols, rows, nil)
			continue
		}

		argc := 1 + g.pick(4) // 1..4 for CONCAT
		if isWS {
			argc = 2 + g.pick(4) // 2..5 for CONCAT_WS
		}
		cols := make([]any, argc)
		gens := make([]func() []any, argc)
		args := make([]any, argc)
		for a := 0; a < argc; a++ {
			kind := []int{0, 1, 1, 1, 2, 3}[g.pick(6)]
			ft, gen := g.concatStrCol(kind)
			cols[a] = sfFtIn(ft)
			gens[a] = gen
			if g.pick(8) == 0 {
				args[a] = likeInNull()
			} else if g.pick(6) == 0 {
				s := concatStrs[g.pick(len(concatStrs))]
				if kind == 0 {
					args[a] = []any{"const", []any{types.KindBytes, hex.EncodeToString([]byte(s))}, sfFtIn(ft)}
				} else {
					pair := concatCharsets[g.pick(len(concatCharsets))]
					if pair[0] == charset.CharsetGBK || pair[0] == charset.CharsetLatin1 {
						s = "abc"
					}
					cft := castFt(mysql.TypeVarString, 0, len(s), 0)
					cft.SetCharset(pair[0])
					cft.SetCollate(pair[1])
					args[a] = []any{"const", []any{types.KindString, vec.GoString(s), pair[1]}, sfFtIn(cft)}
				}
			} else {
				args[a] = []any{"col", a}
			}
		}
		n := 1 + g.pick(6)
		rows := g.arRows(gens, n)
		smallPkt := g.pick(5) == 0
		strict := g.pick(3) == 0
		ctx := g.concatCtx(smallPkt, strict)
		vg.Add("concat", "concatbuild", variant(), name, args, ctx, cols, rows, g.arSel(n))
	}

	// Directed edge records:
	// - R65 (#969) exact 3-row CONCAT_WS max_allowed_packet overflow (warning + strict modes)
	// - CONCAT max_allowed_packet overflow (warning + strict modes)
	// - CONCAT_WS with NULL args[1] + non-NULL args[2] hitting sep targetLength accounting
	// - UnspecifiedLength (-1) flen clamping on both CONCAT and CONCAT_WS
	ftVar := castFt(mysql.TypeVarString, 0, 500, 0)
	ftVar.SetCharset(charset.CharsetUTF8MB4)
	ftVar.SetCollate(charset.CollationUTF8MB4)
	ftUnspec := castFt(mysql.TypeVarString, 0, types.UnspecifiedLength, 0)
	ftUnspec.SetCharset(charset.CharsetUTF8MB4)
	ftUnspec.SetCollate(charset.CollationUTF8MB4)
	strDatum := func(s string) any {
		return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}
	}

	for _, strict := range []bool{false, true} {
		// Exact #969 direction 1 repro (under-count on rows 0..1):
		// sep=400B, a=400B, b=400B, max_allowed_packet=1024 across 3 rows.
		ctx := g.mathCtx()
		ctx[2] = uint64(1024)
		if strict {
			ctx[0] = uint16(0)
		} else {
			ctx[0] = uint16(types.FlagTruncateAsWarning)
		}
		cols := []any{sfFtIn(ftVar), sfFtIn(ftVar), sfFtIn(ftVar)}
		rows := [][]any{
			{strDatum(strings.Repeat("x", 400)), strDatum(strings.Repeat("a", 400)), strDatum(strings.Repeat("b", 400))},
			{strDatum(strings.Repeat("x", 400)), strDatum(strings.Repeat("a", 400)), strDatum(strings.Repeat("b", 400))},
			{strDatum(strings.Repeat("x", 400)), strDatum(strings.Repeat("a", 400)), strDatum(strings.Repeat("b", 400))},
		}
		args := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}
		// NOTE: For CONCAT_WS this record triggers Go bug #969 direction 1 (R65); castExecConcat
		// records Go's row-path output as "vec".
		vg.Add("concatedge", "concatbuild", 1, ast.ConcatWS, args, ctx, cols, rows, nil)
		vg.Add("concatedge", "concatbuild", 1, ast.Concat, args, ctx, cols, rows, nil)

		// Exact #969 direction 2 repro (over-count on rows >= 2):
		// sep=300B, a=800B, b=NULL, max_allowed_packet=1024 across 4 rows (800B <= 1024B).
		// Go vecEvalString over-counts sep on rows 2..3 for j == 1 (1100B > 1024B -> false NULL
		// + 2 spurious 1301s in warning mode, or Error 1301 in strict mode); castExecConcat
		// records Go's row-path output as "vec".
		ftVarBig := castFt(mysql.TypeVarString, 0, 900, 0)
		ftVarBig.SetCharset(charset.CharsetUTF8MB4)
		ftVarBig.SetCollate(charset.CollationUTF8MB4)
		colsDir2 := []any{sfFtIn(ftVar), sfFtIn(ftVarBig), sfFtIn(ftVar)}
		rowsDir2 := [][]any{
			{strDatum(strings.Repeat("s", 300)), strDatum(strings.Repeat("a", 800)), []any{types.KindNull}},
			{strDatum(strings.Repeat("s", 300)), strDatum(strings.Repeat("a", 800)), []any{types.KindNull}},
			{strDatum(strings.Repeat("s", 300)), strDatum(strings.Repeat("a", 800)), []any{types.KindNull}},
			{strDatum(strings.Repeat("s", 300)), strDatum(strings.Repeat("a", 800)), []any{types.KindNull}},
		}
		vg.Add("concatedge", "concatbuild", 1, ast.ConcatWS, args, ctx, colsDir2, rowsDir2, nil)

		// CONCAT_WS with NULL args[1] + non-NULL args[2] testing Go's `i > 1` targetLength rule:
		// sep=600B, args[1]=NULL, args[2]=600B -> 600+600=1200 > 1024 even though sep isn't emitted.
		rowsNull1 := [][]any{
			{strDatum(strings.Repeat("x", 600)), []any{types.KindNull}, strDatum(strings.Repeat("b", 600))},
			{strDatum(strings.Repeat("x", 600)), strDatum(""), strDatum("ok")},
			{[]any{types.KindNull}, strDatum("a"), strDatum("b")},
		}
		vg.Add("concatedge", "concatbuild", 1, ast.ConcatWS, args, ctx, cols, rowsNull1, nil)
	}

	// UnspecifiedLength (-1) flen behavior on CONCAT and CONCAT_WS.
	colsUnspec := []any{sfFtIn(ftUnspec), sfFtIn(ftVar), sfFtIn(ftUnspec)}
	rowsUnspec := [][]any{
		{strDatum("-"), strDatum("hello"), strDatum("world")},
		{strDatum(""), []any{types.KindNull}, strDatum("tail")},
	}
	argsUnspec := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}
	vg.Add("concatedge", "concatbuild", 1, ast.Concat, argsUnspec, g.mathCtx(), colsUnspec, rowsUnspec, nil)
	vg.Add("concatedge", "concatbuild", 1, ast.ConcatWS, argsUnspec, g.mathCtx(), colsUnspec, rowsUnspec, nil)

	// Clone coverage for builtinConcatSig and builtinConcatWSSig (uses large default packet).
	for i := 0; i < 120; i++ {
		name := ast.Concat
		if i%2 == 1 {
			name = ast.ConcatWS
		}
		ft0, gen0 := g.concatStrCol(i % 2)
		ft1, gen1 := g.concatStrCol((i + 1) % 3)
		ft2, gen2 := g.concatStrCol(1)
		cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
		args := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}
		steps := []int{0, 1, 2, 3}
		ctx := g.mathCtx()
		ctx[2] = uint64(67108864)
		vg.Add("concatclone", "mathclone", g.pick(2), name, args, ctx, cols, rows, g.arSel(n), steps)
	}
}

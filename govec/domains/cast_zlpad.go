package domains

// Domain "cast", LPAD / RPAD (D08.6, appended at the end; earlier records are unchanged):
// getFlen4LpadAndRpad, lpadFunctionClass, rpadFunctionClass, builtinLpadSig, builtinLpadUTF8Sig,
// builtinRpadSig, builtinRpadUTF8Sig (pkg/expression/builtin_string.go:2000-2273 and
// pkg/expression/builtin_string_vec.go:968-1122, 1429-1505, 2564-2640).
//   - "lpadbuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold of lpad/rpad, then EvalExpr with vectorization off and on).
//     NOTE (Ruling R77, tidb-rs#1021, Constitution Art. 9.3): Go v8.5.8 panics with
//     `makeslice: len out of range` on non-negative LPAD/RPAD lengths whose `* 4` wraps in uint64
//     (e.g. 2^62). Negative wrapping lengths (-2^62, math.MinInt64, -2^62+100) do not panic in Go
//     (they return plain NULL with no warning) and are pinned in lpadLenCol; tidb-rs unit tests
//     pin non-negative 2^62.
//   - source "lpadclone" (op "mathclone"): all 4 signatures cloned and evaluated.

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

func lpadGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const sv = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "getFlen4LpadAndRpad",
		sg + "lpadFunctionClass.getFunction",
		sg + "rpadFunctionClass.getFunction",
		sg + "builtinLpadSig.evalString",
		sg + "builtinLpadUTF8Sig.evalString",
		sg + "builtinRpadSig.evalString",
		sg + "builtinRpadUTF8Sig.evalString",
		sv + "builtinLpadSig.vectorized",
		sv + "builtinLpadSig.vecEvalString",
		sv + "builtinLpadUTF8Sig.vectorized",
		sv + "builtinLpadUTF8Sig.vecEvalString",
		sv + "builtinRpadSig.vectorized",
		sv + "builtinRpadSig.vecEvalString",
		sv + "builtinRpadUTF8Sig.vectorized",
		sv + "builtinRpadUTF8Sig.vecEvalString",
	}
}

func lpadCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinLpadSig.Clone",
		sg + "builtinLpadUTF8Sig.Clone",
		sg + "builtinRpadSig.Clone",
		sg + "builtinRpadUTF8Sig.Clone",
	}
}

func init() {
	castCoverage["lpadbuild"] = vec.Coverage{Min: 1200, GoFuncs: lpadGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, lpadCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecLpad(op string, p []json.RawMessage) any {
	if op != "lpadbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

var lpadStrPool = []string{
	"", "a", "hi", "hello", "1", "ab", "?", "??",
	"中文", "字符", "😀🎉", "a中b",
	"\x00\x61", "\x61\x62\xff", "\x80\x81",
}

func (g *castGen) lpadStrCol(kind int) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary
		ft := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			s := lpadStrPool[g.pick(len(lpadStrPool))]
			return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
		}
	case 1: // utf8mb4 / gbk / latin1
		cs := castCharsets[g.pick(len(castCharsets))]
		ft := castFt(mysql.TypeVarString, 0, 64, 0)
		ft.SetCharset(cs[0])
		ft.SetCollate(cs[1])
		return ft, func() []any {
			if g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			s := lpadStrPool[g.pick(len(lpadStrPool))]
			return []any{types.KindString, vec.GoString(s), cs[1]}
		}
	default: // non-string (int) cast to string
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			vals := []int64{0, 1, -5, 42, 12345}
			return []any{types.KindInt64, vals[g.pick(len(vals))]}
		}
	}
}

func (g *castGen) lpadLenCol() (*types.FieldType, func() []any) {
	ft := castFt(mysql.TypeLonglong, 0, 20, 0)
	lens := []int64{
		math.MinInt64,
		-(1 << 62) - 1,
		-(1 << 62),
		-(1 << 62) + 100,
		-5, -1, 0, 1, 2, 3, 5, 6, 10, 16, 40, 200,
	}
	return ft, func() []any {
		if g.pick(7) == 0 {
			return []any{types.KindNull}
		}
		return []any{types.KindInt64, lens[g.pick(len(lens))]}
	}
}

func castGenerateLpad(vg *vec.Gen, g *castGen) {
	variant := func() int { return g.pick(3) }

	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)
	ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
	ftBin.SetCharset(charset.CharsetBin)
	ftBin.SetCollate(charset.CollationBin)
	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)
	dummyCols := []any{sfFtIn(ftStr), sfFtIn(ftInt), sfFtIn(ftStr)}
	dummyRows := [][]any{{
		[]any{types.KindString, vec.GoString("hi"), charset.CollationUTF8MB4},
		[]any{types.KindInt64, int64(5)},
		[]any{types.KindString, vec.GoString("?"), charset.CollationUTF8MB4},
	}}

	// Wrong arg counts (0, 1, 2, 4).
	for _, name := range []string{ast.Lpad, ast.Rpad} {
		for _, argc := range []int{0, 1, 2, 4} {
			args := make([]any, argc)
			for k := range args {
				args[k] = []any{"col", k % 3}
			}
			vg.Add("lpad_err", "lpadbuild", variant(), name, args, g.mathCtx(), dummyCols, dummyRows, nil)
		}
	}

	// Main randomized matrix across UTF8/binary/non-string args, column vs constant length,
	// warning vs strict mode, and varied max_allowed_packet.
	for i := 0; i < 1200; i++ {
		name := ast.Lpad
		if i%2 == 1 {
			name = ast.Rpad
		}
		var k0, k2 int
		switch i % 5 {
		case 0: // UTF8 + UTF8
			k0, k2 = 1, 1
		case 1: // bin + UTF8
			k0, k2 = 0, 1
		case 2: // UTF8 + bin
			k0, k2 = 1, 0
		case 3: // bin + bin
			k0, k2 = 0, 0
		default: // mixed non-string
			k0, k2 = g.pick(3), g.pick(3)
		}
		ft0, gen0 := g.lpadStrCol(k0)
		ft1, gen1 := g.lpadLenCol()
		ft2, gen2 := g.lpadStrCol(k2)
		cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
		n := 1 + g.pick(6)
		rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)

		var a0, a1, a2 any = []any{"col", 0}, []any{"col", 1}, []any{"col", 2}
		if g.pick(3) == 0 {
			a0 = []any{"con", sfFtIn(ft0), gen0()}
		}
		if g.pick(3) == 0 {
			constLens := []any{
				[]any{types.KindInt64, int64(-1)},
				[]any{types.KindInt64, int64(0)},
				[]any{types.KindInt64, int64(1)},
				[]any{types.KindInt64, int64(5)},
				[]any{types.KindInt64, int64(12)},
				[]any{types.KindInt64, int64(mysql.MaxBlobWidth)},
				[]any{types.KindInt64, int64(mysql.MaxBlobWidth + 1)},
				[]any{types.KindNull},
			}
			a1 = []any{"con", sfFtIn(ft1), constLens[g.pick(len(constLens))]}
		}
		if g.pick(3) == 0 {
			a2 = []any{"con", sfFtIn(ft2), gen2()}
		}

		ctx := g.mathCtx()
		switch i % 6 {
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
		}
		vg.Add("lpad", "lpadbuild", variant(), name, []any{a0, a1, a2}, ctx, cols, rows, g.arSel(n))
	}

	// Directed edge records:
	// 1. Constant string arg[1] causing EvalInt error in getFlen4LpadAndRpad (e.g. 'abc').
	// 2. Column length > MaxBlobWidth (with large max_allowed_packet) hitting targetLength > GetFlen().
	// 3. UTF-8 and binary max_allowed_packet overflow with NULL padStr (verifying overflow check precedes pad NULL check).
	strD := func(s string) any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	binD := func(s string) any { return []any{types.KindBytes, hex.EncodeToString([]byte(s))} }
	intD := func(v int64) any { return []any{types.KindInt64, v} }

	for _, name := range []string{ast.Lpad, ast.Rpad} {
		// (1) Bad string constant as length (triggers getFlen4LpadAndRpad error fallback to MaxBlobWidth).
		badLen := []any{"con", sfFtIn(ftStr), strD("not_an_int")}
		ctxStrict := g.mathCtx()
		ctxStrict[0] = uint16(0)
		ctxWarn := g.mathCtx()
		ctxWarn[0] = uint16(types.FlagTruncateAsWarning)
		for _, ctx := range [][]any{ctxWarn, ctxStrict} {
			vg.Add("lpad_edge", "lpadbuild", 1, name, []any{[]any{"col", 0}, badLen, []any{"col", 2}}, ctx, dummyCols, dummyRows, nil)
		}

		// (2) Column length > MaxBlobWidth (binary & UTF8) with large max_allowed_packet (64 MiB).
		ctxBig := g.mathCtx()
		ctxBig[2] = uint64(67108864)
		ctxBig[0] = uint16(types.FlagTruncateAsWarning)
		colsUtf8 := []any{sfFtIn(ftStr), sfFtIn(ftInt), sfFtIn(ftStr)}
		rowsUtf8 := [][]any{
			{strD("hi"), intD(int64(mysql.MaxBlobWidth) + 1), strD("?")},
			{strD("hi"), intD(int64(mysql.MaxBlobWidth/4) + 1), strD("?")},
			{strD("hi"), intD(5), strD("")},
			{strD("hi"), intD(1), strD("")},
			{strD("hi"), intD(0), strD("")},
			{strD("中文"), intD(5), strD("字符")},
			{strD("\x80\x81"), intD(6), strD("x")},
		}
		vg.Add("lpad_edge", "lpadbuild", 1, name, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, ctxBig, colsUtf8, rowsUtf8, nil)

		colsBin := []any{sfFtIn(ftBin), sfFtIn(ftInt), sfFtIn(ftBin)}
		rowsBin := [][]any{
			{binD("hi"), intD(int64(mysql.MaxBlobWidth) + 1), binD("?")},
			{binD("\x61\x62"), intD(3), binD("\xff")},
			{binD("\x61\x62\xff"), intD(2), binD("\x00")},
			{binD("hi"), intD(5), binD("")},
			{binD("hi"), intD(1), binD("")},
			{binD("hi"), intD(0), binD("")},
		}
		vg.Add("lpad_edge", "lpadbuild", 1, name, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, ctxBig, colsBin, rowsBin, nil)

		// (3) Overflow check before padStr NULL check (both warning and strict modes).
		for _, strict := range []bool{false, true} {
			ctxSmall := g.mathCtx()
			ctxSmall[2] = uint64(16)
			if strict {
				ctxSmall[0] = uint16(0)
			} else {
				ctxSmall[0] = uint16(types.FlagTruncateAsWarning)
			}
			rowsOverUtf8 := [][]any{
				{strD("hi"), intD(5), []any{types.KindNull}}, // 5*4 = 20 > 16 -> 1301 even though pad is NULL
				{strD("hi"), intD(4), []any{types.KindNull}}, // 4*4 = 16 <= 16 -> NULL without 1301
				{strD("hi"), intD(-1), strD("?")},
			}
			vg.Add("lpad_edge", "lpadbuild", 1, name, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, ctxSmall, colsUtf8, rowsOverUtf8, nil)

			rowsOverBin := [][]any{
				{binD("hi"), intD(17), []any{types.KindNull}}, // 17 > 16 -> 1301 even though pad is NULL
				{binD("hi"), intD(16), []any{types.KindNull}}, // 16 <= 16 -> NULL without 1301
				{binD("hi"), intD(-1), binD("?")},
			}
			vg.Add("lpad_edge", "lpadbuild", 1, name, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, ctxSmall, colsBin, rowsOverBin, nil)
		}
	}

	// Clone coverage for all 4 signatures (builtinLpadSig, builtinLpadUTF8Sig, builtinRpadSig, builtinRpadUTF8Sig).
	for i := 0; i < 120; i++ {
		name := ast.Lpad
		if i%2 == 1 {
			name = ast.Rpad
		}
		k := 1
		if (i/2)%2 == 1 {
			k = 0
		}
		ft0, gen0 := g.lpadStrCol(k)
		ft1, gen1 := g.lpadLenCol()
		ft2, gen2 := g.lpadStrCol(k)
		cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
		args := []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}
		steps := []int{0, 1, 2, 3}
		ctx := g.mathCtx()
		ctx[2] = uint64(67108864)
		vg.Add("lpadclone", "mathclone", g.pick(2), name, args, ctx, cols, rows, g.arSel(n), steps)
	}
}

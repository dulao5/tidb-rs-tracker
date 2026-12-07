package domains

// Domain "cast", ROW() constructor (appended at the end; earlier records are unchanged):
// the function class of ROW (builtin_other.go:855-888 and builtin_other_vec.go:42-48,
// block D08.9, the miscellaneous functions; tidb-rs#882).
//   - "rowbuild": the "arbuild" op of D08.5 batch 1 under its own op name (NewFunctionBase /
//     NewFunction / NewFunctionTryFold of row(args...), then EvalExpr with vectorization off
//     and on). Covers >= 2 arguments of all comparison types (columns, constants, NULL
//     constants verifying typeInferForNull is skipped, mixed string collations, casts, nested
//     row(...) calls), wrong argument counts (0 and 1 -> ErrIncorrectParameterCount),
//     non-vectorized children (CASE over VECTOR), and both 0-row chunks (row mode returns an
//     empty string column while vectorized mode panics immediately) and non-empty chunks
//     (both row and vector modes panic without evaluating children).
//   - source "rowclone" (op "mathclone"): ROW cloned (builtinRowSig.Clone), clone dumped,
//     then original and clone evaluated in turn across 0-row and non-empty chunks.

import (
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

var rowFiles = []string{
	"pkg/expression/builtin_other_vec.go",
}

func rowGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_other.go:rowFunctionClass.getFunction",
		"pkg/expression/builtin_other.go:builtinRowSig.evalString",
		"pkg/expression/builtin_other_vec.go:builtinRowSig.vectorized",
		"pkg/expression/builtin_other_vec.go:builtinRowSig.vecEvalString",
	}
}

func rowCloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_other.go:builtinRowSig.Clone",
	}
}

// rowExempt: the other functions of builtin_other_vec.go (not ported yet, D08.9).
func rowExempt() map[string]string {
	m := map[string]string{}
	const ov = "pkg/expression/builtin_other_vec.go:"
	const bitWhy = "BIT_COUNT, not ported yet (D08.9)"
	for _, f := range []string{"bitCount", "builtinBitCountSig.vectorized", "builtinBitCountSig.vecEvalInt"} {
		m[ov+f] = bitWhy
	}
	const gpWhy = "the prepared-statement parameter function GETPARAM, not ported yet (D08.9)"
	for _, f := range []string{"builtinGetParamStringSig.vectorized", "builtinGetParamStringSig.vecEvalString"} {
		m[ov+f] = gpWhy
	}
	const varWhy = "user variables (GETVAR / SETVAR), not ported yet (D08.9)"
	for _, et := range []struct{ sig, eval string }{
		{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"}, {"String", "String"},
	} {
		m[ov+"builtinGet"+et.sig+"VarSig.vectorized"] = varWhy
		m[ov+"builtinGet"+et.sig+"VarSig.vecEval"+et.eval] = varWhy
		m[ov+"builtinSet"+et.sig+"VarSig.vectorized"] = varWhy
		m[ov+"builtinSet"+et.sig+"VarSig.vecEval"+et.eval] = varWhy
	}
	const valWhy = "VALUES() of INSERT ... ON DUPLICATE KEY UPDATE, not ported yet (D08.9)"
	for _, et := range []struct{ sig, eval string }{
		{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"}, {"String", "String"},
		{"Time", "Time"}, {"Duration", "Duration"}, {"JSON", "JSON"},
	} {
		m[ov+"builtinValues"+et.sig+"Sig.vectorized"] = valWhy
		m[ov+"builtinValues"+et.sig+"Sig.vecEval"+et.eval] = valWhy
	}
	return m
}

func init() {
	castCoverage["rowbuild"] = vec.Coverage{Min: 500, GoFuncs: rowGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, rowCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecRow(op string, p []json.RawMessage) any {
	if op != "rowbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

func (g *castGen) rowArg(fts []*types.FieldType) any {
	switch c := g.pick(12); {
	case c < 4:
		return []any{"col", g.pick(len(fts))}
	case c < 6:
		return likeInNull()
	case c < 8:
		return g.arConst()
	case c < 9:
		cs := likeInCharsets[g.pick(len(likeInCharsets))]
		return likeInStrConst(likeInStrs[g.pick(len(likeInStrs))], cs[1])
	case c < 10:
		return []any{"cast", sfFtIn(g.target()), []any{"col", g.pick(len(fts))}}
	case c < 11:
		// Nested ROW(...) constructor.
		return []any{"fn", ast.RowFunc, []any{[]any{"col", g.pick(len(fts))}, g.arConst()}}
	default:
		// Child that would fail on evaluation (division by zero): neither evalString nor
		// vecEvalString may evaluate it before panicking.
		zero := []any{"const", []any{types.KindInt64, int64(0)}, sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0))}
		one := []any{"const", []any{types.KindInt64, int64(1)}, sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0))}
		return []any{"fn", ast.Div, []any{one, zero}}
	}
}

func castGenerateRow(vg *vec.Gen, g *castGen) {
	ctxOf := func() []any { return g.mathCtx() }
	variant := func() int { return []int{0, 0, 1, 2}[g.pick(4)] }

	// ROW(...) construction, type inference (NULL skip, default collation, TypeVarString),
	// argument count errors, nested rows, and 0-row vs non-empty evaluation.
	for i := 0; i < 600; i++ {
		fts := []*types.FieldType{}
		gens := []func() []any{}
		cols := []any{}
		ncols := 2 + g.pick(3)
		for k := 0; k < ncols; k++ {
			var ft *types.FieldType
			var gen func() []any
			switch g.pick(5) {
			case 0:
				ft, gen = g.likeInStrCol()
			case 1:
				ft, gen = g.fromCol()
			default:
				ft, gen = g.arCol()
			}
			fts = append(fts, ft)
			gens = append(gens, gen)
			cols = append(cols, sfFtIn(ft))
		}
		n := 1 + g.pick(6)
		if g.pick(5) == 0 {
			n = 0 // 0-row chunk: row mode returns empty column, vec mode panics immediately
		}
		rows := g.arRows(gens, n)
		var args []any
		switch {
		case i < 15:
			// Too few arguments: 0 args -> ErrIncorrectParameterCount.
			args = []any{}
		case i < 35:
			// Too few arguments: 1 arg -> ErrIncorrectParameterCount.
			args = []any{g.rowArg(fts)}
		case i < 55:
			// Explicit NULL + typed arg combinations: verify typeInferForNull is skipped.
			args = []any{likeInNull(), []any{"col", 0}}
			if i%2 == 1 {
				args = []any{[]any{"col", 0}, likeInNull(), g.rowArg(fts)}
			}
		case i < 75:
			// Non-vectorized child (CASE over VECTOR(FLOAT32) has vectorized() == false):
			// ScalarFunction.Vectorized() becomes false so vec mode drops to row mode.
			vft := types.NewFieldType(mysql.TypeTiDBVectorFloat32)
			vcol := sfFtIn(vft)
			cols = append(cols, vcol)
			vgen := func() []any { return []any{types.KindNull} }
			gens = append(gens, vgen)
			rows = g.arRows(gens, n)
			one := []any{"const", []any{types.KindInt64, int64(1)}, sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0))}
			caseVec := []any{"fn", ast.Case, []any{one, []any{"col", len(fts)}}}
			args = []any{caseVec, []any{"col", 0}}
		default:
			nargs := 2 + g.pick(4)
			args = make([]any, 0, nargs)
			for k := 0; k < nargs; k++ {
				args = append(args, g.rowArg(fts))
			}
		}
		vg.Add("row", "rowbuild", variant(), ast.RowFunc, args, ctxOf(), cols, rows, g.arSel(n))
	}

	// Clone: ROW cloned, clone dumped, original and clone evaluated across 0-row and non-empty chunks.
	for i := 0; i < 120; i++ {
		ft0, gen0 := g.likeInStrCol()
		ft1, gen1 := g.arCol()
		fts := []*types.FieldType{ft0, ft1}
		cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
		n := 1 + g.pick(4)
		if g.pick(3) == 0 {
			n = 0
		}
		rows := g.arRows([]func() []any{gen0, gen1}, n)
		args := []any{g.rowArg(fts), g.rowArg(fts)}
		if g.pick(2) == 0 {
			args = append(args, likeInNull())
		}
		steps := []int{0, 1, 2, 3}
		vg.Add("rowclone", "mathclone", []int{0, 0, 1}[g.pick(3)], ast.RowFunc, args, ctxOf(), cols, rows, g.arSel(n), steps)
	}
}

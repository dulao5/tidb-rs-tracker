package domains

// Domain "cast", IF / IFNULL (appended at the end; earlier records are unchanged):
// `ifFunctionClass`, `ifNullFunctionClass`, and their 16 signatures (`builtinIf*Sig` and
// `builtinIfNull*Sig`, row and vector versions, `Clone`, `fallbackEval*`, `vectorized`) in
// `pkg/expression/builtin_control.go` and `pkg/expression/builtin_control_vec_generated.go`
// (block D08.9, specs/D08.9-misc-funcs/spec.md §9.2), plus the `ast.If` branch of
// `TryPushCastIntoControlFunctionForHybridType` (`builtin_cast.go`) and constant folding
// (`ifFoldHandler` / `ifNullFoldHandler`).
//
//   - "ifbuild": the "arbuild" op of D08.5 batch 1 under its own op name (`NewFunctionBase` /
//     `NewFunction` / `NewFunctionTryFold` of `if(args...)` / `ifnull(args...)`, then
//     `EvalExpr` with vectorization off and on).
//   - source "if": 1,600 records across all 8 EvalTypes (`Int`, `Real`, `Decimal`, `String`,
//     `Time`, `Duration`, `JSON`, `VectorFloat32`), same-type and mixed-type branches,
//     constant conditions (`ifFoldHandler`), and wrong argument counts.
//   - source "ifnull": 1,600 records across all 8 EvalTypes, `(TypeNull, TypeNull)`,
//     `NotNullFlag` combinations, constant `args[0]` (`ifNullFoldHandler`), and wrong argument
//     counts.
//   - source "iffb": 800 records with failing or warning arguments in `IF` and `IFNULL`
//     (covering `ArgsFallback::AfterFirstArg`: `args[0]` error returns immediately; `args[0]`
//     warnings kept across `args[1]`/`args[2]` fallback to `fallbackEval*`).
//   - source "ifcast": 400 records of `CAST(IF(cond, a, b) AS INT/UNSIGNED/DOUBLE)` over
//     `FLOAT`/`BIT`/`ENUM`/`SET` branches (`TryPushCastIntoControlFunctionForHybridType`).
//   - source "ifclone" (op "mathclone"): 400 records cloning `IF` and `IFNULL` across all 8
//     EvalTypes and alternating evaluation of original and clone.

import (
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func ifGoFuncs() []string {
	const ctl = "pkg/expression/builtin_control.go:"
	const vg = "pkg/expression/builtin_control_vec_generated.go:"
	out := []string{
		ctl + "ifFunctionClass.getFunction",
		ctl + "ifNullFunctionClass.getFunction",
		"pkg/expression/builtin_cast.go:TryPushCastIntoControlFunctionForHybridType",
	}
	for _, f := range []string{"If", "IfNull"} {
		for _, k := range caseWhenSigs {
			n := "builtin" + f + k.sig + "Sig."
			out = append(out, ctl+n+"eval"+k.et, vg+n+"vecEval"+k.et, vg+n+"fallbackEval"+k.et, vg+n+"vectorized")
		}
		out = append(out, ctl+"builtin"+f+"VectorFloat32Sig.evalVectorFloat32")
	}
	return out
}

func ifCloneGoFuncs() []string {
	out := []string{}
	for _, f := range []string{"If", "IfNull"} {
		for _, s := range []string{"Int", "Real", "Decimal", "String", "Time", "Duration", "JSON", "VectorFloat32"} {
			out = append(out, "pkg/expression/builtin_control.go:builtin"+f+s+"Sig.Clone")
		}
	}
	return out
}

func init() {
	castCoverage["ifbuild"] = vec.Coverage{Min: 3000, GoFuncs: ifGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, ifCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecIf(op string, p []json.RawMessage) any {
	if op != "ifbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

func castGenerateIf(vg *vec.Gen, g *castGen) {
	ctxOf := func() []any { return g.mathCtx() }
	variant := func() int { return []int{0, 0, 1, 2}[g.pick(4)] }

	// 1. IF(cond, then, else) across all 8 EvalTypes.
	for i := 0; i < 1600; i++ {
		ft0, gen0 := g.lgBoolCol()
		fts := []*types.FieldType{ft0}
		gens := []func() []any{gen0}
		cols := []any{sfFtIn(ft0)}
		vals := []int{}
		for c, nc := 0, 1+g.pick(2); c < nc; c++ {
			ft, gen := g.cmpCol()
			vals = append(vals, len(fts))
			fts = append(fts, ft)
			gens = append(gens, gen)
			cols = append(cols, sfFtIn(ft))
		}
		same := g.pick(2) == 0
		branch := func() any {
			if same {
				return []any{"col", vals[0]}
			}
			return g.caseThen(fts)
		}
		args := []any{g.caseWhen(fts, []int{0}), branch(), branch()}
		if g.pick(80) == 0 {
			switch g.pick(3) {
			case 0:
				args = []any{}
			case 1:
				args = args[:2]
			default:
				args = append(args, branch())
			}
		}
		n := g.pick(16)
		vg.Add("if", "ifbuild", variant(), ast.If, args, ctxOf(), cols, g.arRows(gens, n), g.arSel(n))
	}

	// 2. IFNULL(lhs, rhs) across all 8 EvalTypes, (NULL, NULL), and NotNullFlag mixes.
	for i := 0; i < 1600; i++ {
		fts := []*types.FieldType{}
		gens := []func() []any{}
		cols := []any{}
		for c := 0; c < 2; c++ {
			ft, gen := g.cmpCol()
			if g.pick(4) == 0 {
				ft = ft.Clone()
				ft.AddFlag(mysql.NotNullFlag)
			}
			fts = append(fts, ft)
			gens = append(gens, gen)
			cols = append(cols, sfFtIn(ft))
		}
		var args []any
		switch {
		case g.pick(50) == 0:
			// Explicit (TypeNull, TypeNull) branch in ifNullFunctionClass.getFunction.
			nullC := []any{"const", []any{types.KindNull}, sfFtIn(types.NewFieldType(mysql.TypeNull))}
			args = []any{nullC, nullC}
		case g.pick(2) == 0:
			args = []any{[]any{"col", 0}, []any{"col", 0}}
		default:
			args = []any{g.caseThen(fts), g.caseThen(fts)}
		}
		if g.pick(80) == 0 {
			switch g.pick(3) {
			case 0:
				args = []any{}
			case 1:
				args = args[:1]
			default:
				args = append(args, []any{"col", 0})
			}
		}
		n := g.pick(16)
		vg.Add("ifnull", "ifbuild", variant(), ast.Ifnull, args, ctxOf(), cols, g.arRows(gens, n), g.arSel(n))
	}

	// 3. Failing / warning arguments for IF and IFNULL (ArgsFallback::AfterFirstArg).
	// Column 0 is bool/int (0/1/NULL); column 1 feeds failing arithmetic/div; column 2 is a
	// string with partial numbers (e.g. "1a") to trigger warnings in args[0]; column 3 is any
	// comparison column (for all 7 vectorized result types).
	for i := 0; i < 800; i++ {
		ft0, gen0 := g.lgBoolCol()
		var flag uint
		if g.pick(3) == 0 {
			flag |= mysql.UnsignedFlag
		}
		ft1 := castFt(mysql.TypeLonglong, flag, 20, 0)
		gen1 := func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			if flag != 0 {
				return []any{types.KindUint64, []uint64{0, 1, 2, 1<<64 - 1}[g.pick(4)]}
			}
			return []any{types.KindInt64, []int64{0, 1, 2, 1<<63 - 1, -1}[g.pick(5)]}
		}
		ft2 := castFt(mysql.TypeVarchar, 0, 16, -1)
		ft2.SetCharset("utf8mb4")
		ft2.SetCollate("utf8mb4_bin")
		gen2 := func() []any {
			if g.pick(5) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindString, []string{"0", "1", "1a", "0x", "abc", ""}[g.pick(6)], "utf8mb4_bin"}
		}
		ft3, gen3 := g.cmpCol()
		n := 1 + g.pick(12)
		rows := g.arRows([]func() []any{gen0, gen1, gen2, gen3}, n)
		// Keep first half of rows non-failing on col 1 so failures hit mid-chunk too.
		for r := 0; r < n/2; r++ {
			if flag != 0 {
				rows[r].([]any)[1] = []any{types.KindUint64, uint64(1)}
			} else {
				rows[r].([]any)[1] = []any{types.KindInt64, int64(1)}
			}
		}
		cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2), sfFtIn(ft3)}
		if g.pick(2) == 0 {
			// IF: test failing/warning in cond (col 2 or lgFailing), arg1, or arg2.
			cond := any([]any{"col", 0})
			switch g.pick(4) {
			case 0:
				cond = []any{"col", 2} // warns when cast to int via istrue_with_null
			case 1:
				cond = g.lgFailing(1, 0)
			}
			a1 := any([]any{"col", 3})
			a2 := any([]any{"col", 3})
			switch g.pick(3) {
			case 0:
				a1 = g.lgFailing(1, 0)
			case 1:
				a2 = g.lgFailing(1, 0)
			default:
				if ft3.EvalType() != types.ETVectorFloat32 {
					// Cast failing expr to col 3's type to exercise fallbackEval for non-int types too.
					a1 = []any{"cast", sfFtIn(ft3), g.lgFailing(1, 0)}
				} else {
					a1 = g.lgFailing(1, 0)
				}
			}
			vg.Add("iffb", "ifbuild", []int{0, 0, 1}[g.pick(3)], ast.If,
				[]any{cond, a1, a2}, ctxOf(), cols, rows, g.arSel(n))
		} else {
			// IFNULL: test failing/warning in arg0 or arg1 across all 7 vectorized types.
			// Avoid JSON/Vector in failing arg0 (Go v8.5.8 row-path bug #984, pinned by unit test).
			a0 := any([]any{"col", 0})
			a1 := any([]any{"col", 1})
			switch g.pick(4) {
			case 0:
				a0 = g.lgFailing(1, 0)
			case 1:
				a1 = g.lgFailing(1, 0)
			case 2:
				if ft3.EvalType() != types.ETVectorFloat32 {
					// Cast failing arg1 to col 3's type to hit fallbackEval for all 7 vectorized types.
					a0 = []any{"col", 3}
					a1 = []any{"cast", sfFtIn(ft3), g.lgFailing(1, 0)}
				} else {
					a1 = g.lgFailing(1, 0)
				}
			default:
				// Both warn/fail: arg0 casts col 2 to int (warns), arg1 fails -> AfterFirstArg.
				a0 = []any{"cast", sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0)), []any{"col", 2}}
				a1 = g.lgFailing(1, 0)
			}
			vg.Add("iffb", "ifbuild", []int{0, 0, 1}[g.pick(3)], ast.Ifnull,
				[]any{a0, a1}, ctxOf(), cols, rows, g.arSel(n))
		}
	}

	// 4. CAST to INT / DOUBLE of IF over FLOAT / BIT / ENUM / SET branches
	// (TryPushCastIntoControlFunctionForHybridType ast.If branch).
	for i := 0; i < 400; i++ {
		ft0, gen0 := g.lgBoolCol()
		fts := []*types.FieldType{ft0}
		gens := []func() []any{gen0}
		cols := []any{sfFtIn(ft0)}
		for c := 0; c < 2; c++ {
			ft, gen := g.convCol()
			if g.pick(4) == 0 {
				ft, gen = g.cmpCol()
			}
			fts = append(fts, ft)
			gens = append(gens, gen)
			cols = append(cols, sfFtIn(ft))
		}
		inner := []any{g.caseWhen(fts, []int{0}), []any{"col", 1}, []any{"col", 2}}
		var tgt *types.FieldType
		switch g.pick(3) {
		case 0:
			tgt = castFt(mysql.TypeLonglong, 0, 20, 0)
		case 1:
			tgt = castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)
		default:
			tgt = castFt(mysql.TypeDouble, 0, -1, -1)
		}
		// Wrap in outer IF so op "ifbuild" runs NewFunction on IF containing CAST(IF(...)).
		args := []any{[]any{"col", 0}, []any{"cast", sfFtIn(tgt), []any{"fn", ast.If, inner}}, g.caseThen(fts)}
		n := g.pick(12)
		vg.Add("ifcast", "ifbuild", variant(), ast.If, args, ctxOf(), cols, g.arRows(gens, n), g.arSel(n))
	}

	// 5. Clone: IF and IFNULL cloned and alternated across all 8 EvalTypes.
	for i := 0; i < 400; i++ {
		ft0, gen0 := g.lgBoolCol()
		ft1, gen1 := g.cmpCol()
		fts := []*types.FieldType{ft0, ft1}
		n := g.pick(10)
		rows := g.arRows([]func() []any{gen0, gen1}, n)
		steps := []int{}
		for s := 1 + g.pick(6); s > 0; s-- {
			steps = append(steps, g.pick(4))
		}
		if i%2 == 0 {
			args := []any{g.caseWhen(fts, []int{0}), []any{"col", 1}, []any{"col", 1}}
			vg.Add("ifclone", "mathclone", []int{0, 0, 1}[g.pick(3)], ast.If, args, ctxOf(),
				[]any{sfFtIn(ft0), sfFtIn(ft1)}, rows, g.arSel(n), steps)
		} else {
			args := []any{[]any{"col", 1}, []any{"col", 1}}
			vg.Add("ifclone", "mathclone", []int{0, 0, 1}[g.pick(3)], ast.Ifnull, args, ctxOf(),
				[]any{sfFtIn(ft0), sfFtIn(ft1)}, rows, g.arSel(n), steps)
		}
	}
}

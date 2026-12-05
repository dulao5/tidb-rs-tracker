package domains

// Domain "cast", CASE WHEN (appended at the end; earlier records are unchanged): the
// function class of CASE WHEN (builtin_control.go, block D08.9, the control functions), its
// eight signatures with their row and vector versions, and the type inference it shares with
// the other control functions (InferType4ControlFuncs and its helpers, ported with COALESCE
// and recorded since D08.4 batch 2, listed here now that D08.9 has records) (tidb-rs#713).
// IF and IFNULL are not ported yet, so builtin_control.go and builtin_control_vec_generated.go
// are listed as Files and their IF / IFNULL functions exempt below.
//   - "casebuild": the "arbuild" op of D08.5 batch 1 under its own op name (NewFunctionBase /
//     NewFunction / NewFunctionTryFold of case(args...), then EvalExpr with vectorization off
//     and on).
//   - source "case": 1 to 4 WHEN / THEN pairs with or without ELSE. The WHENs are integer
//     columns of mostly 0 / 1 / NULL, comparisons, columns of every comparison type (wrapped in
//     istrue_with_null) and constants (folded by NewFunction); the THENs and the ELSE are
//     columns of every comparison type (numeric, strings of several collations, FLOAT, BIT /
//     ENUM / SET, YEAR, DATE / DATETIME / TIMESTAMP, TIME, JSON, VECTOR), constants (NULL of
//     type NULL too) and CASTs, all of one type half of the time (one signature, no CAST
//     around them), so that every signature and the result type inference are reached.
//   - source "casefb": a THEN, the ELSE or a WHEN that fails or warns on some rows (division
//     by zero, BIGINT overflow, truncated strings) behind WHENs that are false or NULL on
//     some rows: Go's vector version evaluates every argument and falls back to the row
//     version (fallbackEvalXxx), which evaluates only the arguments a row reaches, when one
//     of them fails or warns, truncating the warnings (D08.1 spec §3.6).
//   - source "caseclone" (op "mathclone"): CASE WHEN cloned, then the original and the clone
//     evaluated one after the other.
//   - source "casecast": CAST to INT / DOUBLE of a CASE with FLOAT / BIT / ENUM / SET THENs
//     (TryPushCastIntoControlFunctionForHybridType of builtin_cast.go, whose CASE branch is
//     ported with CASE WHEN), inside an outer CASE.

import (
	"encoding/json"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

var caseWhenFiles = []string{
	"pkg/expression/builtin_control.go",
	"pkg/expression/builtin_control_vec_generated.go",
}

// caseWhenSigs: the signature type infixes and their evaluation type names.
var caseWhenSigs = []struct{ sig, et string }{{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"},
	{"String", "String"}, {"Time", "Time"}, {"Duration", "Duration"}, {"JSON", "JSON"}}

func caseWhenGoFuncs() []string {
	const ctl = "pkg/expression/builtin_control.go:"
	const vg = "pkg/expression/builtin_control_vec_generated.go:"
	out := []string{
		ctl + "caseWhenFunctionClass.getFunction",
		// The type inference of the control functions (run by every record).
		ctl + "InferType4ControlFuncs", ctl + "addCollateAndCharsetAndFlagFromArgs", ctl + "setFlenFromArgs",
		ctl + "setDecimalFromArgs", ctl + "maxlen", ctl + "hasNonBinaryStr", ctl + "hasBinaryStr",
		// The CASE branch of the hybrid-type CAST push (source "casecast").
		"pkg/expression/builtin_cast.go:TryPushCastIntoControlFunctionForHybridType",
	}
	for _, k := range caseWhenSigs {
		n := "builtinCaseWhen" + k.sig + "Sig."
		out = append(out, ctl+n+"eval"+k.et, vg+n+"vecEval"+k.et, vg+n+"fallbackEval"+k.et, vg+n+"vectorized")
	}
	return append(out, ctl+"builtinCaseWhenVectorFloat32Sig.evalVectorFloat32")
}

func caseWhenCloneGoFuncs() []string {
	out := []string{}
	for _, s := range []string{"Int", "Real", "Decimal", "String", "Time", "Duration", "JSON", "VectorFloat32"} {
		out = append(out, "pkg/expression/builtin_control.go:builtinCaseWhen"+s+"Sig.Clone")
	}
	return out
}

// caseWhenExempt: IF and IFNULL, the other functions of the two files.
func caseWhenExempt() map[string]string {
	m := map[string]string{}
	const why = "IF / IFNULL, not ported yet (later parts of D08.9, the control functions)"
	m["pkg/expression/builtin_control.go:ifFunctionClass.getFunction"] = why
	m["pkg/expression/builtin_control.go:ifNullFunctionClass.getFunction"] = why
	for _, f := range []string{"If", "IfNull"} {
		for _, k := range append(append([]struct{ sig, et string }{}, caseWhenSigs...),
			struct{ sig, et string }{"VectorFloat32", "VectorFloat32"}) {
			n := "builtin" + f + k.sig + "Sig."
			m["pkg/expression/builtin_control.go:"+n+"Clone"] = why
			m["pkg/expression/builtin_control.go:"+n+"eval"+k.et] = why
			if k.sig == "VectorFloat32" {
				continue // no vector version
			}
			for _, v := range []string{"vecEval" + k.et, "fallbackEval" + k.et, "vectorized"} {
				m["pkg/expression/builtin_control_vec_generated.go:"+n+v] = why
			}
		}
	}
	return m
}

func init() {
	castCoverage["casebuild"] = vec.Coverage{Min: 3000, GoFuncs: caseWhenGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, caseWhenCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecCaseWhen(op string, p []json.RawMessage) any {
	if op != "casebuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

// caseWhen: a WHEN recipe over the columns (ints are the indices of the integer columns).
func (g *castGen) caseWhen(fts []*types.FieldType, ints []int) any {
	switch k := g.pick(12); {
	case k < 5 && len(ints) > 0:
		return []any{"col", ints[g.pick(len(ints))]}
	case k < 7:
		op := []string{ast.LT, ast.GE, ast.EQ, ast.NE}[g.pick(4)]
		return []any{"fn", op, []any{[]any{"col", g.pick(len(fts))}, g.arConst()}}
	case k < 10:
		return []any{"col", g.pick(len(fts))} // any type: istrue_with_null around it
	default:
		c, _ := g.cmpConst()
		return c
	}
}

// caseThen: a THEN / ELSE recipe over the columns: COALESCE's argument recipes.
func (g *castGen) caseThen(fts []*types.FieldType) any {
	return g.coalArg(fts)
}

func castGenerateCaseWhen(vg *vec.Gen, g *castGen) {
	ctxOf := func() []any { return g.mathCtx() }
	variant := func() int { return []int{0, 0, 1, 2}[g.pick(4)] }
	// CASE WHEN over random WHENs and THENs.
	for i := 0; i < 3000; i++ {
		fts := []*types.FieldType{}
		gens := []func() []any{}
		cols := []any{}
		ints := []int{}
		// One or two integer columns for the WHENs, then one to three columns of any type.
		for c, nb := 0, 1+g.pick(2); c < nb; c++ {
			ft, gen := g.lgBoolCol()
			ints = append(ints, len(fts))
			fts = append(fts, ft)
			gens = append(gens, gen)
			cols = append(cols, sfFtIn(ft))
		}
		vals := []int{}
		for c, nc := 0, 1+g.pick(3); c < nc; c++ {
			ft, gen := g.cmpCol()
			vals = append(vals, len(fts))
			fts = append(fts, ft)
			gens = append(gens, gen)
			cols = append(cols, sfFtIn(ft))
		}
		// Same-typed THENs half of the time (one result type, no CAST around them).
		same := g.pick(2) == 0
		then := func() any {
			if same {
				return []any{"col", vals[0]}
			}
			return g.caseThen(fts)
		}
		args := []any{}
		for w, nw := 0, 1+g.pick(4); w < nw; w++ {
			args = append(args, g.caseWhen(fts, ints), then())
		}
		if g.pick(3) != 0 {
			args = append(args, then())
		}
		if g.pick(100) == 0 {
			args = []any{} // too few arguments
		}
		n := g.pick(16)
		vg.Add("case", "casebuild", variant(), ast.Case, args, ctxOf(), cols, g.arRows(gens, n), g.arSel(n))
	}
	// Failing or warning arguments: column 0 holds the WHEN values (mostly 0 / 1 / NULL, so
	// that the row version reaches the later arguments on some rows only), column 1 feeds the
	// failing arguments, column 2 is any comparison column.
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
		ft2, gen2 := g.cmpCol()
		n := 1 + g.pick(12)
		rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
		// The first rows do not fail, so that the failing row is not row 0.
		for r := 0; r < n/2; r++ {
			rows[r].([]any)[1] = []any{types.KindInt64, int64(1)}
			if flag != 0 {
				rows[r].([]any)[1] = []any{types.KindUint64, uint64(1)}
			}
		}
		nw := 1 + g.pick(3)
		hasElse := g.pick(3) != 0
		na := 2 * nw
		if hasElse {
			na++
		}
		failAt := g.pick(na)
		args := make([]any, 0, na)
		for a := 0; a < na; a++ {
			isWhen := a%2 == 0 && a < 2*nw
			switch {
			case a == failAt:
				args = append(args, g.lgFailing(1, 0))
			case isWhen && g.pick(4) == 0:
				op := []string{ast.LT, ast.GE, ast.EQ, ast.NE}[g.pick(4)]
				args = append(args, []any{"fn", op, []any{[]any{"col", 0}, g.arConst()}})
			case isWhen:
				args = append(args, []any{"col", 0})
			case g.pick(3) == 0:
				args = append(args, []any{"col", 2})
			case g.pick(4) == 0:
				c, _ := g.cmpConst()
				args = append(args, c)
			default:
				args = append(args, []any{"col", 1})
			}
		}
		vg.Add("casefb", "casebuild", []int{0, 0, 1}[g.pick(3)], ast.Case, args, ctxOf(),
			[]any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}, rows, g.arSel(n))
	}
	// Clone: the original and the clone evaluated in turn.
	for i := 0; i < 400; i++ {
		ft0, gen0 := g.lgBoolCol()
		ft1, gen1 := g.cmpCol()
		fts := []*types.FieldType{ft0, ft1}
		n := g.pick(10)
		rows := g.arRows([]func() []any{gen0, gen1}, n)
		args := []any{}
		for w, nw := 0, 1+g.pick(3); w < nw; w++ {
			args = append(args, g.caseWhen(fts, []int{0}), []any{"col", 1})
		}
		if g.pick(2) == 0 {
			args = append(args, g.caseThen(fts))
		}
		steps := []int{}
		for s := 1 + g.pick(6); s > 0; s-- {
			steps = append(steps, g.pick(4))
		}
		vg.Add("caseclone", "mathclone", []int{0, 0, 1}[g.pick(3)], ast.Case, args, ctxOf(),
			[]any{sfFtIn(ft0), sfFtIn(ft1)}, rows, g.arSel(n), steps)
	}
	// CAST to INT / DOUBLE of a CASE whose THENs are FLOAT / BIT / ENUM / SET columns or any
	// comparison column: TryPushCastIntoControlFunctionForHybridType (builtin_cast.go) rebuilds
	// the CASE with every THEN and the ELSE cast when one of them is ENUM / SET. The record is
	// an outer CASE WHEN c0 THEN CAST(CASE .. END AS tgt) [ELSE ..] END.
	for i := 0; i < 600; i++ {
		ft0, gen0 := g.lgBoolCol()
		fts := []*types.FieldType{ft0}
		gens := []func() []any{gen0}
		cols := []any{sfFtIn(ft0)}
		for c, nc := 0, 1+g.pick(2); c < nc; c++ {
			ft, gen := g.convCol()
			if g.pick(4) == 0 {
				ft, gen = g.cmpCol()
			}
			fts = append(fts, ft)
			gens = append(gens, gen)
			cols = append(cols, sfFtIn(ft))
		}
		inner := []any{}
		for w, nw := 0, 1+g.pick(3); w < nw; w++ {
			inner = append(inner, g.caseWhen(fts, []int{0}), []any{"col", 1 + g.pick(len(fts)-1)})
		}
		if g.pick(2) == 0 {
			inner = append(inner, g.caseThen(fts))
		}
		var tgt *types.FieldType
		switch g.pick(3) {
		case 0:
			tgt = castFt(mysql.TypeLonglong, 0, 20, 0)
		case 1:
			tgt = castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)
		default:
			tgt = castFt(mysql.TypeDouble, 0, -1, -1)
		}
		args := []any{[]any{"col", 0}, []any{"cast", sfFtIn(tgt), []any{"fn", ast.Case, inner}}}
		if g.pick(2) == 0 {
			args = append(args, g.caseThen(fts))
		}
		n := g.pick(12)
		vg.Add("casecast", "casebuild", variant(), ast.Case, args, ctxOf(), cols, g.arRows(gens, n), g.arSel(n))
	}
}

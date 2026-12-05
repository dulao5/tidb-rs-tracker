package domains

// Domain "cast", LIKE and IN (appended at the end; earlier records are unchanged): the
// function classes of LIKE (builtin_like.go, block D08.6, the string functions) and IN
// (builtin_other.go, block D08.9, the miscellaneous functions), with their signatures, row
// and vector versions (tidb-rs#712). The rest of both blocks is not ported yet, so the four
// Go files are listed as Files and their other functions exempt below.
//   - "likebuild" / "inbuild": the "arbuild" op of D08.5 batch 1 under their own op names
//     (NewFunctionBase / NewFunction / NewFunctionTryFold of name(args...), then EvalExpr with
//     vectorization off and on).
//   - source "in": IN over a column of every comparison type (integers signed and unsigned,
//     DOUBLE, FLOAT, DECIMAL, strings of every charset, BIT / ENUM / SET, YEAR, DATE /
//     DATETIME / TIMESTAMP, TIME) against constants taken from the column's own rows (hits,
//     duplicates for buildHashMapForConstArgs), constants of other types, NULL constants,
//     other columns and CASTs of columns (nonConstArgsIdx).
//   - source "inbit": a BIT column against negative and positive integer constants
//     (inFunctionClass.verifyArgs drops the negative ones).
//   - source "instr": strings under case-insensitive and PAD SPACE collations ('a' / 'A' /
//     'a '), so the hash set and the row comparison use the collator.
//   - source "inreal": DOUBLE columns against +0 / -0 and duplicates (the hash set merges
//     the zeros; the vector version compares with cmp.Compare).
//   - source "like": LIKE over string columns of every charset (and numbers, which are cast
//     to strings), patterns with % and _, escapes, constant or column patterns and escapes.
//   - source "likeinclone" (op "mathclone"): LIKE and IN cloned, then the original and the
//     clone evaluated one after the other (the IN clone shares the hash set).
//   - source "incollide" (op "inbuild"): IN over INT with -1 and 18446744073709551615 in both
//     orders (the same int64 bits, different signedness; tidb-rs#765).

import (
	"encoding/json"
	"math"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

var likeInFiles = []string{
	"pkg/expression/builtin_like.go",
	"pkg/expression/builtin_like_vec.go",
	"pkg/expression/builtin_other.go",
	"pkg/expression/builtin_other_vec_generated.go",
}

var inSigNames = []string{"Int", "Real", "Decimal", "String", "Time", "Duration"}

func likeGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_like.go:likeFunctionClass.getFunction",
		"pkg/expression/builtin_like.go:builtinLikeSig.evalInt",
		"pkg/expression/builtin_like_vec.go:builtinLikeSig.vecEvalInt",
		"pkg/expression/builtin_like_vec.go:builtinLikeSig.vectorized",
	}
}

func inGoFuncs() []string {
	out := []string{
		"pkg/expression/builtin_other.go:inFunctionClass.getFunction",
		"pkg/expression/builtin_other.go:inFunctionClass.verifyArgs",
	}
	for _, s := range inSigNames {
		n := "builtinIn" + s + "Sig."
		out = append(out,
			"pkg/expression/builtin_other.go:"+n+"buildHashMapForConstArgs",
			"pkg/expression/builtin_other.go:"+n+"evalInt",
			"pkg/expression/builtin_other_vec_generated.go:"+n+"vecEvalInt",
			"pkg/expression/builtin_other_vec_generated.go:"+n+"vectorized")
	}
	return out
}

func likeInCloneGoFuncs() []string {
	out := []string{"pkg/expression/builtin_like.go:builtinLikeSig.Clone"}
	for _, s := range inSigNames {
		out = append(out, "pkg/expression/builtin_other.go:builtinIn"+s+"Sig.Clone")
	}
	return out
}

// likeInExempt: the other functions of the four files.
func likeInExempt() map[string]string {
	m := map[string]string{}
	const ji = "IN over JSON or a vector: tidb-rs builds it as a boundary error " +
		"(blocked-by D08.9, the miscellaneous functions; not in the target queries)"
	for _, f := range []string{"builtinInJSONSig.Clone", "builtinInJSONSig.evalInt",
		"builtinInVectorFloat32Sig.Clone", "builtinInVectorFloat32Sig.evalInt"} {
		m["pkg/expression/builtin_other.go:"+f] = ji
	}
	for _, f := range []string{"builtinInJSONSig.vecEvalInt", "builtinInJSONSig.vectorized"} {
		m["pkg/expression/builtin_other_vec_generated.go:"+f] = ji
	}
	later := map[string][]string{
		"user variables (GETVAR / SETVAR), not ported yet (D08.9)": {
			"BuildGetVarFunction", "convertReadonlyVarToConst", "setVarFunctionClass.getFunction",
			"getIntVarFunctionClass.getFunction", "getRealVarFunctionClass.getFunction",
			"getDecimalVarFunctionClass.getFunction", "getStringVarFunctionClass.getFunction",
			"getTimeVarFunctionClass.getFunction",
		},
		"VALUES() of INSERT ... ON DUPLICATE KEY UPDATE, not ported yet (D08.9)": {
			"valuesFunctionClass.getFunction",
		},
		"BIT_COUNT, not ported yet (D08.9)": {
			"bitCountFunctionClass.getFunction", "builtinBitCountSig.Clone", "builtinBitCountSig.evalInt",
		},
		"the prepared-statement parameter function GETPARAM, not ported yet (D08.9)": {
			"getParamFunctionClass.getFunction", "builtinGetParamStringSig.Clone", "builtinGetParamStringSig.evalString",
		},
		"ROW(), not ported yet (D08.9)": {
			"rowFunctionClass.getFunction", "builtinRowSig.Clone", "builtinRowSig.evalString",
		},
	}
	for _, et := range []struct{ sig, eval string }{{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"},
		{"String", "String"}, {"Time", "Time"}} {
		later["user variables (GETVAR / SETVAR), not ported yet (D08.9)"] = append(
			later["user variables (GETVAR / SETVAR), not ported yet (D08.9)"],
			"builtinGet"+et.sig+"VarSig.Clone", "builtinGet"+et.sig+"VarSig.eval"+et.eval,
			"builtinSet"+et.sig+"VarSig.Clone", "builtinSet"+et.sig+"VarSig.eval"+et.eval,
			"builtinSet"+et.sig+"VarSig.RequiredOptionalEvalProps")
	}
	for _, et := range []struct{ sig, eval string }{{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"},
		{"String", "String"}, {"Time", "Time"}, {"Duration", "Duration"}, {"JSON", "JSON"},
		{"VectorFloat32", "VectorFloat32"}} {
		k := "VALUES() of INSERT ... ON DUPLICATE KEY UPDATE, not ported yet (D08.9)"
		later[k] = append(later[k], "builtinValues"+et.sig+"Sig.Clone", "builtinValues"+et.sig+"Sig.eval"+et.eval,
			"builtinValues"+et.sig+"Sig.RequiredOptionalEvalProps")
	}
	for why, fs := range later {
		for _, f := range fs {
			m["pkg/expression/builtin_other.go:"+f] = why
		}
	}
	return m
}

func init() {
	castCoverage["likebuild"] = vec.Coverage{Min: 1500, GoFuncs: likeGoFuncs()}
	castCoverage["inbuild"] = vec.Coverage{Min: 3000, GoFuncs: inGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, likeInCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecLikeIn(op string, p []json.RawMessage) any {
	if op != "likebuild" && op != "inbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

// likeInCharsets: castCharsets plus the UCA collations (their own wildcard patterns).
var likeInCharsets = append(append([][2]string{}, castCharsets...),
	[2]string{charset.CharsetUTF8MB4, "utf8mb4_unicode_ci"},
	[2]string{charset.CharsetUTF8MB4, "utf8mb4_0900_ai_ci"},
	[2]string{charset.CharsetUTF8MB4, "utf8mb4_0900_bin"},
	[2]string{charset.CharsetUTF8, "utf8_general_ci"},
)

var likeInStrs = []string{"", "a", "A", "a ", "A ", " a", "ab", "aB", "AB", "abc", "b", "ß", "ss", "é", "E",
	"e", "%", "_", "\\", "!", "a%", "a_c", "a\\%", "a!%", "abc%", "%c", "\t", "à", "À", "中", "中文",
	"0", "1", "-1", "12", "1.5", "2024-01-02", "10:00:00", "a\x00", "\xff", "a\\", "a!"}

var likePatterns = []string{"", "%", "_", "a", "A", "a%", "%a", "%a%", "a_", "_a", "a_c", "a%c", "%b%", "ab%",
	"\\%", "\\_", "a\\%", "a\\_", "!%", "a!%", "a!_c", "!!", "\\\\", "a\\", "a!", "%%", "__", "%_%", "_%_",
	"é%", "E%", "%ß", "ss", "%中%", "中_", "1%", "%5", "2024%", "%:%", "a ", "a %", "% ", "\\a", "!a",
	"a\x00", "\xff%", "%\xff"}

var likeEscapes = []int64{'\\', '!', 'a', '%', '_', 0, 255, -1, 1 << 9}

// likeInStrCol: a VARCHAR column of likeInStrs in a random charset / collation.
func (g *castGen) likeInStrCol() (*types.FieldType, func() []any) {
	cs := likeInCharsets[g.pick(len(likeInCharsets))]
	var flag uint
	if g.pick(4) == 0 {
		flag |= mysql.NotNullFlag
	}
	tp := []byte{mysql.TypeVarchar, mysql.TypeVarString, mysql.TypeString, mysql.TypeBlob}[g.pick(4)]
	ft := castFt(tp, flag, []int{64, 10, 255}[g.pick(3)], 0)
	ft.SetCharset(cs[0])
	ft.SetCollate(cs[1])
	if cs[0] == charset.CharsetBin {
		ft.AddFlag(mysql.BinaryFlag)
	}
	return ft, func() []any {
		if !mysql.HasNotNullFlag(ft.GetFlag()) && g.pick(7) == 0 {
			return []any{types.KindNull}
		}
		return []any{types.KindString, vec.GoString(likeInStrs[g.pick(len(likeInStrs))]), cs[1]}
	}
}

func likeInStrConst(s, coll string) any {
	cs := charset.CharsetUTF8MB4
	if c, err := charset.GetCollationByName(coll); err == nil {
		cs = c.CharsetName
	}
	ft := castFt(mysql.TypeVarString, 0, len(s), 0)
	ft.SetCharset(cs)
	ft.SetCollate(coll)
	if cs == charset.CharsetBin {
		ft.AddFlag(mysql.BinaryFlag)
	}
	return []any{"const", []any{types.KindString, vec.GoString(s), coll}, sfFtIn(ft)}
}

func likeInNull() any {
	return []any{"const", []any{types.KindNull}, sfFtIn(types.NewFieldType(mysql.TypeNull))}
}

// inColConst: a constant holding a value of column 0's rows (or a new value of its
// generator), typed as column 0 without NOT NULL; a NULL value is a NULL constant.
func inColConst(rows []any, ft0 *types.FieldType, gen0 func() []any, g *castGen) any {
	var v []any
	if len(rows) > 0 && g.pick(3) != 0 {
		v = rows[g.pick(len(rows))].([]any)[0].([]any)
	} else {
		v = gen0()
	}
	if len(v) == 1 { // KindNull
		return likeInNull()
	}
	ft := ft0.Clone()
	ft.DelFlag(mysql.NotNullFlag)
	return []any{"const", v, sfFtIn(ft)}
}

func castGenerateLikeIn(vg *vec.Gen, g *castGen) {
	ctxOf := func() []any { return g.mathCtx() }
	variant := func() int { return []int{0, 0, 1, 2}[g.pick(4)] }
	// IN over a column of every comparison type.
	for i := 0; i < 3000; i++ {
		var ft0 *types.FieldType
		var gen0 func() []any
		switch g.pick(5) {
		case 0:
			ft0, gen0 = g.likeInStrCol()
		case 1:
			ft0, gen0 = g.fromCol() // DATE / DATETIME / TIMESTAMP / TIME
		default:
			ft0, gen0 = g.arCol()
		}
		fts := []*types.FieldType{ft0}
		gens := []func() []any{gen0}
		cols := []any{sfFtIn(ft0)}
		if g.pick(3) == 0 {
			ft1, gen1 := g.arCol()
			if g.pick(2) == 0 {
				ft1, gen1 = ft0, gen0 // a second column of the same type
			}
			fts = append(fts, ft1)
			gens = append(gens, gen1)
			cols = append(cols, sfFtIn(ft1))
		}
		n := g.pick(14)
		rows := g.arRows(gens, n)
		args := []any{[]any{"col", 0}}
		if g.pick(12) == 0 {
			args[0] = []any{"cast", sfFtIn(g.target()), []any{"col", 0}}
		}
		for k := 1 + g.pick(8); k > 0; k-- {
			switch c := g.pick(12); {
			case c < 6:
				args = append(args, inColConst(rows, ft0, gen0, g))
			case c < 8:
				args = append(args, g.arConst())
			case c < 9:
				args = append(args, likeInNull())
			case c < 11:
				args = append(args, []any{"col", g.pick(len(fts))})
			default:
				args = append(args, []any{"cast", sfFtIn(g.target()), []any{"col", g.pick(len(fts))}})
			}
		}
		if g.pick(60) == 0 {
			args = args[:1] // too few arguments
		}
		vg.Add("in", "inbuild", variant(), ast.In, args, ctxOf(), cols, rows, g.arSel(n))
	}
	// A BIT column against negative and positive integer constants (verifyArgs).
	for i := 0; i < 400; i++ {
		ft0, gen0 := g.convCol()
		if ft0.GetType() != mysql.TypeBit {
			bits := []int{1, 8, 16, 64}[g.pick(4)]
			ft0 = castFt(mysql.TypeBit, mysql.UnsignedFlag, bits, 0)
			gen0 = func() []any {
				if g.pick(6) == 0 {
					return []any{types.KindNull}
				}
				b := []string{"00", "01", "02", "ff", "7f", "0000000000000001", "ffffffffffffffff", "8000000000000000"}
				return []any{types.KindMysqlBit, b[g.pick(len(b))]}
			}
		}
		n := g.pick(10)
		rows := g.arRows([]func() []any{gen0}, n)
		args := []any{[]any{"col", 0}}
		bft := castFt(mysql.TypeLonglong, 0, 20, 0)
		for k := 1 + g.pick(5); k > 0; k-- {
			switch g.pick(5) {
			case 0, 1:
				v := []int64{-1, -2, -255, math.MinInt64, -9223372036854775807}[g.pick(5)]
				args = append(args, []any{"const", []any{types.KindInt64, v}, sfFtIn(bft)})
			case 2:
				v := []int64{0, 1, 2, 127, 255, 65535, math.MaxInt64}[g.pick(7)]
				args = append(args, []any{"const", []any{types.KindInt64, v}, sfFtIn(bft)})
			case 3:
				args = append(args, likeInNull())
			default:
				args = append(args, inColConst(rows, ft0, gen0, g))
			}
		}
		vg.Add("inbit", "inbuild", variant(), ast.In, args, ctxOf(), []any{sfFtIn(ft0)}, rows, g.arSel(n))
	}
	// Strings under collations that tie different bytes.
	for i := 0; i < 800; i++ {
		ft0, gen0 := g.likeInStrCol()
		n := g.pick(12)
		rows := g.arRows([]func() []any{gen0}, n)
		args := []any{[]any{"col", 0}}
		for k := 1 + g.pick(6); k > 0; k-- {
			switch g.pick(6) {
			case 0, 1:
				args = append(args, likeInStrConst(likeInStrs[g.pick(len(likeInStrs))], ft0.GetCollate()))
			case 2:
				cs := likeInCharsets[g.pick(len(likeInCharsets))]
				args = append(args, likeInStrConst(likeInStrs[g.pick(len(likeInStrs))], cs[1]))
			case 3:
				args = append(args, likeInNull())
			default:
				args = append(args, inColConst(rows, ft0, gen0, g))
			}
		}
		vg.Add("instr", "inbuild", variant(), ast.In, args, ctxOf(), []any{sfFtIn(ft0)}, rows, g.arSel(n))
	}
	// DOUBLE against +0 / -0 and duplicates.
	zeros := []float64{0, math.Copysign(0, -1), 1, -1, 0.5, math.Inf(1), math.Inf(-1), 1e300}
	for i := 0; i < 400; i++ {
		var flag uint
		if g.pick(3) == 0 {
			flag = mysql.NotNullFlag
		}
		ft0 := castFt(mysql.TypeDouble, flag, 22, -1)
		gen0 := func() []any {
			if flag == 0 && g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindFloat64, math.Float64bits(zeros[g.pick(len(zeros))])}
		}
		n := g.pick(10)
		rows := g.arRows([]func() []any{gen0}, n)
		args := []any{[]any{"col", 0}}
		for k := 1 + g.pick(5); k > 0; k-- {
			switch g.pick(5) {
			case 0, 1, 2:
				v := zeros[g.pick(len(zeros))]
				args = append(args, []any{"const", []any{types.KindFloat64, math.Float64bits(v)}, sfFtIn(castFt(mysql.TypeDouble, 0, 22, -1))})
			case 3:
				args = append(args, likeInNull())
			default:
				args = append(args, []any{"col", 0})
			}
		}
		vg.Add("inreal", "inbuild", variant(), ast.In, args, ctxOf(), []any{sfFtIn(ft0)}, rows, g.arSel(n))
	}
	// LIKE: values, patterns and escapes, constants and columns.
	for i := 0; i < 2000; i++ {
		var ft0 *types.FieldType
		var gen0 func() []any
		switch g.pick(6) {
		case 0:
			ft0, gen0 = g.arCol() // numbers, time, BIT / ENUM / SET: cast to strings
		default:
			ft0, gen0 = g.likeInStrCol()
		}
		patFt, patGen := g.likeInStrCol()
		patGenP := func() []any {
			if !mysql.HasNotNullFlag(patFt.GetFlag()) && g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindString, vec.GoString(likePatterns[g.pick(len(likePatterns))]), patFt.GetCollate()}
		}
		if g.pick(3) == 0 {
			patGenP = patGen
		}
		escFt := castFt(mysql.TypeLonglong, 0, 20, 0)
		escGen := func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			return []any{types.KindInt64, likeEscapes[g.pick(len(likeEscapes))]}
		}
		gens := []func() []any{gen0, patGenP, escGen}
		cols := []any{sfFtIn(ft0), sfFtIn(patFt), sfFtIn(escFt)}
		n := g.pick(14)
		rows := g.arRows(gens, n)
		var a0 any = []any{"col", 0}
		if g.pick(8) == 0 {
			a0 = likeInStrConst(likeInStrs[g.pick(len(likeInStrs))], likeInCharsets[g.pick(len(likeInCharsets))][1])
		}
		var a1 any = []any{"col", 1}
		switch g.pick(4) {
		case 0, 1:
			coll := ft0.GetCollate()
			if g.pick(3) == 0 {
				coll = likeInCharsets[g.pick(len(likeInCharsets))][1]
			}
			a1 = likeInStrConst(likePatterns[g.pick(len(likePatterns))], coll)
		case 2:
			if g.pick(4) == 0 {
				a1 = likeInNull()
			}
		}
		var a2 any = []any{"const", []any{types.KindInt64, likeEscapes[g.pick(len(likeEscapes))]}, sfFtIn(escFt)}
		switch g.pick(10) {
		case 0:
			a2 = []any{"col", 2}
		case 1:
			a2 = likeInNull()
		case 2:
			a2 = g.arConst()
		}
		args := []any{a0, a1, a2}
		if g.pick(50) == 0 {
			args = args[:2] // a wrong argument count
		}
		vg.Add("like", "likebuild", variant(), ast.Like, args, ctxOf(), cols, rows, g.arSel(n))
	}
	// Clone: LIKE and IN, the original and the clone evaluated in turn.
	for i := 0; i < 600; i++ {
		var name string
		var args, cols, rows []any
		n := g.pick(10)
		if g.pick(2) == 0 {
			ft0, gen0 := g.likeInStrCol()
			cols = []any{sfFtIn(ft0)}
			rows = g.arRows([]func() []any{gen0}, n)
			name = ast.Like
			args = []any{[]any{"col", 0}, likeInStrConst(likePatterns[g.pick(len(likePatterns))], ft0.GetCollate()),
				[]any{"const", []any{types.KindInt64, likeEscapes[g.pick(3)]}, sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0))}}
		} else {
			var ft0 *types.FieldType
			var gen0 func() []any
			switch g.pick(3) {
			case 0:
				ft0, gen0 = g.likeInStrCol()
			case 1:
				ft0, gen0 = g.fromCol()
			default:
				ft0, gen0 = g.arCol()
			}
			cols = []any{sfFtIn(ft0)}
			rows = g.arRows([]func() []any{gen0}, n)
			name = ast.In
			args = []any{[]any{"col", 0}}
			for k := 1 + g.pick(5); k > 0; k-- {
				switch g.pick(5) {
				case 0, 1, 2:
					args = append(args, inColConst(rows, ft0, gen0, g))
				case 3:
					args = append(args, likeInNull())
				default:
					args = append(args, []any{"col", 0})
				}
			}
		}
		steps := []int{}
		for s := 1 + g.pick(6); s > 0; s-- {
			steps = append(steps, g.pick(4))
		}
		vg.Add("likeinclone", "mathclone", []int{0, 0, 1}[g.pick(3)], name, args, ctxOf(), cols, rows, g.arSel(n), steps)
	}
	// IN over INT where two constants have the same int64 bits and different signedness
	// (-1 and 18446744073709551615, tidb-rs#765): a signed and an unsigned BIGINT column and a
	// constant first argument, with both list orders, under every build variant. Go v8.5.8
	// prunes the second constant as a duplicate (a wrong result in one of the two orders).
	signedFt := castFt(mysql.TypeLonglong, 0, 20, 0)
	unsignedFt := castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)
	minusOne := []any{"const", []any{types.KindInt64, int64(-1)}, sfFtIn(signedFt)}
	maxUint := []any{"const", []any{types.KindUint64, uint64(math.MaxUint64)}, sfFtIn(unsignedFt)}
	collide := []struct {
		ft   *types.FieldType
		rows []any
		arg0 any
	}{
		{signedFt, []any{[]any{[]any{types.KindInt64, int64(-1)}}, []any{[]any{types.KindInt64, int64(9)}}, []any{[]any{types.KindNull}}}, []any{"col", 0}},
		{unsignedFt, []any{[]any{[]any{types.KindUint64, uint64(math.MaxUint64)}}, []any{[]any{types.KindUint64, uint64(1)}}, []any{[]any{types.KindNull}}}, []any{"col", 0}},
		{signedFt, []any{[]any{[]any{types.KindInt64, int64(0)}}}, minusOne},
		{signedFt, []any{[]any{[]any{types.KindInt64, int64(0)}}}, maxUint},
	}
	for _, c := range collide {
		for _, list := range [][]any{{maxUint, minusOne}, {minusOne, maxUint}} {
			for _, v := range []int{0, 1, 2} {
				args := append([]any{c.arg0}, list...)
				vg.Add("incollide", "inbuild", v, ast.In, args, ctxOf(), []any{sfFtIn(c.ft)}, c.rows, nil)
			}
		}
	}
}

package domains

// Domain "cast", EXTRACT (appended at the end; earlier records are unchanged): the function
// class of EXTRACT (builtin_time.go, block D08.7, the time functions) and its three
// signatures, row and vector versions (tidb-rs#714). The rest of D08.7 is not ported yet, so
// builtin_time.go and builtin_time_vec.go are listed as Files and their other functions are
// exempt (cast_pending_d087.go).
//   - "extractbuild": the "arbuild" op of D08.5 batch 1 under its own op name
//     (NewFunctionBase / NewFunction / NewFunctionTryFold of extract(unit, x), then EvalExpr
//     with vectorization off and on).
//   - source "extract": the unit is a VARCHAR constant as the expression rewriter builds it
//     from the parser's time unit (every unit, also in lower case, invalid units, a NULL
//     constant and an integer constant, which getFunction casts to a string); the second
//     argument is a column of every comparison type (integers, DOUBLE, FLOAT, DECIMAL,
//     strings of several collations, BIT / ENUM / SET, YEAR, DATE / DATETIME / TIMESTAMP,
//     TIME, JSON, VECTOR), a VARCHAR column of time and datetime strings, valid or not, an
//     integer or DECIMAL column of datetime-like numbers, a constant or a CAST of a column
//     to DATETIME / DATE / TIME. Date units pick builtinExtractDatetimeSig, clock units
//     builtinExtractDurationSig, and the DAY_* units pick by the evaluation type of the
//     second argument (builtinExtractDatetimeFromStringSig for strings and numbers, which is
//     not vectorized: its records run the row version in both modes).
//   - source "extractyear0" (op "extractbuild"): directed records of the DAY_* units over
//     strings in year 0 and year 1 (the year check of builtinExtractDatetimeFromStringSig).
//   - source "extractclone" (op "mathclone"): EXTRACT cloned, then the original and the clone
//     evaluated one after the other.

import (
	"encoding/json"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

var extractFiles = []string{
	"pkg/expression/builtin_time.go",
	"pkg/expression/builtin_time_vec.go",
}

func extractGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "extractFunctionClass.getFunction",
		tm + "builtinExtractDatetimeFromStringSig.evalInt",
		tm + "builtinExtractDatetimeSig.evalInt",
		tm + "builtinExtractDurationSig.evalInt",
		tv + "builtinExtractDatetimeFromStringSig.vectorized",
		tv + "builtinExtractDatetimeSig.vecEvalInt",
		tv + "builtinExtractDatetimeSig.vectorized",
		tv + "builtinExtractDurationSig.vecEvalInt",
		tv + "builtinExtractDurationSig.vectorized",
	}
}

func extractCloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinExtractDatetimeFromStringSig.Clone",
		tm + "builtinExtractDatetimeSig.Clone",
		tm + "builtinExtractDurationSig.Clone",
	}
}

// extractExempt: the EXTRACT function no record reaches. The rest of the two files is in
// castExemptD087 (cast_pending_d087.go).
func extractExempt() map[string]string {
	return map[string]string{
		"pkg/expression/builtin_time_vec.go:builtinExtractDatetimeFromStringSig.vecEvalInt": "unreachable in v8.5.8: " +
			"builtinExtractDatetimeFromStringSig.vectorized() is false, so ScalarFunction.Vectorized() is false for " +
			"the node and every node above it and EvalExpr runs the row version. tidb-rs ports it as `novec` (the " +
			"vector driver returns the baseBuiltinFunc error), so Rust has no untested vector path",
	}
}

func init() {
	castCoverage["extractbuild"] = vec.Coverage{Min: 3000, GoFuncs: extractGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, extractCloneGoFuncs()...)
	castCoverage["mathclone"] = c
	d := vec.Lookup("cast")
	d.Files = append(append([]string{}, d.Files...), extractFiles...)
	for k, v := range extractExempt() {
		d.Exempt[k] = v
	}
	for k, v := range castExemptD087() {
		d.Exempt[k] = v
	}
}

func castExecExtract(op string, p []json.RawMessage) any {
	if op != "extractbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

// extractUnits: the time units of the parser (ast.TimeUnitType.String()).
var extractUnits = []string{"MICROSECOND", "SECOND", "MINUTE", "HOUR", "DAY", "WEEK", "MONTH", "QUARTER", "YEAR",
	"SECOND_MICROSECOND", "MINUTE_MICROSECOND", "MINUTE_SECOND", "HOUR_MICROSECOND", "HOUR_SECOND", "HOUR_MINUTE",
	"DAY_MICROSECOND", "DAY_SECOND", "DAY_MINUTE", "DAY_HOUR", "YEAR_MONTH"}

// extractStrs: time and datetime strings, valid or not, for the DAY_* units (which read a
// string as either) and the casts of the other units.
var extractStrs = []string{"2001-01-01 02:03:04", "2001-01-01 02:03:04.123456", "01 02:03:04", "02:03:04",
	"2001-01-01", "20010101020304", "10203", "1020304", "12:34:56.789", "-01:02:03", "838:59:59", "-838:59:59",
	"839:00:00", "abc", "", "0000-00-00 00:00:00", "2024-02-30 01:02:03", " 2001-01-01 02:03:04 ",
	"2001-01-01T02:03:04", "1 2", "25:61:61", "34 22:59:59", "0001-01-01 00:00:00", "9999-12-31 23:59:59.999999",
	"2001-01-01 02:03:04.5", "12abc", "1e3", "2001-1-1 2:3:4", "00:00:00", "0 00:00:00", "-0 01:02:03", "1:2"}

// extractStrCol: a VARCHAR column of extractStrs.
func (g *castGen) extractStrCol() (*types.FieldType, func() []any) {
	coll := []string{charset.CollationUTF8MB4, "utf8mb4_general_ci"}[g.pick(2)]
	ft := castFt(mysql.TypeVarchar, 0, 64, 0)
	ft.SetCollate(coll)
	return ft, func() []any {
		if g.pick(8) == 0 {
			return []any{types.KindNull}
		}
		return []any{types.KindString, vec.GoString(extractStrs[g.pick(len(extractStrs))]), coll}
	}
}

// extractNumCol: an integer or DECIMAL column of datetime-like numbers.
func (g *castGen) extractNumCol() (*types.FieldType, func() []any) {
	if g.pick(2) == 0 {
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(8) == 0 {
				return []any{types.KindNull}
			}
			v := []int64{20010101020304, 10203, 1020304, -10203, 0, 99991231235959, 20010101, 8385959, 8390000,
				1, -1, 100, 20240230010203, 101000000}[g.pick(14)]
			return []any{types.KindInt64, v}
		}
	}
	ft := castFt(mysql.TypeNewDecimal, 0, 22, 6)
	return ft, func() []any {
		if g.pick(8) == 0 {
			return []any{types.KindNull}
		}
		v := []string{"20010101020304.123456", "10203.5", "1020304.000001", "-10203.25", "0", "1.5",
			"8385959.999999", "20010101"}[g.pick(8)]
		return []any{types.KindMysqlDecimal, v}
	}
}

// extractUnit: the unit argument recipe.
func (g *castGen) extractUnit() any {
	vc := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	str := func(s string) any {
		return []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, vc}
	}
	switch k := g.pick(100); {
	case k < 85:
		return str(extractUnits[g.pick(len(extractUnits))])
	case k < 91:
		u := extractUnits[g.pick(len(extractUnits))]
		if g.pick(2) == 0 {
			return str(strings.ToLower(u))
		}
		return str(strings.ToUpper(u[:1]) + strings.ToLower(u[1:]))
	case k < 95:
		return str([]string{"FOO", "", "DAYS", "DAY SECOND", " DAY"}[g.pick(5)])
	case k < 98:
		return []any{"const", []any{types.KindNull}, sfFtIn(types.NewFieldType(mysql.TypeNull))}
	default:
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return []any{"const", []any{types.KindInt64, int64(g.pick(3))}, sfFtIn(ft)}
	}
}

// extractArg: the column of the second argument and its recipe (column 0).
func (g *castGen) extractArg() (*types.FieldType, func() []any, any) {
	col := []any{"col", 0}
	switch k := g.pick(20); {
	case k < 10:
		ft, gen := g.cmpCol()
		return ft, gen, col
	case k < 14:
		ft, gen := g.extractStrCol()
		return ft, gen, col
	case k < 16:
		ft, gen := g.extractNumCol()
		return ft, gen, col
	case k < 18:
		// A constant (the column is there for the row count).
		ft, gen := g.cmpCol()
		if g.pick(2) == 0 {
			s := extractStrs[g.pick(len(extractStrs))]
			cft := castFt(mysql.TypeVarchar, 0, 64, 0)
			return ft, gen, []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, sfFtIn(cft)}
		}
		c, _ := g.cmpConst()
		return ft, gen, c
	default:
		// CAST of a column to DATETIME / DATE / TIME.
		var ft *types.FieldType
		var gen func() []any
		if g.pick(2) == 0 {
			ft, gen = g.extractStrCol()
		} else {
			ft, gen = g.cmpCol()
		}
		fsp := g.pick(7)
		tgt := []*types.FieldType{castFt(mysql.TypeDatetime, 0, -1, fsp), castFt(mysql.TypeDate, 0, -1, 0),
			castFt(mysql.TypeDuration, 0, -1, fsp)}[g.pick(3)]
		return ft, gen, []any{"cast", sfFtIn(tgt), col}
	}
}

func castGenerateExtract(vg *vec.Gen, g *castGen) {
	variant := func() int { return []int{0, 0, 1, 2}[g.pick(4)] }
	for i := 0; i < 3000; i++ {
		ft, gen, arg := g.extractArg()
		args := []any{g.extractUnit(), arg}
		if g.pick(100) == 0 {
			args = args[:1] // too few arguments
		}
		n := g.pick(16)
		vg.Add("extract", "extractbuild", variant(), ast.Extract, args, g.timeCtx(), []any{sfFtIn(ft)},
			g.arRows([]func() []any{gen}, n), g.arSel(n))
	}
	// Clone: the original and the clone evaluated in turn.
	for i := 0; i < 300; i++ {
		ft, gen, arg := g.extractArg()
		n := g.pick(10)
		steps := []int{}
		for s := 1 + g.pick(6); s > 0; s-- {
			steps = append(steps, g.pick(4))
		}
		vg.Add("extractclone", "mathclone", []int{0, 0, 1}[g.pick(3)], ast.Extract, []any{g.extractUnit(), arg},
			g.mathCtx(), []any{sfFtIn(ft)}, g.arRows([]func() []any{gen}, n), g.arSel(n), steps)
	}
	castGenerateExtractYear0(vg, g)
}

// extractYear0Strs: strings that read both as a TIME and as a DATETIME with the same clock,
// in year 0 (the DATETIME reading is ignored, builtin_time.go:2691) and in year 1 (it wins).
var extractYear0Strs = []string{"0000-01-01 10:11:12", "0000-01-02 03:04:05.5", "0000-00-00 10:11:12",
	"0001-01-02 03:04:05"}

// castGenerateExtractYear0: directed records of builtinExtractDatetimeFromStringSig for the
// year check of its evalInt: every DAY_* unit over extractYear0Strs, the string a constant
// (one record per string) or a VARCHAR column (every string and a NULL), in each build
// variant. Appended after every other record of the domain.
func castGenerateExtractYear0(vg *vec.Gen, g *castGen) {
	vc := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	str := func(s string) any {
		return []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, vc}
	}
	ft := castFt(mysql.TypeVarchar, 0, 64, 0)
	ft.SetCollate(charset.CollationUTF8MB4)
	rows := []any{}
	for _, s := range extractYear0Strs {
		rows = append(rows, []any{[]any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}})
	}
	rows = append(rows, []any{[]any{types.KindNull}})
	for _, u := range []string{"DAY_MICROSECOND", "DAY_SECOND", "DAY_MINUTE", "DAY_HOUR"} {
		for variant := 0; variant < 3; variant++ {
			for _, s := range extractYear0Strs {
				vg.Add("extractyear0", "extractbuild", variant, ast.Extract, []any{str(u), str(s)}, g.timeCtx(),
					[]any{sfFtIn(ft)}, rows[:1], nil)
			}
			vg.Add("extractyear0", "extractbuild", variant, ast.Extract, []any{str(u), []any{"col", 0}},
				g.timeCtx(), []any{sfFtIn(ft)}, rows, nil)
		}
	}
}

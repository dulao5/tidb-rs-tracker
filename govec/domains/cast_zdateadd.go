package domains

// Domain "cast", DATE_ADD / DATE_SUB (appended at the end; earlier records are unchanged): the
// function class addSubDateFunctionClass (ADDDATE, DATE_ADD, SUBDATE, DATE_SUB) of
// builtin_time.go (block D08.7, the time functions) and its three signature types, row and
// vector versions (tidb-rs#714, second part). The other D08.7 functions not ported yet stay
// exempt (cast_pending_d087.go).
//   - "dateaddbuild": the "arbuild" op of D08.5 batch 1 under its own op name
//     (NewFunctionBase / NewFunction / NewFunctionTryFold of name(date, interval, unit), then
//     EvalExpr with vectorization off and on), except that a TIME date with a date unit
//     (builtinAddSubDateDurationAnySig with a DATETIME result) reads the wall clock
//     (Duration.ConvertToTime takes today's date): the non-NULL values of its row and vector
//     results are recorded as clockMark, their NULLs, errors and warnings as they are (the
//     replay masks them the same way). The intervals are kept away from the ones that would
//     overflow on some day near today, so a record does not depend on the day it runs. The
//     vector version's "Truncated incorrect DECIMAL value" warnings have their argument
//     recorded as '<pooled>' (dateAddWarns).
//   - source "dateadd": the unit is a VARCHAR constant as the expression rewriter builds it
//     (every parser unit, also in lower and mixed case, invalid units, a NULL constant and an
//     integer constant); the date is a column of every comparison type, a VARCHAR column of
//     date / datetime / time strings (valid, invalid, zero dates), an integer, DOUBLE or
//     DECIMAL column of datetime-like numbers, a DATE / DATETIME / TIMESTAMP / TIME column, a
//     JSON column, a CAST of a column to a time type, or a constant; the interval is an
//     integer (signed or unsigned), DOUBLE, DECIMAL, VARCHAR (single values and compound
//     formats, valid or not), JSON or DATETIME / TIME column, or a constant of those kinds, or
//     NULL. The contexts set NO_ZERO_DATE and strict modes and the truncation error levels.
//   - source "dateaddedge": directed records of every unit over fixed dates and intervals
//     (overflow at year 0 and year 9999, the year-0 result, negative compound intervals,
//     intervals that do not parse), each in the three build variants.
//   - source "dateaddclone" (op "mathclone"): DATE_ADD cloned, then the original and the clone
//     evaluated one after the other (no TIME date: the wall clock; numeric intervals only: the
//     pooled warning argument).

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	contextutil "github.com/pingcap/tidb/pkg/util/context"
)

func dateAddGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "addDuration",
		tm + "addSubDateFunctionClass.getFunction",
		tm + "addTime",
		tm + "baseDateArithmetical.add",
		tm + "baseDateArithmetical.addDate",
		tm + "baseDateArithmetical.addDuration",
		tm + "baseDateArithmetical.getDateFromDatetime",
		tm + "baseDateArithmetical.getDateFromDecimal",
		tm + "baseDateArithmetical.getDateFromInt",
		tm + "baseDateArithmetical.getDateFromReal",
		tm + "baseDateArithmetical.getDateFromString",
		tm + "baseDateArithmetical.getIntervalFromDecimal",
		tm + "baseDateArithmetical.getIntervalFromInt",
		tm + "baseDateArithmetical.getIntervalFromReal",
		tm + "baseDateArithmetical.getIntervalFromString",
		tm + "baseDateArithmetical.intervalDecimalToString",
		tm + "baseDateArithmetical.intervalReformatString",
		tm + "baseDateArithmetical.opDuration",
		tm + "baseDateArithmetical.sub",
		tm + "baseDateArithmetical.subDuration",
		tm + "baseDateArithmetical.vecGetDateFromDatetime",
		tm + "baseDateArithmetical.vecGetDateFromDecimal",
		tm + "baseDateArithmetical.vecGetDateFromInt",
		tm + "baseDateArithmetical.vecGetDateFromReal",
		tm + "baseDateArithmetical.vecGetDateFromString",
		tm + "baseDateArithmetical.vecGetIntervalFromDecimal",
		tm + "baseDateArithmetical.vecGetIntervalFromInt",
		tm + "baseDateArithmetical.vecGetIntervalFromReal",
		tm + "baseDateArithmetical.vecGetIntervalFromString",
		tm + "builtinAddSubDateAsStringSig.evalString",
		tm + "builtinAddSubDateDatetimeAnySig.evalTime",
		tm + "builtinAddSubDateDurationAnySig.evalDuration",
		tm + "builtinAddSubDateDurationAnySig.evalTime",
		tm + "getDateFromDecimal",
		tm + "getDateFromInt",
		tm + "getDateFromReal",
		tm + "getDateFromString",
		tm + "getIntervalFromDecimal",
		tm + "getIntervalFromInt",
		tm + "getIntervalFromReal",
		tm + "getIntervalFromString",
		tm + "newDateArithmeticalUtil",
		tm + "setAdd",
		tm + "setSub",
		tm + "subDuration",
		tm + "subTime",
		tm + "vecGetDateFromDecimal",
		tm + "vecGetDateFromInt",
		tm + "vecGetDateFromReal",
		tm + "vecGetDateFromString",
		tm + "vecGetIntervalFromDecimal",
		tm + "vecGetIntervalFromInt",
		tm + "vecGetIntervalFromReal",
		tm + "vecGetIntervalFromString",
		tv + "builtinAddSubDateAsStringSig.vecEvalString",
		tv + "builtinAddSubDateAsStringSig.vectorized",
		tv + "builtinAddSubDateDatetimeAnySig.vecEvalTime",
		tv + "builtinAddSubDateDatetimeAnySig.vectorized",
		tv + "builtinAddSubDateDurationAnySig.vecEvalDuration",
		tv + "builtinAddSubDateDurationAnySig.vecEvalTime",
		tv + "builtinAddSubDateDurationAnySig.vectorized",
	}
}

func dateAddCloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinAddSubDateAsStringSig.Clone",
		tm + "builtinAddSubDateDatetimeAnySig.Clone",
		tm + "builtinAddSubDateDurationAnySig.Clone",
	}
}

func init() {
	castCoverage["dateaddbuild"] = vec.Coverage{Min: 4000, GoFuncs: dateAddGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, dateAddCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

// dateAddReadsClock: the built function is a DATE_ADD / DATE_SUB of a TIME date with a
// DATETIME result (builtinAddSubDateDurationAnySig.evalTime / vecEvalTime), whose values
// take today's date.
func dateAddReadsClock(ev expression.EvalContext, e expression.Expression) bool {
	sf, ok := e.(*expression.ScalarFunction)
	if !ok {
		return false
	}
	args := sf.GetArgs()
	return len(args) == 3 && args[0].GetType(ev).EvalType() == types.ETDuration &&
		sf.RetType.GetType() == mysql.TypeDatetime
}

// dateAddMask: the values of a column dump with every non-NULL cell as clockMark.
func dateAddMask(v any) any {
	cells, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(cells))
	for i, c := range cells {
		if c != nil {
			out[i] = clockMark
		}
	}
	return out
}

// dateAddWarns: ecWarns; pooled (the vector version) records the argument of a "Truncated
// incorrect DECIMAL value" warning as '<pooled>'. vecGetIntervalFromString passes
// intervalReformatString the string of Column.GetString, which aliases the bytes of a
// column from the signature's buffer pool (hack.String); the warning keeps that string and
// formats it lazily, so once the buffer is reused the warning shows other bytes (the
// "Truncated incorrect DOUBLE value" case of cast2b3c.go, tidb-rs upstream-pitfall issue).
// The row version reads the argument's own string and is recorded as it is.
func dateAddWarns(ws []contextutil.SQLWarn, pooled bool) any {
	out := make([]any, 0, len(ws))
	for _, w := range ws {
		msg := w.Err.Error()
		const p = "Truncated incorrect DECIMAL value: "
		if i := strings.Index(msg, p); pooled && i >= 0 {
			msg = msg[:i+len(p)] + "'<pooled>'"
		}
		out = append(out, []any{w.Level, vec.GoString(msg)})
	}
	return out
}

func castExecDateAdd(op string, p []json.RawMessage) any {
	if op != "dateaddbuild" {
		return nil
	}
	ctx, ev := castCtx(p[3])
	fts, input := evInput(p[4], p[5], p[6])
	m := map[string]any{}
	var args []expression.Expression
	m["args"] = exTry(func() any {
		args = evExprs(ctx, p[2], fts)
		ev.TruncateWarnings(0)
		return nil
	})
	if args == nil {
		return m
	}
	var e expression.Expression
	m["res"] = exTry(func() any {
		var err error
		tp := types.NewFieldType(mysql.TypeUnspecified)
		switch arg[int](p, 0) {
		case 0:
			e, err = expression.NewFunctionBase(ctx, arg[string](p, 1), tp, args...)
		case 1:
			e, err = expression.NewFunction(ctx, arg[string](p, 1), tp, args...)
		default:
			e, err = expression.NewFunctionTryFold(ctx, arg[string](p, 1), tp, args...)
		}
		if err != nil {
			e = nil
			return exErr(err)
		}
		return sfDump(e)
	})
	m["bwarns"] = ecWarns(ev.TruncateWarnings(0))
	if e != nil {
		tp := e.GetType(ev)
		clock := dateAddReadsClock(ev, e)
		for _, mode := range []struct {
			key string
			on  bool
		}{{"row", false}, {"vec", true}} {
			m[mode.key] = exTry(func() any {
				col := chunk.NewColumn(tp, input.NumRows())
				err := expression.EvalExpr(ev, mode.on, e, tp.EvalType(), input, col)
				o := map[string]any{"err": evErrOrNil(err), "warns": dateAddWarns(ev.TruncateWarnings(0), mode.on)}
				if err == nil {
					v := evColumn(col, tp, col.Rows())
					if clock {
						v = dateAddMask(v)
					}
					o["v"] = v
				}
				return o
			})
		}
	}
	return m
}

var dateAddNames = []string{ast.DateAdd, ast.DateSub, ast.AddDate, ast.SubDate}

// dateAddStrs: date, datetime and time strings, valid or not, zero dates.
var dateAddStrs = []string{"2024-01-02", "2024-01-02 03:04:05", "2024-01-02 03:04:05.123456", "20240102",
	"240102", "20240102030405", "2024-02-29", "2023-02-29", "2024-02-30", "0000-00-00", "0000-00-00 00:00:00",
	"2024-00-00", "2024-01-00", "0000-01-01", "0001-01-01", "9999-12-31", "9999-12-31 23:59:59.999999",
	"1000-01-01 00:00:00", "12:34:56", "838:59:59", "-838:59:59", "1 2:3:4", "abc", "", " ",
	"2024-01-02T03:04:05", "2024-1-2 3:4:5", " 2024-01-02 ", "2024-01-02 25:00:00", "10000-01-01", "2024/01/02",
	"1.5", "-12", "2024-12-31 23:59:59.9999995", "0000-00-01", "2024-01-31", "2024-03-31 12:00:00"}

// dateAddNums: datetime-like numbers.
var dateAddNums = []int64{0, 1, 101, 20240102, 240102, 20240229, 20240230, 20240102030405, 99991231235959,
	99991231, 10101, 100000000000000, -1, -20240102, 1231, 700101, 991231, 20241301}

// dateAddReals: datetime-like reals.
var dateAddReals = []float64{20240102, 20240102.5, 20240102030405.25, 0, -1, 1e20, 991231, 20240229.999999,
	101.5, 99991231235959}

// dateAddDecs: datetime-like decimals.
var dateAddDecs = []string{"20240102", "20240102030405.123456", "20240102.5", "0", "-1", "991231.000001",
	"99991231235959.999999", "20240230", "1.5", "100000000000000"}

// dateAddStrCol: a VARCHAR column of dateAddStrs in one of three collations.
func (g *castGen) dateAddStrCol(strs []string) (*types.FieldType, func() []any) {
	coll := []string{charset.CollationUTF8MB4, "utf8mb4_general_ci", charset.CollationBin}[g.pick(3)]
	ft := castFt(mysql.TypeVarchar, 0, 64, 0)
	ft.SetCollate(coll)
	if coll == charset.CollationBin {
		ft.SetCharset(charset.CharsetBin)
		ft.SetFlag(ft.GetFlag() | mysql.BinaryFlag)
	}
	return ft, func() []any {
		if g.pick(8) == 0 {
			return []any{types.KindNull}
		}
		return []any{types.KindString, vec.GoString(strs[g.pick(len(strs))]), coll}
	}
}

// dateAddNumCol: an integer (signed or unsigned), DOUBLE or DECIMAL column of datetime-like
// numbers.
func (g *castGen) dateAddNumCol() (*types.FieldType, func() []any) {
	null := func() bool { return g.pick(8) == 0 }
	switch g.pick(4) {
	case 0:
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if null() {
				return []any{types.KindNull}
			}
			return []any{types.KindInt64, dateAddNums[g.pick(len(dateAddNums))]}
		}
	case 1:
		ft := castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)
		return ft, func() []any {
			if null() {
				return []any{types.KindNull}
			}
			v := uint64(dateAddNums[g.pick(len(dateAddNums))])
			if g.pick(6) == 0 {
				v = math.MaxUint64
			}
			return []any{types.KindUint64, v}
		}
	case 2:
		ft := castFt(mysql.TypeDouble, 0, 22, -1)
		return ft, func() []any {
			if null() {
				return []any{types.KindNull}
			}
			return []any{types.KindFloat64, math.Float64bits(dateAddReals[g.pick(len(dateAddReals))])}
		}
	default:
		ft := castFt(mysql.TypeNewDecimal, 0, 22, 6)
		return ft, func() []any {
			if null() {
				return []any{types.KindNull}
			}
			return []any{types.KindMysqlDecimal, dateAddDecs[g.pick(len(dateAddDecs))]}
		}
	}
}

// dateAddDate: the column of the date and its recipe (column 0); noTime leaves out TIME dates
// (the clone records, which do not mask the wall clock).
func (g *castGen) dateAddDate(noTime bool) (*types.FieldType, func() []any, any) {
	col := []any{"col", 0}
	for {
		var ft *types.FieldType
		var gen func() []any
		recipe := col
		switch k := g.pick(20); {
		case k < 4:
			ft, gen = g.cmpCol()
		case k < 8:
			ft, gen = g.dateAddStrCol(dateAddStrs)
		case k < 11:
			ft, gen = g.dateAddNumCol()
		case k < 15:
			ft, gen = g.fromColTemporal()
		case k < 16:
			ft, gen = g.fromCol()
		case k < 18:
			// A constant (the column is there for the row count). Never a TIME constant: with
			// a constant interval NewFunction would fold it at build time with today's date.
			ft, gen = g.dateAddStrCol(dateAddStrs)
			switch g.pick(4) {
			case 0, 1:
				s := dateAddStrs[g.pick(len(dateAddStrs))]
				recipe = []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4},
					sfFtIn(castFt(mysql.TypeVarchar, 0, 64, 0))}
			case 2:
				recipe = []any{"const", []any{types.KindInt64, dateAddNums[g.pick(len(dateAddNums))]},
					sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0))}
			default:
				recipe = []any{"const", []any{types.KindNull}, sfFtIn(types.NewFieldType(mysql.TypeNull))}
			}
		default:
			// CAST of a column to DATETIME / DATE / TIMESTAMP / TIME.
			if g.pick(2) == 0 {
				ft, gen = g.dateAddStrCol(dateAddStrs)
			} else {
				ft, gen = g.fromColTemporal()
			}
			tgt := g.timeTarget()
			if noTime && tgt.GetType() == mysql.TypeDuration {
				continue
			}
			recipe = []any{"cast", sfFtIn(tgt), col}
		}
		if noTime && recipe[0] == "col" && ft.EvalType() == types.ETDuration {
			continue
		}
		return ft, gen, recipe
	}
}

// dateAddInts / dateAddIntervalReals / dateAddIntervalDecs / dateAddIntervalStrs: intervals of
// every kind. None overflows on some days near today only (see the file comment): the large
// ones overflow for every unit they overflow with on any day.
var dateAddInts = []int64{0, 1, -1, 2, -2, 7, -7, 12, 30, -30, 100, -100, 1000, -1000, 100000, -100000,
	10000000, -10000000, math.MaxInt64, math.MinInt64, 59, 61, 3600, 1000000}

var dateAddIntervalReals = []float64{0, 1, -1, 0.5, -0.5, 1.5, 2.5, -2.5, 1.000001, 1.9999999, 100.25,
	1e10, -1e10, 1e300, math.Inf(1), math.NaN(), 0.0000001}

var dateAddIntervalDecs = []string{"0", "1", "-1", "0.5", "-0.5", "1.5", "2.5", "-2.5", "1.000001",
	"10.25", "-10.25", "1.123456", "123.456789", "12345678901234567890.5", "-12345678901234567890.5",
	"99999999999999999999999999999.9", "0.999999", "1.1", "-0.000001", "100000"}

var dateAddIntervalStrs = []string{"1", "-1", "+3", " 5 ", "1.5", "-1.5", "1e2", "abc", "", "12abc", "1 2",
	"1:2", "1:2:3", "-1:2:3", "1 2:3:4", "-1 10:00:00.5", "1-2", "-1-2", "1.000001", "1:2:3.5", "99999999999",
	"1 1:1:1.000001", "0", "  -7  ", "1:59:59", "10000-11", "2 3", "1.2.3", "1:", ":1", "1 25:61:61", "0x10",
	"999999999999999999999999", "--1", "1  2"}

// dateAddInterval: the column of the interval and its recipe (column 1); numeric leaves out
// the string intervals (the clone records, whose vector steps do not mask the pooled warning
// argument of dateAddWarns).
func (g *castGen) dateAddInterval(numeric bool) (*types.FieldType, func() []any, any) {
	col := []any{"col", 1}
	null := func() bool { return g.pick(8) == 0 }
	var ft *types.FieldType
	var gen func() []any
	k := g.pick(12)
	if numeric {
		k = g.pick(6)
	}
	switch k {
	case 0, 1:
		ft = castFt(mysql.TypeLonglong, 0, 20, 0)
		gen = func() []any {
			if null() {
				return []any{types.KindNull}
			}
			return []any{types.KindInt64, dateAddInts[g.pick(len(dateAddInts))]}
		}
	case 2:
		ft = castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)
		gen = func() []any {
			if null() {
				return []any{types.KindNull}
			}
			v := uint64(dateAddInts[g.pick(len(dateAddInts))])
			return []any{types.KindUint64, v}
		}
	case 3:
		dec := []int{-1, -1, 0, 2, 6}[g.pick(5)]
		ft = castFt(mysql.TypeDouble, 0, 22, dec)
		gen = func() []any {
			if null() {
				return []any{types.KindNull}
			}
			return []any{types.KindFloat64, math.Float64bits(dateAddIntervalReals[g.pick(len(dateAddIntervalReals))])}
		}
	case 4, 5:
		dec := []int{0, 1, 2, 6, 10}[g.pick(5)]
		ft = castFt(mysql.TypeNewDecimal, 0, 65, dec)
		gen = func() []any {
			if null() {
				return []any{types.KindNull}
			}
			return []any{types.KindMysqlDecimal, dateAddIntervalDecs[g.pick(len(dateAddIntervalDecs))]}
		}
	case 6, 7:
		ft, gen = g.dateAddStrCol(dateAddIntervalStrs)
	case 8:
		// JSON (read as a string), DATETIME / TIME (read as an integer) and the rest.
		ft, gen = g.fromCol()
	case 9:
		ft, gen = g.cmpCol()
	default:
		// A constant interval (the column is there for the row count).
		ft, gen = g.dateAddStrCol(dateAddIntervalStrs)
		switch g.pick(5) {
		case 0:
			return ft, gen, []any{"const", []any{types.KindInt64, dateAddInts[g.pick(len(dateAddInts))]},
				sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0))}
		case 1:
			return ft, gen, []any{"const", []any{types.KindMysqlDecimal, dateAddIntervalDecs[g.pick(len(dateAddIntervalDecs))]},
				sfFtIn(castFt(mysql.TypeNewDecimal, 0, 30, []int{0, 1, 6}[g.pick(3)]))}
		case 2:
			s := dateAddIntervalStrs[g.pick(len(dateAddIntervalStrs))]
			return ft, gen, []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4},
				sfFtIn(castFt(mysql.TypeVarchar, 0, 64, 0))}
		case 3:
			return ft, gen, []any{"const", []any{types.KindFloat64, math.Float64bits(dateAddIntervalReals[g.pick(len(dateAddIntervalReals))])},
				sfFtIn(castFt(mysql.TypeDouble, 0, 22, -1))}
		default:
			return ft, gen, []any{"const", []any{types.KindNull}, sfFtIn(types.NewFieldType(mysql.TypeNull))}
		}
	}
	return ft, gen, col
}

// dateAddUnit: the unit argument recipe.
func (g *castGen) dateAddUnit() any {
	vc := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	str := func(s string) any {
		return []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, vc}
	}
	switch k := g.pick(100); {
	case k < 82:
		return str(extractUnits[g.pick(len(extractUnits))])
	case k < 92:
		u := extractUnits[g.pick(len(extractUnits))]
		if g.pick(2) == 0 {
			return str(strings.ToLower(u))
		}
		return str(strings.ToUpper(u[:1]) + strings.ToLower(u[1:]))
	case k < 96:
		return str([]string{"FOO", "", "DAYS", "DAY SECOND", " DAY", "ſecond"}[g.pick(6)])
	case k < 98:
		return []any{"const", []any{types.KindNull}, sfFtIn(types.NewFieldType(mysql.TypeNull))}
	default:
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return []any{"const", []any{types.KindInt64, int64(g.pick(3))}, sfFtIn(ft)}
	}
}

func castGenerateDateAdd(vg *vec.Gen, g *castGen) {
	variant := func() int { return []int{0, 0, 1, 2}[g.pick(4)] }
	for i := 0; i < 5000; i++ {
		dft, dgen, darg := g.dateAddDate(false)
		ift, igen, iarg := g.dateAddInterval(false)
		args := []any{darg, iarg, g.dateAddUnit()}
		if g.pick(150) == 0 {
			args = args[:2] // too few arguments
		}
		n := g.pick(16)
		vg.Add("dateadd", "dateaddbuild", variant(), dateAddNames[g.pick(len(dateAddNames))], args, g.timeCtx(),
			[]any{sfFtIn(dft), sfFtIn(ift)}, g.arRows([]func() []any{dgen, igen}, n), g.arSel(n))
	}
	// Clone: the original and the clone evaluated in turn.
	for i := 0; i < 300; i++ {
		dft, dgen, darg := g.dateAddDate(true)
		ift, igen, iarg := g.dateAddInterval(true)
		n := g.pick(10)
		steps := []int{}
		for s := 1 + g.pick(6); s > 0; s-- {
			steps = append(steps, g.pick(4))
		}
		vg.Add("dateaddclone", "mathclone", []int{0, 0, 1}[g.pick(3)], dateAddNames[g.pick(len(dateAddNames))],
			[]any{darg, iarg, g.dateAddUnit()}, g.mathCtx(), []any{sfFtIn(dft), sfFtIn(ift)},
			g.arRows([]func() []any{dgen, igen}, n), g.arSel(n), steps)
	}
	castGenerateDateAddEdge(vg, g)
}

// dateAddEdgeDates: DATETIME(6) values at the edges (year 0 and 1, year 9999, the end of a
// month, a leap day).
var dateAddEdgeDates = []types.CoreTime{
	types.FromDate(1, 1, 1, 0, 0, 0, 0),
	types.FromDate(0, 1, 1, 0, 0, 0, 0),
	types.FromDate(9999, 12, 31, 23, 59, 59, 999999),
	types.FromDate(2024, 1, 31, 12, 0, 0, 0),
	types.FromDate(2024, 2, 29, 0, 0, 0, 500000),
	types.FromDate(1000, 1, 1, 0, 0, 0, 0),
}

// dateAddEdgeIntervals: string intervals, in every unit.
var dateAddEdgeIntervals = []string{"1", "-1", "12", "-12", "1.5", "-1.5", "1 1", "-1 1", "1:1:1.5",
	"-1:1:1.5", "1 1:1:1.000001", "abc", "", "10000", "-10000", "1.999999"}

// castGenerateDateAddEdge: directed records of the four names and every unit over the edge
// dates (a DATETIME(6) column) and string intervals (a VARCHAR column), in each build variant.
// Appended after every other record of the domain.
func castGenerateDateAddEdge(vg *vec.Gen, g *castGen) {
	vc := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	dft := castFt(mysql.TypeDatetime, 0, -1, 6)
	ift := castFt(mysql.TypeVarchar, 0, 64, 0)
	ift.SetCollate(charset.CollationUTF8MB4)
	rows := []any{}
	for _, d := range dateAddEdgeDates {
		for _, s := range dateAddEdgeIntervals {
			rows = append(rows, []any{[]any{types.KindMysqlTime, rawOfTime(types.NewTime(d, mysql.TypeDatetime, 6))},
				[]any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}})
		}
	}
	rows = append(rows, []any{[]any{types.KindNull}, []any{types.KindString, "1", charset.CollationUTF8MB4}})
	for _, name := range dateAddNames {
		for _, u := range extractUnits {
			unit := []any{"const", []any{types.KindString, vec.GoString(u), charset.CollationUTF8MB4}, vc}
			vg.Add("dateaddedge", "dateaddbuild", g.pick(3), name, []any{[]any{"col", 0}, []any{"col", 1}, unit},
				g.timeCtx(), []any{sfFtIn(dft), sfFtIn(ift)}, rows, nil)
		}
	}
}

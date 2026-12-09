package domains

// Domain "timefuncs", TIME3 (appended after TIME2; earlier records are unchanged):
// DATE, HOUR, MINUTE, SECOND, MICROSECOND, MONTH, MONTHNAME, DAYNAME (including implicit Int/Real
// evaluation and VecEvalBool / implicitEvalReal), DAY / DAYOFMONTH, DAYOFWEEK, DAYOFYEAR,
// WEEKDAY, WEEKOFYEAR, YEAR, TIME, QUARTER.

import (
	"encoding/json"
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/errctx"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
)

func time3PartsGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "dateFunctionClass.getFunction",
		tm + "builtinDateSig.evalTime",
		tv + "builtinDateSig.vectorized",
		tv + "builtinDateSig.vecEvalTime",
		tm + "hourFunctionClass.getFunction",
		tm + "builtinHourSig.evalInt",
		tv + "builtinHourSig.vectorized",
		tv + "builtinHourSig.vecEvalInt",
		tm + "minuteFunctionClass.getFunction",
		tm + "builtinMinuteSig.evalInt",
		tv + "builtinMinuteSig.vectorized",
		tv + "builtinMinuteSig.vecEvalInt",
		tm + "secondFunctionClass.getFunction",
		tm + "builtinSecondSig.evalInt",
		tv + "builtinSecondSig.vectorized",
		tv + "builtinSecondSig.vecEvalInt",
		tm + "microSecondFunctionClass.getFunction",
		tm + "builtinMicroSecondSig.evalInt",
		tv + "builtinMicroSecondSig.vectorized",
		tv + "builtinMicroSecondSig.vecEvalInt",
		tm + "monthFunctionClass.getFunction",
		tm + "builtinMonthSig.evalInt",
		tv + "builtinMonthSig.vectorized",
		tv + "builtinMonthSig.vecEvalInt",
		tm + "monthNameFunctionClass.getFunction",
		tm + "builtinMonthNameSig.evalString",
		tv + "builtinMonthNameSig.vectorized",
		tv + "builtinMonthNameSig.vecEvalString",
		tm + "dayNameFunctionClass.getFunction",
		tm + "builtinDayNameSig.evalIndex",
		tm + "builtinDayNameSig.evalString",
		tm + "builtinDayNameSig.evalReal",
		tm + "builtinDayNameSig.evalInt",
		tv + "builtinDayNameSig.vectorized",
		tv + "builtinDayNameSig.vecEvalIndex",
		tv + "builtinDayNameSig.vecEvalString",
		tv + "builtinDayNameSig.vecEvalReal",
		tv + "builtinDayNameSig.vecEvalInt",
		tm + "dayOfMonthFunctionClass.getFunction",
		tm + "builtinDayOfMonthSig.evalInt",
		tv + "builtinDayOfMonthSig.vectorized",
		tv + "builtinDayOfMonthSig.vecEvalInt",
		tm + "dayOfWeekFunctionClass.getFunction",
		tm + "builtinDayOfWeekSig.evalInt",
		tv + "builtinDayOfWeekSig.vectorized",
		tv + "builtinDayOfWeekSig.vecEvalInt",
		tm + "dayOfYearFunctionClass.getFunction",
		tm + "builtinDayOfYearSig.evalInt",
		tv + "builtinDayOfYearSig.vectorized",
		tv + "builtinDayOfYearSig.vecEvalInt",
		tm + "weekDayFunctionClass.getFunction",
		tm + "builtinWeekDaySig.evalInt",
		tv + "builtinWeekDaySig.vectorized",
		tv + "builtinWeekDaySig.vecEvalInt",
		tm + "weekOfYearFunctionClass.getFunction",
		tm + "builtinWeekOfYearSig.evalInt",
		tv + "builtinWeekOfYearSig.vectorized",
		tv + "builtinWeekOfYearSig.vecEvalInt",
		tm + "yearFunctionClass.getFunction",
		tm + "builtinYearSig.evalInt",
		tv + "builtinYearSig.vectorized",
		tv + "builtinYearSig.vecEvalInt",
		tm + "timeFunctionClass.getFunction",
		tm + "builtinTimeSig.evalDuration",
		tv + "builtinTimeSig.vectorized",
		tv + "builtinTimeSig.vecEvalDuration",
		tm + "quarterFunctionClass.getFunction",
		tm + "builtinQuarterSig.evalInt",
		tv + "builtinQuarterSig.vectorized",
		tv + "builtinQuarterSig.vecEvalInt",
	}
}

func time3CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinDateSig.Clone",
		tm + "builtinHourSig.Clone",
		tm + "builtinMinuteSig.Clone",
		tm + "builtinSecondSig.Clone",
		tm + "builtinMicroSecondSig.Clone",
		tm + "builtinMonthSig.Clone",
		tm + "builtinMonthNameSig.Clone",
		tm + "builtinDayNameSig.Clone",
		tm + "builtinDayOfMonthSig.Clone",
		tm + "builtinDayOfWeekSig.Clone",
		tm + "builtinDayOfYearSig.Clone",
		tm + "builtinWeekDaySig.Clone",
		tm + "builtinWeekOfYearSig.Clone",
		tm + "builtinYearSig.Clone",
		tm + "builtinTimeSig.Clone",
		tm + "builtinQuarterSig.Clone",
	}
}

func init() {
	timefuncsCoverage["partbuild"] = vec.Coverage{Min: 180, GoFuncs: time3PartsGoFuncs()}
	timefuncsCoverage["partimp"] = vec.Coverage{Min: 16}
	c := timefuncsCoverage["timeclone"]
	c.GoFuncs = append(c.GoFuncs, time3CloneGoFuncs()...)
	timefuncsCoverage["timeclone"] = c
}

// timefuncsPartImp executes DAYNAME implicit numeric evaluation paths:
// [mode, args, ctx, cols, rows, sel] where:
//   - mode 0: BuildCastFunctionWithCheck(DAYNAME(args...), SIGNED) + EvalExpr (row & vec)
//   - mode 1: BuildCastFunctionWithCheck(DAYNAME(args...), UNSIGNED) + EvalExpr (row & vec)
//   - mode 2: BuildCastFunctionWithCheck(DAYNAME(args...), DOUBLE) + EvalExpr (row & vec)
//   - mode 3: VecEvalBool(ev, vecEnabled, [DAYNAME(args...)], input) (exercises implicitEvalReal)
func timefuncsPartImp(p []json.RawMessage) any {
	mode := arg[int](p, 0)
	ctx, ev := timefuncsCtx(p[2])
	fts, input := evInput(p[3], p[4], p[5])
	m := map[string]any{}
	args := evExprs(ctx, p[1], fts)
	ev.TruncateWarnings(0)
	dn, err := expression.NewFunctionBase(ctx, ast.DayName, types.NewFieldType(mysql.TypeUnspecified), args...)
	must(err)
	if mode == 3 {
		m["expr"] = sfDump(dn)
		for _, mm := range []struct {
			key string
			on  bool
		}{{"row", false}, {"vec", true}} {
			m[mm.key] = exTry(func() any {
				sel, nulls, err := expression.VecEvalBool(ev, mm.on, []expression.Expression{dn}, input, []bool{}, []bool{})
				o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(ev.TruncateWarnings(0))}
				if err == nil {
					if sel == nil {
						sel = []bool{}
					}
					if nulls == nil {
						nulls = []bool{}
					}
					o["sel"] = sel
					o["nulls"] = nulls
				}
				return o
			})
		}
		return m
	}
	var target *types.FieldType
	switch mode {
	case 0:
		target = types.NewFieldType(mysql.TypeLonglong)
	case 1:
		target = types.NewFieldType(mysql.TypeLonglong)
		target.AddFlag(mysql.UnsignedFlag)
	default:
		target = types.NewFieldType(mysql.TypeDouble)
	}
	e, err := expression.BuildCastFunctionWithCheck(ctx, dn, target, false, false)
	must(err)
	m["expr"] = sfDump(e)
	m["bwarns"] = ecWarns(ev.TruncateWarnings(0))
	tp := e.GetType(ev)
	for _, mm := range []struct {
		key string
		on  bool
	}{{"row", false}, {"vec", true}} {
		m[mm.key] = exTry(func() any {
			col := chunk.NewColumn(tp, input.NumRows())
			err := expression.EvalExpr(ev, mm.on, e, tp.EvalType(), input, col)
			o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(ev.TruncateWarnings(0))}
			if err == nil {
				o["v"] = evColumn(col, tp, col.Rows())
			}
			return o
		})
	}
	return m
}

func timefuncsGenerateTime3(vg *vec.Gen, _ *rand.Rand) {
	defaultLevels := [7]int{}
	warnLevels := [7]int{
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
	}
	strictLevels := [7]int{
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
	}
	tzs := []string{"UTC", "Asia/Shanghai", "America/Sao_Paulo", "+05:30"}

	// Representative date/datetime strings: all 7 weekdays, all 12 months, leap year, bounds,
	// zero & partial-zero dates, NULLs, and invalid strings.
	validDates := []any{
		"2020-01-01 00:00:00", // Wed (month 1, Q1)
		"2020-02-29 12:34:56.789012",
		"2020-03-01",          // Sun (month 3, Q1)
		"2020-04-06 23:59:59", // Mon (month 4, Q2)
		"2020-05-05",          // Tue (month 5, Q2)
		"2020-06-04",          // Thu (month 6, Q2)
		"2020-07-03",          // Fri (month 7, Q3)
		"2020-08-01",          // Sat (month 8, Q3)
		"2020-09-15",          // Q3
		"2020-10-31",          // Q4
		"2020-11-30",          // Q4
		"2020-12-31 23:59:59.999999",
		"0001-01-01",
		"9999-12-31 23:59:59",
		nil,
	}
	zeroAndPartialDates := []any{
		"0000-00-00",
		"0000-00-00 00:00:00",
		"0000-00-00 12:34:56",
		"2020-00-01",
		"2020-01-00",
		"0000-01-01",
		"2020-00-00",
		"2020-06-15",
		nil,
	}
	mixedBadDates := []any{
		"2020-06-15",
		"bad-date",
		"2023-02-29",
		"",
		nil,
		"2024-02-29 01:02:03",
	}

	datePartFns := []string{
		ast.Date,
		ast.Year,
		ast.Month,
		ast.MonthName,
		ast.DayName,
		ast.Day,
		ast.DayOfMonth,
		ast.DayOfWeek,
		ast.DayOfYear,
		ast.Weekday,
		ast.WeekOfYear,
		ast.Quarter,
	}

	// 1. All 12 date/datetime part functions over valid dates, zero/partial-zero dates,
	//    bad dates, int/real inputs, constants, NULLs, selection vectors, 0 rows, and SQL modes.
	vCols, vRows := tfStrRows(validDates)
	zCols, zRows := tfStrRows(zeroAndPartialDates)
	bCols, bRows := tfStrRows(mixedBadDates)
	iCols, iRows := tfIntRows([]any{int64(20200102), int64(20240229), int64(0), int64(99999999), nil})
	eCols, eRows := tfStrRows([]any{})

	for fi, fn := range datePartFns {
		tz := tzs[fi%len(tzs)]
		// Valid column (full + selected + empty chunk)
		vg.Add("part_valid", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), vCols, vRows, nil)
		vg.Add("part_valid_sel", "partbuild", 1, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, warnLevels), vCols, vRows, []int{0, 2, 3, 7, 11, 14})
		vg.Add("part_empty", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), eCols, eRows, nil)

		// Zero & partial-zero dates across SQL modes & warn/strict levels
		for mi, mode := range []mysql.SQLMode{mysql.ModeNone, mysql.ModeNoZeroDate, mysql.ModeNoZeroInDate} {
			lv := warnLevels
			if mi == 1 {
				lv = strictLevels
			}
			vg.Add("part_zero", "partbuild", 0, fn, []any{[]any{"col", 0}},
				tfCtx(mode, tzs[(fi+mi)%len(tzs)], 0, lv), zCols, zRows, nil)
		}

		// Invalid date strings under warn & strict levels (exercises row handleInvalidTimeError vs vec propagation)
		vg.Add("part_bad_warn", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, warnLevels), bCols, bRows, nil)
		vg.Add("part_bad_strict", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, strictLevels), bCols, bRows, nil)

		// Numeric column & constant folding variants + wrong arity
		vg.Add("part_int", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, warnLevels), iCols, iRows, nil)
		vg.Add("part_const", "partbuild", 2, fn, []any{tfStrConst("2024-02-29 12:34:56")},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), vCols, vRows[:2], nil)
		vg.Add("part_null", "partbuild", 1, fn, []any{tfNullConst()},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), vCols, vRows[:2], nil)
		vg.Add("part_arity", "partbuild", 0, fn, []any{},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), vCols, vRows[:1], nil)
	}

	// 2. Duration part functions: HOUR, MINUTE, SECOND, MICROSECOND (OwnArgs fallback on bad rows).
	validDurs := []any{
		"12:34:56",
		"-12:34:56.789012",
		"00:00:00",
		"838:59:59",
		"-838:59:59",
		"1 02:03:04.5",
		"2020-01-02 03:04:05.654321",
		"123456.123456",
		nil,
	}
	badDurs := []any{
		"12:34:56.123456",
		"not-a-duration",
		"999:00:00",
		"12:60:00",
		nil,
		"-05:10:15.000001",
	}
	dCols, dRows := tfStrRows(validDurs)
	bdCols, bdRows := tfStrRows(badDurs)
	durFns := []string{ast.Hour, ast.Minute, ast.Second, ast.MicroSecond}
	for fi, fn := range durFns {
		tz := tzs[fi%len(tzs)]
		vg.Add("dur_valid", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), dCols, dRows, nil)
		vg.Add("dur_valid_sel", "partbuild", 1, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, warnLevels), dCols, dRows, []int{0, 1, 3, 6, 8})
		vg.Add("dur_empty", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), eCols, eRows, nil)
		// Triggers VecEvalDuration error -> OwnArgs fallback to row-by-row evalInt (swallows error -> NULL)
		vg.Add("dur_bad_warn", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, warnLevels), bdCols, bdRows, nil)
		vg.Add("dur_bad_strict", "partbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, tz, 0, strictLevels), bdCols, bdRows, nil)
		vg.Add("dur_const", "partbuild", 2, fn, []any{tfStrConst("12:34:56.123456")},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), dCols, dRows[:2], nil)
		vg.Add("dur_null", "partbuild", 1, fn, []any{tfNullConst()},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), dCols, dRows[:2], nil)
		vg.Add("dur_arity", "partbuild", 0, fn, []any{},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), dCols, dRows[:1], nil)
	}

	// 3. TIME(expr): fsp 0..6, fsp > 6 (CheckFsp error), datetime strings, invalid strings (ErrTruncatedWrongVal).
	timeStrs := []any{
		"12:34:56",
		"12:34:56.1",
		"12:34:56.123456",
		"-838:59:59",
		"2020-01-02 03:04:05.789",
		"1 02:03:04.5",
		"00:00:00",
		nil,
	}
	timeBadStrs := []any{
		"12:34:56",
		"not-a-time",
		"12:60:00",
		"",
		nil,
	}
	timeLongFspStrs := []any{
		"12:34:56.1234567",
	}
	tCols, tRows := tfStrRows(timeStrs)
	tbCols, tbRows := tfStrRows(timeBadStrs)
	tlCols, tlRows := tfStrRows(timeLongFspStrs)
	vg.Add("time_valid", "partbuild", 0, ast.Time, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), tCols, tRows, nil)
	vg.Add("time_valid_sel", "partbuild", 1, ast.Time, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "Asia/Shanghai", 0, warnLevels), tCols, tRows, []int{0, 2, 4, 7})
	vg.Add("time_empty", "partbuild", 0, ast.Time, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), eCols, eRows, nil)
	vg.Add("time_bad_warn", "partbuild", 0, ast.Time, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", types.FlagTruncateAsWarning, warnLevels), tbCols, tbRows, nil)
	vg.Add("time_bad_ignore", "partbuild", 0, ast.Time, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", types.FlagIgnoreTruncateErr, defaultLevels), tbCols, tbRows, nil)
	vg.Add("time_bad_strict", "partbuild", 0, ast.Time, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, strictLevels), tbCols, tbRows, nil)
	vg.Add("time_long_fsp", "partbuild", 0, ast.Time, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), tlCols, tlRows, nil)
	for _, lit := range []string{"12:34:56", "12:34:56.12", "12:34:56.123456", "2020-01-02 03:04:05.9876", "bad"} {
		vg.Add("time_const", "partbuild", 2, ast.Time, []any{tfStrConst(lit)},
			tfCtx(mysql.ModeNone, "America/Sao_Paulo", types.FlagTruncateAsWarning, warnLevels), tCols, tRows[:2], nil)
	}
	vg.Add("time_null", "partbuild", 1, ast.Time, []any{tfNullConst()},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), tCols, tRows[:2], nil)
	vg.Add("time_arity", "partbuild", 0, ast.Time, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), tCols, tRows[:1], nil)

	// 4. DAYNAME implicit numeric evaluation:
	//    (a) Nested in partbuild via Plus(CAST(DAYNAME(col) AS SIGNED/UNSIGNED/DOUBLE), 1):
	//        covers builtinDayNameSig.{evalInt, evalReal, vecEvalInt, vecEvalReal} inside partbuild
	//        AND tests nested RpnNode::Call.as_type propagation!
	signedFt := sfFtIn(types.NewFieldType(mysql.TypeLonglong))
	unsignedTp := types.NewFieldType(mysql.TypeLonglong)
	unsignedTp.AddFlag(mysql.UnsignedFlag)
	unsignedFt := sfFtIn(unsignedTp)
	doubleFt := sfFtIn(types.NewFieldType(mysql.TypeDouble))
	dnCol := []any{"fn", ast.DayName, []any{[]any{"col", 0}}}
	for _, ft := range []any{signedFt, unsignedFt, doubleFt} {
		vg.Add("dayname_nested_valid", "partbuild", 0, ast.Plus,
			[]any{[]any{"cast", ft, dnCol}, tfIntConst(1)},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), vCols, vRows, nil)
		vg.Add("dayname_nested_zero", "partbuild", 0, ast.Plus,
			[]any{[]any{"cast", ft, dnCol}, tfIntConst(1)},
			tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, warnLevels), zCols, zRows, nil)
		vg.Add("dayname_nested_zero_strict", "partbuild", 0, ast.Plus,
			[]any{[]any{"cast", ft, dnCol}, tfIntConst(1)},
			tfCtx(mysql.ModeNone, "UTC", 0, strictLevels), zCols, zRows, nil)
	}

	//    (b) Root CAST(DAYNAME(col) AS SIGNED/UNSIGNED/DOUBLE) and WHERE DAYNAME(col) (VecEvalBool -> implicitEvalReal)
	for mode := range 4 {
		vg.Add("dayname_imp_valid", "partimp", mode, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), vCols, vRows, nil)
		vg.Add("dayname_imp_sel", "partimp", mode, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, "Asia/Shanghai", 0, warnLevels), vCols, vRows, []int{0, 2, 3, 7, 14})
		vg.Add("dayname_imp_zero_warn", "partimp", mode, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, warnLevels), zCols, zRows, nil)
		vg.Add("dayname_imp_zero_strict", "partimp", mode, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, "UTC", 0, strictLevels), zCols, zRows, nil)
		vg.Add("dayname_imp_empty", "partimp", mode, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), eCols, eRows, nil)
	}

	// 5. Clone records covering all 16 TIME3 signatures (row & vec, original & clone).
	steps := []int{0, 1, 2, 3, 1, 2}
	allCloneFns := []struct {
		name string
		cols []any
		rows [][]any
		sel  any
	}{
		{ast.Date, vCols, vRows[:5], nil},
		{ast.Hour, dCols, dRows[:5], nil},
		{ast.Minute, dCols, dRows[:5], []int{0, 2, 4}},
		{ast.Second, bdCols, bdRows, nil},
		{ast.MicroSecond, dCols, dRows[:5], nil},
		{ast.Month, vCols, vRows[:5], []int{0, 1, 4}},
		{ast.MonthName, zCols, zRows[:5], nil},
		{ast.DayName, vCols, vRows[:6], []int{0, 3, 5}},
		{ast.DayOfMonth, vCols, vRows[:5], nil},
		{ast.DayOfWeek, zCols, zRows[:5], nil},
		{ast.DayOfYear, vCols, vRows[:5], nil},
		{ast.Weekday, zCols, zRows[:5], nil},
		{ast.WeekOfYear, zCols, zRows[:5], nil},
		{ast.Year, vCols, vRows[:5], nil},
		{ast.Time, tCols, tRows[:5], []int{0, 2, 4}},
		{ast.Quarter, vCols, vRows[:5], nil},
	}
	for i, tc := range allCloneFns {
		for variant := range 2 {
			vg.Add("time3_clone", "timeclone", variant, tc.name, []any{[]any{"col", 0}},
				tfCtx(mysql.ModeNone, tzs[(i+variant)%len(tzs)], 0, warnLevels), tc.cols, tc.rows, tc.sel, steps)
		}
	}
}

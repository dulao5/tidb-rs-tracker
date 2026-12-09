package domains

// TIME7: Calendar constructor, period arithmetic, seconds conversion, and week/yearweek functions
// (specs/D08.7-time-funcs/spec.md §19):
//   - makeDateFunctionClass / builtinMakeDateSig
//   - makeTimeFunctionClass / builtinMakeTimeSig (makeTime, getVecIntParam)
//   - periodAddFunctionClass / builtinPeriodAddSig (+ validPeriod, period2Month, month2Period)
//   - periodDiffFunctionClass / builtinPeriodDiffSig
//   - secToTimeFunctionClass / builtinSecToTimeSig
//   - timeToSecFunctionClass / builtinTimeToSecSig
//   - weekFunctionClass / builtinWeekWithModeSig, builtinWeekWithoutModeSig
//   - yearWeekFunctionClass / builtinYearWeekWithModeSig, builtinYearWeekWithoutModeSig

import (
	"math"
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func time7WeekGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "weekFunctionClass.getFunction",
		tm + "builtinWeekWithModeSig.evalInt",
		tv + "builtinWeekWithModeSig.vectorized",
		tv + "builtinWeekWithModeSig.vecEvalInt",
		tm + "builtinWeekWithoutModeSig.evalInt",
		tv + "builtinWeekWithoutModeSig.vectorized",
		tv + "builtinWeekWithoutModeSig.vecEvalInt",
		tm + "yearWeekFunctionClass.getFunction",
		tm + "builtinYearWeekWithModeSig.evalInt",
		tv + "builtinYearWeekWithModeSig.vectorized",
		tv + "builtinYearWeekWithModeSig.vecEvalInt",
		tm + "builtinYearWeekWithoutModeSig.evalInt",
		tv + "builtinYearWeekWithoutModeSig.vectorized",
		tv + "builtinYearWeekWithoutModeSig.vecEvalInt",
		tm + "makeDateFunctionClass.getFunction",
		tm + "builtinMakeDateSig.evalTime",
		tv + "builtinMakeDateSig.vectorized",
		tv + "builtinMakeDateSig.vecEvalTime",
		tm + "makeTimeFunctionClass.getFunction",
		tm + "builtinMakeTimeSig.makeTime",
		tm + "builtinMakeTimeSig.evalDuration",
		tv + "builtinMakeTimeSig.vectorized",
		tv + "builtinMakeTimeSig.getVecIntParam",
		tv + "builtinMakeTimeSig.vecEvalDuration",
		tm + "periodAddFunctionClass.getFunction",
		tm + "validPeriod",
		tm + "period2Month",
		tm + "month2Period",
		tm + "builtinPeriodAddSig.evalInt",
		tv + "builtinPeriodAddSig.vectorized",
		tv + "builtinPeriodAddSig.vecEvalInt",
		tm + "periodDiffFunctionClass.getFunction",
		tm + "builtinPeriodDiffSig.evalInt",
		tv + "builtinPeriodDiffSig.vectorized",
		tv + "builtinPeriodDiffSig.vecEvalInt",
		tm + "secToTimeFunctionClass.getFunction",
		tm + "builtinSecToTimeSig.evalDuration",
		tv + "builtinSecToTimeSig.vectorized",
		tv + "builtinSecToTimeSig.vecEvalDuration",
		tm + "timeToSecFunctionClass.getFunction",
		tm + "builtinTimeToSecSig.evalInt",
		tv + "builtinTimeToSecSig.vectorized",
		tv + "builtinTimeToSecSig.vecEvalInt",
	}
}

func time7CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinWeekWithModeSig.Clone",
		tm + "builtinWeekWithoutModeSig.Clone",
		tm + "builtinYearWeekWithModeSig.Clone",
		tm + "builtinYearWeekWithoutModeSig.Clone",
		tm + "builtinMakeDateSig.Clone",
		tm + "builtinMakeTimeSig.Clone",
		tm + "builtinPeriodAddSig.Clone",
		tm + "builtinPeriodDiffSig.Clone",
		tm + "builtinSecToTimeSig.Clone",
		tm + "builtinTimeToSecSig.Clone",
	}
}

func init() {
	timefuncsCoverage["weekbuild"] = vec.Coverage{Min: 90, GoFuncs: time7WeekGoFuncs()}
	tc := timefuncsCoverage["timeclone"]
	tc.GoFuncs = append(tc.GoFuncs, time7CloneGoFuncs()...)
	timefuncsCoverage["timeclone"] = tc
}

func tfCtxWithDWF(sqlMode mysql.SQLMode, tz string, flags types.Flags, levels [7]int, dwf string) []any {
	c := tfCtx(sqlMode, tz, flags, levels)
	return append(c, dwf)
}

func timefuncsGenerateTime7(vg *vec.Gen, _ *rand.Rand) {
	defaultLevels := [7]int{1, 1, 1, 1, 1, 1, 1}
	strictLevels := [7]int{0, 0, 0, 0, 0, 0, 0}
	tzs := []string{"UTC", "+08:00", "America/Sao_Paulo"}

	ftDt := types.NewFieldType(mysql.TypeDatetime)
	ftDt.SetDecimal(0)
	ftDate := types.NewFieldType(mysql.TypeDate)
	ftInt := types.NewFieldType(mysql.TypeLonglong)
	ftUint := types.NewFieldType(mysql.TypeLonglong)
	ftUint.AddFlag(mysql.UnsignedFlag)
	ftDbl := types.NewFieldType(mysql.TypeDouble)
	ftDbl.SetDecimal(types.UnspecifiedLength)
	ftDec := types.NewFieldType(mysql.TypeNewDecimal)
	ftDec.SetFlen(20)
	ftDec.SetDecimal(2)
	ftStr := types.NewFieldType(mysql.TypeVarchar)
	ftStr.SetFlen(64)
	ftDur := types.NewFieldType(mysql.TypeDuration)
	ftDur.SetDecimal(3)

	cols := []any{
		sfFtIn(ftDt),   // 0: datetime(0)
		sfFtIn(ftDate), // 1: date
		sfFtIn(ftInt),  // 2: signed bigint (years / hours / periods / mode / secs)
		sfFtIn(ftInt),  // 3: signed bigint (days / minutes / months / mode)
		sfFtIn(ftUint), // 4: unsigned bigint (unsigned hours)
		sfFtIn(ftDbl),  // 5: double (seconds)
		sfFtIn(ftDec),  // 6: decimal(20,2) (seconds)
		sfFtIn(ftStr),  // 7: varchar(64) (strings)
		sfFtIn(ftDur),  // 8: time(3)
	}

	dt := func(s string) any { return tfTimeDatum(mysql.TypeDatetime, s, 0) }
	da := func(s string) any { return tfTimeDatum(mysql.TypeDate, s, 0) }
	i64 := func(v int64) any { return []any{types.KindInt64, v} }
	u64 := func(v uint64) any { return []any{types.KindUint64, v} }
	dbl := func(f float64) any { return []any{types.KindFloat64, math.Float64bits(f)} }
	dec := func(s string) any { return []any{types.KindMysqlDecimal, s} }
	st := func(s string) any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	dur := func(ns int64, fsp int) any { return []any{types.KindMysqlDuration, ns, fsp} }
	nl := []any{types.KindNull}

	const hour = int64(3600 * 1e9)
	const sec = int64(1e9)

	// Rows with mixed normal, boundary, zero/partial-zero, overflow, and NULL values.
	rows := [][]any{
		// 0: normal dates, normal numbers
		{dt("2020-01-01 12:34:56"), da("2020-01-01"), i64(2020), i64(32), u64(12),
			dbl(45.5), dec("12.34"), st("2020-06-15"), dur(2*hour+3*60*sec+4*sec+500_000_000, 3)},
		// 1: leap year & negative hour/secs/duration, mode 3
		{dt("2024-02-29 23:59:59"), da("2023-12-31"), i64(24), i64(3), u64(900),
			dbl(0.00001), dec("59.99"), st("3661.25"), dur(-(5*hour + 10*60*sec + 20*sec), 3)},
		// 2: 2-digit year 70..99, high hour overflow, mode 7, boundary 0001-01-01
		{dt("0001-01-01 00:00:00"), da("2000-01-01"), i64(85), i64(59), u64(math.MaxUint64),
			dbl(59.5), dec("0.00"), st("-3600"), dur(838*hour+59*60*sec+59*sec, 3)},
		// 3: zero date, partial zero date, negative year / out-of-range minute/second
		{dt("0000-00-00 00:00:00"), da("2020-00-15"), i64(-900), i64(60), u64(0),
			dbl(-1.0), dec("60.00"), st("0000-00-00"), dur(-(838*hour + 59*60*sec + 59*sec), 3)},
		// 4: partial zero day, huge seconds overflow, negative minute, NULL mode
		{dt("2020-03-00 00:00:00"), da("0000-00-00"), i64(838), i64(-1), u64(838),
			dbl(4000000.5), dec("-4000000.50"), st("not-a-date"), dur(0, 3)},
		// 5: NULLs
		{nl, nl, nl, nl, nl, nl, nl, nl, nl},
	}
	cleanRows := rows[:3]
	emptyRows := [][]any{}
	sel := []int{0, 1, 2, 4, 5}

	// ---- 1. WEEK (1-arg & 2-arg) ----
	for mi, dwf := range []string{"", "0", "1", "3", "7", "bad"} {
		vg.Add("week_1arg", "weekbuild", mi%2, ast.Week, []any{[]any{"col", 0}},
			tfCtxWithDWF(mysql.ModeNone, tzs[mi%len(tzs)], 0, defaultLevels, dwf), cols, rows, nil)
		vg.Add("week_1arg_date", "weekbuild", 1, ast.Week, []any{[]any{"col", 1}},
			tfCtxWithDWF(mysql.ModeNone, tzs[mi%len(tzs)], 0, defaultLevels, dwf), cols, rows, sel)
	}
	// Invalid default_week_format under strict mode & empty/all-NULL chunks
	vg.Add("week_bad_dwf_strict", "weekbuild", 1, ast.Week, []any{[]any{"col", 0}},
		tfCtxWithDWF(mysql.ModeStrictTransTables, "UTC", 0, strictLevels, "bad"), cols, cleanRows, nil)
	vg.Add("week_bad_dwf_empty", "weekbuild", 1, ast.Week, []any{[]any{"col", 0}},
		tfCtxWithDWF(mysql.ModeStrictTransTables, "UTC", 0, strictLevels, "bad"), cols, emptyRows, nil)
	vg.Add("week_bad_dwf_null", "weekbuild", 1, ast.Week, []any{[]any{"col", 0}},
		tfCtxWithDWF(mysql.ModeStrictTransTables, "UTC", 0, strictLevels, "bad"), cols, rows[5:6], nil)
	// WEEK(date, mode) across modes 0..7, NULL mode, column mode, strict mode
	for mode := range 8 {
		vg.Add("week_2arg_mode", "weekbuild", mode%2, ast.Week,
			[]any{[]any{"col", mode % 2}, tfIntConst(int64(mode))},
			tfCtx(mysql.ModeNone, tzs[mode%len(tzs)], 0, defaultLevels), cols, rows, nil)
	}
	vg.Add("week_2arg_col", "weekbuild", 1, ast.Week, []any{[]any{"col", 0}, []any{"col", 3}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, sel)
	vg.Add("week_2arg_nullmode", "weekbuild", 1, ast.Week, []any{[]any{"col", 0}, tfNullConst()},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("week_2arg_str", "weekbuild", 1, ast.Week, []any{[]any{"col", 7}, tfIntConst(1)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("week_2arg_strict", "weekbuild", 1, ast.Week, []any{[]any{"col", 1}, tfIntConst(2)},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("week_empty", "weekbuild", 0, ast.Week, []any{[]any{"col", 0}, tfIntConst(0)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("week_err", "weekbuild", 0, ast.Week, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 2. YEARWEEK (1-arg & 2-arg) ----
	vg.Add("yearweek_1arg", "weekbuild", 0, ast.YearWeek, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("yearweek_1arg_date", "weekbuild", 1, ast.YearWeek, []any{[]any{"col", 1}},
		tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, defaultLevels), cols, rows, sel)
	vg.Add("yearweek_1arg_str", "weekbuild", 1, ast.YearWeek, []any{[]any{"col", 7}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("yearweek_1arg_strict", "weekbuild", 1, ast.YearWeek, []any{[]any{"col", 1}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	for mode := range 8 {
		vg.Add("yearweek_2arg_mode", "weekbuild", mode%2, ast.YearWeek,
			[]any{[]any{"col", mode % 2}, tfIntConst(int64(mode))},
			tfCtx(mysql.ModeNone, tzs[mode%len(tzs)], 0, defaultLevels), cols, rows, nil)
	}
	vg.Add("yearweek_2arg_col", "weekbuild", 1, ast.YearWeek, []any{[]any{"col", 0}, []any{"col", 3}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, sel)
	// NULL mode in YEARWEEK(date, NULL) falls back to mode 0 (NOT NULL result!)
	vg.Add("yearweek_2arg_nullmode", "weekbuild", 1, ast.YearWeek, []any{[]any{"col", 0}, tfNullConst()},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("yearweek_2arg_strict", "weekbuild", 1, ast.YearWeek, []any{[]any{"col", 1}, tfIntConst(3)},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("yearweek_empty", "weekbuild", 0, ast.YearWeek, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("yearweek_err", "weekbuild", 0, ast.YearWeek, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 3. MAKEDATE ----
	vg.Add("makedate_col", "weekbuild", 0, ast.MakeDate, []any{[]any{"col", 2}, []any{"col", 3}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("makedate_col_sel", "weekbuild", 1, ast.MakeDate, []any{[]any{"col", 2}, []any{"col", 3}},
		tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, defaultLevels), cols, rows, sel)
	mdPairs := [][2]int64{
		{2020, 1}, {2020, 366}, {2021, 366}, {0, 1}, {69, 365}, {70, 1}, {99, 365},
		{100, 1}, {9999, 365}, {9999, 366}, {10000, 1}, {-1, 10}, {2020, 0}, {2020, -5},
	}
	for i, p := range mdPairs {
		vg.Add("makedate_const", "weekbuild", i%3, ast.MakeDate,
			[]any{tfIntConst(p[0]), tfIntConst(p[1])},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)
	}
	vg.Add("makedate_null", "weekbuild", 1, ast.MakeDate, []any{tfNullConst(), tfIntConst(10)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)
	vg.Add("makedate_empty", "weekbuild", 0, ast.MakeDate, []any{[]any{"col", 2}, []any{"col", 3}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("makedate_err", "weekbuild", 0, ast.MakeDate, []any{tfIntConst(2020)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)

	// ---- 4. MAKETIME ----
	// Different arg2 types (ETInt, ETReal, ETDecimal, ETString) to exercise decimal inference
	vg.Add("maketime_dbl", "weekbuild", 0, ast.MakeTime, []any{[]any{"col", 2}, []any{"col", 3}, []any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("maketime_dec", "weekbuild", 1, ast.MakeTime, []any{[]any{"col", 2}, []any{"col", 3}, []any{"col", 6}},
		tfCtx(mysql.ModeNone, "+08:00", 0, defaultLevels), cols, rows, sel)
	vg.Add("maketime_int", "weekbuild", 1, ast.MakeTime, []any{[]any{"col", 2}, []any{"col", 3}, tfIntConst(30)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("maketime_str", "weekbuild", 1, ast.MakeTime, []any{[]any{"col", 2}, []any{"col", 3}, tfStrConst("12.345")},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("maketime_uint", "weekbuild", 1, ast.MakeTime, []any{[]any{"col", 4}, []any{"col", 3}, []any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("maketime_clamp_pos", "weekbuild", 2, ast.MakeTime,
		[]any{tfIntConst(838), tfIntConst(59), []any{"const", []any{types.KindFloat64, math.Float64bits(59.5)}, sfFtIn(ftDbl)}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)
	vg.Add("maketime_clamp_neg", "weekbuild", 2, ast.MakeTime,
		[]any{tfIntConst(-838), tfIntConst(59), []any{"const", []any{types.KindFloat64, math.Float64bits(59.5)}, sfFtIn(ftDbl)}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)
	vg.Add("maketime_neg_small", "weekbuild", 2, ast.MakeTime,
		[]any{tfIntConst(-5), tfIntConst(3), []any{"const", []any{types.KindFloat64, math.Float64bits(0.00001)}, sfFtIn(ftDbl)}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)
	vg.Add("maketime_empty", "weekbuild", 0, ast.MakeTime, []any{[]any{"col", 2}, []any{"col", 3}, []any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("maketime_err", "weekbuild", 0, ast.MakeTime, []any{tfIntConst(1), tfIntConst(2)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)

	// ---- 5. PERIOD_ADD & PERIOD_DIFF ----
	paCols := []any{sfFtIn(ftInt), sfFtIn(ftInt)}
	paValidRows := [][]any{
		{i64(202006), i64(6)},
		{i64(6912), i64(1)},
		{i64(7001), i64(-2)},
		{i64(9912), i64(1)},
		{i64(0), i64(5)},
		{i64(202001), i64(-2020 * 12)},
		{nl, i64(5)},
		{i64(202013), nl}, // invalid p with NULL n -> NULL, not error!
	}
	vg.Add("period_add_valid", "weekbuild", 0, ast.PeriodAdd, []any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, paValidRows, nil)
	vg.Add("period_add_sel", "weekbuild", 1, ast.PeriodAdd, []any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, defaultLevels), paCols, paValidRows, []int{0, 1, 2, 6, 7})
	for _, bad := range []int64{-1, 202000, 202013} {
		vg.Add("period_add_bad", "weekbuild", 1, ast.PeriodAdd, []any{tfIntConst(bad), tfIntConst(1)},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, paValidRows[:1], nil)
	}
	vg.Add("period_add_empty", "weekbuild", 0, ast.PeriodAdd, []any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, emptyRows, nil)
	vg.Add("period_add_err", "weekbuild", 0, ast.PeriodAdd, []any{tfIntConst(202001)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, paValidRows[:1], nil)

	pdValidRows := [][]any{
		{i64(202006), i64(201906)},
		{i64(6912), i64(7001)},
		{i64(9912), i64(0001)},
		{i64(0), i64(202001)},
		{i64(202001), i64(0)},
		{nl, i64(202001)},
		{i64(202013), nl},
	}
	vg.Add("period_diff_valid", "weekbuild", 0, ast.PeriodDiff, []any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, pdValidRows, nil)
	vg.Add("period_diff_sel", "weekbuild", 1, ast.PeriodDiff, []any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "+08:00", 0, defaultLevels), paCols, pdValidRows, []int{0, 1, 2, 5, 6})
	vg.Add("period_diff_bad1", "weekbuild", 1, ast.PeriodDiff, []any{tfIntConst(202000), tfIntConst(202001)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, pdValidRows[:1], nil)
	vg.Add("period_diff_bad2", "weekbuild", 1, ast.PeriodDiff, []any{tfIntConst(202001), tfIntConst(202013)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, pdValidRows[:1], nil)
	vg.Add("period_diff_empty", "weekbuild", 0, ast.PeriodDiff, []any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, emptyRows, nil)
	vg.Add("period_diff_err", "weekbuild", 0, ast.PeriodDiff, []any{tfIntConst(202001)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), paCols, pdValidRows[:1], nil)

	// ---- 6. SEC_TO_TIME ----
	vg.Add("sec_to_time_int", "weekbuild", 0, ast.SecToTime, []any{[]any{"col", 2}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("sec_to_time_dbl", "weekbuild", 1, ast.SecToTime, []any{[]any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("sec_to_time_dec", "weekbuild", 1, ast.SecToTime, []any{[]any{"col", 6}},
		tfCtx(mysql.ModeNone, "+08:00", 0, defaultLevels), cols, rows, sel)
	vg.Add("sec_to_time_str", "weekbuild", 1, ast.SecToTime, []any{[]any{"col", 7}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows[:3], nil)
	vg.Add("sec_to_time_strict_ovf", "weekbuild", 1, ast.SecToTime, []any{[]any{"col", 5}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("sec_to_time_neg_ovf", "weekbuild", 2, ast.SecToTime, []any{tfIntConst(-4000000)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)
	vg.Add("sec_to_time_empty", "weekbuild", 0, ast.SecToTime, []any{[]any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("sec_to_time_err", "weekbuild", 0, ast.SecToTime, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)

	// ---- 7. TIME_TO_SEC ----
	vg.Add("time_to_sec_dur", "weekbuild", 0, ast.TimeToSec, []any{[]any{"col", 8}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("time_to_sec_sel", "weekbuild", 1, ast.TimeToSec, []any{[]any{"col", 8}},
		tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, defaultLevels), cols, rows, sel)
	vg.Add("time_to_sec_dt", "weekbuild", 1, ast.TimeToSec, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("time_to_sec_empty", "weekbuild", 0, ast.TimeToSec, []any{[]any{"col", 8}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("time_to_sec_err", "weekbuild", 0, ast.TimeToSec, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows[:1], nil)

	// ---- 8. timeclone for all 10 TIME7 signatures ----
	steps := []int{0, 1, 2, 3, 1, 2}
	cloneCases := []struct {
		fn   string
		args []any
		c    []any
		r    [][]any
		s    any
	}{
		{ast.Week, []any{[]any{"col", 0}}, cols, rows, nil},
		{ast.Week, []any{[]any{"col", 0}, tfIntConst(3)}, cols, rows, sel},
		{ast.YearWeek, []any{[]any{"col", 0}}, cols, rows, nil},
		{ast.YearWeek, []any{[]any{"col", 0}, tfIntConst(3)}, cols, rows, sel},
		{ast.MakeDate, []any{[]any{"col", 2}, []any{"col", 3}}, cols, rows, nil},
		{ast.MakeTime, []any{[]any{"col", 2}, []any{"col", 3}, []any{"col", 5}}, cols, rows, sel},
		{ast.PeriodAdd, []any{[]any{"col", 0}, []any{"col", 1}}, paCols, paValidRows, nil},
		{ast.PeriodDiff, []any{[]any{"col", 0}, []any{"col", 1}}, paCols, pdValidRows, nil},
		{ast.SecToTime, []any{[]any{"col", 5}}, cols, rows, nil},
		{ast.TimeToSec, []any{[]any{"col", 8}}, cols, rows, sel},
	}
	for _, cc := range cloneCases {
		for variant := range 2 {
			vg.Add("time7_clone", "timeclone", variant, cc.fn, cc.args,
				tfCtxWithDWF(mysql.ModeNone, "UTC", 0, defaultLevels, "3"), cc.c, cc.r, cc.s, steps)
		}
	}
}

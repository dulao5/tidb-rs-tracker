package domains

// Domain "timefuncs", TIME5 (appended after TIME4; earlier records are unchanged):
// TIMESTAMPADD, TIMESTAMPDIFF, TIMESTAMP (1-arg / 2-arg), DATEDIFF, FROM_DAYS, TO_DAYS,
// TO_SECONDS, LAST_DAY.
// Note: TimestampAdd uses Go's process `time.Local`; vectors use post-2019 dates and wide
// overflow deltas so results are invariant across UTC and America/Sao_Paulo, while tight
// 0001/9999 and DST-gap boundaries are verified by Rust unit test
// `timestamp_add_local_boundaries_and_dst_gap`.

import (
	"math"
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/errctx"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func time5ArithGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "timestampAddFunctionClass.getFunction",
		tm + "builtinTimestampAddSig.evalString",
		tm + "builtinTimestampAddSig.resolveType",
		tm + "addUnitToTime",
		tm + "validAddTime",
		tm + "validAddMonth",
		tv + "builtinTimestampAddSig.vectorized",
		tv + "builtinTimestampAddSig.vecEvalString",
		tm + "timestampDiffFunctionClass.getFunction",
		tm + "builtinTimestampDiffSig.evalInt",
		tv + "builtinTimestampDiffSig.vectorized",
		tv + "builtinTimestampDiffSig.vecEvalInt",
		tm + "timestampFunctionClass.getFunction",
		tm + "builtinTimestamp1ArgSig.evalTime",
		tv + "builtinTimestamp1ArgSig.vectorized",
		tv + "builtinTimestamp1ArgSig.vecEvalTime",
		tm + "builtinTimestamp2ArgsSig.evalTime",
		tv + "builtinTimestamp2ArgsSig.vectorized",
		tv + "builtinTimestamp2ArgsSig.vecEvalTime",
		tm + "dateDiffFunctionClass.getFunction",
		tm + "builtinDateDiffSig.evalInt",
		tv + "builtinDateDiffSig.vectorized",
		tv + "builtinDateDiffSig.vecEvalInt",
		tm + "fromDaysFunctionClass.getFunction",
		tm + "builtinFromDaysSig.evalTime",
		tv + "builtinFromDaysSig.vectorized",
		tv + "builtinFromDaysSig.vecEvalTime",
		tm + "toDaysFunctionClass.getFunction",
		tm + "builtinToDaysSig.evalInt",
		tv + "builtinToDaysSig.vectorized",
		tv + "builtinToDaysSig.vecEvalInt",
		tm + "toSecondsFunctionClass.getFunction",
		tm + "builtinToSecondsSig.evalInt",
		tv + "builtinToSecondsSig.vectorized",
		tv + "builtinToSecondsSig.vecEvalInt",
		tm + "lastDayFunctionClass.getFunction",
		tm + "builtinLastDaySig.evalTime",
		tv + "builtinLastDaySig.vectorized",
		tv + "builtinLastDaySig.vecEvalTime",
	}
}

func time5CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinTimestampAddSig.Clone",
		tm + "builtinTimestampDiffSig.Clone",
		tm + "builtinTimestamp1ArgSig.Clone",
		tm + "builtinTimestamp2ArgsSig.Clone",
		tm + "builtinDateDiffSig.Clone",
		tm + "builtinFromDaysSig.Clone",
		tm + "builtinToDaysSig.Clone",
		tm + "builtinToSecondsSig.Clone",
		tm + "builtinLastDaySig.Clone",
	}
}

func init() {
	timefuncsCoverage["arithbuild"] = vec.Coverage{Min: 120, GoFuncs: time5ArithGoFuncs()}
	cl := timefuncsCoverage["timeclone"]
	cl.GoFuncs = append(cl.GoFuncs, time5CloneGoFuncs()...)
	timefuncsCoverage["timeclone"] = cl
}

func timefuncsGenerateTime5(vg *vec.Gen, _ *rand.Rand) {
	defaultLevels := [7]int{
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
	}
	strictLevels := [7]int{
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
	}
	tzs := []string{"UTC", "+08:00", "America/Sao_Paulo"}

	ftDt0 := types.NewFieldType(mysql.TypeDatetime)
	ftDt0.SetDecimal(0)
	ftDt6 := types.NewFieldType(mysql.TypeDatetime)
	ftDt6.SetDecimal(6)
	ftDate := types.NewFieldType(mysql.TypeDate)
	ftStr := types.NewFieldType(mysql.TypeVarchar)
	ftStr.SetFlen(64)
	ftInt := types.NewFieldType(mysql.TypeLonglong)
	ftDbl := types.NewFieldType(mysql.TypeDouble)
	ftDbl.SetDecimal(types.UnspecifiedLength)
	ftDec := types.NewFieldType(mysql.TypeNewDecimal)
	ftDec.SetFlen(20)
	ftDec.SetDecimal(4)
	ftDur := types.NewFieldType(mysql.TypeDuration)
	ftDur.SetDecimal(3)

	cols := []any{
		sfFtIn(ftDt0),  // 0: datetime(0)
		sfFtIn(ftDt6),  // 1: datetime(6)
		sfFtIn(ftDate), // 2: date
		sfFtIn(ftStr),  // 3: varchar(64) - dates / datetimes / invalid
		sfFtIn(ftStr),  // 4: varchar(64) - durations / invalid
		sfFtIn(ftInt),  // 5: bigint - days / intervals / compact dates
		sfFtIn(ftDbl),  // 6: double - intervals / float timestamps
		sfFtIn(ftDec),  // 7: decimal(20,4) - float-like timestamps
		sfFtIn(ftDur),  // 8: time(3)
	}

	dt := func(s string, fsp int) any { return tfTimeDatum(mysql.TypeDatetime, s, fsp) }
	da := func(s string) any { return tfTimeDatum(mysql.TypeDate, s, 0) }
	st := func(s string) any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	i64 := func(v int64) any { return []any{types.KindInt64, v} }
	dbl := func(f float64) any { return []any{types.KindFloat64, math.Float64bits(f)} }
	dec := func(s string) any { return []any{types.KindMysqlDecimal, s} }
	dur := func(ns int64, fsp int) any { return []any{types.KindMysqlDuration, ns, fsp} }
	nl := []any{types.KindNull}

	// Safe rows for TIMESTAMPADD (post-2019 dates so UTC & America/Sao_Paulo have zero DST transitions).
	rows := [][]any{
		// 0: normal
		{dt("2020-01-31 12:34:56", 0), dt("2020-06-15 12:34:56.123456", 6), da("2020-01-31"),
			st("2020-06-15 12:34:56"), st("01:02:03.456"), i64(1), dbl(1.5), dec("20200615.1234"), dur(3600*1e9, 3)},
		// 1: leap day & negative interval
		{dt("2024-02-29 08:15:30", 0), dt("2024-02-29 23:59:59.500000", 6), da("2024-02-29"),
			st("2024-02-29"), st("-02:30:00"), i64(-3), dbl(-2.6), dec("20240229081530.5000"), dur(-7200*1e9, 3)},
		// 2: year boundary & large FROM_DAYS
		{dt("2023-12-31 23:59:59", 0), dt("2023-07-01 00:00:00.000001", 6), da("2023-02-01"),
			st("2023-12-31 10:20:30.5"), st("1 12:00:00"), i64(738885), dbl(0.0), dec("20231231.0000"), dur(0, 3)},
		// 3: zero date / partial zero / small days
		{dt("0000-00-00 00:00:00", 0), dt("2020-00-15 00:00:00.000000", 6), da("2020-03-00"),
			st("0000-00-00 00:00:00"), st("not-a-dur"), i64(365), dbl(100000.0), dec("0.0000"), dur(838*3600*1e9, 3)},
		// 4: invalid / out-of-range days / non-leap Feb
		{dt("2021-02-01 00:00:00", 0), dt("2022-04-30 18:00:00.000000", 6), da("0000-00-00"),
			st("bad-date"), st("999:00:00"), i64(3652425), dbl(-100000.0), dec("99999999.9999"), nl},
		// 5: NULLs
		{nl, nl, nl, nl, nl, nl, nl, nl, nl},
	}
	cleanRows := rows[:3]
	emptyRows := [][]any{}
	sel := []int{0, 1, 3, 5}

	// ---- 1. TIMESTAMPADD (all 9 units + invalid unit, DATE->DATETIME resolveType, overflow, zero-date, errors) ----
	units := []string{"MICROSECOND", "SECOND", "MINUTE", "HOUR", "DAY", "WEEK", "MONTH", "QUARTER", "YEAR", "BADUNIT"}
	for ui, u := range units {
		// Datetime(0) & Date column inputs (covers resolveType DATE -> DATETIME for HOUR..MICROSECOND)
		vg.Add("tsadd_dt", "arithbuild", ui%3, ast.TimestampAdd,
			[]any{tfStrConst(u), []any{"col", 6}, []any{"col", 0}},
			tfCtx(mysql.ModeNone, tzs[ui%len(tzs)], 0, defaultLevels), cols, rows, nil)
		vg.Add("tsadd_date", "arithbuild", (ui+1)%3, ast.TimestampAdd,
			[]any{tfStrConst(u), []any{"col", 5}, []any{"col", 2}},
			tfCtx(mysql.ModeNone, tzs[(ui+1)%len(tzs)], 0, defaultLevels), cols, cleanRows, nil)
	}
	// Overflow & underflow with wide deltas (TZ-invariant) across all units, plus strict mode
	for ui, u := range []string{"MICROSECOND", "SECOND", "MINUTE", "HOUR", "DAY", "WEEK", "MONTH", "QUARTER", "YEAR"} {
		vg.Add("tsadd_ovf", "arithbuild", 1, ast.TimestampAdd,
			[]any{tfStrConst(u), tfFloatConst(1e18, types.UnspecifiedLength), []any{"col", 0}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, sel[:2])
		vg.Add("tsadd_ovf_strict", "arithbuild", 1, ast.TimestampAdd,
			[]any{tfStrConst(u), tfFloatConst(-1e18, types.UnspecifiedLength), []any{"col", 0}},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, cleanRows[:1], nil)
		if ui < 2 {
			// Also test fractional SECOND & MICROSECOND rounding
			vg.Add("tsadd_frac", "arithbuild", 1, ast.TimestampAdd,
				[]any{tfStrConst(u), tfFloatConst(1.234567, 6), []any{"col", 1}},
				tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
		}
	}
	// Build-time errors: non-const unit, NULL unit, wrong arity, empty chunk
	vg.Add("tsadd_err", "arithbuild", 0, ast.TimestampAdd,
		[]any{[]any{"col", 3}, tfIntConst(1), []any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("tsadd_err", "arithbuild", 0, ast.TimestampAdd,
		[]any{tfNullConst(), tfIntConst(1), []any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("tsadd_err", "arithbuild", 0, ast.TimestampAdd,
		[]any{tfStrConst("DAY"), tfIntConst(1)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("tsadd_empty", "arithbuild", 0, ast.TimestampAdd,
		[]any{tfStrConst("DAY"), []any{"col", 5}, []any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)

	// ---- 2. TIMESTAMPDIFF (all 9 units, NULL/zero/invalid-zero lhs & rhs, strict mode, row vs vec errors) ----
	for ui, u := range units[:9] {
		var s any
		if ui%2 == 1 {
			s = sel
		}
		vg.Add("tsdiff_col", "arithbuild", ui%3, ast.TimestampDiff,
			[]any{tfStrConst(u), []any{"col", 0}, []any{"col", 1}},
			tfCtx(mysql.ModeNone, tzs[ui%len(tzs)], 0, defaultLevels), cols, rows, s)
	}
	// Invalid string / zero-date in both lhs & rhs, non-strict and strict
	vg.Add("tsdiff_bad", "arithbuild", 1, ast.TimestampDiff,
		[]any{tfStrConst("DAY"), []any{"col", 3}, []any{"col", 2}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("tsdiff_bad_strict", "arithbuild", 1, ast.TimestampDiff,
		[]any{tfStrConst("DAY"), []any{"col", 3}, []any{"col", 2}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("tsdiff_both_zero", "arithbuild", 1, ast.TimestampDiff,
		[]any{tfStrConst("SECOND"), []any{"col", 2}, []any{"col", 1}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("tsdiff_empty", "arithbuild", 0, ast.TimestampDiff,
		[]any{tfStrConst("DAY"), []any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("tsdiff_err", "arithbuild", 0, ast.TimestampDiff,
		[]any{tfStrConst("DAY"), []any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 3. TIMESTAMP (1-arg & 2-arg: string, datetime, date, int/float/decimal isFloat=true, zero-year, bad dur) ----
	for _, ci := range []int{0, 1, 2, 3, 5, 6, 7} {
		var s any
		if ci%2 == 1 {
			s = sel
		}
		vg.Add("ts1_col", "arithbuild", ci%3, ast.Timestamp, []any{[]any{"col", ci}},
			tfCtx(mysql.ModeNone, tzs[ci%len(tzs)], 0, defaultLevels), cols, rows, s)
	}
	vg.Add("ts1_strict", "arithbuild", 1, ast.Timestamp, []any{[]any{"col", 3}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	for i, a := range []any{
		tfStrConst("2020-06-15"),
		tfStrConst("2020-06-15 12:34:56.123456"),
		tfStrConst("bad-ts"),
		tfIntConst(20200615),
		tfDecConst("20200615123456.5", 20, 1),
		tfFloatConst(20200615.0, 0),
		tfNullConst(),
	} {
		vg.Add("ts1_const", "arithbuild", i%3, ast.Timestamp, []any{a},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	}
	// 2-arg TIMESTAMP
	for _, pair := range [][2]int{{0, 4}, {1, 8}, {2, 4}, {3, 4}, {5, 4}, {6, 4}, {7, 8}} {
		vg.Add("ts2_col", "arithbuild", (pair[0]+pair[1])%3, ast.Timestamp,
			[]any{[]any{"col", pair[0]}, []any{"col", pair[1]}},
			tfCtx(mysql.ModeNone, tzs[pair[0]%len(tzs)], 0, defaultLevels), cols, rows, nil)
	}
	vg.Add("ts2_strict", "arithbuild", 1, ast.Timestamp,
		[]any{[]any{"col", 3}, []any{"col", 4}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, sel)
	vg.Add("ts2_const", "arithbuild", 2, ast.Timestamp,
		[]any{tfStrConst("2020-06-15"), tfStrConst("12:34:56.123456")},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("ts2_zero_yr", "arithbuild", 1, ast.Timestamp,
		[]any{tfStrConst("0000-00-00"), tfStrConst("12:00:00")},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("ts_empty", "arithbuild", 0, ast.Timestamp, []any{[]any{"col", 3}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("ts_empty", "arithbuild", 0, ast.Timestamp, []any{[]any{"col", 3}, []any{"col", 4}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("ts_err", "arithbuild", 0, ast.Timestamp, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 4. DATEDIFF ----
	for _, pair := range [][2]int{{0, 1}, {1, 2}, {2, 0}, {3, 0}, {0, 3}} {
		vg.Add("datediff_col", "arithbuild", (pair[0]+pair[1])%3, ast.DateDiff,
			[]any{[]any{"col", pair[0]}, []any{"col", pair[1]}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	}
	vg.Add("datediff_strict", "arithbuild", 1, ast.DateDiff,
		[]any{[]any{"col", 3}, []any{"col", 2}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, sel)
	vg.Add("datediff_empty", "arithbuild", 0, ast.DateDiff,
		[]any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("datediff_err", "arithbuild", 0, ast.DateDiff, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 5. FROM_DAYS ----
	vg.Add("from_days_col", "arithbuild", 1, ast.FromDays, []any{[]any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("from_days_col_sel", "arithbuild", 1, ast.FromDays, []any{[]any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, sel)
	for i, n := range []int64{-10, 0, 1, 365, 366, 730669, 3652424, 3652425, 4000000} {
		vg.Add("from_days_const", "arithbuild", i%3, ast.FromDays, []any{tfIntConst(n)},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	}
	vg.Add("from_days_empty", "arithbuild", 0, ast.FromDays, []any{[]any{"col", 5}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("from_days_err", "arithbuild", 0, ast.FromDays, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 6. TO_DAYS & TO_SECONDS (including row InvalidZero vs vec omit-InvalidZero & ret==0) ----
	for _, fn := range []string{ast.ToDays, ast.ToSeconds} {
		for _, ci := range []int{0, 1, 2, 3} {
			vg.Add("todays_sec_col", "arithbuild", ci%3, fn, []any{[]any{"col", ci}},
				tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		}
		vg.Add("todays_sec_strict", "arithbuild", 1, fn, []any{[]any{"col", 3}},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, sel)
		vg.Add("todays_sec_zero_strict", "arithbuild", 1, fn, []any{[]any{"col", 1}},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
		vg.Add("todays_sec_empty", "arithbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
		vg.Add("todays_sec_err", "arithbuild", 0, fn, []any{},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	}

	// ---- 7. LAST_DAY (leap/non-leap, zero month, zero day with/without NO_ZERO_DATE, strict) ----
	for _, ci := range []int{0, 1, 2, 3} {
		vg.Add("last_day_col", "arithbuild", ci%3, ast.LastDay, []any{[]any{"col", ci}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("last_day_nzd", "arithbuild", 1, ast.LastDay, []any{[]any{"col", ci}},
			tfCtx(mysql.ModeNoZeroDate, "UTC", 0, defaultLevels), cols, rows, sel)
	}
	vg.Add("last_day_strict", "arithbuild", 1, ast.LastDay, []any{[]any{"col", 2}},
		tfCtx(mysql.ModeStrictTransTables|mysql.ModeNoZeroDate, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("last_day_empty", "arithbuild", 0, ast.LastDay, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("last_day_err", "arithbuild", 0, ast.LastDay, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 8. Clone records covering all 9 TIME5 signatures ----
	steps := []int{0, 1, 2, 3, 1, 2}
	cloneCases := []struct {
		name string
		args []any
		sel  any
	}{
		{ast.TimestampAdd, []any{tfStrConst("MONTH"), []any{"col", 5}, []any{"col", 0}}, sel},
		{ast.TimestampDiff, []any{tfStrConst("HOUR"), []any{"col", 0}, []any{"col", 1}}, nil},
		{ast.Timestamp, []any{[]any{"col", 3}}, sel},
		{ast.Timestamp, []any{[]any{"col", 6}, []any{"col", 4}}, nil},
		{ast.DateDiff, []any{[]any{"col", 0}, []any{"col", 2}}, sel},
		{ast.FromDays, []any{[]any{"col", 5}}, nil},
		{ast.ToDays, []any{[]any{"col", 0}}, sel},
		{ast.ToSeconds, []any{[]any{"col", 1}}, nil},
		{ast.LastDay, []any{[]any{"col", 2}}, sel},
	}
	for _, cc := range cloneCases {
		for variant := range 2 {
			vg.Add("time5_clone", "timeclone", variant, cc.name, cc.args,
				tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, cc.sel, steps)
		}
	}
}

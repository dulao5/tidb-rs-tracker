package domains

// Domain "timefuncs", TIME4 (appended after TIME3; earlier records are unchanged):
// UNIX_TIMESTAMP (Current / Int / Dec), FROM_UNIXTIME (1Arg / 2Arg), CONVERT_TZ.
// Also exercises util.go:timeZone2int (D08.12 P1-1) via ConvertTz offsets.
// Note: vectors avoid "SYSTEM" time zone because its resolution depends on the host OS TZ;
// "SYSTEM" and boundary offsets are covered by Rust unit test convert_tz_and_time_zone2int_offsets.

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

func time4TzGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "unixTimestampFunctionClass.getFunction",
		tm + "builtinUnixTimestampCurrentSig.evalInt",
		tv + "builtinUnixTimestampCurrentSig.vectorized",
		tv + "builtinUnixTimestampCurrentSig.vecEvalInt",
		tm + "builtinUnixTimestampIntSig.evalInt",
		tv + "builtinUnixTimestampIntSig.vectorized",
		tv + "builtinUnixTimestampIntSig.vecEvalInt",
		tm + "builtinUnixTimestampDecSig.evalDecimal",
		tv + "builtinUnixTimestampDecSig.vectorized",
		tv + "builtinUnixTimestampDecSig.vecEvalDecimal",
		tm + "goTimeToMysqlUnixTimestamp",
		tm + "fromUnixTimeFunctionClass.getFunction",
		tm + "builtinFromUnixTime1ArgSig.evalTime",
		tv + "builtinFromUnixTime1ArgSig.vectorized",
		tv + "builtinFromUnixTime1ArgSig.vecEvalTime",
		tm + "builtinFromUnixTime2ArgSig.evalString",
		tv + "builtinFromUnixTime2ArgSig.vectorized",
		tv + "builtinFromUnixTime2ArgSig.vecEvalString",
		tm + "evalFromUnixTime",
		tm + "fieldString",
		tm + "convertTzFunctionClass.getFunction",
		tm + "convertTzFunctionClass.getDecimal",
		tm + "builtinConvertTzSig.evalTime",
		tm + "builtinConvertTzSig.convertTz",
		tv + "builtinConvertTzSig.vectorized",
		tv + "builtinConvertTzSig.vecEvalTime",
		tm + "getTimeZone",
		tm + "convertTimeToMysqlTime",
	}
}

func time4CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinUnixTimestampCurrentSig.Clone",
		tm + "builtinUnixTimestampIntSig.Clone",
		tm + "builtinUnixTimestampDecSig.Clone",
		tm + "builtinFromUnixTime1ArgSig.Clone",
		tm + "builtinFromUnixTime2ArgSig.Clone",
		tm + "builtinConvertTzSig.Clone",
	}
}

func init() {
	timefuncsCoverage["tzbuild"] = vec.Coverage{Min: 120, GoFuncs: time4TzGoFuncs()}
	cl := timefuncsCoverage["timeclone"]
	cl.GoFuncs = append(cl.GoFuncs, time4CloneGoFuncs()...)
	timefuncsCoverage["timeclone"] = cl
}

func tfCtxAt(sqlMode mysql.SQLMode, tz string, flags types.Flags, levels [7]int, stmtTimeUnixNano int64) []any {
	return []any{
		uint16(flags),
		levels[:],
		uint64(67108864),
		uint64(sqlMode),
		stmtTimeUnixNano,
		4,
		int64(42),
		tz,
	}
}

func tfDecConst(s string, flen, dec int) any {
	ft := types.NewFieldType(mysql.TypeNewDecimal)
	ft.SetFlen(flen)
	ft.SetDecimal(dec)
	return []any{"const", []any{types.KindMysqlDecimal, s}, sfFtIn(ft)}
}

func tfFloatConst(f float64, dec int) any {
	ft := types.NewFieldType(mysql.TypeDouble)
	ft.SetDecimal(dec)
	return []any{"const", []any{types.KindFloat64, math.Float64bits(f)}, sfFtIn(ft)}
}

func tfTimeDatum(tp byte, s string, fsp int) any {
	t, err := types.ParseTime(types.DefaultStmtNoWarningContext, s, tp, fsp)
	if err != nil {
		// Allow partial-zero dates (e.g. 2020-00-10) via IgnoreZeroInDate.
		tc := types.DefaultStmtNoWarningContext.WithFlags(types.FlagIgnoreZeroInDateErr | types.FlagIgnoreInvalidDateErr)
		t, err = types.ParseTime(tc, s, tp, fsp)
		must(err)
	}
	return []any{types.KindMysqlTime, rawOfTime(t)}
}

func tfTimeConst(tp byte, s string, fsp int) any {
	ft := types.NewFieldType(tp)
	ft.SetDecimal(fsp)
	return []any{"const", tfTimeDatum(tp, s, fsp), sfFtIn(ft)}
}

func tfDurConst(ns int64, fsp int) any {
	ft := types.NewFieldType(mysql.TypeDuration)
	ft.SetDecimal(fsp)
	return []any{"const", []any{types.KindMysqlDuration, ns, fsp}, sfFtIn(ft)}
}

func timefuncsGenerateTime4(vg *vec.Gen, _ *rand.Rand) {
	defaultLevels := [7]int{
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
	}
	strictLevels := [7]int{
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
	}
	tzs := []string{"UTC", "+08:00", "-05:00", "America/Sao_Paulo"}

	// Shared rich column schema covering datetime, timestamp, date, varchar, int, decimal, double, duration, year.
	ftDt0 := types.NewFieldType(mysql.TypeDatetime)
	ftDt0.SetDecimal(0)
	ftDt6 := types.NewFieldType(mysql.TypeDatetime)
	ftDt6.SetDecimal(6)
	ftTs3 := types.NewFieldType(mysql.TypeTimestamp)
	ftTs3.SetDecimal(3)
	ftDate := types.NewFieldType(mysql.TypeDate)
	ftStr := types.NewFieldType(mysql.TypeVarchar)
	ftStr.SetFlen(64)
	ftInt := types.NewFieldType(mysql.TypeLonglong)
	ftDec0 := types.NewFieldType(mysql.TypeNewDecimal)
	ftDec0.SetFlen(20)
	ftDec0.SetDecimal(0)
	ftDec6 := types.NewFieldType(mysql.TypeNewDecimal)
	ftDec6.SetFlen(26)
	ftDec6.SetDecimal(6)
	ftDbl := types.NewFieldType(mysql.TypeDouble)
	ftDbl.SetDecimal(types.UnspecifiedLength)
	ftDur := types.NewFieldType(mysql.TypeDuration)
	ftDur.SetDecimal(3)
	ftYear := types.NewFieldType(mysql.TypeYear)
	ftStrShort := types.NewFieldType(mysql.TypeVarchar)
	ftStrShort.SetFlen(16)

	cols := []any{
		sfFtIn(ftDt0),      // 0: datetime(0)
		sfFtIn(ftDt6),      // 1: datetime(6)
		sfFtIn(ftTs3),      // 2: timestamp(3)
		sfFtIn(ftDate),     // 3: date
		sfFtIn(ftStr),      // 4: varchar(64) - timestamps / strings / invalid
		sfFtIn(ftInt),      // 5: bigint
		sfFtIn(ftDec0),     // 6: decimal(20,0)
		sfFtIn(ftDec6),     // 7: decimal(26,6)
		sfFtIn(ftDbl),      // 8: double
		sfFtIn(ftDur),      // 9: time(3)
		sfFtIn(ftYear),     // 10: year
		sfFtIn(ftStrShort), // 11: varchar(16) - from_tz / format
		sfFtIn(ftStrShort), // 12: varchar(16) - to_tz
	}

	dt := func(s string, fsp int) any { return tfTimeDatum(mysql.TypeDatetime, s, fsp) }
	ts := func(s string, fsp int) any { return tfTimeDatum(mysql.TypeTimestamp, s, fsp) }
	da := func(s string) any { return tfTimeDatum(mysql.TypeDate, s, 0) }
	st := func(s string) any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	i64 := func(v int64) any { return []any{types.KindInt64, v} }
	dec := func(s string) any { return []any{types.KindMysqlDecimal, s} }
	dbl := func(f float64) any { return []any{types.KindFloat64, math.Float64bits(f)} }
	dur := func(ns int64, fsp int) any { return []any{types.KindMysqlDuration, ns, fsp} }
	nl := []any{types.KindNull}

	// Rows covering normal dates, epoch/max timestamp bounds, Sao Paulo DST gap (2018-11-04 00:30:00)
	// and overlap (2019-02-17 00:30:00), pre-1970, post-3001, zero dates, invalid strings, NULLs.
	rows := [][]any{
		// 0: normal
		{dt("2020-06-15 12:34:56", 0), dt("2020-06-15 12:34:56.123456", 6), ts("2020-06-15 12:34:56.123", 3), da("2020-06-15"),
			st("2020-06-15 12:34:56.5"), i64(1592224496), dec("1592224496"), dec("1592224496.123456"), dbl(1592224496.5), dur(12*3600*1e9, 3), i64(2020), st("UTC"), st("+08:00")},
		// 1: Sao Paulo DST spring-forward gap (2018-11-04 00:00->01:00)
		{dt("2018-11-04 00:30:00", 0), dt("2018-11-04 00:30:00.500000", 6), ts("2018-11-04 03:30:00.000", 3), da("2018-11-04"),
			st("2018-11-04 00:30:00"), i64(1541299800), dec("1541299800"), dec("1541299800.500000"), dbl(1541299800.25), dur(30*60*1e9, 3), i64(2018), st("America/Sao_Paulo"), st("UTC")},
		// 2: Sao Paulo DST fall-back overlap (2019-02-17 00:00->23:00)
		{dt("2019-02-17 00:30:00", 0), dt("2019-02-17 00:30:00.999999", 6), ts("2019-02-17 02:30:00.000", 3), da("2019-02-17"),
			st("2019-02-17 00:30:00"), i64(1550370600), dec("1550370600"), dec("1550370600.999999"), dbl(0.0), dur(0, 3), i64(2019), st("America/Sao_Paulo"), st("+09:30")},
		// 3: epoch boundary (1970-01-01 00:00:01) & small / zero unix ts
		{dt("1970-01-01 00:00:01", 0), dt("1970-01-01 00:00:00.000001", 6), ts("1970-01-01 00:00:01.000", 3), da("1970-01-01"),
			st("1970-01-01 00:00:01"), i64(0), dec("0"), dec("0.123456"), dbl(-1.5), dur(-3600*1e9, 3), i64(1970), st("+00:00"), st("-12:59")},
		// 4: max supported timestamp boundary (3001-01-18 23:59:59.999999) & out-of-range
		{dt("3001-01-18 23:59:59", 0), dt("3001-01-18 23:59:59.999999", 6), ts("2038-01-19 03:14:07.999", 3), da("3001-01-19"),
			st("3001-01-19 03:14:08"), i64(32536771199), dec("32536771199"), dec("32536771199.999999"), dbl(32536771200.0), dur(838*3600*1e9, 3), i64(2038), st("+14:00"), st("-13:59")},
		// 5: pre-1970, negative, zero date, bad tz
		{dt("1969-12-31 23:59:59", 0), dt("0000-00-00 00:00:00.000000", 6), ts("1970-01-01 00:00:01.000", 3), da("0000-00-00"),
			st("1969-12-31 12:00:00"), i64(-100), dec("-1"), dec("-0.500000"), dbl(1e20), dur(1000, 3), i64(0), st("+14:01"), st("UTC")},
		// 6: invalid string & invalid tz & partial zero
		{dt("2020-00-10 12:00:00", 0), dt("2020-02-00 00:00:00.000000", 6), nl, da("2020-00-01"),
			st("not-a-date"), i64(20200615), dec("32536771200"), dec("32536771200.000000"), dbl(2147483647.5), nl, i64(2024), st("Invalid/Zone"), st("UTC")},
		// 7: all NULLs
		{nl, nl, nl, nl, nl, nl, nl, nl, nl, nl, nl, nl, nl},
	}

	// Safe rows without invalid string/partial-zero errors (for strict / clean paths too)
	cleanRows := rows[:5]
	emptyRows := [][]any{}
	sel := []int{0, 1, 2, 4, 7}

	// ---- 1. UNIX_TIMESTAMP (0-arg: Current) across stmtTimeUnixNano, tz, empty/selected chunks ----
	stmtTimes := []int64{
		0,
		1_000_000_000,
		1700000000_123_456_789,
		1541299800_500_000_000, // during Sao Paulo DST gap
		1550370600_999_999_000, // during Sao Paulo DST overlap
		-1000_000_000,          // pre-1970 stmt time
	}
	for i, ns := range stmtTimes {
		tz := tzs[i%len(tzs)]
		rws := rows
		var s any
		if i == 0 {
			rws = emptyRows
		} else if i%2 == 1 {
			s = sel
		}
		vg.Add("unix_ts_cur", "tzbuild", i%3, ast.UnixTimestamp, []any{},
			tfCtxAt(mysql.ModeNone, tz, 0, defaultLevels, ns), cols, rws, s)
	}

	// ---- 2. UNIX_TIMESTAMP (1-arg: Int & Dec sigs across all column types, constants, errors, TZs) ----
	for ci := range 11 {
		for ti, tz := range tzs {
			rws := rows
			var s any
			if (ci+ti)%4 == 1 {
				s = sel
			}
			vg.Add("unix_ts_col", "tzbuild", (ci+ti)%3, ast.UnixTimestamp, []any{[]any{"col", ci}},
				tfCtx(mysql.ModeNone, tz, 0, defaultLevels), cols, rws, s)
		}
	}
	// Strict levels & NO_ZERO_DATE / NO_ZERO_IN_DATE
	for _, ci := range []int{0, 1, 3, 4, 5, 7, 8} {
		vg.Add("unix_ts_strict", "tzbuild", 1, ast.UnixTimestamp, []any{[]any{"col", ci}},
			tfCtx(mysql.ModeStrictTransTables|mysql.ModeNoZeroDate|mysql.ModeNoZeroInDate, "America/Sao_Paulo", 0, strictLevels), cols, rows, nil)
	}
	// Constants for UNIX_TIMESTAMP (Int vs Dec sig dispatch, fsp, zero, boundary, invalid, wrong arity)
	unixConstArgs := []any{
		tfStrConst("2020-06-15 12:34:56"),
		tfStrConst("2020-06-15 12:34:56.123456"),
		tfStrConst("2020-06-15 12:34:56.123"),
		tfStrConst("2018-11-04 00:30:00"),
		tfStrConst("2019-02-17 00:30:00"),
		tfStrConst("1970-01-01 00:00:01"),
		tfStrConst("3001-01-18 23:59:59.999999"),
		tfStrConst("3001-01-19 03:14:08"),
		tfStrConst("0000-00-00 00:00:00"),
		tfStrConst("bad-time"),
		tfIntConst(20200615),
		tfIntConst(20200615123456),
		tfDecConst("20200615123456.123456", 20, 6),
		tfDecConst("20200615123456", 14, 0),
		tfFloatConst(20200615123456.5, 1),
		tfTimeConst(mysql.TypeDatetime, "2020-06-15 12:34:56", 0),
		tfTimeConst(mysql.TypeDatetime, "2020-06-15 12:34:56.123456", 6),
		tfTimeConst(mysql.TypeTimestamp, "2020-06-15 12:34:56.123", 3),
		tfTimeConst(mysql.TypeDate, "2020-06-15", 0),
		tfDurConst(12*3600*1e9+34*60*1e9+56*1e9, 0),
		tfDurConst(12*3600*1e9+500_000_000, 3),
		tfNullConst(),
	}
	for i, a := range unixConstArgs {
		tz := tzs[i%len(tzs)]
		vg.Add("unix_ts_const", "tzbuild", i%3, ast.UnixTimestamp, []any{a},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), cols, cleanRows, nil)
	}
	// Empty chunk + wrong arity
	vg.Add("unix_ts_empty", "tzbuild", 0, ast.UnixTimestamp, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("unix_ts_empty", "tzbuild", 0, ast.UnixTimestamp, []any{[]any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("unix_ts_err", "tzbuild", 0, ast.UnixTimestamp, []any{tfIntConst(1), tfIntConst(2)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 3. FROM_UNIXTIME (1-arg & 2-arg, decimal/int/float/string/null/datetime args, format strings) ----
	// 1-arg column inputs across types & TZs
	for _, ci := range []int{4, 5, 6, 7, 8, 0, 1, 9, 10} {
		for ti, tz := range tzs {
			var s any
			if (ci+ti)%3 == 0 {
				s = sel
			}
			vg.Add("from_unix_1_col", "tzbuild", (ci+ti)%3, ast.FromUnixTime, []any{[]any{"col", ci}},
				tfCtx(mysql.ModeNone, tz, 0, defaultLevels), cols, rows, s)
		}
	}
	// 1-arg constants (covering string decimal precision adjustment, int, decimal, float, bounds, negative, NULL)
	fromUnix1Consts := []any{
		tfIntConst(0),
		tfIntConst(1),
		tfIntConst(1592224496),
		tfIntConst(2147483647),
		tfIntConst(32536771199),
		tfIntConst(32536771200),
		tfIntConst(-1),
		tfDecConst("0.000000", 10, 6),
		tfDecConst("1592224496.123456", 20, 6),
		tfDecConst("1592224496.9999999", 21, 7),
		tfDecConst("32536771199.999999", 20, 6),
		tfDecConst("32536771199.9999999", 21, 7),
		tfDecConst("-0.000001", 10, 6),
		tfFloatConst(1592224496.5, 2),
		tfFloatConst(1592224496.1234567, types.UnspecifiedLength),
		tfStrConst("1592224496"),
		tfStrConst("1592224496.123456"),
		tfStrConst("1592224496.123456789"),
		tfStrConst("0"),
		tfStrConst("-5"),
		tfStrConst("abc"),
		tfStrConst("1592224496.5abc"),
		tfNullConst(),
	}
	for i, a := range fromUnix1Consts {
		tz := tzs[i%len(tzs)]
		vg.Add("from_unix_1_const", "tzbuild", i%3, ast.FromUnixTime, []any{a},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), cols, cleanRows, nil)
	}
	// 2-arg FROM_UNIXTIME (column + const format, const + col format, col + col, error order)
	fmts := []string{"%Y-%m-%d %H:%i:%s", "%Y-%m-%d %H:%i:%s.%f", "%W %M %e %Y", "", "%x"}
	for fi, fmtStr := range fmts {
		tz := tzs[fi%len(tzs)]
		vg.Add("from_unix_2_col", "tzbuild", fi%3, ast.FromUnixTime, []any{[]any{"col", 7}, tfStrConst(fmtStr)},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), cols, rows, nil)
		vg.Add("from_unix_2_col", "tzbuild", (fi+1)%3, ast.FromUnixTime, []any{[]any{"col", 4}, tfStrConst(fmtStr)},
			tfCtx(mysql.ModeNone, tz, 0, defaultLevels), cols, rows, sel)
	}
	// Non-const format column & bad arg0 + NULL arg1 (verifies OwnArgs evaluation order)
	vg.Add("from_unix_2_order", "tzbuild", 1, ast.FromUnixTime, []any{[]any{"col", 4}, []any{"col", 11}},
		tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, defaultLevels), cols, rows, nil)
	vg.Add("from_unix_2_order", "tzbuild", 1, ast.FromUnixTime, []any{[]any{"col", 4}, tfNullConst()},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("from_unix_2_order", "tzbuild", 1, ast.FromUnixTime, []any{tfNullConst(), []any{"col", 4}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	vg.Add("from_unix_empty", "tzbuild", 0, ast.FromUnixTime, []any{[]any{"col", 7}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("from_unix_empty", "tzbuild", 0, ast.FromUnixTime, []any{[]any{"col", 7}, tfStrConst("%Y-%m-%d")},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	// Wrong arity
	vg.Add("from_unix_err", "tzbuild", 0, ast.FromUnixTime, []any{},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("from_unix_err", "tzbuild", 0, ast.FromUnixTime, []any{tfIntConst(1), tfStrConst("%Y"), tfIntConst(3)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 4. CONVERT_TZ (3-arg: IANA, offsets +14:00/-13:59/out-of-range, DST gap/overlap, fsp/getDecimal, row vs vec errors) ----
	tzPairs := [][2]string{
		{"UTC", "+08:00"},
		{"+00:00", "+10:00"},
		{"+14:00", "-13:59"},
		{"-13:59", "+14:00"},
		{"+14:01", "UTC"},       // invalid offset (> +14:00)
		{"-14:00", "UTC"},       // invalid offset (<= -14:00)
		{"+08:60", "UTC"},       // invalid minutes
		{"America/Sao_Paulo", "UTC"},
		{"UTC", "America/Sao_Paulo"},
		{"America/New_York", "Asia/Tokyo"},
		{"+05:30", "-03:30"},
		{"", "UTC"},             // empty tz -> NULL
		{"Invalid/Zone", "UTC"}, // invalid tz -> NULL
		{"UTC", "Invalid/Zone"},
	}
	for i, pair := range tzPairs {
		colIdx := []int{0, 1, 2, 3, 4, 5, 7}[i%7]
		var s any
		if i%3 == 1 {
			s = sel
		}
		vg.Add("convert_tz_col", "tzbuild", i%3, ast.ConvertTz,
			[]any{[]any{"col", colIdx}, tfStrConst(pair[0]), tfStrConst(pair[1])},
			tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, defaultLevels), cols, rows, s)
	}
	// Non-const from_tz / to_tz columns (col 11 & col 12) + strict mode (exercises row-swallow vs vec-propagate)
	vg.Add("convert_tz_dyn", "tzbuild", 1, ast.ConvertTz,
		[]any{[]any{"col", 1}, []any{"col", 11}, []any{"col", 12}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	vg.Add("convert_tz_dyn", "tzbuild", 1, ast.ConvertTz,
		[]any{[]any{"col", 4}, []any{"col", 11}, []any{"col", 12}},
		tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, defaultLevels), cols, rows, sel)
	vg.Add("convert_tz_strict", "tzbuild", 1, ast.ConvertTz,
		[]any{[]any{"col", 4}, tfStrConst("UTC"), tfStrConst("+08:00")},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, nil)
	// Constant datetime + fsp/getDecimal coverage (string, decimal, float, datetime, date, int, null)
	convConsts := []any{
		tfStrConst("2020-06-15 12:34:56"),
		tfStrConst("2020-06-15 12:34:56.123456"),
		tfStrConst("2018-11-04 00:30:00"),
		tfStrConst("2019-02-17 00:30:00"),
		tfStrConst("1969-12-31 23:59:59"),
		tfStrConst("2038-01-19 03:14:07"),
		tfStrConst("3001-01-18 23:59:59.999999"),
		tfStrConst("0000-00-00 00:00:00"),
		tfStrConst("2020-00-10 00:00:00"),
		tfStrConst("not-a-datetime"),
		tfIntConst(20200615123456),
		tfDecConst("20200615123456.1234", 20, 4),
		tfFloatConst(20200615123456.5, 2),
		tfTimeConst(mysql.TypeDatetime, "2020-06-15 12:34:56.12", 2),
		tfTimeConst(mysql.TypeDate, "2020-06-15", 0),
		tfNullConst(),
	}
	for i, a := range convConsts {
		pair := tzPairs[i%len(tzPairs)]
		vg.Add("convert_tz_const", "tzbuild", i%3, ast.ConvertTz,
			[]any{a, tfStrConst(pair[0]), tfStrConst(pair[1])},
			tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, defaultLevels), cols, cleanRows, nil)
	}
	// Empty chunk + NULL tz + wrong arity
	vg.Add("convert_tz_empty", "tzbuild", 0, ast.ConvertTz,
		[]any{[]any{"col", 0}, tfStrConst("UTC"), tfStrConst("+08:00")},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("convert_tz_null_tz", "tzbuild", 1, ast.ConvertTz,
		[]any{[]any{"col", 0}, tfNullConst(), tfStrConst("+08:00")},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("convert_tz_null_tz", "tzbuild", 1, ast.ConvertTz,
		[]any{[]any{"col", 0}, tfStrConst("UTC"), tfNullConst()},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("convert_tz_err", "tzbuild", 0, ast.ConvertTz,
		[]any{tfStrConst("2020-06-15 12:34:56"), tfStrConst("UTC")},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 5. Clone records covering all 6 TIME4 signatures ----
	steps := []int{0, 1, 2, 3, 1, 2}
	cloneCases := []struct {
		name string
		args []any
		tz   string
		sel  any
	}{
		{ast.UnixTimestamp, []any{}, "UTC", nil},
		{ast.UnixTimestamp, []any{[]any{"col", 0}}, "America/Sao_Paulo", sel},
		{ast.UnixTimestamp, []any{[]any{"col", 1}}, "+08:00", nil},
		{ast.FromUnixTime, []any{[]any{"col", 7}}, "America/Sao_Paulo", sel},
		{ast.FromUnixTime, []any{[]any{"col", 7}, tfStrConst("%Y-%m-%d %H:%i:%s.%f")}, "+08:00", nil},
		{ast.ConvertTz, []any{[]any{"col", 1}, tfStrConst("America/Sao_Paulo"), tfStrConst("+08:00")}, "UTC", sel},
	}
	for _, cc := range cloneCases {
		for variant := range 2 {
			vg.Add("time4_clone", "timeclone", variant, cc.name, cc.args,
				tfCtx(mysql.ModeNone, cc.tz, 0, defaultLevels), cols, rows, cc.sel, steps)
		}
	}
}

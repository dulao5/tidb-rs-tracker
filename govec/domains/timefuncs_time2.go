package domains

// Domain "timefuncs", TIME2 (appended after TIME1; earlier records are unchanged):
// DATE_FORMAT, GET_FORMAT, STR_TO_DATE (Date/Datetime/Duration), and TIME_FORMAT.

import (
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/errctx"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func time2FormatGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "dateFormatFunctionClass.getFunction",
		tm + "builtinDateFormatSig.evalString",
		tv + "builtinDateFormatSig.vectorized",
		tv + "builtinDateFormatSig.vecEvalString",
		tm + "getFormatFunctionClass.getFunction",
		tm + "builtinGetFormatSig.evalString",
		tv + "builtinGetFormatSig.vectorized",
		tv + "builtinGetFormatSig.vecEvalString",
		tv + "builtinGetFormatSig.getFormat",
		tm + "strToDateFunctionClass.getRetTp",
		tm + "strToDateFunctionClass.getFunction",
		tm + "builtinStrToDateDateSig.evalTime",
		tv + "builtinStrToDateDateSig.vectorized",
		tv + "builtinStrToDateDateSig.vecEvalTime",
		tm + "builtinStrToDateDatetimeSig.evalTime",
		tv + "builtinStrToDateDatetimeSig.vectorized",
		tv + "builtinStrToDateDatetimeSig.vecEvalTime",
		tm + "builtinStrToDateDurationSig.evalDuration",
		tv + "builtinStrToDateDurationSig.vectorized",
		tv + "builtinStrToDateDurationSig.vecEvalDuration",
		tm + "timeFormatFunctionClass.getFunction",
		tm + "builtinTimeFormatSig.evalString",
		tm + "builtinTimeFormatSig.formatTime",
		tv + "builtinTimeFormatSig.vectorized",
		tv + "builtinTimeFormatSig.vecEvalString",
	}
}

func time2CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinDateFormatSig.Clone",
		tm + "builtinGetFormatSig.Clone",
		tm + "builtinStrToDateDateSig.Clone",
		tm + "builtinStrToDateDatetimeSig.Clone",
		tm + "builtinStrToDateDurationSig.Clone",
		tm + "builtinTimeFormatSig.Clone",
	}
}

func init() {
	timefuncsCoverage["fmtbuild"] = vec.Coverage{Min: 120, GoFuncs: time2FormatGoFuncs()}
	c := timefuncsCoverage["timeclone"]
	c.GoFuncs = append(c.GoFuncs, time2CloneGoFuncs()...)
	timefuncsCoverage["timeclone"] = c
}

func tfStrRows(vals []any) ([]any, [][]any) {
	ft := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	rows := make([][]any, len(vals))
	for i, v := range vals {
		if v == nil {
			rows[i] = []any{[]any{types.KindNull}}
		} else {
			rows[i] = []any{[]any{types.KindString, vec.GoString(v.(string)), charset.CollationUTF8MB4}}
		}
	}
	return []any{ft}, rows
}

func tfTwoStrRows(pairs [][2]any) ([]any, [][]any) {
	ft := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	rows := make([][]any, len(pairs))
	for i, p := range pairs {
		row := make([]any, 2)
		for j := range 2 {
			if p[j] == nil {
				row[j] = []any{types.KindNull}
			} else {
				row[j] = []any{types.KindString, vec.GoString(p[j].(string)), charset.CollationUTF8MB4}
			}
		}
		rows[i] = row
	}
	return []any{ft, ft}, rows
}

func tfIntRows(vals []any) ([]any, [][]any) {
	ft := sfFtIn(types.NewFieldType(mysql.TypeLonglong))
	rows := make([][]any, len(vals))
	for i, v := range vals {
		if v == nil {
			rows[i] = []any{[]any{types.KindNull}}
		} else {
			rows[i] = []any{[]any{types.KindInt64, v.(int64)}}
		}
	}
	return []any{ft}, rows
}

func tfRealRows(vals []any) ([]any, [][]any) {
	ft := sfFtIn(types.NewFieldType(mysql.TypeDouble))
	rows := make([][]any, len(vals))
	for i, v := range vals {
		if v == nil {
			rows[i] = []any{[]any{types.KindNull}}
		} else {
			rows[i] = []any{[]any{types.KindFloat64, v.(uint64)}}
		}
	}
	return []any{ft}, rows
}

func timefuncsGenerateTime2(vg *vec.Gen, _ *rand.Rand) {
	defaultLevels := [7]int{}
	warnLevels := [7]int{
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
		int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn), int(errctx.LevelWarn),
	}
	strictLevels := [7]int{
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
		int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError), int(errctx.LevelError),
	}
	tzs := []string{"UTC", "Asia/Shanghai", "America/Sao_Paulo"}

	// 1. GET_FORMAT: full 4x5 matrix + invalid/lowercase/NULL cases (const & col).
	gfTypes := []string{"DATE", "DATETIME", "TIMESTAMP", "TIME", "date", "UNKNOWN", ""}
	gfLocs := []string{"USA", "JIS", "ISO", "EUR", "INTERNAL", "usa", "OTHER", ""}
	for i, ft := range gfTypes {
		for j, loc := range gfLocs {
			if (i >= 4 || j >= 5) && (i+j)%3 != 0 {
				continue
			}
			cols, rows := tfRows(2)
			vg.Add("get_format", "fmtbuild", (i+j)%3, ast.GetFormat, []any{tfStrConst(ft), tfStrConst(loc)},
				tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		}
	}
	{
		pairs := [][2]any{
			{"DATE", "USA"}, {"DATE", "JIS"}, {"DATE", "ISO"}, {"DATE", "EUR"}, {"DATE", "INTERNAL"},
			{"DATETIME", "USA"}, {"DATETIME", "EUR"}, {"TIMESTAMP", "ISO"}, {"TIMESTAMP", "INTERNAL"},
			{"TIME", "USA"}, {"TIME", "EUR"}, {"TIME", "INTERNAL"}, {"TIME", "UNKNOWN"},
			{nil, "USA"}, {"DATE", nil}, {"bad", "USA"},
		}
		cols, rows := tfTwoStrRows(pairs)
		vg.Add("get_format_col", "fmtbuild", 0, ast.GetFormat, []any{[]any{"col", 0}, []any{"col", 1}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("get_format_col_sel", "fmtbuild", 0, ast.GetFormat, []any{[]any{"col", 0}, []any{"col", 1}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, []int{0, 5, 9, 13, 14, 15})
		// Wrong arg count
		vg.Add("get_format_edge", "fmtbuild", 0, ast.GetFormat, []any{tfStrConst("DATE")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	}

	// 2. DATE_FORMAT: specifiers, "0" mask, zero/invalid dates from string/int/real, SQLModes, strict/warn levels.
	dfMasks := []string{
		"%Y-%m-%d %H:%i:%s.%f",
		"%W %a %M %b %D %e %c %j %w %k %h %I %l %p %r %T %%",
		"%U %u %V %v %X %x %y %S %s",
		"0",
		"literal-%Y-end",
		"",
	}
	{
		strVals := []any{
			"2020-01-02 03:04:05.123456",
			"2024-02-29 23:59:59",
			"2000-12-31 00:00:00",
			"0000-00-00",
			"0000-00-00 00:00:00",
			"2020-00-01",
			"2020-01-00",
			"not-a-date",
			nil,
		}
		cols, rows := tfStrRows(strVals)
		for i, mask := range dfMasks {
			lv := warnLevels
			if i%2 == 1 {
				lv = defaultLevels
			}
			vg.Add("date_format_str", "fmtbuild", i%3, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst(mask)},
				tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, lv), cols, rows, nil)
		}
		// Strict error level on invalid/zero dates
		vg.Add("date_format_strict", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d")},
			tfCtx(mysql.ModeStrictTransTables|mysql.ModeNoZeroDate, "UTC", 0, strictLevels), cols, rows, []int{0, 3, 7})
		// Zero int (0 -> NULL without warning) and zero real (0.0 -> NULL without warning)
		intCols, intRows := tfIntRows([]any{int64(0), int64(20200102), int64(20200102030405), int64(99999999), nil})
		vg.Add("date_format_int", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), intCols, intRows, nil)
		vg.Add("date_format_int_mask0", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("0")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), intCols, intRows, nil)
		realCols, realRows := tfRealRows([]any{uint64(0), uint64(0x417343e460000000), nil})
		vg.Add("date_format_real", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), realCols, realRows, nil)
		// Column format mask + NULL format mask
		pairCols, pairRows := tfTwoStrRows([][2]any{
			{"2020-01-02 03:04:05", "%Y/%m/%d"},
			{"2020-01-02 03:04:05", "0"},
			{"2020-01-02 03:04:05", nil},
			{nil, "%Y"},
			{"0000-00-00", "0"},
			{"0000-00-00", "%Y"},
		})
		vg.Add("date_format_colmask", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, []any{"col", 1}},
			tfCtx(mysql.ModeNone, "Asia/Shanghai", 0, warnLevels), pairCols, pairRows, nil)
		vg.Add("date_format_const", "fmtbuild", 1, ast.DateFormat, []any{tfStrConst("2020-01-02 03:04:05.654321"), tfStrConst("%Y-%m-%d %H:%i:%s.%f")},
			tfCtx(mysql.ModeNone, "America/Sao_Paulo", 0, defaultLevels), cols, rows, nil)
		vg.Add("date_format_nullmask", "fmtbuild", 1, ast.DateFormat, []any{tfStrConst("2020-01-02"), tfNullConst()},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("date_format_edge", "fmtbuild", 0, ast.DateFormat, []any{tfStrConst("2020-01-02")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	}

	// 3. STR_TO_DATE: Date, Datetime (fsp=0 and fsp=6), Duration (fsp=0 and fsp=6), non-const format, NULL/int format, NO_ZERO_DATE row vs vec.
	stdCases := []struct {
		src  string
		fmt  string
		vals []any
	}{
		{"std_date", "%d,%m,%Y", []any{"01,5,2013", "29,02,2024", "00,00,0000", "00,05,2013", "01,00,2013", "31,02,2023", "bad", nil}},
		{"std_date_iso", "%Y-%m-%d", []any{"2020-01-02", "0000-00-00", "2020-00-01", "2020-01-00", "invalid", nil}},
		{"std_dt", "%Y-%m-%d %H:%i:%s", []any{"2020-01-02 03:04:05", "0000-00-00 00:00:00", "2020-00-01 12:00:00", "bad", nil}},
		{"std_dt_fsp", "%Y-%m-%d %H:%i:%s.%f", []any{"2020-01-02 03:04:05.123456", "2020-01-02 03:04:05.5", "0000-00-00 00:00:00.000000", "bad", nil}},
		{"std_dur", "%H:%i:%s", []any{"12:34:56", "00:00:00", "23:59:59", "bad", nil}},
		{"std_dur_fsp", "%h:%i:%s.%f %p", []any{"09:30:17.123456 AM", "09:30:17.5 PM", "12:00:00.000000 AM", "bad", nil}},
		{"std_monthname", "%M %d,%Y", []any{"May 1,2013", "February 29,2024", "Nope 1,2020", nil}},
	}
	for i, tc := range stdCases {
		cols, rows := tfStrRows(tc.vals)
		vg.Add(tc.src, "fmtbuild", i%3, ast.StrToDate, []any{[]any{"col", 0}, tfStrConst(tc.fmt)},
			tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, warnLevels), cols, rows, nil)
		vg.Add(tc.src+"_nozero", "fmtbuild", 0, ast.StrToDate, []any{[]any{"col", 0}, tfStrConst(tc.fmt)},
			tfCtx(mysql.ModeNoZeroDate, "UTC", 0, warnLevels), cols, rows, nil)
		vg.Add(tc.src+"_nozero_strict", "fmtbuild", 0, ast.StrToDate, []any{[]any{"col", 0}, tfStrConst(tc.fmt)},
			tfCtx(mysql.ModeNoZeroDate|mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, []int{0, 2})
	}
	// Non-constant format (column), NULL constant format, integer constant format, wrong arg count.
	{
		pairCols, pairRows := tfTwoStrRows([][2]any{
			{"2020-01-02", "%Y-%m-%d"},
			{"2020-01-02 03:04:05.123", "%Y-%m-%d %H:%i:%s.%f"},
			{"12:34:56", "%H:%i:%s"},
			{"0000-00-00", "%Y-%m-%d"},
			{"bad", "%Y-%m-%d"},
			{nil, "%Y-%m-%d"},
			{"2020-01-02", nil},
		})
		vg.Add("std_colfmt", "fmtbuild", 0, ast.StrToDate, []any{[]any{"col", 0}, []any{"col", 1}},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), pairCols, pairRows, nil)
		vg.Add("std_colfmt_nozero", "fmtbuild", 0, ast.StrToDate, []any{[]any{"col", 0}, []any{"col", 1}},
			tfCtx(mysql.ModeNoZeroDate, "UTC", 0, warnLevels), pairCols, pairRows, []int{0, 1, 3, 4})
		vg.Add("std_nullfmt", "fmtbuild", 1, ast.StrToDate, []any{tfStrConst("2020-01-02"), tfNullConst()},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), pairCols, pairRows, nil)
		vg.Add("std_intfmt", "fmtbuild", 1, ast.StrToDate, []any{tfStrConst("2020"), tfIntConst(2020)},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), pairCols, pairRows, nil)
		vg.Add("std_edge", "fmtbuild", 0, ast.StrToDate, []any{tfStrConst("2020-01-02")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), pairCols, pairRows, nil)
	}

	// 4. TIME_FORMAT: valid durations, >24h, negative, fractional, invalid strings (warn & strict), column masks.
	{
		durStrs := []any{
			"100:00:00",
			"22:23:00",
			"00:00:00",
			"12:34:56.123456",
			"-12:34:56",
			"838:59:59",
			"not-a-time",
			nil,
		}
		cols, rows := tfStrRows(durStrs)
		for i, mask := range []string{"%H %k %h %I %l", "%H:%i:%s.%f %p %r %T", "%h:%i %p", ""} {
			vg.Add("time_format_str", "fmtbuild", i%3, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst(mask)},
				tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, warnLevels), cols, rows, nil)
		}
		// Strict error on invalid time string -> triggers VecEvalDuration error -> vecEvalStringByRows fallback!
		vg.Add("time_format_strict_invalid", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows, []int{0, 6})
		// Int duration column (valid + invalid)
		intCols, intRows := tfIntRows([]any{int64(123456), int64(0), int64(8385959), int64(9999999), nil})
		vg.Add("time_format_int", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), intCols, intRows, nil)
		vg.Add("time_format_int_strict", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), intCols, intRows, []int{0, 3})
		// Column mask + const + NULL mask + wrong arity
		pairCols, pairRows := tfTwoStrRows([][2]any{
			{"100:00:00", "%H %h %p"},
			{"12:34:56.789", "%H:%i:%s.%f"},
			{"12:34:56", nil},
			{nil, "%H:%i:%s"},
		})
		vg.Add("time_format_colmask", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, []any{"col", 1}},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), pairCols, pairRows, nil)
		vg.Add("time_format_const", "fmtbuild", 1, ast.TimeFormat, []any{tfStrConst("100:00:00"), tfStrConst("%H %k %h %I %l")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("time_format_edge", "fmtbuild", 0, ast.TimeFormat, []any{tfStrConst("12:34:56")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		// Overflow duration strings ("999:00:00", "-999:00:00") under warn and strict error levels.
		ovCols, ovRows := tfStrRows([]any{"999:00:00", "-999:00:00", "838:59:59.9999999", "12:34:56", nil})
		vg.Add("time_format_overflow_warn", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), ovCols, ovRows, nil)
		vg.Add("time_format_overflow_strict", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), ovCols, ovRows, nil)
		// Empty 0-row chunks for all 4 functions.
		eCols, eRows := tfStrRows([]any{})
		vg.Add("fmt_empty_df", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), eCols, eRows, nil)
		vg.Add("fmt_empty_tf", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), eCols, eRows, nil)
		vg.Add("fmt_empty_std", "fmtbuild", 0, ast.StrToDate, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d")},
			tfCtx(mysql.ModeNoZeroDate, "UTC", 0, defaultLevels), eCols, eRows, nil)
		vg.Add("fmt_empty_gf", "fmtbuild", 0, ast.GetFormat, []any{[]any{"col", 0}, tfStrConst("USA")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), eCols, eRows, nil)
	}

	// 4b. Additional DATE_FORMAT, STR_TO_DATE, and GET_FORMAT combinations (specifiers, DECIMAL, SQLModes, nested fn).
	{
		decFt := sfFtIn(castFt(mysql.TypeNewDecimal, 0, 22, 6))
		decRows := [][]any{
			{[]any{types.KindMysqlDecimal, "0.000000"}},
			{[]any{types.KindMysqlDecimal, "20200102.000000"}},
			{[]any{types.KindMysqlDecimal, "20200102030405.123456"}},
			{[]any{types.KindMysqlDecimal, "123456.789"}},
			{[]any{types.KindNull}},
		}
		vg.Add("date_format_dec", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d %H:%i:%s.%f")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), []any{decFt}, decRows, nil)
		vg.Add("time_format_dec", "fmtbuild", 0, ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s.%f")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), []any{decFt}, decRows, nil)
		// Nested DATE_FORMAT(col, GET_FORMAT(DATE, loc))
		sCols, sRows := tfStrRows([]any{"2020-01-02 03:04:05", "2024-02-29 15:30:45", nil})
		for i, loc := range []string{"USA", "JIS", "ISO", "EUR", "INTERNAL"} {
			vg.Add("df_with_gf", "fmtbuild", i%3, ast.DateFormat,
				[]any{[]any{"col", 0}, []any{"fn", ast.GetFormat, []any{tfStrConst("DATE"), tfStrConst(loc)}}},
				tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, warnLevels), sCols, sRows, nil)
			vg.Add("tf_with_gf", "fmtbuild", i%3, ast.TimeFormat,
				[]any{[]any{"col", 0}, []any{"fn", ast.GetFormat, []any{tfStrConst("TIME"), tfStrConst(loc)}}},
				tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, warnLevels), sCols, sRows, nil)
		}
		// More STR_TO_DATE format specifiers & SQLModes
		extraStd := []struct {
			fmt  string
			vals []any
		}{
			{"%Y%m%d", []any{"20200102", "20240229", "00000000", "20201301", nil}},
			{"%b %e, %Y", []any{"Jan 2, 2020", "Feb 29, 2024", "Dec 31, 1999", "Foo 1, 2020"}},
			{"%a %W %Y-%m-%d", []any{"Thu Thursday 2020-01-02", "Mon Monday 2024-01-01", "bad"}},
			{"%Y %j", []any{"2020 001", "2020 366", "2021 366", "2020 000"}},
			{"%X %V %W", []any{"2020 01 Sunday", "2020 52 Sunday", "2020 53 Sunday"}},
			{"%x %v %W", []any{"2020 01 Monday", "2020 53 Monday", "2021 01 Monday"}},
			{"%r", []any{"12:00:00 AM", "12:00:00 PM", "01:02:03 PM", "13:00:00 PM"}},
			{"%T", []any{"00:00:00", "23:59:59", "24:00:00", "12:34:56"}},
			{"%Y-%m-%d %T.%f", []any{"2020-01-02 03:04:05.123456", "2020-01-02 03:04:05.000001"}},
			{"%Y-%m-%d", []any{"2020-02-31", "2020-04-31", "2020-00-01", "2020-01-00"}},
		}
		modes := []mysql.SQLMode{mysql.ModeNone, mysql.ModeNoZeroDate, mysql.ModeNoZeroInDate, mysql.ModeAllowInvalidDates}
		for i, es := range extraStd {
			c, r := tfStrRows(es.vals)
			vg.Add("std_extra", "fmtbuild", i%3, ast.StrToDate, []any{[]any{"col", 0}, tfStrConst(es.fmt)},
				tfCtx(modes[i%len(modes)], tzs[i%len(tzs)], 0, warnLevels), c, r, nil)
			vg.Add("std_extra_strict", "fmtbuild", 0, ast.StrToDate, []any{[]any{"col", 0}, tfStrConst(es.fmt)},
				tfCtx(modes[(i+1)%len(modes)]|mysql.ModeStrictTransTables, "UTC", 0, strictLevels), c, r, nil)
		}
		// DATE_FORMAT under NO_ZERO_IN_DATE & ALLOW_INVALID_DATES
		zCols, zRows := tfStrRows([]any{"0000-00-00", "2020-00-01", "2020-01-00", "2020-02-30", "2020-01-02"})
		for i, m := range modes {
			vg.Add("df_modes", "fmtbuild", 0, ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d")},
				tfCtx(m, tzs[i%len(tzs)], 0, warnLevels), zCols, zRows, nil)
		}
	}

	// 5. Clone records for all 6 TIME2 signatures.
	steps := []int{0, 1, 2, 3, 1, 2}
	{
		sCols, sRows := tfStrRows([]any{"2020-01-02 03:04:05", "0000-00-00", nil})
		dCols, dRows := tfStrRows([]any{"01,5,2013", "00,00,0000", nil})
		tCols, tRows := tfStrRows([]any{"100:00:00", "12:34:56.5", nil})
		gCols, gRows := tfTwoStrRows([][2]any{{"DATE", "USA"}, {"TIME", "EUR"}, {nil, "ISO"}})

		cloneItems := []struct {
			name string
			args []any
			cols []any
			rows [][]any
			mode mysql.SQLMode
		}{
			{ast.DateFormat, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d %H:%i")}, sCols, sRows, mysql.ModeNone},
			{ast.GetFormat, []any{[]any{"col", 0}, []any{"col", 1}}, gCols, gRows, mysql.ModeNone},
			{ast.StrToDate, []any{[]any{"col", 0}, tfStrConst("%d,%m,%Y")}, dCols, dRows, mysql.ModeNoZeroDate},
			{ast.StrToDate, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d %H:%i:%s")}, sCols, sRows, mysql.ModeNone},
			{ast.StrToDate, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s")}, tCols, tRows, mysql.ModeNone},
			{ast.TimeFormat, []any{[]any{"col", 0}, tfStrConst("%H:%i:%s.%f")}, tCols, tRows, mysql.ModeNone},
		}
		for i, tc := range cloneItems {
			for variant := range 2 {
				vg.Add("time2_clone", "timeclone", variant, tc.name, tc.args,
					tfCtx(tc.mode, tzs[(i+variant)%len(tzs)], 0, warnLevels), tc.cols, tc.rows, nil, steps)
			}
		}
	}

	// 6. TIME_FORMAT cast-wrapper strict-mode cases (CastTimeAsDuration, nested CastDurationAsDuration,
	// CastJSONAsDuration, overflow CastRealAsDuration / CastDecimalAsDuration).
	{
		// 6a. CastTimeAsDuration wrapping DATE literal '0000-00-00' and STR_TO_DATE under strictLevels.
		sCols, sRows := tfStrRows([]any{"2020-01-02", "0000-00-00", "bad", nil})
		vg.Add("time_format_datelit_strict", "fmtbuild", 0, ast.TimeFormat,
			[]any{[]any{"fn", ast.DateLiteral, []any{tfStrConst("0000-00-00")}}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables|mysql.ModeNoZeroDate, "UTC", 0, strictLevels), sCols, sRows, []int{0})
		vg.Add("time_format_strtodate_strict", "fmtbuild", 0, ast.TimeFormat,
			[]any{[]any{"fn", ast.StrToDate, []any{[]any{"col", 0}, tfStrConst("%Y-%m-%d")}}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables|mysql.ModeNoZeroDate, "UTC", 0, strictLevels), sCols, sRows, nil)

		// 6b. Nested CastDurationAsDuration: CAST(CAST(col AS TIME(6)) AS TIME(0)) under strictLevels.
		durFt6 := sfFtIn(castFt(mysql.TypeDuration, 0, -1, 6))
		durFt0 := sfFtIn(castFt(mysql.TypeDuration, 0, -1, 0))
		nestedCols, nestedRows := tfStrRows([]any{"999:00:00", "-999:00:00", "12:34:56.789", "not-a-time", nil})
		nestedCast := []any{"cast", durFt0, []any{"cast", durFt6, []any{"col", 0}}}
		vg.Add("time_format_nested_cast_strict_ov", "fmtbuild", 0, ast.TimeFormat,
			[]any{nestedCast, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), nestedCols, nestedRows, []int{0, 1, 2, 4})
		vg.Add("time_format_nested_cast_strict_bad", "fmtbuild", 0, ast.TimeFormat,
			[]any{nestedCast, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), nestedCols, nestedRows, []int{3})

		// 6c. CastJSONAsDuration: string JSON ('"999:00:00"' -> '838:59:59', '"not-a-time"' -> '00:00:00')
		// vs non-string JSON (123 -> 1292 error) under strictLevels & warnLevels.
		jsonFt := sfFtIn(castFt(mysql.TypeJSON, 0, -1, 0))
		jsonRows := [][]any{
			{castJSONIn(`"999:00:00"`)},
			{castJSONIn(`"not-a-time"`)},
			{castJSONIn(`"12:34:56"`)},
			{castJSONIn(`123`)},
			{[]any{types.KindNull}},
		}
		vg.Add("time_format_json_warn", "fmtbuild", 0, ast.TimeFormat,
			[]any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeNone, "UTC", 0, warnLevels), []any{jsonFt}, jsonRows, nil)
		vg.Add("time_format_json_strict_str", "fmtbuild", 0, ast.TimeFormat,
			[]any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), []any{jsonFt}, jsonRows, []int{0, 1, 2, 4})
		vg.Add("time_format_json_strict_num", "fmtbuild", 0, ast.TimeFormat,
			[]any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), []any{jsonFt}, jsonRows, []int{3})

		// 6d. Overflow DOUBLE & DECIMAL under strictLevels.
		ovRealCols, ovRealRows := tfRealRows([]any{
			uint64(0x41630da000000000), // 9990000.0 (overflow -> 838:59:59)
			uint64(0x40fe240000000000), // 123456.0
			nil,
		})
		vg.Add("time_format_real_strict_ov", "fmtbuild", 0, ast.TimeFormat,
			[]any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), ovRealCols, ovRealRows, nil)
		ovDecFt := sfFtIn(castFt(mysql.TypeNewDecimal, 0, 22, 2))
		ovDecRows := [][]any{
			{[]any{types.KindMysqlDecimal, "9990000.00"}},
			{[]any{types.KindMysqlDecimal, "123456.00"}},
			{[]any{types.KindNull}},
		}
		vg.Add("time_format_dec_strict_ov", "fmtbuild", 0, ast.TimeFormat,
			[]any{[]any{"col", 0}, tfStrConst("%H:%i:%s")},
			tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), []any{ovDecFt}, ovDecRows, nil)
	}
}

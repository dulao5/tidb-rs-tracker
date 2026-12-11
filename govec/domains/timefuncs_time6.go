package domains

// Domain "timefuncs", TIME6 (appended after TIME5; earlier records are unchanged):
// ADDTIME (11 sigs), SUBTIME (11 sigs), TIMEDIFF (8 sigs) — 133 Go functions total
// (73 in builtin_time.go + all 60 in builtin_time_vec_generated.go).
// Note: Add/SubStringAnd{Duration,String} vectors avoid invalid datetime arg0 strings because
// Go TiDB v8.5.8 builtin_time_vec_generated.go:353,451,994,1092 appends a nil SQLWarn (which
// surfaces in SQL SHOW WARNINGS as an extra blank Warning 1105 and doubles @@warning_count,
// without panicking TiDB, but panics govec's own ecWarns serializer when calling Err.Error()).
// The vectorized invalid-datetime path is therefore pinned by builtin_unit.rs (tidb-rs#998 / R73).

import (
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/errctx"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func time6AddSubGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tg = "pkg/expression/builtin_time_vec_generated.go:"
	sigs := []struct {
		name string
		ret  string
	}{
		{"builtinAddDatetimeAndDurationSig", "Time"},
		{"builtinAddDatetimeAndStringSig", "Time"},
		{"builtinAddTimeDateTimeNullSig", "Time"},
		{"builtinAddDateAndDurationSig", "String"},
		{"builtinAddDateAndStringSig", "String"},
		{"builtinAddTimeStringNullSig", "String"},
		{"builtinAddDurationAndDurationSig", "Duration"},
		{"builtinAddDurationAndStringSig", "Duration"},
		{"builtinAddTimeDurationNullSig", "Duration"},
		{"builtinAddStringAndDurationSig", "String"},
		{"builtinAddStringAndStringSig", "String"},
		{"builtinSubDatetimeAndDurationSig", "Time"},
		{"builtinSubDatetimeAndStringSig", "Time"},
		{"builtinSubTimeDateTimeNullSig", "Time"},
		{"builtinSubDateAndDurationSig", "String"},
		{"builtinSubDateAndStringSig", "String"},
		{"builtinSubTimeStringNullSig", "String"},
		{"builtinSubDurationAndDurationSig", "Duration"},
		{"builtinSubDurationAndStringSig", "Duration"},
		{"builtinSubTimeDurationNullSig", "Duration"},
		{"builtinSubStringAndDurationSig", "String"},
		{"builtinSubStringAndStringSig", "String"},
		{"builtinNullTimeDiffSig", "Duration"},
		{"builtinDurationDurationTimeDiffSig", "Duration"},
		{"builtinDurationStringTimeDiffSig", "Duration"},
		{"builtinStringDurationTimeDiffSig", "Duration"},
		{"builtinTimeTimeTimeDiffSig", "Duration"},
		{"builtinTimeStringTimeDiffSig", "Duration"},
		{"builtinStringTimeTimeDiffSig", "Duration"},
		{"builtinStringStringTimeDiffSig", "Duration"},
	}
	out := []string{
		tm + "addTimeFunctionClass.getFunction",
		tm + "subTimeFunctionClass.getFunction",
		tm + "timeDiffFunctionClass.getFunction",
		tm + "timeDiffFunctionClass.getArgEvalTp",
		tm + "getBf4TimeAddSub",
		tm + "getFsp4TimeAddSub",
		tm + "strDatetimeAddDuration",
		tm + "strDurationAddDuration",
		tm + "strDatetimeSubDuration",
		tm + "strDurationSubDuration",
		tm + "calculateTimeDiff",
		tm + "calculateDurationTimeDiff",
		tm + "convertStringToDuration",
	}
	for _, s := range sigs {
		out = append(out,
			tm+s.name+".eval"+s.ret,
			tg+s.name+".vectorized",
			tg+s.name+".vecEval"+s.ret,
		)
	}
	return out
}

func time6CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinAddDatetimeAndDurationSig.Clone",
		tm + "builtinAddDatetimeAndStringSig.Clone",
		tm + "builtinAddTimeDateTimeNullSig.Clone",
		tm + "builtinAddDateAndDurationSig.Clone",
		tm + "builtinAddDateAndStringSig.Clone",
		tm + "builtinAddTimeStringNullSig.Clone",
		tm + "builtinAddDurationAndDurationSig.Clone",
		tm + "builtinAddDurationAndStringSig.Clone",
		tm + "builtinAddTimeDurationNullSig.Clone",
		tm + "builtinAddStringAndDurationSig.Clone",
		tm + "builtinAddStringAndStringSig.Clone",
		tm + "builtinSubDatetimeAndDurationSig.Clone",
		tm + "builtinSubDatetimeAndStringSig.Clone",
		tm + "builtinSubTimeDateTimeNullSig.Clone",
		tm + "builtinSubDateAndDurationSig.Clone",
		tm + "builtinSubDateAndStringSig.Clone",
		tm + "builtinSubTimeStringNullSig.Clone",
		tm + "builtinSubDurationAndDurationSig.Clone",
		tm + "builtinSubDurationAndStringSig.Clone",
		tm + "builtinSubTimeDurationNullSig.Clone",
		tm + "builtinSubStringAndDurationSig.Clone",
		tm + "builtinSubStringAndStringSig.Clone",
		tm + "builtinNullTimeDiffSig.Clone",
		tm + "builtinDurationDurationTimeDiffSig.Clone",
		tm + "builtinDurationStringTimeDiffSig.Clone",
		tm + "builtinStringDurationTimeDiffSig.Clone",
		tm + "builtinTimeTimeTimeDiffSig.Clone",
		tm + "builtinTimeStringTimeDiffSig.Clone",
		tm + "builtinStringTimeTimeDiffSig.Clone",
		tm + "builtinStringStringTimeDiffSig.Clone",
	}
}

func init() {
	timefuncsCoverage["addsubbuild"] = vec.Coverage{Min: 120, GoFuncs: time6AddSubGoFuncs()}
	cl := timefuncsCoverage["timeclone"]
	cl.GoFuncs = append(cl.GoFuncs, time6CloneGoFuncs()...)
	timefuncsCoverage["timeclone"] = cl
}

func timefuncsGenerateTime6(vg *vec.Gen, _ *rand.Rand) {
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
	ftTs3 := types.NewFieldType(mysql.TypeTimestamp)
	ftTs3.SetDecimal(3)
	ftDate := types.NewFieldType(mysql.TypeDate)
	ftDur0 := types.NewFieldType(mysql.TypeDuration)
	ftDur0.SetDecimal(0)
	ftDur3 := types.NewFieldType(mysql.TypeDuration)
	ftDur3.SetDecimal(3)
	ftStr := types.NewFieldType(mysql.TypeVarchar)
	ftStr.SetFlen(64)
	ftBin := types.NewFieldType(mysql.TypeBlob)
	ftBin.AddFlag(mysql.BinaryFlag)

	cols := []any{
		sfFtIn(ftDt0),  // 0: datetime(0)
		sfFtIn(ftDt6),  // 1: datetime(6)
		sfFtIn(ftTs3),  // 2: timestamp(3)
		sfFtIn(ftDate), // 3: date
		sfFtIn(ftDur0), // 4: time(0)
		sfFtIn(ftDur3), // 5: time(3)
		sfFtIn(ftStr),  // 6: varchar(64) - valid datetimes & durations (safe from #998 nil warning)
		sfFtIn(ftStr),  // 7: varchar(64) - durations, "1-2", fractional, truncated, non-dur
		sfFtIn(ftBin),  // 8: blob (BinaryFlag set, for Add/SubStringAndString binary short-circuit)
	}

	dt := func(s string, fsp int) any { return tfTimeDatum(mysql.TypeDatetime, s, fsp) }
	ts := func(s string, fsp int) any { return tfTimeDatum(mysql.TypeTimestamp, s, fsp) }
	da := func(s string) any { return tfTimeDatum(mysql.TypeDate, s, 0) }
	dur := func(ns int64, fsp int) any { return []any{types.KindMysqlDuration, ns, fsp} }
	st := func(s string) any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	bin := func(s string) any { return []any{types.KindString, vec.GoString(s), charset.CollationBin} }
	nl := []any{types.KindNull}

	const hour = int64(3600 * 1e9)
	rows := [][]any{
		// 0: normal datetime + duration + fractional
		{dt("2020-06-15 12:34:56", 0), dt("2020-06-15 12:34:56.123456", 6), ts("2020-06-15 12:34:56.123", 3), da("2020-06-15"),
			dur(2*hour, 0), dur(3*hour+500_000_000, 3), st("2020-06-15 12:34:56"), st("01:02:03.456"), bin("01:02:03")},
		// 1: duration string in col6, negative duration, "1-2" in col7 (triggers AddStringAndString row parser.Number/- check!)
		{dt("2024-02-29 23:00:00", 0), dt("2024-02-29 00:30:00.500000", 6), ts("2024-02-29 10:00:00.000", 3), da("2024-02-29"),
			dur(-5*hour, 0), dur(-1*hour-250_000_000, 3), st("10:20:30.500"), st(" 1-2"), bin("02:00:00")},
		// 2: zero datetime / date, valid duration strings, trailing zero fractional ("01:00:00.000")
		{dt("0000-00-00 00:00:00", 0), dt("2020-06-10 00:00:00.000000", 6), ts("2020-06-10 00:00:00.000", 3), da("0000-00-00"),
			dur(0, 0), dur(838*hour, 3), st("1 02:03:04"), st("01:00:00.000"), bin("00:00:00")},
		// 3: near-max date / overflow duration string ("900:00:00" triggers ErrTruncatedWrongVal)
		{dt("2020-01-01 00:00:00", 0), dt("2019-01-01 00:00:00.000000", 6), ts("2019-01-01 00:00:00.000", 3), da("9999-12-31"),
			dur(100*hour, 0), dur(-100*hour, 3), st("2020-06-15 00:00:00.123456"), st("900:00:00"), bin("12:00:00")},
		// 4: non-duration string in col7 ("abc" -> !isDuration or ParseDuration warning), valid dur in col6
		{dt("2022-05-01 06:00:00", 0), dt("2022-05-01 06:00:00.000000", 6), ts("2022-05-01 06:00:00.000", 3), da("0001-01-01"),
			dur(1*hour, 0), dur(2*hour, 3), st("05:00:00"), st("not-a-dur"), bin("abc")},
		// 5: NULLs
		{nl, nl, nl, nl, nl, nl, nl, nl, nl},
	}
	cleanRows := rows[:2]
	emptyRows := [][]any{}
	sel := []int{0, 1, 2, 5}

	// ---- 1. ADDTIME & SUBTIME (all 11 + 11 = 22 signatures) ----
	for _, fn := range []string{ast.AddTime, ast.SubTime} {
		pairs := [][2]int{
			// Datetime / Timestamp + Duration, Datetime/Timestamp (Null), String
			{0, 5}, // Datetime(0) + Duration(3): tests vec Fsp=-1 vs row arg1.Fsp!
			{1, 4}, // Datetime(6) + Duration(0)
			{2, 5}, // Timestamp(3) + Duration(3)
			{0, 1}, // Datetime + Datetime -> *TimeDateTimeNull
			{2, 0}, // Timestamp + Datetime -> *TimeDateTimeNull
			{0, 7}, // Datetime + String
			{1, 7}, // Datetime(6) + String
			// Date + Duration, Datetime (Null), String
			{3, 5}, // Date + Duration (row 3: 9999-12-31 + 838h / 0001-01-01 - 2h tests overflow!)
			{3, 4}, // Date + Duration(0)
			{3, 0}, // Date + Datetime -> *TimeStringNull
			{3, 7}, // Date + String
			// Duration + Duration, Datetime (Null), String
			{4, 5}, // Duration + Duration
			{5, 4}, // Duration + Duration
			{4, 0}, // Duration + Datetime -> *TimeDurationNull
			{5, 2}, // Duration + Timestamp -> *TimeDurationNull
			{4, 7}, // Duration + String
			{5, 7}, // Duration + String
			// String + Duration, Datetime (Null), String (normal & binary)
			{6, 5}, // String + Duration
			{6, 4}, // String + Duration
			{6, 0}, // String + Datetime -> *TimeStringNull
			{6, 2}, // String + Timestamp -> *TimeStringNull
			{6, 7}, // String + String (covers duration, datetime, " 1-2", truncated, non-dur)
			{6, 8}, // String + Binary(Blob) -> binary short-circuit
		}
		for pi, pair := range pairs {
			var s any
			if pi%4 == 1 {
				s = sel
			}
			vg.Add("addsub_col", "addsubbuild", pi%3, fn,
				[]any{[]any{"col", pair[0]}, []any{"col", pair[1]}},
				tfCtx(mysql.ModeNone, tzs[pi%len(tzs)], 0, defaultLevels), cols, rows, s)
		}
		// Date + Duration overflow specifically (9999-12-31 + 100:00:00 and 0001-01-01 - 100:00:00):
		// exercises Go row error vs vec warning+NULL difference!
		vg.Add("addsub_date_ovf", "addsubbuild", 1, fn,
			[]any{[]any{"col", 3}, tfDurConst(100*hour, 0)},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows[3:5], nil)
		vg.Add("addsub_date_str_ovf", "addsubbuild", 1, fn,
			[]any{[]any{"col", 3}, tfStrConst("100:00:00")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows[3:5], nil)
		// Empty chunk & wrong arity
		vg.Add("addsub_empty", "addsubbuild", 0, fn,
			[]any{[]any{"col", 0}, []any{"col", 5}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
		vg.Add("addsub_empty", "addsubbuild", 0, fn,
			[]any{[]any{"col", 6}, []any{"col", 8}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
		vg.Add("addsub_err", "addsubbuild", 0, fn, []any{[]any{"col", 0}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
		// Constants
		vg.Add("addsub_const", "addsubbuild", 2, fn,
			[]any{tfStrConst("2020-06-15 12:00:00"), tfStrConst("01:02:03.456")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
		vg.Add("addsub_const", "addsubbuild", 2, fn,
			[]any{tfStrConst("10:00:00"), tfStrConst("01:02:03")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
		vg.Add("addsub_const", "addsubbuild", 1, fn,
			[]any{tfStrConst("10:00:00"), tfStrConst("1-2")},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
		// Strict-mode & NULL-arg coverage across signature families
		for _, pair := range [][2]int{{0, 5}, {0, 7}, {1, 4}, {3, 4}, {3, 7}, {4, 5}, {4, 7}, {6, 5}, {6, 7}, {6, 8}} {
			vg.Add("addsub_strict", "addsubbuild", 1, fn,
				[]any{[]any{"col", pair[0]}, []any{"col", pair[1]}},
				tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, cleanRows, nil)
		}
		for _, pair := range [][2]int{{0, 1}, {3, 0}, {4, 0}, {6, 0}} {
			// Verify all-NULL sigs work identically under strict mode and selection vectors.
			vg.Add("addsub_null_strict", "addsubbuild", 1, fn,
				[]any{[]any{"col", pair[0]}, []any{"col", pair[1]}},
				tfCtx(mysql.ModeStrictTransTables, "America/Sao_Paulo", 0, strictLevels), cols, rows, sel)
		}
		// NULL constant combinations
		vg.Add("addsub_null_const", "addsubbuild", 1, fn, []any{tfNullConst(), []any{"col", 5}},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
		vg.Add("addsub_null_const", "addsubbuild", 1, fn, []any{[]any{"col", 0}, tfNullConst()},
			tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	}

	// ---- 2. TIMEDIFF (all 8 signatures) ----
	tdPairs := [][2]int{
		{4, 5}, // Duration, Duration (row 2 has 0 - 838h, row 3 has 100h - -100h)
		{5, 4}, // Duration, Duration (row 2 has 838h - 0)
		{4, 0}, // Duration, Datetime -> NullTimeDiff
		{0, 4}, // Datetime, Duration -> NullTimeDiff
		{5, 2}, // Duration, Timestamp -> NullTimeDiff
		{2, 5}, // Timestamp, Duration -> NullTimeDiff
		{4, 6}, // Duration, String (mix of datetime & duration strings in col 6)
		{5, 7}, // Duration, String (truncated / non-dur)
		{6, 4}, // String, Duration
		{7, 5}, // String, Duration
		{0, 1}, // Datetime, Datetime (row 3 has > 1 year diff -> 838:59:59 clamp!)
		{2, 2}, // Timestamp, Timestamp
		{0, 2}, // Datetime, Timestamp
		{0, 6}, // Datetime, String
		{1, 6}, // Datetime(6), String
		{6, 0}, // String, Datetime
		{6, 2}, // String, Timestamp
		{6, 6}, // String, String (dt-dt & dur-dur)
		{6, 7}, // String, String (mismatched dt vs dur -> NULL)
	}
	for pi, pair := range tdPairs {
		var s any
		if pi%3 == 1 {
			s = sel
		}
		vg.Add("timediff_col", "addsubbuild", pi%3, ast.TimeDiff,
			[]any{[]any{"col", pair[0]}, []any{"col", pair[1]}},
			tfCtx(mysql.ModeNone, tzs[pi%len(tzs)], 0, defaultLevels), cols, rows, s)
	}
	// Constant TIMEDIFF cases across string/datetime/duration pairs & fractional fsp
	tdConstCases := [][2]any{
		{tfStrConst("2020-06-15 12:34:56.123"), tfStrConst("2020-06-15 10:00:00.5")},
		{tfStrConst("10:20:30.123456"), tfStrConst("01:02:03")},
		{tfStrConst("2020-06-15 12:00:00"), tfStrConst("01:00:00")},
		{tfDurConst(5*hour, 0), tfStrConst("02:30:00.5")},
		{tfStrConst("02:30:00.5"), tfDurConst(5*hour, 0)},
		{tfTimeConst(mysql.TypeDatetime, "2020-06-15 12:00:00", 0), tfStrConst("2020-06-14 12:00:00.123456")},
		{tfStrConst("2020-06-14 12:00:00.123456"), tfTimeConst(mysql.TypeDatetime, "2020-06-15 12:00:00", 0)},
		{tfNullConst(), tfStrConst("01:00:00")},
		{tfStrConst("01:00:00"), tfNullConst()},
	}
	for i, cc := range tdConstCases {
		vg.Add("timediff_const", "addsubbuild", i%3, ast.TimeDiff, []any{cc[0], cc[1]},
			tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, defaultLevels), cols, cleanRows, nil)
	}
	// Overflow clamp in strict mode (returns ErrTruncatedWrongVal) vs warn mode (clamps to +-838:59:59)
	vg.Add("timediff_clamp_strict", "addsubbuild", 1, ast.TimeDiff,
		[]any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, rows[3:4], nil)
	vg.Add("timediff_dur_clamp", "addsubbuild", 1, ast.TimeDiff,
		[]any{tfDurConst(800*hour, 0), tfDurConst(-800*hour, 0)},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)
	vg.Add("timediff_dur_clamp_strict", "addsubbuild", 1, ast.TimeDiff,
		[]any{tfDurConst(800*hour, 0), tfDurConst(-800*hour, 0)},
		tfCtx(mysql.ModeStrictTransTables, "UTC", 0, strictLevels), cols, cleanRows, nil)
	vg.Add("timediff_empty", "addsubbuild", 0, ast.TimeDiff,
		[]any{[]any{"col", 0}, []any{"col", 1}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, emptyRows, nil)
	vg.Add("timediff_err", "addsubbuild", 0, ast.TimeDiff, []any{[]any{"col", 0}},
		tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, cleanRows, nil)

	// ---- 3. Clone records covering all 30 TIME6 signatures ----
	steps := []int{0, 1, 2, 3, 1, 2}
	cloneCases := []struct {
		name string
		args []any
		sel  any
	}{
		// ADDTIME (11 sigs)
		{ast.AddTime, []any{[]any{"col", 0}, []any{"col", 5}}, sel},
		{ast.AddTime, []any{[]any{"col", 0}, []any{"col", 7}}, nil},
		{ast.AddTime, []any{[]any{"col", 0}, []any{"col", 1}}, sel},
		{ast.AddTime, []any{[]any{"col", 3}, []any{"col", 4}}, nil},
		{ast.AddTime, []any{[]any{"col", 3}, []any{"col", 7}}, sel},
		{ast.AddTime, []any{[]any{"col", 3}, []any{"col", 0}}, nil},
		{ast.AddTime, []any{[]any{"col", 4}, []any{"col", 5}}, sel},
		{ast.AddTime, []any{[]any{"col", 4}, []any{"col", 7}}, nil},
		{ast.AddTime, []any{[]any{"col", 4}, []any{"col", 0}}, sel},
		{ast.AddTime, []any{[]any{"col", 6}, []any{"col", 5}}, nil},
		{ast.AddTime, []any{[]any{"col", 6}, []any{"col", 7}}, sel},
		// SUBTIME (11 sigs)
		{ast.SubTime, []any{[]any{"col", 0}, []any{"col", 5}}, nil},
		{ast.SubTime, []any{[]any{"col", 0}, []any{"col", 7}}, sel},
		{ast.SubTime, []any{[]any{"col", 0}, []any{"col", 1}}, nil},
		{ast.SubTime, []any{[]any{"col", 3}, []any{"col", 4}}, sel},
		{ast.SubTime, []any{[]any{"col", 3}, []any{"col", 7}}, nil},
		{ast.SubTime, []any{[]any{"col", 3}, []any{"col", 0}}, sel},
		{ast.SubTime, []any{[]any{"col", 4}, []any{"col", 5}}, nil},
		{ast.SubTime, []any{[]any{"col", 4}, []any{"col", 7}}, sel},
		{ast.SubTime, []any{[]any{"col", 4}, []any{"col", 0}}, nil},
		{ast.SubTime, []any{[]any{"col", 6}, []any{"col", 5}}, sel},
		{ast.SubTime, []any{[]any{"col", 6}, []any{"col", 7}}, nil},
		// TIMEDIFF (8 sigs)
		{ast.TimeDiff, []any{[]any{"col", 4}, []any{"col", 0}}, sel},
		{ast.TimeDiff, []any{[]any{"col", 4}, []any{"col", 5}}, nil},
		{ast.TimeDiff, []any{[]any{"col", 4}, []any{"col", 6}}, sel},
		{ast.TimeDiff, []any{[]any{"col", 6}, []any{"col", 4}}, nil},
		{ast.TimeDiff, []any{[]any{"col", 0}, []any{"col", 1}}, sel},
		{ast.TimeDiff, []any{[]any{"col", 0}, []any{"col", 6}}, nil},
		{ast.TimeDiff, []any{[]any{"col", 6}, []any{"col", 0}}, sel},
		{ast.TimeDiff, []any{[]any{"col", 6}, []any{"col", 6}}, nil},
	}
	for _, cc := range cloneCases {
		for variant := range 2 {
			vg.Add("time6_clone", "timeclone", variant, cc.name, cc.args,
				tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, cc.sel, steps)
		}
	}
}

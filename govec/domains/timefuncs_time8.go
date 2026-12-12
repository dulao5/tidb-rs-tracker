package domains

// TIME8: Statement clock, SYSDATE, UTC clock, and TiDB TSO / bounded staleness functions
// (specs/D08.7-time-funcs/spec.md §20):
//   - nowFunctionClass (NOW, CURRENT_TIMESTAMP, LOCALTIME, LOCALTIMESTAMP) /
//     builtinNowWithArgSig, builtinNowWithoutArgSig
//   - currentDateFunctionClass (CURDATE, CURRENT_DATE) / builtinCurrentDateSig
//   - currentTimeFunctionClass (CURTIME, CURRENT_TIME) /
//     builtinCurrentTime0ArgSig, builtinCurrentTime1ArgSig
//   - utcDateFunctionClass / builtinUTCDateSig
//   - utcTimeFunctionClass / builtinUTCTimeWithArgSig, builtinUTCTimeWithoutArgSig
//   - utcTimestampFunctionClass / builtinUTCTimestampWithArgSig, builtinUTCTimestampWithoutArgSig
//   - sysDateFunctionClass / builtinSysDateWithFspSig, builtinSysDateWithoutFspSig
//   - tidbParseTsoFunctionClass / builtinTidbParseTsoSig
//   - tidbParseTsoLogicalFunctionClass / builtinTidbParseTsoLogicalSig
//   - tidbBoundedStalenessFunctionClass / builtinTiDBBoundedStalenessSig
//   - tidbCurrentTsoFunctionClass / builtinTiDBCurrentTsoSig
//   - Free helpers: GetStmtTimestamp, evalNowWithFsp, evalUTCTimestampWithFsp,
//     GetStmtMinSafeTime, CalAppropriateTime, calAppropriateTime, getFspByIntArg, getExpressionFsp

import (
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

type mockSafeTsStore struct {
	kv.Storage
	safeTS uint64
}

func (s mockSafeTsStore) GetMinSafeTS(_ string) uint64 {
	return s.safeTS
}

func time8ClockGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "nowFunctionClass.getFunction",
		tm + "GetStmtTimestamp",
		tm + "evalNowWithFsp",
		tm + "builtinNowWithArgSig.evalTime",
		tv + "builtinNowWithArgSig.vectorized",
		tv + "builtinNowWithArgSig.vecEvalTime",
		tm + "builtinNowWithoutArgSig.evalTime",
		tv + "builtinNowWithoutArgSig.vectorized",
		tv + "builtinNowWithoutArgSig.vecEvalTime",
		tm + "currentDateFunctionClass.getFunction",
		tm + "builtinCurrentDateSig.evalTime",
		tv + "builtinCurrentDateSig.vectorized",
		tv + "builtinCurrentDateSig.vecEvalTime",
		tm + "currentTimeFunctionClass.getFunction",
		tm + "builtinCurrentTime0ArgSig.evalDuration",
		tv + "builtinCurrentTime0ArgSig.vectorized",
		tv + "builtinCurrentTime0ArgSig.vecEvalDuration",
		tm + "builtinCurrentTime1ArgSig.evalDuration",
		tv + "builtinCurrentTime1ArgSig.vectorized",
		tv + "builtinCurrentTime1ArgSig.vecEvalDuration",
		tm + "utcDateFunctionClass.getFunction",
		tm + "builtinUTCDateSig.evalTime",
		tv + "builtinUTCDateSig.vectorized",
		tv + "builtinUTCDateSig.vecEvalTime",
		tm + "utcTimeFunctionClass.getFunction",
		tm + "builtinUTCTimeWithArgSig.evalDuration",
		tv + "builtinUTCTimeWithArgSig.vectorized",
		tv + "builtinUTCTimeWithArgSig.vecEvalDuration",
		tm + "builtinUTCTimeWithoutArgSig.evalDuration",
		tv + "builtinUTCTimeWithoutArgSig.vectorized",
		tv + "builtinUTCTimeWithoutArgSig.vecEvalDuration",
		tm + "utcTimestampFunctionClass.getFunction",
		tm + "evalUTCTimestampWithFsp",
		tm + "builtinUTCTimestampWithArgSig.evalTime",
		tv + "builtinUTCTimestampWithArgSig.vectorized",
		tv + "builtinUTCTimestampWithArgSig.vecEvalTime",
		tm + "builtinUTCTimestampWithoutArgSig.evalTime",
		tv + "builtinUTCTimestampWithoutArgSig.vectorized",
		tv + "builtinUTCTimestampWithoutArgSig.vecEvalTime",
		tm + "sysDateFunctionClass.getFunction",
		tm + "builtinSysDateWithFspSig.evalTime",
		tv + "builtinSysDateWithFspSig.vectorized",
		tv + "builtinSysDateWithFspSig.vecEvalTime",
		tm + "builtinSysDateWithoutFspSig.evalTime",
		tv + "builtinSysDateWithoutFspSig.vectorized",
		tv + "builtinSysDateWithoutFspSig.vecEvalTime",
		tm + "tidbParseTsoFunctionClass.getFunction",
		tm + "builtinTidbParseTsoSig.evalTime",
		tv + "builtinTidbParseTsoSig.vectorized",
		tv + "builtinTidbParseTsoSig.vecEvalTime",
		tm + "tidbParseTsoLogicalFunctionClass.getFunction",
		tm + "builtinTidbParseTsoLogicalSig.evalInt",
		tm + "tidbBoundedStalenessFunctionClass.getFunction",
		tm + "builtinTiDBBoundedStalenessSig.RequiredOptionalEvalProps",
		tm + "builtinTiDBBoundedStalenessSig.evalTime",
		tv + "builtinTiDBBoundedStalenessSig.vectorized",
		tv + "builtinTiDBBoundedStalenessSig.vecEvalTime",
		tm + "GetStmtMinSafeTime",
		tm + "CalAppropriateTime",
		tm + "calAppropriateTime",
		tm + "getFspByIntArg",
		tm + "getExpressionFsp",
		tm + "tidbCurrentTsoFunctionClass.getFunction",
		tm + "builtinTiDBCurrentTsoSig.RequiredOptionalEvalProps",
		tm + "builtinTiDBCurrentTsoSig.evalInt",
	}
}

func time8CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinNowWithArgSig.Clone",
		tm + "builtinNowWithoutArgSig.Clone",
		tm + "builtinCurrentDateSig.Clone",
		tm + "builtinCurrentTime0ArgSig.Clone",
		tm + "builtinCurrentTime1ArgSig.Clone",
		tm + "builtinUTCDateSig.Clone",
		tm + "builtinUTCTimeWithArgSig.Clone",
		tm + "builtinUTCTimeWithoutArgSig.Clone",
		tm + "builtinUTCTimestampWithArgSig.Clone",
		tm + "builtinUTCTimestampWithoutArgSig.Clone",
		tm + "builtinSysDateWithFspSig.Clone",
		tm + "builtinSysDateWithoutFspSig.Clone",
		tm + "builtinTidbParseTsoSig.Clone",
		tm + "builtinTidbParseTsoLogicalSig.Clone",
		// builtinTiDBBoundedStalenessSig.Clone is exempt (go-bug-fixed tidb-rs#999)
		tm + "builtinTiDBCurrentTsoSig.Clone",
	}
}

func init() {
	timefuncsCoverage["clockbuild"] = vec.Coverage{Min: 90, GoFuncs: time8ClockGoFuncs()}
	tc := timefuncsCoverage["timeclone"]
	tc.GoFuncs = append(tc.GoFuncs, time8CloneGoFuncs()...)
	timefuncsCoverage["timeclone"] = tc
}

func tfCtxClock(
	sqlMode mysql.SQLMode,
	tz string,
	stmtNs int64,
	sysdateIsNow bool,
	levels [7]int,
	tidbCurrentTs any,
	minSafeTs any,
) []any {
	c := []any{
		uint16(0),
		levels[:],
		uint64(67108864),
		uint64(sqlMode),
		stmtNs,
		4,
		int64(42),
		tz,
		"",
		sysdateIsNow,
	}
	if tidbCurrentTs != nil || minSafeTs != nil {
		c = append(c, tidbCurrentTs)
	}
	if minSafeTs != nil {
		c = append(c, minSafeTs)
	}
	return c
}

func timefuncsGenerateTime8(vg *vec.Gen, _ *rand.Rand) {
	defaultLevels := [7]int{1, 1, 1, 1, 1, 1, 1}
	strictLevels := [7]int{0, 0, 0, 0, 0, 0, 0}
	tzs := []string{"UTC", "+08:00", "America/Sao_Paulo"}
	// Non-zero sub-microsecond nanos (0.612966789s) distinguish NOW's ModeTruncate from UTC_TIMESTAMP's ModeHalfUp.
	stmtTimes := []int64{
		1700000000_612966789,
		1700000000_999999900,
		1709251199_500500500, // 2024-02-29 23:59:59.5005005 UTC (date rollover in +08:00!)
	}

	ftInt := types.NewFieldType(mysql.TypeLonglong)
	ftDt := types.NewFieldType(mysql.TypeDatetime)
	ftDt.SetDecimal(3)
	ftStr := types.NewFieldType(mysql.TypeVarchar)
	ftStr.SetFlen(64)

	cols := []any{
		sfFtIn(ftInt), // 0: fsp / small ints (0, 3, 6, NULL)
		sfFtIn(ftInt), // 1: TSO values (valid, 0, negative, NULL)
		sfFtIn(ftDt),  // 2: bounded staleness leftTime
		sfFtIn(ftDt),  // 3: bounded staleness rightTime
		sfFtIn(ftStr), // 4: strings (valid/invalid ints/dates)
	}

	i64 := func(v int64) any { return []any{types.KindInt64, v} }
	dt := func(s string) any { return tfTimeDatum(mysql.TypeDatetime, s, 3) }
	st := func(s string) any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	nl := []any{types.KindNull}

	// 1_700_000_000_000 ms (2023-11-14 22:13:20.000 UTC) << 18 | logical
	const safeTS = uint64(1700000000_000) << 18
	const tso1 = int64((uint64(1700000000_123) << 18) | 42)
	const tso2 = int64((uint64(1709251199_500) << 18) | 262143) // max 18-bit logical

	rows := [][]any{
		// 0: fsp=0, normal TSO, safeTS inside [left, right]
		{i64(0), i64(tso1), dt("2023-11-14 22:13:10.000"), dt("2023-11-14 22:13:30.000"), st("123")},
		// 1: fsp=3, normal TSO, safeTS < left (clamps to left)
		{i64(3), i64(tso2), dt("2023-11-14 22:13:25.000"), dt("2023-11-14 22:13:50.000"), st("2023-11-14 22:13:20")},
		// 2: fsp=6, TSO=0 (NULL), safeTS > right (clamps to right)
		{i64(6), i64(0), dt("2023-11-14 22:12:00.000"), dt("2023-11-14 22:13:15.000"), st("0")},
		// 3: NULL fsp, negative TSO (NULL), minTime > maxTime (NULL)
		{nl, i64(-5), dt("2023-11-14 22:14:00.000"), dt("2023-11-14 22:13:00.000"), st("not-a-num")},
		// 4: fsp=2, NULL TSO, partial zero date (InvalidZero warning/NULL)
		{i64(2), nl, dt("2023-00-14 22:13:10.000"), dt("2023-11-14 22:13:30.000"), st("0000-00-00")},
		// 5: NULLs
		{nl, nl, nl, nl, nl},
	}
	cleanRows := rows[:3]
	emptyRows := [][]any{}
	sel := []int{0, 1, 2, 3, 5}

	// ---- 1. NOW / CURRENT_TIMESTAMP / LOCALTIME / LOCALTIMESTAMP ----
	for i, fn := range []string{ast.Now, ast.CurrentTimestamp, ast.LocalTime, ast.LocalTimestamp} {
		for ti, tz := range tzs {
			ns := stmtTimes[(i+ti)%len(stmtTimes)]
			vg.Add("now_0arg", "clockbuild", (i+ti)%2, fn, []any{},
				tfCtxClock(mysql.ModeNone, tz, ns, false, defaultLevels, nil, nil), cols, cleanRows, nil)
		}
		vg.Add("now_1arg_const", "clockbuild", 1, fn, []any{tfIntConst(int64(i % 7))},
			tfCtxClock(mysql.ModeNone, tzs[i%len(tzs)], stmtTimes[i%len(stmtTimes)], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	}
	for fsp := int64(0); fsp <= 6; fsp++ {
		vg.Add("now_fsp_sweep", "clockbuild", 1, ast.Now, []any{tfIntConst(fsp)},
			tfCtxClock(mysql.ModeNone, tzs[int(fsp)%len(tzs)], stmtTimes[int(fsp)%len(stmtTimes)], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	}
	// NOW(col) including NULL fsp -> non-NULL in BOTH row & vec!
	vg.Add("now_1arg_col", "clockbuild", 0, ast.Now, []any{[]any{"col", 0}},
		tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	vg.Add("now_1arg_null", "clockbuild", 1, ast.Now, []any{tfNullConst()},
		tfCtxClock(mysql.ModeNone, "America/Sao_Paulo", stmtTimes[1], false, defaultLevels, nil, nil), cols, cleanRows, sel)
	vg.Add("now_bad_fsp_neg", "clockbuild", 1, ast.Now, []any{tfIntConst(-1)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	vg.Add("now_bad_fsp_big", "clockbuild", 1, ast.Now, []any{tfIntConst(7)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	vg.Add("now_empty", "clockbuild", 0, ast.Now, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, emptyRows, nil)

	// ---- 2. CURDATE / CURRENT_DATE ----
	for i, fn := range []string{ast.Curdate, ast.CurrentDate} {
		for ti, tz := range tzs {
			vg.Add("curdate", "clockbuild", (i+ti)%2, fn, []any{},
				tfCtxClock(mysql.ModeNone, tz, stmtTimes[2], false, defaultLevels, nil, nil), cols, cleanRows, nil)
		}
	}
	vg.Add("curdate_empty", "clockbuild", 0, ast.Curdate, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, emptyRows, nil)

	// ---- 3. CURTIME / CURRENT_TIME ----
	for i, fn := range []string{ast.Curtime, ast.CurrentTime} {
		vg.Add("curtime_0arg", "clockbuild", i%2, fn, []any{},
			tfCtxClock(mysql.ModeNone, tzs[i%len(tzs)], stmtTimes[i%len(stmtTimes)], false, defaultLevels, nil, nil), cols, cleanRows, nil)
		vg.Add("curtime_1arg_const", "clockbuild", 1, fn, []any{tfIntConst(3)},
			tfCtxClock(mysql.ModeNone, tzs[(i+1)%len(tzs)], stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows, sel)
	}
	// CURTIME(col) including NULL fsp -> non-NULL with fsp=0 in BOTH row & vec!
	vg.Add("curtime_1arg_col", "clockbuild", 0, ast.Curtime, []any{[]any{"col", 0}},
		tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	vg.Add("curtime_1arg_null", "clockbuild", 1, ast.Curtime, []any{tfNullConst()},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("curtime_bad_fsp", "clockbuild", 1, ast.Curtime, []any{tfIntConst(7)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	vg.Add("curtime_empty", "clockbuild", 0, ast.Curtime, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, emptyRows, nil)

	// ---- 4. UTC_DATE / UTC_TIME / UTC_TIMESTAMP ----
	for ti, tz := range tzs {
		vg.Add("utc_date", "clockbuild", ti%2, ast.UTCDate, []any{},
			tfCtxClock(mysql.ModeNone, tz, stmtTimes[2], false, defaultLevels, nil, nil), cols, cleanRows, nil)
		vg.Add("utc_time_0arg", "clockbuild", ti%2, ast.UTCTime, []any{},
			tfCtxClock(mysql.ModeNone, tz, stmtTimes[ti%len(stmtTimes)], false, defaultLevels, nil, nil), cols, cleanRows, nil)
		vg.Add("utc_ts_0arg", "clockbuild", ti%2, ast.UTCTimestamp, []any{},
			tfCtxClock(mysql.ModeNone, tz, stmtTimes[ti%len(stmtTimes)], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	}
	vg.Add("utc_time_1arg_col", "clockbuild", 0, ast.UTCTime, []any{[]any{"col", 0}},
		tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	vg.Add("utc_time_1arg_const", "clockbuild", 1, ast.UTCTime, []any{tfIntConst(6)},
		tfCtxClock(mysql.ModeNone, "America/Sao_Paulo", stmtTimes[1], false, defaultLevels, nil, nil), cols, cleanRows, sel)
	vg.Add("utc_time_bad_fsp", "clockbuild", 1, ast.UTCTime, []any{tfIntConst(8)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	// UTC_TIMESTAMP(col) including NULL fsp -> row returns non-NULL, vec returns NULL!
	vg.Add("utc_ts_1arg_col", "clockbuild", 0, ast.UTCTimestamp, []any{[]any{"col", 0}},
		tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	vg.Add("utc_ts_1arg_null", "clockbuild", 1, ast.UTCTimestamp, []any{tfNullConst()},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[1], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("utc_ts_1arg_const", "clockbuild", 1, ast.UTCTimestamp, []any{tfIntConst(3)},
		tfCtxClock(mysql.ModeNone, "America/Sao_Paulo", stmtTimes[1], false, defaultLevels, nil, nil), cols, cleanRows, sel)
	vg.Add("utc_ts_bad_fsp_neg", "clockbuild", 1, ast.UTCTimestamp, []any{tfIntConst(-2)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	vg.Add("utc_ts_bad_fsp_big", "clockbuild", 1, ast.UTCTimestamp, []any{tfIntConst(7)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	vg.Add("utc_empty", "clockbuild", 0, ast.UTCDate, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, emptyRows, nil)

	// ---- 5. SYSDATE (both sysdate_is_now=false [<clock> masked] and sysdate_is_now=true [exact NOW]) ----
	vg.Add("sysdate_0arg_live", "clockbuild", 0, ast.Sysdate, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("sysdate_1arg_live", "clockbuild", 1, ast.Sysdate, []any{tfIntConst(3)},
		tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("sysdate_1arg_col_live", "clockbuild", 0, ast.Sysdate, []any{[]any{"col", 0}},
		tfCtxClock(mysql.ModeNone, "America/Sao_Paulo", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	vg.Add("sysdate_0arg_isnow", "clockbuild", 1, ast.Sysdate, []any{},
		tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], true, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("sysdate_1arg_isnow", "clockbuild", 1, ast.Sysdate, []any{tfIntConst(6)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], true, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("sysdate_bad_fsp", "clockbuild", 1, ast.Sysdate, []any{tfIntConst(7)},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	vg.Add("sysdate_empty", "clockbuild", 0, ast.Sysdate, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, emptyRows, nil)

	// ---- 6. TIDB_PARSE_TSO & TIDB_PARSE_TSO_LOGICAL ----
	for ti, tz := range tzs {
		vg.Add("parse_tso", "clockbuild", ti%2, ast.TiDBParseTso, []any{[]any{"col", 1}},
			tfCtxClock(mysql.ModeNone, tz, stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	}
	vg.Add("parse_tso_sel", "clockbuild", 1, ast.TiDBParseTso, []any{[]any{"col", 1}},
		tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, sel)
	vg.Add("parse_tso_str", "clockbuild", 1, ast.TiDBParseTso, []any{[]any{"col", 4}},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	vg.Add("parse_tso_empty", "clockbuild", 0, ast.TiDBParseTso, []any{[]any{"col", 1}},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, emptyRows, nil)

	vg.Add("parse_tso_logical", "clockbuild", 0, ast.TiDBParseTsoLogical, []any{[]any{"col", 1}},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, nil)
	vg.Add("parse_tso_logical_sel", "clockbuild", 1, ast.TiDBParseTsoLogical, []any{[]any{"col", 1}},
		tfCtxClock(mysql.ModeNone, "America/Sao_Paulo", stmtTimes[0], false, defaultLevels, nil, nil), cols, rows, sel)
	vg.Add("parse_tso_logical_empty", "clockbuild", 0, ast.TiDBParseTsoLogical, []any{[]any{"col", 1}},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, emptyRows, nil)

	// ---- 7. TIDB_BOUNDED_STALENESS ----
	for ti, tz := range tzs {
		vg.Add("bounded_staleness", "clockbuild", ti%2, ast.TiDBBoundedStaleness,
			[]any{[]any{"col", 2}, []any{"col", 3}},
			tfCtxClock(mysql.ModeNone, tz, stmtTimes[0], false, defaultLevels, "0", safeTS), cols, rows, nil)
	}
	vg.Add("bounded_staleness_sel", "clockbuild", 1, ast.TiDBBoundedStaleness,
		[]any{[]any{"col", 2}, []any{"col", 3}},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, "0", safeTS), cols, rows, sel)
	vg.Add("bounded_staleness_strict", "clockbuild", 1, ast.TiDBBoundedStaleness,
		[]any{[]any{"col", 2}, []any{"col", 3}},
		tfCtxClock(mysql.ModeStrictTransTables, "UTC", stmtTimes[0], false, strictLevels, "0", safeTS), cols, rows, nil)
	vg.Add("bounded_staleness_noprop", "clockbuild", 1, ast.TiDBBoundedStaleness,
		[]any{[]any{"col", 2}, []any{"col", 3}},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("bounded_staleness_empty", "clockbuild", 0, ast.TiDBBoundedStaleness,
		[]any{[]any{"col", 2}, []any{"col", 3}},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, "0", safeTS), cols, emptyRows, nil)

	// ---- 8. TIDB_CURRENT_TSO ----
	vg.Add("current_tso_zero", "clockbuild", 0, ast.TiDBCurrentTso, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, "0", nil), cols, cleanRows, nil)
	vg.Add("current_tso_val", "clockbuild", 1, ast.TiDBCurrentTso, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, "445600000000000001", nil), cols, cleanRows, sel)
	vg.Add("current_tso_noprop", "clockbuild", 1, ast.TiDBCurrentTso, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows, nil)
	vg.Add("current_tso_empty", "clockbuild", 0, ast.TiDBCurrentTso, []any{},
		tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, "445600000000000001", nil), cols, emptyRows, nil)

	// ---- 9. Wrong arity errors ----
	for _, fn := range []string{ast.Curdate, ast.UTCDate, ast.TiDBCurrentTso} {
		vg.Add("clock_err", "clockbuild", 0, fn, []any{tfIntConst(1)},
			tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	}
	for _, fn := range []string{ast.TiDBParseTso, ast.TiDBParseTsoLogical, ast.TiDBBoundedStaleness} {
		vg.Add("clock_err", "clockbuild", 0, fn, []any{},
			tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil), cols, cleanRows[:1], nil)
	}

	// ---- 10. timeclone for all 15 TIME8 signatures (excluding builtinTiDBBoundedStalenessSig.Clone #999) ----
	steps := []int{0, 1, 2, 3, 1, 2}
	cloneCases := []struct {
		fn   string
		args []any
		ctx  []any
	}{
		{ast.Now, []any{}, tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.Now, []any{[]any{"col", 0}}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.Curdate, []any{}, tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[2], false, defaultLevels, nil, nil)},
		{ast.Curtime, []any{}, tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.Curtime, []any{[]any{"col", 0}}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.UTCDate, []any{}, tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[2], false, defaultLevels, nil, nil)},
		{ast.UTCTime, []any{}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.UTCTime, []any{[]any{"col", 0}}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.UTCTimestamp, []any{}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[1], false, defaultLevels, nil, nil)},
		{ast.UTCTimestamp, []any{[]any{"col", 0}}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[1], false, defaultLevels, nil, nil)},
		{ast.Sysdate, []any{}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.Sysdate, []any{[]any{"col", 0}}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.TiDBParseTso, []any{[]any{"col", 1}}, tfCtxClock(mysql.ModeNone, "+08:00", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.TiDBParseTsoLogical, []any{[]any{"col", 1}}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, nil, nil)},
		{ast.TiDBCurrentTso, []any{}, tfCtxClock(mysql.ModeNone, "UTC", stmtTimes[0], false, defaultLevels, "445600000000000001", nil)},
	}
	for _, cc := range cloneCases {
		for variant := range 2 {
			vg.Add("time8_clone", "timeclone", variant, cc.fn, cc.args, cc.ctx, cols, rows, sel, steps)
		}
	}
}

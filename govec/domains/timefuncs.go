package domains

// Domain "timefuncs", block D08.7 (Time Functions & Temporal Literals, specs/D08.7-time-funcs).
// Separate from the "cast" domain so cast.jsonl.gz stays untouched.
//
// TIME1: DATE / TIME / TIMESTAMP literals (`dateLiteralFunctionClass`, `timeLiteralFunctionClass`,
// `timestampLiteralFunctionClass`, and `isDuration`).
//   - "litbuild": [variant, name, args, ctx, cols, rows, sel] -> NewFunctionBase (0), NewFunction
//     (1) or NewFunctionTryFold (2) of name(args...), then EvalExpr with vectorization off ("row")
//     and on ("vec"). ctx extends castCtx [0..=6] with optional trailing fields:
//     [7] timeZone (string, parsed with variable.ParseTimeZone), [8] defaultWeekFormat (string),
//     [9] sysdateIsNow (bool).
//   - "timeclone": [variant, name, args, ctx, cols, rows, sel, steps] -> NewFunctionBase (0) or
//     NewFunction (1), e.Clone(), then EvalExpr alternating original/clone (bit 0) and row/vec
//     (bit 1).

import (
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"strings"
	gotime "time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/errctx"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/exprctx"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/sessionctx/stmtctx"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	contextutil "github.com/pingcap/tidb/pkg/util/context"
	"github.com/pingcap/tidb/pkg/util/mathutil"
	"github.com/pingcap/tidb/pkg/util/timeutil"
)

const timefuncsSeed = 20261209

func init() {
	vec.Register(&vec.Domain{
		Name:     "timefuncs",
		Seed:     timefuncsSeed,
		Coverage: timefuncsCoverage,
		Blocks:   []string{"D08.7"},
		Exempt:   timefuncsExemptAll(),
		Gzip:     true,
		Generate: timefuncsGenerate,
		Exec:     timefuncsExec,
	})
}

func time1LiteralGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	const tv = "pkg/expression/builtin_time_vec.go:"
	return []string{
		tm + "dateLiteralFunctionClass.getFunction",
		tm + "builtinDateLiteralSig.evalTime",
		tv + "builtinDateLiteralSig.vectorized",
		tv + "builtinDateLiteralSig.vecEvalTime",
		tm + "timeLiteralFunctionClass.getFunction",
		tm + "builtinTimeLiteralSig.evalDuration",
		tv + "builtinTimeLiteralSig.vectorized",
		tv + "builtinTimeLiteralSig.vecEvalDuration",
		tm + "timestampLiteralFunctionClass.getFunction",
		tm + "builtinTimestampLiteralSig.evalTime",
		tv + "builtinTimestampLiteralSig.vectorized",
		tv + "builtinTimestampLiteralSig.vecEvalTime",
		tm + "isDuration",
	}
}

func time1CloneGoFuncs() []string {
	const tm = "pkg/expression/builtin_time.go:"
	return []string{
		tm + "builtinDateLiteralSig.Clone",
		tm + "builtinTimeLiteralSig.Clone",
		tm + "builtinTimestampLiteralSig.Clone",
	}
}

var timefuncsCoverage = map[string]vec.Coverage{
	"litbuild":  {Min: 180, GoFuncs: time1LiteralGoFuncs()},
	"timeclone": {Min: 30, GoFuncs: time1CloneGoFuncs()},
}

// ---------------------------------------------------------------- execution

// timefuncsCtx builds an ExprContext + EvalContext from the extended castCtx array:
// [typeFlags, errLevels, maxAllowedPacket, sqlMode, stmtTimeUnixNano, divPrecInc, rngSeed,
//
//	timeZone?, defaultWeekFormat?, sysdateIsNow?].
func timefuncsCtx(raw json.RawMessage) (*exprstatic.ExprContext, *exprstatic.EvalContext) {
	a := exArr(raw)
	var lv []int
	must(json.Unmarshal(a[1], &lv))
	var lm errctx.LevelMap
	for i := range lm {
		lm[i] = errctx.Level(lv[i])
	}
	opts := []exprstatic.EvalCtxOption{
		exprstatic.WithTypeFlags(types.Flags(arg[uint16](a, 0))),
		exprstatic.WithErrLevelMap(lm),
		exprstatic.WithWarnHandler(contextutil.NewStaticWarnHandler(0)),
	}
	if len(a) > 2 {
		opts = append(opts,
			exprstatic.WithMaxAllowedPacket(arg[uint64](a, 2)),
			exprstatic.WithSQLMode(mysql.SQLMode(arg[uint64](a, 3))),
		)
	}
	if len(a) > 4 {
		ns := arg[int64](a, 4)
		opts = append(opts, exprstatic.WithCurrentTime(func() (gotime.Time, error) {
			return gotime.Unix(0, ns).UTC(), nil
		}))
	}
	if len(a) > 5 {
		opts = append(opts, exprstatic.WithDivPrecisionIncrement(arg[int](a, 5)))
	}
	var loc *gotime.Location
	if len(a) > 7 {
		if tz := arg[string](a, 7); tz != "" {
			var err error
			loc, err = timeutil.ParseTimeZone(tz)
			must(err)
			opts = append(opts, exprstatic.WithLocation(loc))
		}
	}
	if len(a) > 8 {
		if dwf := arg[string](a, 8); dwf != "" {
			opts = append(opts, exprstatic.WithDefaultWeekFormatMode(dwf))
		}
	}
	if len(a) > 10 {
		var props []exprctx.OptionalEvalPropProvider
		if string(a[10]) != "null" {
			tsoStr := arg[string](a, 10)
			sv := variable.NewSessionVars(nil)
			if loc != nil {
				sv.TimeZone = loc
			}
			sv.StmtCtx = stmtctx.NewStmtCtx()
			if tsoStr != "" {
				ts, err := strconv.ParseUint(tsoStr, 10, 64)
				must(err)
				sv.TxnCtx.StartTS = ts
			}
			props = append(props, expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}))
		}
		if len(a) > 11 && string(a[11]) != "null" {
			safeTS := arg[uint64](a, 11)
			props = append(props, expropt.KVStorePropProvider(func() kv.Storage {
				return mockSafeTsStore{safeTS: safeTS}
			}))
		}
		if len(props) > 0 {
			opts = append(opts, exprstatic.WithOptionalProperty(props...))
		}
	}
	ev := exprstatic.NewEvalContext(opts...)
	copts := []exprstatic.ExprCtxOption{exprstatic.WithEvalCtx(ev)}
	if len(a) > 6 {
		copts = append(copts, exprstatic.WithRng(mathutil.NewWithSeed(arg[int64](a, 6))))
	}
	if len(a) > 9 {
		copts = append(copts, exprstatic.WithSysDateIsNow(arg[bool](a, 9)))
	}
	return exprstatic.NewExprContext(copts...), ev
}

func maskClockVals(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(arr))
	for i, x := range arr {
		if x != nil {
			out[i] = "<clock>"
		}
	}
	return out
}

func timefuncsExec(op string, p []json.RawMessage) (any, error) {
	switch op {
	case "litbuild", "fmtbuild", "partbuild", "tzbuild", "arithbuild", "addsubbuild", "weekbuild", "clockbuild":
		return timefuncsBuild(p), nil
	case "partimp":
		return timefuncsPartImp(p), nil
	case "timeclone":
		return timefuncsClone(p), nil
	}
	panic("timefuncs: unknown op " + op)
}

func timefuncsBuild(p []json.RawMessage) any {
	ctx, ev := timefuncsCtx(p[3])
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
		maskClock := strings.EqualFold(arg[string](p, 1), "sysdate") && !ctx.GetSysdateIsNow()
		tp := e.GetType(ev)
		for _, mode := range []struct {
			key string
			on  bool
		}{{"row", false}, {"vec", true}} {
			m[mode.key] = exTry(func() any {
				col := chunk.NewColumn(tp, input.NumRows())
				err := expression.EvalExpr(ev, mode.on, e, tp.EvalType(), input, col)
				o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(ev.TruncateWarnings(0))}
				if err == nil {
					v := evColumn(col, tp, col.Rows())
					if maskClock {
						v = maskClockVals(v)
					}
					o["v"] = v
				}
				return o
			})
		}
	}
	return m
}

func timefuncsClone(p []json.RawMessage) any {
	ctx, ev := timefuncsCtx(p[3])
	fts, input := evInput(p[4], p[5], p[6])
	m := map[string]any{}
	var e, c expression.Expression
	m["res"] = exTry(func() any {
		args := evExprs(ctx, p[2], fts)
		ev.TruncateWarnings(0)
		var err error
		tp := types.NewFieldType(mysql.TypeUnspecified)
		if arg[int](p, 0) == 0 {
			e, err = expression.NewFunctionBase(ctx, arg[string](p, 1), tp, args...)
		} else {
			e, err = expression.NewFunction(ctx, arg[string](p, 1), tp, args...)
		}
		if err != nil {
			e = nil
			return exErr(err)
		}
		c = e.Clone()
		return sfDump(c)
	})
	ev.TruncateWarnings(0)
	if e == nil {
		return m
	}
	maskClock := strings.EqualFold(arg[string](p, 1), "sysdate") && !ctx.GetSysdateIsNow()
	tp := e.GetType(ev)
	var steps []int
	must(json.Unmarshal(p[7], &steps))
	out := []any{}
	for _, s := range steps {
		x := e
		if s&1 != 0 {
			x = c
		}
		out = append(out, exTry(func() any {
			col := chunk.NewColumn(tp, input.NumRows())
			err := expression.EvalExpr(ev, s&2 != 0, x, tp.EvalType(), input, col)
			o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(ev.TruncateWarnings(0))}
			if err == nil {
				v := evColumn(col, tp, col.Rows())
				if maskClock {
					v = maskClockVals(v)
				}
				o["v"] = v
			}
			return o
		}))
	}
	m["steps"] = out
	return m
}

// ---------------------------------------------------------------- generation

func tfCtx(sqlMode mysql.SQLMode, tz string, flags types.Flags, levels [7]int) []any {
	return []any{
		uint16(flags),
		levels[:],
		uint64(67108864),
		uint64(sqlMode),
		int64(1700000000_000_000_000),
		4,
		int64(42),
		tz,
	}
}

func tfStrConst(s string) any {
	vc := sfFtIn(types.NewFieldType(mysql.TypeVarchar))
	return []any{"const", []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}, vc}
}

func tfNullConst() any {
	nl := sfFtIn(types.NewFieldType(mysql.TypeNull))
	return []any{"const", []any{types.KindNull}, nl}
}

func tfIntConst(v int64) any {
	ft := sfFtIn(types.NewFieldType(mysql.TypeLonglong))
	return []any{"const", []any{types.KindInt64, v}, ft}
}

func tfRows(n int) ([]any, [][]any) {
	ft := sfFtIn(types.NewFieldType(mysql.TypeLonglong))
	rows := make([][]any, n)
	for i := range n {
		rows[i] = []any{[]any{types.KindInt64, int64(i + 1)}}
	}
	return []any{ft}, rows
}

var time1DateCases = []string{
	// Valid delimited and compact dates
	"2020-01-02", "2020-1-2", "9999-12-31", "0001-01-01", "2024-02-29",
	"2020/01/02", "2020.01.02", "2020@01@02", "0002020-001-002",
	" 2020-01-02 ", "\t2020-01-02\n", "\r\f2020-01-02\t ",
	"20200102", "200102", "000102", "991231", "700101", "691231",
	"2020年01月02",
	// Zero and partial-zero dates
	"0000-00-00", "2020-00-01", "2020-01-00", "0000-01-01", "2020-00-00",
	// Invalid dates & RE2 edge cases
	"2023-02-29", "2020-13-01", "2020-01-32", "2020-01-02 12:34:56",
	"", "abc", "2020-01", "2020010", "202001020",
	"\v2020-01-02", "2020-01-02\v", "2020--01-02", "10000-01-01",
	"-2020-01-02", "2020-01-02T00:00:00", "2020-01-02 ",
}

var time1TimeCases = []string{
	// Valid durations (positive, negative, fractional, day+time, compact, RE2 edge cases)
	"12:34:56", "-12:34:56", "00:00:00", "838:59:59", "-838:59:59",
	"12:34:56.1", "12:34:56.12", "12:34:56.123", "12:34:56.1234", "12:34:56.12345",
	"12:34:56.123456", "12:34:56.1234567", "12:34:56.9999999",
	"1 12:34:56", "-1 12:34:56.5", "34 22:59:59", "0 00:00:00",
	"12:34", "12", "123456", "-123456", "123456.789", "1234", "12.5",
	" 12:34:56 ", "\t12:34:56\r\n", "12 .5", "000012:0034:0056",
	"0:0:0", "000000", ".5", "12:34:56.", "-00:00:00", "1 2:3:4",
	// Invalid durations & RE2 edge cases
	"839:00:00", "-839:00:00", "12:60:00", "12:34:60",
	"abc", "", "+12:34:56", "2020-01-02 12:34:56", "1 2 3",
	"\v12:34:56", "12:34:56\v", "12:34:56.abc", "12:34:56z", "838:59:59.9999999",
}

var time1TimestampCases = []string{
	// Valid date-only and datetime strings across all fsp 0..6 and RE2 edge cases
	"2020-01-02", "20200102", "200102", "2020-1-2",
	"2020-01-02 03:04:05", "2020-01-02 03:04:05.1", "2020-01-02 03:04:05.12",
	"2020-01-02 03:04:05.123", "2020-01-02 03:04:05.1234", "2020-01-02 03:04:05.12345",
	"2020-01-02 03:04:05.123456", "2020-01-02 03:04:05.1234567", "2020-01-02 03:04:05.9999999",
	"2020-01-02T03:04:05", "2020-01-02T03:04:05.123456",
	"2020-01-02 ", "2020-01-02  12:34", "2020-01-02 12", "2020-01-02 12:34",
	"2020-01-02 12:34:56.", "20200102030405", "200102030405", "20200102030405.123",
	"2020/01/02 03.04.05", "2020年01月02 03时04分05", " 2020-01-02 03:04:05 ",
	"9999-12-31 23:59:59.999999", "0001-01-01 00:00:00",
	// Zero and partial-zero timestamps
	"0000-00-00 00:00:00", "2020-00-01 00:00:00", "2020-01-00 12:00:00", "0000-00-00",
	// Invalid timestamps
	"2023-02-29 00:00:00", "2020-01-02 25:00:00", "2020-01-02 12:60:00",
	"", "abc", "\v2020-01-02", "2020-01-02 12:34:56z", "2020-01-02T12:34:56Z",
	"2020-01-02 12:34:56+08:00", "12:34:56", "2020-01-02 12:34:56.abc",
}

func timefuncsGenerate(vg *vec.Gen, r *rand.Rand) {
	defaultLevels := [7]int{}
	strictLevels := [7]int{int(errctx.LevelWarn), int(errctx.LevelError), int(errctx.LevelWarn)}
	tzs := []string{"UTC", "Asia/Shanghai", "America/Sao_Paulo", "+05:30"}

	// 1. Directed DATE literal cases across variants, timezones, and chunk sizes.
	for i, s := range time1DateCases {
		cols, rows := tfRows([]int{3, 0, 4}[i%3])
		var sel any
		if len(rows) == 4 {
			sel = []int{0, 2, 3}
		}
		vg.Add("date_lit", "litbuild", i%3, ast.DateLiteral, []any{tfStrConst(s)},
			tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, defaultLevels), cols, rows, sel)
	}

	// 2. DATE literal zero/partial-zero matrix across SQLModes, including empty 0-row chunk.
	zeroModes := []mysql.SQLMode{
		mysql.ModeNone,
		mysql.ModeNoZeroDate,
		mysql.ModeNoZeroInDate,
		mysql.ModeNoZeroDate | mysql.ModeNoZeroInDate,
		mysql.ModeAllowInvalidDates,
		mysql.ModeStrictTransTables | mysql.ModeNoZeroDate,
		mysql.ModeStrictAllTables | mysql.ModeNoZeroInDate,
		mysql.ModeStrictTransTables | mysql.ModeNoZeroDate | mysql.ModeNoZeroInDate,
	}
	for mi, mode := range zeroModes {
		for si, s := range []string{"0000-00-00", "2020-00-01", "2020-01-00", "2020-01-02"} {
			n := []int{0, 2}[(mi+si)%2]
			cols, rows := tfRows(n)
			flags := types.Flags(0)
			lv := defaultLevels
			if mi%2 == 1 {
				flags = types.FlagIgnoreZeroInDateErr
				lv = strictLevels
			}
			vg.Add("date_lit_zero", "litbuild", 0, ast.DateLiteral, []any{tfStrConst(s)},
				tfCtx(mode, "UTC", flags, lv), cols, rows, nil)
		}
	}

	// 3. Directed TIME literal cases.
	for i, s := range time1TimeCases {
		cols, rows := tfRows([]int{3, 0, 5}[i%3])
		var sel any
		if len(rows) == 5 {
			sel = []int{1, 3, 4}
		}
		vg.Add("time_lit", "litbuild", i%3, ast.TimeLiteral, []any{tfStrConst(s)},
			tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, defaultLevels), cols, rows, sel)
	}

	// 4. Directed TIMESTAMP literal cases.
	for i, s := range time1TimestampCases {
		cols, rows := tfRows([]int{3, 0, 4}[i%3])
		var sel any
		if len(rows) == 4 {
			sel = []int{0, 3}
		}
		vg.Add("ts_lit", "litbuild", i%3, ast.TimestampLiteral, []any{tfStrConst(s)},
			tfCtx(mysql.ModeNone, tzs[i%len(tzs)], 0, defaultLevels), cols, rows, sel)
	}

	// 5. TIMESTAMP literal zero/partial-zero matrix across SQLModes + empty chunk.
	for mi, mode := range zeroModes {
		for si, s := range []string{"0000-00-00 00:00:00", "2020-00-01 00:00:00", "2020-01-00 12:00:00"} {
			n := []int{0, 2}[(mi+si)%2]
			cols, rows := tfRows(n)
			vg.Add("ts_lit_zero", "litbuild", 0, ast.TimestampLiteral, []any{tfStrConst(s)},
				tfCtx(mode, tzs[mi%len(tzs)], 0, defaultLevels), cols, rows, nil)
		}
	}

	// 6. Error & edge cases: non-string constants, wrong arities, non-Constant column panic.
	cols, rows := tfRows(2)
	for _, name := range []string{ast.DateLiteral, ast.TimeLiteral, ast.TimestampLiteral} {
		vg.Add("lit_edge", "litbuild", 0, name, []any{tfNullConst()}, tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("lit_edge", "litbuild", 0, name, []any{tfIntConst(20200102)}, tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("lit_edge", "litbuild", 0, name, []any{}, tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("lit_edge", "litbuild", 0, name, []any{tfStrConst("2020-01-02"), tfStrConst("2020-01-02")}, tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
		vg.Add("lit_edge", "litbuild", 0, name, []any{[]any{"col", 0}}, tfCtx(mysql.ModeNone, "UTC", 0, defaultLevels), cols, rows, nil)
	}

	// 7. Clone records covering all 3 literal signatures (row & vec, original & clone, empty/selected chunks, NO_ZERO_DATE).
	cloneCases := []struct {
		name string
		lit  string
		mode mysql.SQLMode
		n    int
		sel  any
	}{
		{ast.DateLiteral, "2020-01-02", mysql.ModeNone, 3, nil},
		{ast.DateLiteral, "2024-02-29", mysql.ModeNone, 4, []int{0, 2}},
		{ast.DateLiteral, "0000-00-00", mysql.ModeNone, 2, nil},
		{ast.DateLiteral, "0000-00-00", mysql.ModeNoZeroDate, 0, nil},
		{ast.DateLiteral, "0000-00-00", mysql.ModeNoZeroDate, 2, nil},
		{ast.DateLiteral, "2020-00-01", mysql.ModeNoZeroInDate, 2, nil},
		{ast.TimeLiteral, "12:34:56", mysql.ModeNone, 3, nil},
		{ast.TimeLiteral, "-12:34:56.123456", mysql.ModeNone, 4, []int{1, 3}},
		{ast.TimeLiteral, "838:59:59", mysql.ModeNone, 0, nil},
		{ast.TimeLiteral, "1 02:03:04.5", mysql.ModeNone, 2, nil},
		{ast.TimeLiteral, "12 .5", mysql.ModeNone, 2, nil},
		{ast.TimestampLiteral, "2020-01-02 03:04:05", mysql.ModeNone, 3, nil},
		{ast.TimestampLiteral, "2020-01-02 03:04:05.123456", mysql.ModeNone, 4, []int{0, 1, 3}},
		{ast.TimestampLiteral, "2020-01-02", mysql.ModeNone, 0, nil},
		{ast.TimestampLiteral, "0000-00-00 00:00:00", mysql.ModeNoZeroDate, 2, nil},
		{ast.TimestampLiteral, "2020-01-02  12:34", mysql.ModeNone, 2, nil},
	}
	steps := []int{0, 1, 2, 3, 1, 2}
	for i, tc := range cloneCases {
		cCols, cRows := tfRows(tc.n)
		for variant := range 2 {
			vg.Add("time1_clone", "timeclone", variant, tc.name, []any{tfStrConst(tc.lit)},
				tfCtx(tc.mode, tzs[(i+variant)%len(tzs)], 0, defaultLevels), cCols, cRows, tc.sel, steps)
		}
	}
	timefuncsGenerateTime2(vg, r)
	timefuncsGenerateTime3(vg, r)
	timefuncsGenerateTime4(vg, r)
	timefuncsGenerateTime5(vg, r)
	timefuncsGenerateTime6(vg, r)
	timefuncsGenerateTime7(vg, r)
	timefuncsGenerateTime8(vg, r)
}

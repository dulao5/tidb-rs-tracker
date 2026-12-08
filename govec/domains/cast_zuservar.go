package domains

// Domain "cast", user-defined variables GETVAR / SETVAR (appended at the end; earlier records
// are unchanged): all 49 user-variable functions in pkg/expression/builtin_other.go and
// pkg/expression/builtin_other_vec.go (block D08.9) plus all 4 functions in
// pkg/expression/expropt/sessionvars.go (block D00.1, OptPropSessionVars; PREPARE1).
//   - "uvset": [variant, nameArg, valArg, ctx, rows, seedVars]
//     Builds set_var(nameArg, valArg) with NewFunctionBase/NewFunction/NewFunctionTryFold,
//     records RequiredOptionalEvalProps, Clone, row-mode eval + UserVars snapshot, then runs
//     vector-mode eval on a fresh SessionVars + clone + UserVars snapshot.
//   - "uvget": [name, varTypeFtIn, isReadOnly, ctx, numRows, seedVars]
//     Seeds UserVars, builds BuildGetVarFunction(bctx, const(name), varType) with
//     IsReadonlyUserVar(name) == isReadOnly, records sfDump, Clone, row-mode eval, and
//     vector-mode eval on the clone.

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
	gotime "time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
)

var userVarFiles = []string{
	"pkg/expression/expropt/sessionvars.go",
}

func uvSetGoFuncs() []string {
	out := []string{
		"pkg/expression/builtin_other.go:setVarFunctionClass.getFunction",
		"pkg/expression/expropt/sessionvars.go:NewSessionVarsProvider",
		"pkg/expression/expropt/sessionvars.go:SessionVarsPropProvider.Desc",
		"pkg/expression/expropt/sessionvars.go:SessionVarsPropReader.RequiredOptionalEvalProps",
		"pkg/expression/expropt/sessionvars.go:SessionVarsPropReader.GetSessionVars",
	}
	for _, et := range []struct{ sig, eval string }{
		{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"}, {"String", "String"}, {"Time", "Time"},
	} {
		out = append(out,
			"pkg/expression/builtin_other.go:builtinSet"+et.sig+"VarSig.Clone",
			"pkg/expression/builtin_other.go:builtinSet"+et.sig+"VarSig.eval"+et.eval,
			"pkg/expression/builtin_other.go:builtinSet"+et.sig+"VarSig.RequiredOptionalEvalProps",
		)
	}
	for _, et := range []struct{ sig, eval string }{
		{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"}, {"String", "String"},
	} {
		out = append(out,
			"pkg/expression/builtin_other_vec.go:builtinSet"+et.sig+"VarSig.vectorized",
			"pkg/expression/builtin_other_vec.go:builtinSet"+et.sig+"VarSig.vecEval"+et.eval,
		)
	}
	return out
}

func uvGetGoFuncs() []string {
	out := []string{
		"pkg/expression/builtin_other.go:BuildGetVarFunction",
		"pkg/expression/builtin_other.go:convertReadonlyVarToConst",
	}
	for _, et := range []struct{ sig, eval string }{
		{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"}, {"String", "String"}, {"Time", "Time"},
	} {
		out = append(out,
			"pkg/expression/builtin_other.go:get"+et.sig+"VarFunctionClass.getFunction",
			"pkg/expression/builtin_other.go:builtinGet"+et.sig+"VarSig.Clone",
			"pkg/expression/builtin_other.go:builtinGet"+et.sig+"VarSig.eval"+et.eval,
		)
	}
	for _, et := range []struct{ sig, eval string }{
		{"Int", "Int"}, {"Real", "Real"}, {"Decimal", "Decimal"}, {"String", "String"},
	} {
		out = append(out,
			"pkg/expression/builtin_other_vec.go:builtinGet"+et.sig+"VarSig.vectorized",
			"pkg/expression/builtin_other_vec.go:builtinGet"+et.sig+"VarSig.vecEval"+et.eval,
		)
	}
	return out
}

func init() {
	castCoverage["uvset"] = vec.Coverage{Min: 120, GoFuncs: uvSetGoFuncs()}
	castCoverage["uvget"] = vec.Coverage{Min: 120, GoFuncs: uvGetGoFuncs()}
}

type uvSessVarsProvider struct {
	sv *variable.SessionVars
}

func (p uvSessVarsProvider) GetSessionVars() *variable.SessionVars {
	return p.sv
}

type uvReadonlyBuildCtx struct {
	*exprstatic.ExprContext
	ro bool
}

func (c uvReadonlyBuildCtx) IsReadonlyUserVar(_ string) bool {
	return c.ro
}

var uvProbeKeys = []string{
	"a", "b", "d", "dt", "dur", "e", "i", "myvar", "r", "s", "t", "t2", "ts", "tz", "u", "var1", "var2", "x",
}

func uvNewCtx(ctxRaw json.RawMessage, seedRaw json.RawMessage) (*variable.SessionVars, *exprstatic.ExprContext, *exprstatic.EvalContext, []string) {
	sv := variable.NewSessionVars(nil)
	sv.TimeZone = gotime.UTC
	_ = sv.SetSystemVar(variable.CharacterSetConnection, charset.CharsetUTF8MB4)
	_ = sv.SetSystemVar(variable.CollationConnection, charset.CollationUTF8MB4)

	keySet := map[string]struct{}{}
	for _, k := range uvProbeKeys {
		keySet[k] = struct{}{}
	}
	var entries []json.RawMessage
	must(json.Unmarshal(seedRaw, &entries))
	for _, e := range entries {
		a := exArr(e)
		name := strings.ToLower(arg[string](a, 0))
		keySet[name] = struct{}{}
		d := d2DatumIn(exArr(a[1]))
		sv.UserVars.SetUserVarVal(name, d)
		if len(a) > 2 && string(a[2]) != "null" {
			sv.UserVars.SetUserVarType(name, d2FtIn(exArr(a[2])))
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	ctx, ev := castCtx(
		ctxRaw,
		exprstatic.WithUserVarsReader(sv.UserVars),
		exprstatic.WithOptionalProperty(expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv})),
	)
	return sv, ctx, ev, keys
}

func uvSnapshot(sv *variable.SessionVars, keys []string) any {
	out := make([]any, 0)
	for _, k := range keys {
		d, ok := sv.UserVars.GetUserVarVal(k)
		if !ok {
			continue
		}
		out = append(out, []any{vec.GoString(k), d2DatumInOf(d)})
	}
	return out
}

func uvBuildArg(raw json.RawMessage, colIdx int) (expression.Expression, *types.FieldType) {
	a := exArr(raw)
	switch arg[string](a, 0) {
	case "col":
		ft := d2FtIn(exArr(a[1]))
		return &expression.Column{UniqueID: int64(colIdx + 1), Index: colIdx, RetType: ft, OrigName: "c"}, ft
	case "const":
		return &expression.Constant{Value: d2DatumIn(exArr(a[1])), RetType: d2FtIn(exArr(a[2]))}, nil
	}
	panic("uvBuildArg: " + arg[string](a, 0))
}

func castExecUserVar(op string, p []json.RawMessage) any {
	switch op {
	case "uvset":
		variant := arg[int](p, 0)
		svRow, ctx, evRow, keys := uvNewCtx(p[3], p[5])

		var colFts []*types.FieldType
		colIdx := 0
		nameArg, nft := uvBuildArg(p[1], colIdx)
		if nft != nil {
			colFts = append(colFts, nft)
			colIdx++
		}
		valArg, vft := uvBuildArg(p[2], colIdx)
		if vft != nil {
			colFts = append(colFts, vft)
		}

		var rowData []json.RawMessage
		must(json.Unmarshal(p[4], &rowData))
		var chk *chunk.Chunk
		if len(colFts) > 0 {
			chk = chunk.NewChunkWithCapacity(colFts, len(rowData))
			for _, r := range rowData {
				cells := exArr(r)
				for c, cell := range cells {
					d := d2DatumIn(exArr(cell))
					chk.AppendDatum(c, &d)
				}
			}
		} else {
			chk = chunk.NewChunkWithCapacity(nil, len(rowData))
			chk.SetNumVirtualRows(len(rowData))
		}

		var res expression.Expression
		build := exTry(func() any {
			var e expression.Expression
			var err error
			switch variant {
			case 0:
				e, err = expression.NewFunctionBase(ctx, ast.SetVar, types.NewFieldType(mysql.TypeUnspecified), nameArg, valArg)
			case 1:
				e, err = expression.NewFunction(ctx, ast.SetVar, types.NewFieldType(mysql.TypeUnspecified), nameArg, valArg)
			case 2:
				e, err = expression.NewFunctionTryFold(ctx, ast.SetVar, types.NewFieldType(mysql.TypeUnspecified), nameArg, valArg)
			default:
				panic("uvset variant")
			}
			if err != nil {
				return exErr(err)
			}
			res = e
			return sfDump(e)
		})
		m := map[string]any{
			"build":  build,
			"bwarns": ecWarns(evRow.TruncateWarnings(0)),
		}
		if res == nil {
			return m
		}
		if sf, ok := res.(*expression.ScalarFunction); ok {
			m["props"] = uint64(sf.Function.RequiredOptionalEvalProps())
		}
		cloned := res.Clone()
		m["clone"] = sfDump(cloned)

		// Row-mode evaluation.
		rows := make([]any, 0, chk.NumRows())
		for i := 0; i < chk.NumRows(); i++ {
			v := exTry(func() any { return castRowVal(evRow, res, chk.GetRow(i)) })
			rows = append(rows, []any{v, ecWarns(evRow.TruncateWarnings(0))})
		}
		m["rows"] = rows
		m["vars_row"] = uvSnapshot(svRow, keys)

		// Vector-mode evaluation on a fresh SessionVars and the cloned expression.
		svVec, _, evVec, _ := uvNewCtx(p[3], p[5])
		m["vec"] = exTry(func() any { return castVec(evVec, cloned, chk) })
		m["vars_vec"] = uvSnapshot(svVec, keys)
		evVec.TruncateWarnings(0)
		return m

	case "uvget":
		name := arg[string](p, 0)
		varType := d2FtIn(exArr(p[1]))
		isReadOnly := arg[bool](p, 2)
		numRows := arg[int](p, 4)

		_, ctx, ev, _ := uvNewCtx(p[3], p[5])
		bctx := uvReadonlyBuildCtx{ExprContext: ctx, ro: isReadOnly}

		nameFt := types.NewFieldType(mysql.TypeVarString)
		nameFt.SetCharset(charset.CharsetUTF8MB4)
		nameFt.SetCollate(charset.CollationUTF8MB4)
		nameFt.SetFlen(len(name))
		nameExpr := &expression.Constant{
			Value:   types.NewCollationStringDatum(name, charset.CollationUTF8MB4),
			RetType: nameFt,
		}

		var res expression.Expression
		build := exTry(func() any {
			e, err := expression.BuildGetVarFunction(bctx, nameExpr, varType)
			if err != nil {
				return exErr(err)
			}
			res = e
			return sfDump(e)
		})
		m := map[string]any{
			"build":  build,
			"bwarns": ecWarns(ev.TruncateWarnings(0)),
		}
		if res == nil {
			return m
		}
		cloned := res.Clone()
		m["clone"] = sfDump(cloned)

		chk := chunk.NewChunkWithCapacity(nil, numRows)
		chk.SetNumVirtualRows(numRows)
		rows := make([]any, 0, numRows)
		for i := 0; i < numRows; i++ {
			v := exTry(func() any { return castRowVal(ev, res, chk.GetRow(i)) })
			rows = append(rows, []any{v, ecWarns(ev.TruncateWarnings(0))})
		}
		m["rows"] = rows
		m["vec"] = exTry(func() any { return castVec(ev, cloned, chk) })
		ev.TruncateWarnings(0)
		return m
	}
	return nil
}

func uvConstStr(s string, coll string) any {
	cs := charset.CharsetUTF8MB4
	if coll == charset.CollationBin {
		cs = charset.CharsetBin
	} else if coll == charset.CollationLatin1 {
		cs = charset.CharsetLatin1
	}
	ft := castFt(mysql.TypeVarString, 0, len(s), 0)
	ft.SetCharset(cs)
	ft.SetCollate(coll)
	return []any{"const", []any{types.KindString, vec.GoString(s), coll}, sfFtIn(ft)}
}

func uvFt(tp byte, flag uint, flen, dec int, cs, coll string) any {
	ft := castFt(tp, flag, flen, dec)
	if cs != "" {
		ft.SetCharset(cs)
	}
	if coll != "" {
		ft.SetCollate(coll)
	}
	return sfFtIn(ft)
}

func castGenerateUserVar(vg *vec.Gen, g *castGen) {
	ctxOf := func() []any { return g.mathCtx() }
	strictCtx := func() []any {
		c := g.mathCtx()
		c[0] = uint16(0)
		c[1] = []int{0, 0, 0, 0, 0, 0, 0}
		c[3] = uint64(mysql.ModeStrictAllTables | mysql.ModeNoZeroDate | mysql.ModeNoZeroInDate)
		return c
	}
	warnCtx := func() []any {
		c := g.mathCtx()
		c[0] = uint16(types.FlagTruncateAsWarning)
		c[1] = []int{1, 1, 1, 1, 1, 1, 1}
		c[3] = uint64(0)
		return c
	}

	intFt := uvFt(mysql.TypeLonglong, 0, 20, 0, charset.CharsetBin, charset.CollationBin)
	uintFt := uvFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0, charset.CharsetBin, charset.CollationBin)
	realFt := uvFt(mysql.TypeDouble, 0, 22, -1, charset.CharsetBin, charset.CollationBin)
	decFt := uvFt(mysql.TypeNewDecimal, 0, 12, 3, charset.CharsetBin, charset.CollationBin)
	strFt := uvFt(mysql.TypeVarString, 0, 64, 0, charset.CharsetUTF8MB4, charset.CollationUTF8MB4)
	strCiFt := uvFt(mysql.TypeVarString, 0, 64, 0, charset.CharsetUTF8MB4, "utf8mb4_general_ci")
	binFt := uvFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0, charset.CharsetBin, charset.CollationBin)
	dtFt := uvFt(mysql.TypeDatetime, 0, 19, 0, charset.CharsetBin, charset.CollationBin)
	dtFspFt := uvFt(mysql.TypeDatetime, 0, 23, 3, charset.CharsetBin, charset.CollationBin)
	dateFt := uvFt(mysql.TypeDate, 0, 10, 0, charset.CharsetBin, charset.CollationBin)
	tsFt := uvFt(mysql.TypeTimestamp, 0, 19, 0, charset.CharsetBin, charset.CollationBin)
	durFt := uvFt(mysql.TypeDuration, 0, 10, 0, charset.CharsetBin, charset.CollationBin)
	bitFt := uvFt(mysql.TypeBit, mysql.UnsignedFlag, 16, 0, charset.CharsetBin, charset.CollationBin)
	nullFt := uvFt(mysql.TypeNull, 0, 0, 0, charset.CharsetBin, charset.CollationBin)

	mkTime := func(tp byte, y, m, d, hh, mm, ss, us int, fsp int8) []any {
		t := types.NewTime(types.FromDate(y, m, d, hh, mm, ss, us), tp, int(fsp))
		return []any{types.KindMysqlTime, rawOfTime(t)}
	}

	type setCase struct {
		src      string
		variant  int
		nameArg  any
		valArg   any
		ctx      []any
		rows     []any
		seedVars []any
	}
	intRows := []any{
		[]any{[]any{types.KindInt64, int64(0)}},
		[]any{[]any{types.KindInt64, int64(42)}},
		[]any{[]any{types.KindInt64, int64(-99)}},
		[]any{[]any{types.KindNull}},
		[]any{[]any{types.KindInt64, int64(1234567890)}},
	}
	uintRows := []any{
		[]any{[]any{types.KindUint64, uint64(0)}},
		[]any{[]any{types.KindUint64, uint64(18446744073709551615)}},
		[]any{[]any{types.KindNull}},
	}
	realRows := []any{
		[]any{[]any{types.KindFloat64, math.Float64bits(0.0)}},
		[]any{[]any{types.KindFloat64, math.Float64bits(3.14159)}},
		[]any{[]any{types.KindFloat64, math.Float64bits(-1e20)}},
		[]any{[]any{types.KindNull}},
	}
	decRows := []any{
		[]any{[]any{types.KindMysqlDecimal, "0.000"}},
		[]any{[]any{types.KindMysqlDecimal, "123.456"}},
		[]any{[]any{types.KindMysqlDecimal, "-99999.999"}},
		[]any{[]any{types.KindNull}},
	}
	strRows := []any{
		[]any{[]any{types.KindString, vec.GoString(""), charset.CollationUTF8MB4}},
		[]any{[]any{types.KindString, vec.GoString("hello"), charset.CollationUTF8MB4}},
		[]any{[]any{types.KindNull}},
		[]any{[]any{types.KindString, vec.GoString("TiDB-Rust"), charset.CollationUTF8MB4}},
	}
	dtRows := []any{
		[]any{mkTime(mysql.TypeDatetime, 2026, 12, 8, 10, 20, 30, 0, 0)},
		[]any{[]any{types.KindNull}},
		[]any{mkTime(mysql.TypeDatetime, 1999, 1, 2, 3, 4, 5, 0, 0)},
	}
	dtZeroRows := []any{
		[]any{mkTime(mysql.TypeDatetime, 0, 0, 0, 0, 0, 0, 0, 0)},
		[]any{mkTime(mysql.TypeDatetime, 2026, 5, 0, 0, 0, 0, 0, 0)},
	}
	dateRows := []any{
		[]any{mkTime(mysql.TypeDate, 2026, 12, 8, 0, 0, 0, 0, 0)},
		[]any{[]any{types.KindNull}},
	}
	tsRows := []any{
		[]any{mkTime(mysql.TypeTimestamp, 2026, 12, 8, 12, 0, 0, 0, 0)},
		[]any{[]any{types.KindNull}},
	}
	durRows := []any{
		[]any{[]any{types.KindMysqlDuration, int64(3723_000_000_000), int8(0)}},
		[]any{[]any{types.KindNull}},
	}
	seedKeep := []any{
		[]any{"x", []any{types.KindString, vec.GoString("keep"), charset.CollationUTF8MB4}, strFt},
	}

	detSets := []setCase{
		{"uvset/int", 0, uvConstStr("A", charset.CollationUTF8MB4), []any{"col", intFt}, ctxOf(), intRows, []any{}},
		{"uvset/int", 1, uvConstStr("a", charset.CollationUTF8MB4), []any{"col", intFt}, ctxOf(), intRows, seedKeep},
		{"uvset/uint", 2, uvConstStr("u", charset.CollationUTF8MB4), []any{"col", uintFt}, ctxOf(), uintRows, []any{}},
		{"uvset/real", 0, uvConstStr("R", charset.CollationUTF8MB4), []any{"col", realFt}, ctxOf(), realRows, []any{}},
		{"uvset/real", 1, uvConstStr("r", charset.CollationUTF8MB4), []any{"col", realFt}, ctxOf(), realRows, seedKeep},
		{"uvset/dec", 0, uvConstStr("D", charset.CollationUTF8MB4), []any{"col", decFt}, ctxOf(), decRows, []any{}},
		{"uvset/dec", 2, uvConstStr("d", charset.CollationUTF8MB4), []any{"col", decFt}, ctxOf(), decRows, seedKeep},
		{"uvset/str", 0, uvConstStr("S", charset.CollationUTF8MB4), []any{"col", strFt}, ctxOf(), strRows, []any{}},
		{"uvset/str-ci", 1, uvConstStr("s", charset.CollationUTF8MB4), []any{"col", strCiFt}, ctxOf(), strRows, seedKeep},
		{"uvset/str-bin", 2, uvConstStr("b", charset.CollationUTF8MB4), []any{"col", binFt}, ctxOf(), strRows, []any{}},
		{"uvset/dt", 0, uvConstStr("T", charset.CollationUTF8MB4), []any{"col", dtFt}, ctxOf(), dtRows, []any{}},
		{"uvset/dt-fsp", 1, uvConstStr("t2", charset.CollationUTF8MB4), []any{"col", dtFspFt}, ctxOf(), dtRows, []any{}},
		{"uvset/date", 2, uvConstStr("dt", charset.CollationUTF8MB4), []any{"col", dateFt}, ctxOf(), dateRows, []any{}},
		{"uvset/dt-zero-strict", 1, uvConstStr("tz", charset.CollationUTF8MB4), []any{"col", dtFt}, strictCtx(), dtZeroRows, []any{}},
		{"uvset/dt-zero-warn", 1, uvConstStr("tz", charset.CollationUTF8MB4), []any{"col", dtFt}, warnCtx(), dtZeroRows, []any{}},
		{"uvset/ts-to-str", 1, uvConstStr("ts", charset.CollationUTF8MB4), []any{"col", tsFt}, ctxOf(), tsRows, []any{}},
		{"uvset/dur-to-str", 1, uvConstStr("dur", charset.CollationUTF8MB4), []any{"col", durFt}, ctxOf(), durRows, []any{}},
		{"uvset/null-noop", 1, uvConstStr("x", charset.CollationUTF8MB4), []any{"const", []any{types.KindNull}, nullFt}, ctxOf(), []any{[]any{}, []any{}}, seedKeep},
		{
			"uvset/dyn-name",
			1,
			[]any{"col", strFt},
			[]any{"col", intFt},
			ctxOf(),
			[]any{
				[]any{[]any{types.KindString, vec.GoString("Var1"), charset.CollationUTF8MB4}, []any{types.KindInt64, int64(10)}},
				[]any{[]any{types.KindNull}, []any{types.KindInt64, int64(20)}},
				[]any{[]any{types.KindString, vec.GoString("var1"), charset.CollationUTF8MB4}, []any{types.KindInt64, int64(30)}},
				[]any{[]any{types.KindString, vec.GoString("Var2"), charset.CollationUTF8MB4}, []any{types.KindNull}},
			},
			seedKeep,
		},
		{"uvset/empty-int", 1, uvConstStr("e", charset.CollationUTF8MB4), []any{"col", intFt}, ctxOf(), []any{}, seedKeep},
		{"uvset/empty-str", 1, uvConstStr("e", charset.CollationUTF8MB4), []any{"col", strFt}, ctxOf(), []any{}, seedKeep},
		{"uvset/empty-dt", 1, uvConstStr("e", charset.CollationUTF8MB4), []any{"col", dtFt}, ctxOf(), []any{}, seedKeep},
	}
	for _, sc := range detSets {
		vg.Add(sc.src, "uvset", sc.variant, sc.nameArg, sc.valArg, sc.ctx, sc.rows, sc.seedVars)
	}

	type colSpec struct {
		ft   any
		gen  func() []any
		name string
	}
	specs := []colSpec{
		{intFt, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			vals := []int64{0, 1, -1, 42, -999999, math.MaxInt64, math.MinInt64}
			return []any{types.KindInt64, vals[g.pick(len(vals))]}
		}, "i"},
		{uintFt, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			vals := []uint64{0, 1, 100, math.MaxInt64, math.MaxUint64}
			return []any{types.KindUint64, vals[g.pick(len(vals))]}
		}, "u"},
		{realFt, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			vals := []float64{0, -0.0, 1.5, -2.25, 1e12, -1e-6}
			return []any{types.KindFloat64, math.Float64bits(vals[g.pick(len(vals))])}
		}, "r"},
		{decFt, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			vals := []string{"0.000", "1.234", "-99.500", "12345678.901"}
			return []any{types.KindMysqlDecimal, vals[g.pick(len(vals))]}
		}, "d"},
		{strFt, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			vals := []string{"", "abc", "ABC", "123", "  pad  ", "日本語"}
			return []any{types.KindString, vec.GoString(vals[g.pick(len(vals))]), charset.CollationUTF8MB4}
		}, "s"},
		{dtFt, func() []any {
			if g.pick(4) == 0 {
				return []any{types.KindNull}
			}
			ys := []int{2020, 2026, 1970, 0}
			y := ys[g.pick(len(ys))]
			if y == 0 {
				return mkTime(mysql.TypeDatetime, 0, 0, 0, 0, 0, 0, 0, 0)
			}
			return mkTime(mysql.TypeDatetime, y, 1+g.pick(12), 1+g.pick(28), g.pick(24), g.pick(60), g.pick(60), 0, 0)
		}, "t"},
	}
	varNames := []string{"a", "A", "b", "MyVar", "x"}
	for i := 0; i < 110; i++ {
		sp := specs[g.pick(len(specs))]
		vn := varNames[g.pick(len(varNames))]
		nr := 1 + g.pick(6)
		rows := make([]any, nr)
		for r := 0; r < nr; r++ {
			rows[r] = []any{sp.gen()}
		}
		var seed []any
		if g.pick(2) == 0 {
			seed = seedKeep
		} else {
			seed = []any{}
		}
		ctx := ctxOf()
		if sp.name == "t" && g.pick(2) == 0 {
			ctx = warnCtx()
		}
		vg.Add("uvset/rand", "uvset", g.pick(3), uvConstStr(vn, charset.CollationUTF8MB4), []any{"col", sp.ft}, ctx, rows, seed)
	}

	// --- uvget: deterministic grid covering BuildGetVarFunction + convertReadonlyVarToConst ---
	unsetStrFt := uvFt(mysql.TypeVarString, 0, mysql.MaxFieldVarCharLength, 0, charset.CharsetUTF8MB4, charset.CollationUTF8MB4)
	seedAll := []any{
		[]any{"vi", []any{types.KindInt64, int64(-42)}, intFt},
		[]any{"vu", []any{types.KindUint64, uint64(18446744073709551610)}, uintFt},
		[]any{"vr", []any{types.KindFloat64, math.Float64bits(3.5)}, realFt},
		[]any{"vd", []any{types.KindMysqlDecimal, "12.345"}, decFt},
		[]any{"vs", []any{types.KindString, vec.GoString("123.45"), charset.CollationUTF8MB4}, strFt},
		[]any{"vstr", []any{types.KindString, vec.GoString("2026-12-08 01:02:03"), charset.CollationUTF8MB4}, strFt},
		[]any{"vbad", []any{types.KindString, vec.GoString("not-a-number"), charset.CollationUTF8MB4}, strFt},
		[]any{"vbin", []any{types.KindBinaryLiteral, "6162"}, bitFt},
		[]any{"vbytes", []any{types.KindBytes, "616263"}, binFt},
		[]any{"vt", mkTime(mysql.TypeDatetime, 2026, 12, 8, 10, 20, 30, 0, 0), dtFt},
		[]any{"vdur", []any{types.KindMysqlDuration, int64(3661_000_000_000), int8(0)}, durFt},
		[]any{"vnull", []any{types.KindNull}, nullFt},
	}

	varTypes := []struct {
		label string
		ft    any
	}{
		{"int", intFt},
		{"uint", uintFt},
		{"real", realFt},
		{"dec", decFt},
		{"str", strFt},
		{"unset_str", unsetStrFt},
		{"dt", dtFt},
		{"ts", tsFt},
		{"dur", durFt},
	}
	getNames := []string{"vi", "VI", "vu", "vr", "vd", "vs", "vstr", "vbad", "vbin", "vbytes", "vt", "vdur", "vnull", "unset_var"}

	for _, vt := range varTypes {
		for _, nm := range getNames {
			for _, ro := range []bool{false, true} {
				// Avoid triggering Go's intest.Assert in convertReadonlyVarToConst when readonly eval fails.
				if ro && nm == "vbad" {
					continue
				}
				nr := 3
				if ro {
					nr = 2
				}
				ctx := warnCtx()
				if nm == "vbad" && !ro {
					ctx = strictCtx()
				}
				vg.Add("uvget/"+vt.label, "uvget", nm, vt.ft, ro, ctx, nr, seedAll)
			}
		}
	}
	for _, vt := range []any{intFt, realFt, decFt, strFt, dtFt} {
		vg.Add("uvget/empty", "uvget", "vi", vt, false, ctxOf(), 0, seedAll)
	}
	// Large string flen promotion (TypeMediumBlob / TypeLongBlob) and empty-charset backfill
	// via f.getRetTp() + convertReadonlyVarToConst (both isReadOnly=false and true).
	medBlobStrFt := uvFt(mysql.TypeVarString, 0, mysql.MaxFieldVarCharLength+1, 0, charset.CharsetUTF8MB4, charset.CollationUTF8MB4)
	longBlobStrFt := uvFt(mysql.TypeVarString, 0, mysql.MaxBlobWidth+1, 0, charset.CharsetUTF8MB4, charset.CollationUTF8MB4)
	emptyCsStrFt := uvFt(mysql.TypeVarString, 0, 32, 0, "", "")
	for _, tc := range []struct {
		src string
		ft  any
	}{
		{"uvget/medblob", medBlobStrFt},
		{"uvget/longblob", longBlobStrFt},
		{"uvget/emptycs", emptyCsStrFt},
	} {
		for _, ro := range []bool{false, true} {
			vg.Add(tc.src, "uvget", "vs", tc.ft, ro, warnCtx(), 2, seedAll)
		}
	}
}

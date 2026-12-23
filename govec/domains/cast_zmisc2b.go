package domains

// Domain "cast", MISC2b miscellaneous functions (D08.9, appended at the end; earlier records unchanged):
// Remaining 92 Go functions across pkg/expression/builtin_miscellaneous.go + builtin_miscellaneous_vec.go:
// SLEEP, GET_LOCK / RELEASE_LOCK / IS_FREE_LOCK / IS_USED_LOCK / RELEASE_ALL_LOCKS,
// UUID / IS_UUID / UUID_TO_BIN / BIN_TO_UUID / UUID_SHORT, NAME_CONST (8 EvalType signatures),
// VITESS_HASH, TIDB_SHARD, DEFAULT, MASTER_POS_WAIT, TIDB_ROW_CHECKSUM.
//   - "misc2bbuild": the "arbuild" op for deterministic pure/error builtins.
//   - "misc2bprop": builds & evaluates optional-property / non-deterministic builtins
//     (SLEEP, advisory locks with deterministic in-memory mock lock table, and UUID with
//     deterministic RFC 4122 v1 shape/uniqueness checks) + RequiredOptionalEvalProps + Clone.
//   - source "misc2bclone" (op "mathclone"): deterministic non-prop signatures cloned and evaluated.

import (
	"encoding/hex"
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
	"github.com/pingcap/tidb/pkg/util/dbterror"
)

func misc2bBuildGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_miscellaneous.go:binToUUIDFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:builtinBinToUUIDSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinIsUUIDSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDecimalSig.evalDecimal",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDurationSig.evalDuration",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstIntSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstJSONSig.evalJSON",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstRealSig.evalReal",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstStringSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstTimeSig.evalTime",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstVectorFloat32Sig.evalVectorFloat32",
		"pkg/expression/builtin_miscellaneous.go:builtinTidbShardSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDToBinSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinVitessHashSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:defaultFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:isUUIDFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:masterPosWaitFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:nameConstFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:swapBinaryUUID",
		"pkg/expression/builtin_miscellaneous.go:swapStringUUID",
		"pkg/expression/builtin_miscellaneous.go:tidbRowChecksumFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:tidbShardFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:uuidShortFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:uuidToBinFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:vitessHashFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinBinToUUIDSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinBinToUUIDSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsUUIDSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsUUIDSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDecimalSig.vecEvalDecimal",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDecimalSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDurationSig.vecEvalDuration",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDurationSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstIntSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstIntSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstJSONSig.vecEvalJSON",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstJSONSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstRealSig.vecEvalReal",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstRealSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstStringSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstStringSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstTimeSig.vecEvalTime",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstTimeSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDToBinSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDToBinSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinVitessHashSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinVitessHashSig.vectorized",
	}
}

func misc2bPropGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_miscellaneous.go:builtinFreeLockSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinFreeLockSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_miscellaneous.go:builtinFreeLockSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinLockSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinLockSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_miscellaneous.go:builtinLockSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseAllLocksSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseAllLocksSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseAllLocksSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseLockSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseLockSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseLockSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinSleepSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinSleepSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_miscellaneous.go:builtinSleepSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinUsedLockSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinUsedLockSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_miscellaneous.go:builtinUsedLockSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:isFreeLockFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:isUsedLockFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:lockFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:releaseAllLocksFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:releaseLockFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:sleepFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:uuidFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinSleepSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinSleepSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:doSleep",
	}
}

func misc2bCloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_miscellaneous.go:builtinBinToUUIDSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinIsUUIDSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDecimalSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDurationSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstIntSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstJSONSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstRealSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstStringSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstTimeSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstVectorFloat32Sig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinTidbShardSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDToBinSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinVitessHashSig.Clone",
	}
}

func init() {
	castCoverage["misc2bbuild"] = vec.Coverage{Min: 200, GoFuncs: misc2bBuildGoFuncs()}
	castCoverage["misc2bprop"] = vec.Coverage{Min: 40, GoFuncs: misc2bPropGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, misc2bCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

// ---------------------------------------------------------------- deterministic mock advisory lock context

const misc2bSelfConnID uint64 = 42

var (
	// Use Synthesize rather than NewStd so importing this file does not register
	// new codes into terror.ErrClassToMySQLCodes and alter the `base` domain.
	misc2bErrLockWaitTimeout = dbterror.ClassExecutor.Synthesize(mysql.ErrLockWaitTimeout, "Lock wait timeout exceeded")
	misc2bErrLockDeadlock    = dbterror.ClassExecutor.Synthesize(mysql.ErrLockDeadlock, "Deadlock found when trying to get lock; try restarting transaction")
)

type misc2bMockLockCtx struct {
	held map[string]uint64
}

func newMisc2bMockLockCtx(seedRaw json.RawMessage) *misc2bMockLockCtx {
	held := map[string]uint64{}
	if len(seedRaw) > 0 && string(seedRaw) != "null" {
		var entries []json.RawMessage
		must(json.Unmarshal(seedRaw, &entries))
		for _, e := range entries {
			a := exArr(e)
			held[arg[string](a, 0)] = arg[uint64](a, 1)
		}
	}
	return &misc2bMockLockCtx{held: held}
}

func (m *misc2bMockLockCtx) GetAdvisoryLock(lockName string, _ int64) error {
	if lockName == "__timeout__" {
		return misc2bErrLockWaitTimeout
	}
	if lockName == "__deadlock__" {
		return misc2bErrLockDeadlock
	}
	if owner, ok := m.held[lockName]; ok && owner != misc2bSelfConnID {
		return misc2bErrLockWaitTimeout
	}
	m.held[lockName] = misc2bSelfConnID
	return nil
}

func (m *misc2bMockLockCtx) IsUsedAdvisoryLock(lockName string) uint64 {
	return m.held[lockName]
}

func (m *misc2bMockLockCtx) ReleaseAdvisoryLock(lockName string) bool {
	if owner, ok := m.held[lockName]; ok && owner == misc2bSelfConnID {
		delete(m.held, lockName)
		return true
	}
	return false
}

func (m *misc2bMockLockCtx) ReleaseAllAdvisoryLocks() int {
	var count int
	for k, owner := range m.held {
		if owner == misc2bSelfConnID {
			delete(m.held, k)
			count++
		}
	}
	return count
}

func (m *misc2bMockLockCtx) snapshot() []any {
	keys := make([]string, 0, len(m.held))
	for k := range m.held {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, []any{k, m.held[k]})
	}
	return out
}

func misc2bPropCtx(ctxRaw json.RawMessage, seedRaw json.RawMessage, withProps bool) (*exprstatic.ExprContext, *exprstatic.EvalContext, *misc2bMockLockCtx) {
	if !withProps {
		ctx, ev := castCtx(ctxRaw)
		return ctx, ev, nil
	}
	sv := variable.NewSessionVars(nil)
	sv.TimeZone = gotime.UTC
	_ = sv.SetSystemVar(variable.CharacterSetConnection, charset.CharsetUTF8MB4)
	_ = sv.SetSystemVar(variable.CollationConnection, charset.CollationUTF8MB4)
	locks := newMisc2bMockLockCtx(seedRaw)
	ctx, ev := castCtx(
		ctxRaw,
		exprstatic.WithOptionalProperty(
			expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}),
			expropt.NewAdvisoryLockPropProvider(locks),
		),
	)
	return ctx, ev, locks
}

func misc2bUUIDShape(s string) []any {
	validChars := len(s) == 36
	for i := 0; i < len(s) && validChars; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				validChars = false
			}
		} else if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			validChars = false
		}
	}
	v1 := len(s) == 36 && s[14] == '1'
	rfcVariant := len(s) == 36 && (s[19] == '8' || s[19] == '9' || s[19] == 'a' || s[19] == 'b')
	return []any{len(s), validChars, v1, rfcVariant}
}

func castExecMisc2b(op string, p []json.RawMessage) any {
	switch op {
	case "misc2bbuild":
		return castExecD085("arbuild", p)
	case "misc2bprop":
		// p: [variant, fn, args, ctxRaw, cols, rows, seedLocks, withProps]
		variant := arg[int](p, 0)
		fn := arg[string](p, 1)
		withProps := arg[bool](p, 7)

		ctxRow, evRow, locksRow := misc2bPropCtx(p[3], p[6], withProps)
		fts, input := evInput(p[4], p[5], json.RawMessage("null"))
		m := map[string]any{}
		var args []expression.Expression
		m["args"] = exTry(func() any {
			args = evExprs(ctxRow, p[2], fts)
			evRow.TruncateWarnings(0)
			return nil
		})
		if args == nil {
			return m
		}
		var e expression.Expression
		m["res"] = exTry(func() any {
			var err error
			tp := types.NewFieldType(mysql.TypeUnspecified)
			switch variant {
			case 0:
				e, err = expression.NewFunctionBase(ctxRow, fn, tp, args...)
			case 1:
				e, err = expression.NewFunction(ctxRow, fn, tp, args...)
			default:
				e, err = expression.NewFunctionTryFold(ctxRow, fn, tp, args...)
			}
			if err != nil {
				e = nil
				return exErr(err)
			}
			return sfDump(e)
		})
		m["bwarns"] = ecWarns(evRow.TruncateWarnings(0))
		if e == nil {
			return m
		}
		if sf, ok := e.(*expression.ScalarFunction); ok {
			m["props"] = uint64(sf.Function.RequiredOptionalEvalProps())
		}
		cloned := e.Clone()
		m["clone"] = sfDump(cloned)

		tp := e.GetType(evRow)
		_, evVec, locksVec := misc2bPropCtx(p[3], p[6], withProps)
		if fn == ast.UUID {
			for _, mode := range []struct {
				key  string
				on   bool
				ev   *exprstatic.EvalContext
				expr expression.Expression
			}{{"row", false, evRow, e}, {"vec", true, evVec, cloned}} {
				m[mode.key] = exTry(func() any {
					col := chunk.NewColumn(tp, input.NumRows())
					err := expression.EvalExpr(mode.ev, mode.on, mode.expr, tp.EvalType(), input, col)
					o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(mode.ev.TruncateWarnings(0))}
					if err == nil {
						shapes := make([]any, 0, col.Rows())
						seen := map[string]struct{}{}
						allDistinct := true
						for i := 0; i < col.Rows(); i++ {
							if col.IsNull(i) {
								shapes = append(shapes, nil)
								continue
							}
							s := col.GetString(i)
							if _, dup := seen[s]; dup {
								allDistinct = false
							}
							seen[s] = struct{}{}
							shapes = append(shapes, misc2bUUIDShape(s))
						}
						o["shapes"] = shapes
						o["distinct"] = allDistinct
					}
					return o
				})
			}
			return m
		}

		for _, mode := range []struct {
			key   string
			on    bool
			ev    *exprstatic.EvalContext
			expr  expression.Expression
			locks *misc2bMockLockCtx
		}{{"row", false, evRow, e, locksRow}, {"vec", true, evVec, cloned, locksVec}} {
			m[mode.key] = exTry(func() any {
				col := chunk.NewColumn(tp, input.NumRows())
				err := expression.EvalExpr(mode.ev, mode.on, mode.expr, tp.EvalType(), input, col)
				o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(mode.ev.TruncateWarnings(0))}
				if err == nil {
					o["v"] = evColumn(col, tp, col.Rows())
				}
				if mode.locks != nil {
					o["locks"] = mode.locks.snapshot()
				}
				return o
			})
		}
		return m
	default:
		return nil
	}
}

func castGenerateMisc2b(vg *vec.Gen, g *castGen) {
	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)

	ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
	ftBin.SetCharset(charset.CharsetBin)
	ftBin.SetCollate(charset.CollationBin)

	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)
	ftUint := castFt(mysql.TypeLonglong, mysql.UnsignedFlag, 20, 0)
	ftIntNN := castFt(mysql.TypeLonglong, mysql.NotNullFlag, 20, 0)
	ftReal := castFt(mysql.TypeDouble, 0, 22, -1)
	ftDec := castFt(mysql.TypeNewDecimal, 0, 12, 4)
	ftTime := castFt(mysql.TypeDatetime, mysql.NotNullFlag|mysql.BinaryFlag, 26, 6)
	ftTs := castFt(mysql.TypeTimestamp, 0, 19, 0)
	ftDur := castFt(mysql.TypeDuration, 0, 14, 3)
	ftJSON := castFt(mysql.TypeJSON, mysql.BinaryFlag, -1, 0)
	ftVec := castFt(mysql.TypeTiDBVectorFloat32, mysql.BinaryFlag, -1, 0)

	strD := func(s string) []any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	binD := func(b []byte) []any { return []any{types.KindString, vec.GoString(string(b)), charset.CollationBin} }
	intD := func(v int64) []any { return []any{types.KindInt64, v} }
	uintD := func(v uint64) []any { return []any{types.KindUint64, v} }
	realD := func(v float64) []any { return []any{types.KindFloat64, math.Float64bits(v)} }
	decD := func(s string) []any { return []any{types.KindMysqlDecimal, s} }
	timeD := func(s string) []any {
		t, _ := types.ParseDatetime(types.DefaultStmtNoWarningContext, s)
		return []any{types.KindMysqlTime, uint64(t.CoreTime()), t.Type(), t.Fsp()}
	}
	durD := func(ns int64, fsp int) []any { return []any{types.KindMysqlDuration, ns, fsp} }
	jsonD := func(s string) []any {
		j, _ := types.ParseBinaryJSONFromString(s)
		return []any{types.KindMysqlJSON, j.TypeCode, hex.EncodeToString(j.Value)}
	}
	vecD := func(s string) []any { return []any{types.KindVectorFloat32, s} }
	nullD := []any{types.KindNull}

	cStr := func(s string, ft *types.FieldType) any {
		return []any{"const", []any{types.KindString, vec.GoString(s), ft.GetCollate()}, sfFtIn(ft)}
	}
	cBin := func(b []byte) any { return []any{"const", binD(b), sfFtIn(ftBin)} }
	cInt := func(v int64) any { return []any{"const", intD(v), sfFtIn(ftInt)} }
	cUint := func(v uint64) any { return []any{"const", uintD(v), sfFtIn(ftUint)} }
	cReal := func(v float64) any { return []any{"const", realD(v), sfFtIn(ftReal)} }
	cDec := func(s string) any { return []any{"const", decD(s), sfFtIn(ftDec)} }
	cTime := func(s string) any { return []any{"const", timeD(s), sfFtIn(ftTime)} }
	cDur := func(ns int64, fsp int) any { return []any{"const", durD(ns, fsp), sfFtIn(ftDur)} }
	cJSON := func(s string) any { return []any{"const", jsonD(s), sfFtIn(ftJSON)} }
	cVec := func(s string) any { return []any{"const", vecD(s), sfFtIn(ftVec)} }
	cNull := func(ft *types.FieldType) any { return []any{"const", nullD, sfFtIn(ft)} }
	colArg := func(idx int) any { return []any{"col", idx} }
	colsOf := func(fts ...*types.FieldType) []any {
		out := make([]any, len(fts))
		for i, ft := range fts {
			out[i] = sfFtIn(ft)
		}
		return out
	}

	emitBuild := func(src string, v int, fn string, args []any, cols []any, rows [][]any) {
		vg.Add(src, "misc2bbuild", v, fn, args, g.mathCtx(), cols, rows, nil)
	}
	emitProp := func(src string, v int, fn string, args []any, cols []any, rows [][]any, seedLocks []any, withProps bool) {
		vg.Add(src, "misc2bprop", v, fn, args, g.mathCtx(), cols, rows, seedLocks, withProps)
	}

	dummyCols := colsOf(ftStr)
	dummyRows := [][]any{{strD("x")}}

	// ------------------------------------------------------------------ 1. Unimplemented stubs & arity errors
	for _, fn := range []string{ast.DefaultFunc, ast.MasterPosWait, ast.UUIDShort, ast.TiDBRowChecksum} {
		for v := 0; v <= 2; v++ {
			emitBuild("misc2b_stub", v, fn, []any{}, dummyCols, dummyRows)
			emitBuild("misc2b_stub", v, fn, []any{cStr("a", ftStr)}, dummyCols, dummyRows)
			emitBuild("misc2b_stub", v, fn, []any{cStr("a", ftStr), cInt(1)}, dummyCols, dummyRows)
		}
	}
	for _, fn := range []string{ast.IsUUID, ast.VitessHash, ast.TiDBShard, ast.Sleep, ast.ReleaseLock, ast.IsFreeLock, ast.IsUsedLock} {
		emitBuild("misc2b_err", 0, fn, []any{}, dummyCols, dummyRows)
		emitBuild("misc2b_err", 0, fn, []any{cStr("a", ftStr), cInt(1)}, dummyCols, dummyRows)
	}
	for _, fn := range []string{ast.NameConst, ast.GetLock} {
		emitBuild("misc2b_err", 0, fn, []any{cStr("a", ftStr)}, dummyCols, dummyRows)
		emitBuild("misc2b_err", 0, fn, []any{cStr("a", ftStr), cInt(1), cInt(2)}, dummyCols, dummyRows)
	}
	for _, fn := range []string{ast.UUIDToBin, ast.BinToUUID} {
		emitBuild("misc2b_err", 0, fn, []any{}, dummyCols, dummyRows)
		emitBuild("misc2b_err", 0, fn, []any{cStr("a", ftStr), cInt(1), cInt(2)}, dummyCols, dummyRows)
	}
	for _, fn := range []string{ast.UUID, ast.ReleaseAllLocks} {
		emitBuild("misc2b_err", 0, fn, []any{cInt(1)}, dummyCols, dummyRows)
	}

	// ------------------------------------------------------------------ 2. NAME_CONST (all 8 EvalTypes)
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_int", ftStr), colArg(0)}, colsOf(ftInt), [][]any{{intD(-7)}, {intD(0)}, {intD(9223372036854775807)}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_uint", ftStr), colArg(0)}, colsOf(ftUint), [][]any{{uintD(0)}, {uintD(18446744073709551615)}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_nn", ftStr), colArg(0)}, colsOf(ftIntNN), [][]any{{intD(1)}, {intD(2)}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_real", ftStr), colArg(0)}, colsOf(ftReal), [][]any{{realD(0.0)}, {realD(-3.5)}, {realD(1e100)}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_dec", ftStr), colArg(0)}, colsOf(ftDec), [][]any{{decD("0.0000")}, {decD("12345.6789")}, {decD("-0.0001")}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_str", ftStr), colArg(0)}, colsOf(ftStr), [][]any{{strD("")}, {strD("hello")}, {strD("日本語")}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_bin", ftStr), colArg(0)}, colsOf(ftBin), [][]any{{binD([]byte{0x00, 0xff})}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_dt", ftStr), colArg(0)}, colsOf(ftTime), [][]any{{timeD("2026-06-15 12:34:56.789000")}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_ts", ftStr), colArg(0)}, colsOf(ftTs), [][]any{{timeD("2026-06-15 12:34:56")}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_dur", ftStr), colArg(0)}, colsOf(ftDur), [][]any{{durD(3723000000000, 3)}, {durD(-5000000000, 3)}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_json", ftStr), colArg(0)}, colsOf(ftJSON), [][]any{{jsonD(`{"k":[1,true,null]}`)}, {jsonD(`"abc"`)}, {nullD}})
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{cStr("n_vec", ftStr), colArg(0)}, colsOf(ftVec), [][]any{{vecD("[1,2.5,-3]")}, {vecD("[]")}, {nullD}})
	// Non-constant / NULL first arg ignored at runtime in both row & vec modes
	emitBuild("misc2b_nameconst", 0, ast.NameConst, []any{colArg(0), colArg(1)}, colsOf(ftStr, ftInt), [][]any{{nullD, intD(10)}, {strD("k"), nullD}, {strD("k2"), intD(-99)}})
	// Constants + fold variants
	for v := 0; v <= 2; v++ {
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_int", ftStr), cInt(7)}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_uint", ftStr), cUint(7)}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_real", ftStr), cReal(2.5)}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_dec", ftStr), cDec("1.2500")}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_str", ftStr), cStr("abc", ftStr)}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_dt", ftStr), cTime("2026-01-02 03:04:05.000000")}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_dur", ftStr), cDur(1000000000, 3)}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_json", ftStr), cJSON(`[1,2]`)}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cStr("c_vec", ftStr), cVec("[0.5,-1.5]")}, dummyCols, dummyRows)
		emitBuild("misc2b_nameconst", v, ast.NameConst, []any{cNull(ftStr), cNull(ftInt)}, dummyCols, dummyRows)
	}

	// ------------------------------------------------------------------ 3. IS_UUID
	isUUIDSamples := []string{
		"6ccd780c-baba-1026-9564-5b8c656024db",
		"6CCD780C-BABA-1026-9564-5B8C656024DB",
		"6ccd780cbaba102695645b8c656024db",
		"{6ccd780c-baba-1026-9564-5b8c656024db}",
		"{99a9ad03-5298-11ec-8f5c-00ff90147ac3*", // google/uuid#60 quirk preserved by Go v8.5.8
		"urn:uuid:6ccd780c-baba-1026-9564-5b8c656024db",
		"URN:UUID:6CCD780C-BABA-1026-9564-5B8C656024DB",
		"bad:uuid:6ccd780c-baba-1026-9564-5b8c656024db",
		"00000000-0000-0000-0000-000000000000",
		"ffffffff-ffff-ffff-ffff-ffffffffffff",
		"6ccd780c-baba-1026-9564-5b8c656024d",
		"6ccd780c-baba-1026-9564-5b8c656024dbb",
		"6ccd780c_baba-1026-9564-5b8c656024db",
		"6ccd780g-baba-1026-9564-5b8c656024db",
		"6ccd780cbaba102695645b8c656024dg",
		"",
		"not-a-uuid",
		" 6ccd780c-baba-1026-9564-5b8c656024db",
		"6ccd780c-baba-1026-9564-5b8c656024db ",
	}
	isUUIDRows := make([][]any, 0, len(isUUIDSamples)+2)
	for _, s := range isUUIDSamples {
		isUUIDRows = append(isUUIDRows, []any{strD(s)})
		emitBuild("misc2b_is_uuid", g.pick(3), ast.IsUUID, []any{cStr(s, ftStr)}, dummyCols, dummyRows)
	}
	isUUIDRows = append(isUUIDRows, []any{nullD}, []any{binD([]byte{0xff, 0xfe, 0x00})})
	emitBuild("misc2b_is_uuid", 0, ast.IsUUID, []any{colArg(0)}, colsOf(ftStr), isUUIDRows)
	emitBuild("misc2b_is_uuid", 1, ast.IsUUID, []any{cNull(ftStr)}, dummyCols, dummyRows)

	// ------------------------------------------------------------------ 4. UUID_TO_BIN & BIN_TO_UUID
	validUUIDs := []string{
		"6ccd780c-baba-1026-9564-5b8c656024db",
		"6CCD780C-BABA-1026-9564-5B8C656024DB",
		"6ccd780cbaba102695645b8c656024db",
		"{6ccd780c-baba-1026-9564-5b8c656024db}",
		"urn:uuid:6ccd780c-baba-1026-9564-5b8c656024db",
		"00000000-0000-0000-0000-000000000000",
		"ffffffff-ffff-ffff-ffff-ffffffffffff",
		"01020304-0506-0708-090a-0b0c0d0e0f10",
	}
	for _, u := range validUUIDs {
		emitBuild("misc2b_uuid_to_bin", g.pick(3), ast.UUIDToBin, []any{cStr(u, ftStr)}, dummyCols, dummyRows)
		emitBuild("misc2b_uuid_to_bin", g.pick(3), ast.UUIDToBin, []any{cStr(u, ftStr), cInt(0)}, dummyCols, dummyRows)
		emitBuild("misc2b_uuid_to_bin", g.pick(3), ast.UUIDToBin, []any{cStr(u, ftStr), cInt(1)}, dummyCols, dummyRows)
		emitBuild("misc2b_uuid_to_bin", g.pick(3), ast.UUIDToBin, []any{cStr(u, ftStr), cInt(-5)}, dummyCols, dummyRows)
		emitBuild("misc2b_uuid_to_bin", g.pick(3), ast.UUIDToBin, []any{cStr(u, ftStr), cNull(ftInt)}, dummyCols, dummyRows)
	}
	u2bRows1 := make([][]any, 0, len(validUUIDs)+1)
	u2bRows2 := make([][]any, 0, len(validUUIDs)+2)
	for i, u := range validUUIDs {
		u2bRows1 = append(u2bRows1, []any{strD(u)})
		var flag any = intD(int64(i % 3) - 1)
		if i == 3 {
			flag = nullD
		}
		u2bRows2 = append(u2bRows2, []any{strD(u), flag})
	}
	u2bRows1 = append(u2bRows1, []any{nullD})
	u2bRows2 = append(u2bRows2, []any{nullD, intD(1)}, []any{nullD, nullD})
	emitBuild("misc2b_uuid_to_bin", 0, ast.UUIDToBin, []any{colArg(0)}, colsOf(ftStr), u2bRows1)
	emitBuild("misc2b_uuid_to_bin", 0, ast.UUIDToBin, []any{colArg(0), colArg(1)}, colsOf(ftStr, ftInt), u2bRows2)
	// Invalid UUID error paths (row & vec)
	for _, bad := range []string{"", "not-a-uuid", "6ccd780g-baba-1026-9564-5b8c656024db"} {
		emitBuild("misc2b_uuid_to_bin_err", 0, ast.UUIDToBin, []any{cStr(bad, ftStr)}, dummyCols, dummyRows)
		emitBuild("misc2b_uuid_to_bin_err", 0, ast.UUIDToBin, []any{colArg(0)}, colsOf(ftStr), [][]any{{strD(validUUIDs[0])}, {strD(bad)}})
		emitBuild("misc2b_uuid_to_bin_err", 0, ast.UUIDToBin, []any{colArg(0), colArg(1)}, colsOf(ftStr, ftInt), [][]any{{nullD, intD(1)}, {strD(bad), intD(0)}})
	}

	validBins := [][]byte{
		{0x6c, 0xcd, 0x78, 0x0c, 0xba, 0xba, 0x10, 0x26, 0x95, 0x64, 0x5b, 0x8c, 0x65, 0x60, 0x24, 0xdb},
		{0x10, 0x26, 0xba, 0xba, 0x6c, 0xcd, 0x78, 0x0c, 0x95, 0x64, 0x5b, 0x8c, 0x65, 0x60, 0x24, 0xdb},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
	}
	for _, b := range validBins {
		emitBuild("misc2b_bin_to_uuid", g.pick(3), ast.BinToUUID, []any{cBin(b)}, dummyCols, dummyRows)
		emitBuild("misc2b_bin_to_uuid", g.pick(3), ast.BinToUUID, []any{cBin(b), cInt(0)}, dummyCols, dummyRows)
		emitBuild("misc2b_bin_to_uuid", g.pick(3), ast.BinToUUID, []any{cBin(b), cInt(1)}, dummyCols, dummyRows)
		emitBuild("misc2b_bin_to_uuid", g.pick(3), ast.BinToUUID, []any{cBin(b), cInt(-3)}, dummyCols, dummyRows)
		emitBuild("misc2b_bin_to_uuid", g.pick(3), ast.BinToUUID, []any{cBin(b), cNull(ftInt)}, dummyCols, dummyRows)
	}
	b2uRows1 := make([][]any, 0, len(validBins)+1)
	b2uRows2 := make([][]any, 0, len(validBins)+2)
	for i, b := range validBins {
		b2uRows1 = append(b2uRows1, []any{binD(b)})
		var flag any = intD(int64(i % 2))
		if i == 2 {
			flag = nullD
		}
		b2uRows2 = append(b2uRows2, []any{binD(b), flag})
	}
	b2uRows1 = append(b2uRows1, []any{nullD})
	b2uRows2 = append(b2uRows2, []any{nullD, intD(1)}, []any{nullD, nullD})
	emitBuild("misc2b_bin_to_uuid", 0, ast.BinToUUID, []any{colArg(0)}, colsOf(ftBin), b2uRows1)
	emitBuild("misc2b_bin_to_uuid", 0, ast.BinToUUID, []any{colArg(0), colArg(1)}, colsOf(ftBin, ftInt), b2uRows2)
	for _, bad := range [][]byte{{}, {1, 2, 3}, make([]byte, 15), make([]byte, 17)} {
		emitBuild("misc2b_bin_to_uuid_err", 0, ast.BinToUUID, []any{cBin(bad)}, dummyCols, dummyRows)
		emitBuild("misc2b_bin_to_uuid_err", 0, ast.BinToUUID, []any{colArg(0)}, colsOf(ftBin), [][]any{{binD(validBins[0])}, {binD(bad)}})
	}

	// ------------------------------------------------------------------ 5. VITESS_HASH & TIDB_SHARD
	hashInts := []int64{
		0, 1, -1, 2, -2, 42, 100, 255, 256, 123456789,
		math.MaxInt32, math.MinInt32, math.MaxInt64, math.MinInt64,
		0x0123456789abcdef, -0x0123456789abcdef,
	}
	hashRows := make([][]any, 0, len(hashInts)+1)
	for _, v := range hashInts {
		hashRows = append(hashRows, []any{intD(v)})
		emitBuild("misc2b_vitess_hash", g.pick(3), ast.VitessHash, []any{cInt(v)}, dummyCols, dummyRows)
		emitBuild("misc2b_tidb_shard", g.pick(3), ast.TiDBShard, []any{cInt(v)}, dummyCols, dummyRows)
	}
	hashRows = append(hashRows, []any{nullD})
	emitBuild("misc2b_vitess_hash", 0, ast.VitessHash, []any{colArg(0)}, colsOf(ftInt), hashRows)
	emitBuild("misc2b_tidb_shard", 0, ast.TiDBShard, []any{colArg(0)}, colsOf(ftInt), hashRows)
	// Unsigned & string coercion
	emitBuild("misc2b_vitess_hash", 0, ast.VitessHash, []any{colArg(0)}, colsOf(ftUint), [][]any{{uintD(0)}, {uintD(math.MaxUint64)}, {nullD}})
	emitBuild("misc2b_tidb_shard", 0, ast.TiDBShard, []any{colArg(0)}, colsOf(ftUint), [][]any{{uintD(0)}, {uintD(math.MaxUint64)}, {nullD}})
	emitBuild("misc2b_vitess_hash", 0, ast.VitessHash, []any{cStr("abc", ftStr)}, dummyCols, dummyRows)
	emitBuild("misc2b_tidb_shard", 0, ast.TiDBShard, []any{cStr("abc", ftStr)}, dummyCols, dummyRows)
	emitBuild("misc2b_vitess_hash", 1, ast.VitessHash, []any{cNull(ftInt)}, dummyCols, dummyRows)
	emitBuild("misc2b_tidb_shard", 1, ast.TiDBShard, []any{cNull(ftInt)}, dummyCols, dummyRows)

	// ------------------------------------------------------------------ 6. Randomized misc2bbuild coverage
	for i := 0; i < 120; i++ {
		switch g.pick(5) {
		case 0: // VITESS_HASH random int64
			v := int64(g.rng.Uint64())
			emitBuild("misc2b_rand", g.pick(3), ast.VitessHash, []any{cInt(v)}, dummyCols, dummyRows)
		case 1: // TIDB_SHARD random int64
			v := int64(g.rng.Uint64())
			emitBuild("misc2b_rand", g.pick(3), ast.TiDBShard, []any{cInt(v)}, dummyCols, dummyRows)
		case 2: // UUID_TO_BIN random 16-byte round-trip
			var b [16]byte
			for j := range b {
				b[j] = byte(g.rng.Uint32())
			}
			swap := int64(g.pick(3) - 1)
			emitBuild("misc2b_rand", g.pick(3), ast.BinToUUID, []any{cBin(b[:]), cInt(swap)}, dummyCols, dummyRows)
		case 3: // IS_UUID random string
			s := isUUIDSamples[g.pick(len(isUUIDSamples))]
			emitBuild("misc2b_rand", g.pick(3), ast.IsUUID, []any{cStr(s, ftStr)}, dummyCols, dummyRows)
		default: // NAME_CONST random int
			v := int64(g.rng.Int64N(10000) - 5000)
			emitBuild("misc2b_rand", g.pick(3), ast.NameConst, []any{cStr("r", ftStr), cInt(v)}, dummyCols, dummyRows)
		}
	}

	// ------------------------------------------------------------------ 7. Optional-prop & UUID (misc2bprop)
	seedLocks := []any{
		[]any{"other_lock", uint64(7)},
		[]any{"my_lock", misc2bSelfConnID},
		[]any{"my_second", misc2bSelfConnID},
	}
	long65 := strings.Repeat("a", 65)
	long64 := strings.Repeat("A", 64)
	// Unicode expanding lowercase: U+0130 ('İ') lowercases to 'i' + U+0307 (2 runes) in Go strings.ToLower
	expanding64 := strings.Repeat("\u0130", 33) + strings.Repeat("a", 31) // 64 runes -> 97 runes after ToLower!

	// SLEEP (deterministic: 0, -1, NULL, overflow; with & without SessionVarsPropProvider)
	for v := 0; v <= 2; v++ {
		emitProp("misc2b_sleep", v, ast.Sleep, []any{cReal(0.0)}, dummyCols, dummyRows, nil, true)
		emitProp("misc2b_sleep", v, ast.Sleep, []any{cReal(-1.0)}, dummyCols, dummyRows, nil, true)
		emitProp("misc2b_sleep", v, ast.Sleep, []any{cNull(ftReal)}, dummyCols, dummyRows, nil, true)
	}
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{cReal(1e308)}, dummyCols, dummyRows, nil, true)
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{cReal(math.NaN())}, dummyCols, dummyRows, nil, true)
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{cReal(math.Inf(1))}, dummyCols, dummyRows, nil, true)
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{cReal(math.Inf(-1))}, dummyCols, dummyRows, nil, true)
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{cReal(0.0)}, dummyCols, dummyRows, nil, false)
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{colArg(0)}, colsOf(ftReal), [][]any{{realD(0.0)}, {realD(-0.5)}, {nullD}}, nil, true)
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{colArg(0)}, colsOf(ftReal), [][]any{{realD(0.0)}, {realD(math.NaN())}, {realD(0.0)}}, nil, true)
	emitProp("misc2b_sleep", 0, ast.Sleep, []any{colArg(0)}, colsOf(ftReal), [][]any{{realD(0.0)}, {realD(1e308)}}, nil, true)

	// GET_LOCK
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("NewLock", ftStr), cInt(10)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("MY_LOCK", ftStr), cInt(5)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("other_lock", ftStr), cInt(5)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("__timeout__", ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("__deadlock__", ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("null_to", ftStr), cNull(ftInt)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("neg_to", ftStr), cInt(-1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("big_to", ftStr), cInt(99999)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cNull(ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("", ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr(long64, ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr(long65, ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr(expanding64, ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr(expanding64, ftStr), cInt(-1)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr(expanding64, ftStr), cInt(99999)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{cStr("noprop", ftStr), cInt(1)}, dummyCols, dummyRows, seedLocks, false)
	emitProp("misc2b_lock", 0, ast.GetLock, []any{colArg(0), colArg(1)}, colsOf(ftStr, ftInt), [][]any{{strD("k1"), intD(0)}, {strD("K2"), intD(-5)}, {strD("other_lock"), intD(1)}}, seedLocks, true)

	// RELEASE_LOCK
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cStr("MY_LOCK", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cStr("other_lock", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cStr("missing", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cNull(ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cStr("", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cStr(long65, ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cStr(expanding64, ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_lock", 0, ast.ReleaseLock, []any{cStr("my_lock", ftStr)}, dummyCols, dummyRows, seedLocks, false)

	// IS_FREE_LOCK
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cStr("MY_LOCK", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cStr("other_lock", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cStr("free_one", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cNull(ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cStr("", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cStr(long65, ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cStr(expanding64, ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_free_lock", 0, ast.IsFreeLock, []any{cStr("free_one", ftStr)}, dummyCols, dummyRows, seedLocks, false)

	// IS_USED_LOCK
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cStr("MY_LOCK", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cStr("other_lock", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cStr("free_one", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cNull(ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cStr("", ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cStr(long65, ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cStr(expanding64, ftStr)}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_is_used_lock", 0, ast.IsUsedLock, []any{cStr("my_lock", ftStr)}, dummyCols, dummyRows, seedLocks, false)

	// RELEASE_ALL_LOCKS
	emitProp("misc2b_release_all_locks", 0, ast.ReleaseAllLocks, []any{}, dummyCols, dummyRows, seedLocks, true)
	emitProp("misc2b_release_all_locks", 0, ast.ReleaseAllLocks, []any{}, dummyCols, dummyRows, nil, true)
	emitProp("misc2b_release_all_locks", 0, ast.ReleaseAllLocks, []any{}, dummyCols, dummyRows, seedLocks, false)

	// UUID (shape & uniqueness across multi-row chunk in both row & vec modes)
	for v := 0; v <= 2; v++ {
		emitProp("misc2b_uuid", v, ast.UUID, []any{}, dummyCols, [][]any{{strD("r1")}, {strD("r2")}, {strD("r3")}, {strD("r4")}}, nil, true)
	}

	// ------------------------------------------------------------------ 8. Clone coverage (mathclone)
	cloneSteps := []int{0, 1, 0, 1}
	cloneIdx := 0
	cloneCols := func(fn string, args []any, fts []*types.FieldType, rows [][]any) {
		vg.Add("misc2bclone", "mathclone", cloneIdx%2, fn, args, g.mathCtx(), colsOf(fts...), rows, nil, cloneSteps)
		cloneIdx++
	}
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftInt}, [][]any{{intD(1)}, {nullD}})
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftReal}, [][]any{{realD(1.5)}, {nullD}})
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftDec}, [][]any{{decD("2.5000")}, {nullD}})
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftStr}, [][]any{{strD("hi")}, {nullD}})
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftTime}, [][]any{{timeD("2026-06-15 00:00:00.000000")}, {nullD}})
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftDur}, [][]any{{durD(1000000000, 3)}, {nullD}})
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftJSON}, [][]any{{jsonD(`{"a":1}`)}, {nullD}})
	cloneCols(ast.NameConst, []any{cStr("n", ftStr), colArg(0)}, []*types.FieldType{ftVec}, [][]any{{vecD("[1,2]")}, {nullD}})
	cloneCols(ast.IsUUID, []any{colArg(0)}, []*types.FieldType{ftStr}, [][]any{{strD(validUUIDs[0])}, {strD("bad")}, {nullD}})
	cloneCols(ast.UUIDToBin, []any{colArg(0), cInt(1)}, []*types.FieldType{ftStr}, [][]any{{strD(validUUIDs[0])}, {nullD}})
	cloneCols(ast.BinToUUID, []any{colArg(0), cInt(1)}, []*types.FieldType{ftBin}, [][]any{{binD(validBins[0])}, {nullD}})
	cloneCols(ast.VitessHash, []any{colArg(0)}, []*types.FieldType{ftInt}, [][]any{{intD(42)}, {nullD}})
	cloneCols(ast.TiDBShard, []any{colArg(0)}, []*types.FieldType{ftInt}, [][]any{{intD(42)}, {nullD}})
}

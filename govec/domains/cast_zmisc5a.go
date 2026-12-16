package domains

// Domain "cast", MISC5a information/formatting/BENCHMARK/SQL-digest functions (D08.9 + D08.12 P1-1,
// appended at the end; earlier records are unchanged):
// 93 D08.9 Go functions (65 in pkg/expression/builtin_info.go + 28 in builtin_info_vec.go) +
// 5 D08.12 P1-1 SQLDigestTextRetriever functions (runMockQuery is unit-tested in Rust):
//   - "misc5abuild": the "arbuild" op for FORMAT_BYTES, FORMAT_NANO_TIME, BENCHMARK (const > 0
//     vectorized, const == 0 / < 0 / non-const non-vectorized, all 7 supported EvalTypes +
//     ETVectorFloat32 unsupported error, arg error propagation), and TIDB_ENCODE_SQL_DIGEST.
//   - "misc5aprop":
//       (a) "info": DATABASE / SCHEMA, FOUND_ROWS, CURRENT_USER, CURRENT_ROLE,
//           CURRENT_RESOURCE_GROUP (+ getHintResourceGroupName), USER / SESSION_USER / SYSTEM_USER,
//           CONNECTION_ID, LAST_INSERT_ID (0-arg & 1-arg incl. reverse-scan SetLastInsertID check),
//           VERSION, TIDB_VERSION, TIDB_IS_DDL_OWNER, ROW_COUNT (row & vec, 0-row chunks,
//           missing props, nil user, RequiredOptionalEvalProps, Clone);
//       (b) "digest_decode": TIDB_DECODE_SQL_DIGESTS (ProcessPriv denied at build & eval,
//           invalid JSON array >32B truncation warning, "null" JSON, 1-arg & 2-arg truncation +
//           HTML escaping, SQLExecutor error & context deadline/canceled, missing props, Clone);
//       (c) "digest_retriever": SQLDigestTextRetriever (RetrieveLocal / RetrieveGlobal /
//           runFetchDigestQuery / updateDigestInfo via mock SQLExecutor).
//   - source "misc5aclone" (op "mathclone"): FORMAT_BYTES, FORMAT_NANO_TIME, BENCHMARK,
//     TIDB_ENCODE_SQL_DIGEST cloned and evaluated.

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	gotime "time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/auth"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/sqlexec"
)

func misc5aBuildGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_info.go:formatBytesFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinFormatBytesSig.evalString",
		"pkg/expression/builtin_info.go:formatNanoTimeFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinFormatNanoTimeSig.evalString",
		"pkg/expression/builtin_info.go:benchmarkFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinBenchmarkSig.evalInt",
		"pkg/expression/builtin_info_vec.go:builtinBenchmarkSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinBenchmarkSig.vecEvalInt",
		"pkg/expression/builtin_info.go:tidbEncodeSQLDigestFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeSQLDigestSig.evalString",
	}
}

func misc5aPropGoFuncs() []string {
	return []string{
		// DATABASE / SCHEMA
		"pkg/expression/builtin_info.go:databaseFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinDatabaseSig.Clone",
		"pkg/expression/builtin_info.go:builtinDatabaseSig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinDatabaseSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinDatabaseSig.vecEvalString",
		// FOUND_ROWS
		"pkg/expression/builtin_info.go:foundRowsFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinFoundRowsSig.Clone",
		"pkg/expression/builtin_info.go:builtinFoundRowsSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinFoundRowsSig.evalInt",
		"pkg/expression/builtin_info_vec.go:builtinFoundRowsSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinFoundRowsSig.vecEvalInt",
		// CURRENT_USER
		"pkg/expression/builtin_info.go:currentUserFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinCurrentUserSig.Clone",
		"pkg/expression/builtin_info.go:builtinCurrentUserSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinCurrentUserSig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinCurrentUserSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinCurrentUserSig.vecEvalString",
		// CURRENT_ROLE
		"pkg/expression/builtin_info.go:currentRoleFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinCurrentRoleSig.Clone",
		"pkg/expression/builtin_info.go:builtinCurrentRoleSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinCurrentRoleSig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinCurrentRoleSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinCurrentRoleSig.vecEvalString",
		// CURRENT_RESOURCE_GROUP
		"pkg/expression/builtin_info.go:currentResourceGroupFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinCurrentResourceGroupSig.Clone",
		"pkg/expression/builtin_info.go:builtinCurrentResourceGroupSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinCurrentResourceGroupSig.evalString",
		"pkg/expression/builtin_info.go:getHintResourceGroupName",
		"pkg/expression/builtin_info_vec.go:builtinCurrentResourceGroupSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinCurrentResourceGroupSig.vecEvalString",
		// USER / SESSION_USER / SYSTEM_USER
		"pkg/expression/builtin_info.go:userFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinUserSig.Clone",
		"pkg/expression/builtin_info.go:builtinUserSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinUserSig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinUserSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinUserSig.vecEvalString",
		// CONNECTION_ID
		"pkg/expression/builtin_info.go:connectionIDFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinConnectionIDSig.Clone",
		"pkg/expression/builtin_info.go:builtinConnectionIDSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinConnectionIDSig.evalInt",
		"pkg/expression/builtin_info_vec.go:builtinConnectionIDSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinConnectionIDSig.vecEvalInt",
		// LAST_INSERT_ID (0-arg & 1-arg)
		"pkg/expression/builtin_info.go:lastInsertIDFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinLastInsertIDSig.Clone",
		"pkg/expression/builtin_info.go:builtinLastInsertIDSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinLastInsertIDSig.evalInt",
		"pkg/expression/builtin_info_vec.go:builtinLastInsertIDSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinLastInsertIDSig.vecEvalInt",
		"pkg/expression/builtin_info.go:builtinLastInsertIDWithIDSig.Clone",
		"pkg/expression/builtin_info.go:builtinLastInsertIDWithIDSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinLastInsertIDWithIDSig.evalInt",
		"pkg/expression/builtin_info_vec.go:builtinLastInsertIDWithIDSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinLastInsertIDWithIDSig.vecEvalInt",
		// VERSION / TIDB_VERSION
		"pkg/expression/builtin_info.go:versionFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinVersionSig.Clone",
		"pkg/expression/builtin_info.go:builtinVersionSig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinVersionSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinVersionSig.vecEvalString",
		"pkg/expression/builtin_info.go:tidbVersionFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBVersionSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBVersionSig.evalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBVersionSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinTiDBVersionSig.vecEvalString",
		// TIDB_IS_DDL_OWNER
		"pkg/expression/builtin_info.go:tidbIsDDLOwnerFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBIsDDLOwnerSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBIsDDLOwnerSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBIsDDLOwnerSig.evalInt",
		"pkg/expression/builtin_info_vec.go:builtinTiDBIsDDLOwnerSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinTiDBIsDDLOwnerSig.vecEvalInt",
		// ROW_COUNT
		"pkg/expression/builtin_info.go:rowCountFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinRowCountSig.Clone",
		"pkg/expression/builtin_info.go:builtinRowCountSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinRowCountSig.evalInt",
		"pkg/expression/builtin_info_vec.go:builtinRowCountSig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinRowCountSig.vecEvalInt",
		// TIDB_DECODE_SQL_DIGESTS
		"pkg/expression/builtin_info.go:tidbDecodeSQLDigestsFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeSQLDigestsSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeSQLDigestsSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeSQLDigestsSig.evalString",
		// P1-1 (D08.12): SQLDigestTextRetriever
		"NewSQLDigestTextRetriever",
		"SQLDigestTextRetriever.RetrieveLocal",
		"SQLDigestTextRetriever.RetrieveGlobal",
		"SQLDigestTextRetriever.runFetchDigestQuery",
		"SQLDigestTextRetriever.updateDigestInfo",
	}
}

func misc5aCloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_info.go:builtinFormatBytesSig.Clone",
		"pkg/expression/builtin_info.go:builtinFormatNanoTimeSig.Clone",
		"pkg/expression/builtin_info.go:builtinBenchmarkSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeSQLDigestSig.Clone",
	}
}

func init() {
	castCoverage["misc5abuild"] = vec.Coverage{Min: 60, GoFuncs: misc5aBuildGoFuncs()}
	castCoverage["misc5aprop"] = vec.Coverage{Min: 60, GoFuncs: misc5aPropGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, misc5aCloneGoFuncs()...)
	castCoverage["mathclone"] = c
	d := vec.Lookup("cast")
	d.Files = append(append([]string{}, d.Files...), "pkg/expression/builtin_info_vec.go")
}

func castExecMisc5a(op string, p []json.RawMessage) any {
	switch op {
	case "misc5abuild":
		return castExecD085("arbuild", p)
	case "misc5aprop":
		return castExecMisc5aProp(p)
	default:
		return nil
	}
}

func castExecMisc5aProp(p []json.RawMessage) any {
	kind := arg[string](p, 0)
	switch kind {
	case "info":
		return castExecMisc5aInfo(p)
	case "digest_decode":
		return castExecMisc5aDigestDecode(p)
	case "digest_retriever":
		return castExecMisc5aDigestRetriever(p)
	default:
		panic("misc5aprop: unknown kind " + kind)
	}
}

type misc5aPrivChecker struct {
	allowProcess bool
}

func (c *misc5aPrivChecker) RequestVerification(_, _, _ string, priv mysql.PrivilegeType) bool {
	if priv == mysql.ProcessPriv {
		return c.allowProcess
	}
	return true
}

func (c *misc5aPrivChecker) RequestDynamicVerification(_ string, _ bool) bool {
	return true
}

type misc5aSQLExec struct {
	local  map[string]string
	global map[string]string
	errMsg string
}

func (e *misc5aSQLExec) ExecRestrictedSQL(_ context.Context, _ []sqlexec.OptionFuncAlias, sql string, args ...any) ([]chunk.Row, []*resolve.ResultField, error) {
	if e.errMsg != "" {
		switch e.errMsg {
		case "deadline":
			return nil, nil, context.DeadlineExceeded
		case "canceled":
			return nil, nil, context.Canceled
		default:
			return nil, nil, errors.New(e.errMsg)
		}
	}
	src := e.local
	if strings.Contains(sql, "cluster_statements_summary") {
		src = e.global
	}
	ft := types.NewFieldType(mysql.TypeVarchar)
	chk := chunk.NewChunkWithCapacity([]*types.FieldType{ft, ft}, len(src))
	if len(args) > 0 {
		for _, a := range args {
			k, _ := a.(string)
			if v, ok := src[k]; ok {
				chk.AppendString(0, k)
				chk.AppendString(1, v)
			}
		}
	} else {
		keys := make([]string, 0, len(src))
		for k := range src {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			chk.AppendString(0, k)
			chk.AppendString(1, src[k])
		}
	}
	rows := make([]chunk.Row, chk.NumRows())
	for i := 0; i < chk.NumRows(); i++ {
		rows[i] = chk.GetRow(i)
	}
	return rows, nil, nil
}

// "info": ["info", variant, fn, argsIn, ctxIn, colsIn, rowsIn, envSpec, withProps, doClone]
// envSpec = [currentDB, lastFoundRows, connectionID, prevLastInsertID, prevAffectedRows,
//
//	resGroupName, hasHintResGroup, hintResGroup, isDDLOwner, userSpec, rolesSpec]
func castExecMisc5aInfo(p []json.RawMessage) any {
	variant := arg[int](p, 1)
	fn := arg[string](p, 2)
	withProps := arg[bool](p, 8)
	doClone := arg[bool](p, 9)
	env := exArr(p[7])

	currentDB := arg[string](env, 0)
	lastFoundRows := arg[uint64](env, 1)
	connectionID := arg[uint64](env, 2)
	prevLastInsertID := arg[uint64](env, 3)
	prevAffectedRows := arg[int64](env, 4)
	resGroupName := arg[string](env, 5)
	hasHintResGroup := arg[bool](env, 6)
	hintResGroup := arg[string](env, 7)
	isDDLOwner := arg[bool](env, 8)

	var user *auth.UserIdentity
	if len(env[9]) > 0 && string(env[9]) != "null" {
		ua := exArr(env[9])
		user = &auth.UserIdentity{
			Username:     arg[string](ua, 0),
			Hostname:     arg[string](ua, 1),
			AuthUsername: arg[string](ua, 2),
			AuthHostname: arg[string](ua, 3),
		}
	}
	roles := make([]*auth.RoleIdentity, 0)
	if len(env[10]) > 0 && string(env[10]) != "null" {
		var rawRoles [][]string
		must(json.Unmarshal(env[10], &rawRoles))
		for _, rr := range rawRoles {
			roles = append(roles, &auth.RoleIdentity{Username: rr[0], Hostname: rr[1]})
		}
	}

	makeCtx := func() (*exprstatic.ExprContext, *exprstatic.EvalContext, *variable.SessionVars) {
		sv := variable.NewSessionVars(nil)
		sv.TimeZone = gotime.UTC
		_ = sv.SetSystemVar(variable.CharacterSetConnection, charset.CharsetUTF8MB4)
		_ = sv.SetSystemVar(variable.CollationConnection, charset.CollationUTF8MB4)
		sv.LastFoundRows = lastFoundRows
		sv.ConnectionID = connectionID
		sv.StmtCtx.PrevLastInsertID = prevLastInsertID
		sv.StmtCtx.PrevAffectedRows = prevAffectedRows
		sv.StmtCtx.ResourceGroupName = resGroupName
		sv.StmtCtx.HasResourceGroup = hasHintResGroup
		sv.StmtCtx.StmtHints.ResourceGroup = hintResGroup
		opts := []exprstatic.EvalCtxOption{exprstatic.WithCurrentDB(currentDB)}
		if withProps {
			opts = append(opts, exprstatic.WithOptionalProperty(
				expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}),
				expropt.CurrentUserPropProvider(func() (*auth.UserIdentity, []*auth.RoleIdentity) {
					return user, roles
				}),
				expropt.DDLOwnerInfoProvider(func() bool { return isDDLOwner }),
			))
		}
		ec, ev := castCtx(p[4], opts...)
		return ec, ev, sv
	}

	ctxRow, evRow, svRow := makeCtx()
	_, evVec, svVec := makeCtx()
	fts, input := evInput(p[5], p[6], json.RawMessage("null"))

	m := map[string]any{}
	var args []expression.Expression
	m["args"] = exTry(func() any {
		args = evExprs(ctxRow, p[3], fts)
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
	exprVec := e
	if doClone {
		exprVec = e.Clone()
		m["clone"] = sfDump(exprVec)
	}
	m["vec_flag"] = e.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, e, exprVec, input)
	m["lid_row"] = svRow.StmtCtx.LastInsertID
	m["lid_vec"] = svVec.StmtCtx.LastInsertID
	return m
}

// "digest_decode": ["digest_decode", variant, argsIn, ctxIn, colsIn, rowsIn, allowBuild, allowEval,
//
//	maxExecMs, localMap, globalMap, execErrMode, withProps, doClone]
func castExecMisc5aDigestDecode(p []json.RawMessage) any {
	variant := arg[int](p, 1)
	allowBuild := arg[bool](p, 6)
	allowEval := arg[bool](p, 7)
	maxExecMs := arg[uint64](p, 8)
	var localMap, globalMap map[string]string
	must(json.Unmarshal(p[9], &localMap))
	must(json.Unmarshal(p[10], &globalMap))
	execErrMode := arg[string](p, 11)
	withProps := arg[bool](p, 12)
	doClone := arg[bool](p, 13)

	makeCtx := func(allow bool) (*exprstatic.ExprContext, *exprstatic.EvalContext, *misc5aPrivChecker) {
		sv := variable.NewSessionVars(nil)
		sv.TimeZone = gotime.UTC
		sv.MaxExecutionTime = maxExecMs
		pc := &misc5aPrivChecker{allowProcess: allow}
		exec := &misc5aSQLExec{local: localMap, global: globalMap, errMsg: execErrMode}
		var opts []exprstatic.EvalCtxOption
		if withProps {
			opts = append(opts, exprstatic.WithOptionalProperty(
				expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}),
				expropt.PrivilegeCheckerProvider(func() expropt.PrivilegeChecker { return pc }),
				expropt.SQLExecutorPropProvider(func() (expropt.SQLExecutor, error) { return exec, nil }),
			))
		}
		ec, ev := castCtx(p[3], opts...)
		return ec, ev, pc
	}

	ctxRow, evRow, pcRow := makeCtx(allowBuild)
	_, evVec, pcVec := makeCtx(allowEval)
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
			e, err = expression.NewFunctionBase(ctxRow, ast.TiDBDecodeSQLDigests, tp, args...)
		case 1:
			e, err = expression.NewFunction(ctxRow, ast.TiDBDecodeSQLDigests, tp, args...)
		default:
			e, err = expression.NewFunctionTryFold(ctxRow, ast.TiDBDecodeSQLDigests, tp, args...)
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
	exprVec := e
	if doClone {
		exprVec = e.Clone()
		m["clone"] = sfDump(exprVec)
	}
	pcRow.allowProcess = allowEval
	pcVec.allowProcess = allowEval
	m["vec_flag"] = e.Vectorized()
	m["row"], m["vec"] = misc4EvalBoth(evRow, evVec, e, exprVec, input)
	return m
}

// "digest_retriever": ["digest_retriever", mode, digests, localMap, globalMap, execErrMode]
func castExecMisc5aDigestRetriever(p []json.RawMessage) any {
	mode := arg[string](p, 1)
	var digests []string
	must(json.Unmarshal(p[2], &digests))
	var localMap, globalMap map[string]string
	must(json.Unmarshal(p[3], &localMap))
	must(json.Unmarshal(p[4], &globalMap))
	execErrMode := arg[string](p, 5)

	r := expression.NewSQLDigestTextRetriever()
	for _, d := range digests {
		r.SQLDigestsMap[d] = ""
	}
	exec := &misc5aSQLExec{local: localMap, global: globalMap, errMsg: execErrMode}
	var err error
	if mode == "local" {
		err = r.RetrieveLocal(context.Background(), exec)
	} else {
		err = r.RetrieveGlobal(context.Background(), exec)
	}
	return map[string]any{
		"err": evErrOrNil(err),
		"map": r.SQLDigestsMap,
	}
}

func castGenerateMisc5a(vg *vec.Gen, g *castGen) {
	nonStrictCtx := []any{uint16(0), []int{0, 0, 0, 0, 0, 0, 0}, uint64(1 << 20), uint64(0)}
	strictCtx := []any{uint16(0), []int{0, 0, 0, 0, 0, 0, 0}, uint64(1 << 20), uint64(mysql.ModeStrictTransTables)}

	realFt := castFt(mysql.TypeDouble, 0, -1, -1)
	intFt := castFt(mysql.TypeLonglong, 0, 20, 0)
	decFt := castFt(mysql.TypeNewDecimal, 0, 10, 2)
	strFt := castFt(mysql.TypeVarchar, 0, 128, -1)
	strFt.SetCharset(charset.CharsetUTF8MB4)
	strFt.SetCollate(charset.CollationUTF8MB4)
	dtFt := castFt(mysql.TypeDatetime, 0, 19, 0)
	durFt := castFt(mysql.TypeDuration, 0, 10, 0)
	jsonFt := castFt(mysql.TypeJSON, 0, -1, 0)
	vecFt := castFt(mysql.TypeTiDBVectorFloat32, 0, -1, 0)

	// Helper wrappers using d2DatumInOf so every datum matches d2DatumIn/datum_in exactly.
	dNull := d2DatumInOf(types.NewDatum(nil))
	dInt := func(v int64) any { return d2DatumInOf(types.NewIntDatum(v)) }
	dF64 := func(v float64) any { return d2DatumInOf(types.NewFloat64Datum(v)) }
	dStr := func(s string) any { return d2DatumInOf(types.NewStringDatum(s)) }
	dDec := func(s string) any {
		var dec types.MyDecimal
		must(dec.FromString([]byte(s)))
		return d2DatumInOf(types.NewDecimalDatum(&dec))
	}
	dTime := func(s string) any {
		tm, err := types.ParseDatetime(types.DefaultStmtNoWarningContext, s)
		must(err)
		return d2DatumInOf(types.NewTimeDatum(tm))
	}
	dDur := func(ns int64) any {
		return d2DatumInOf(types.NewDurationDatum(types.Duration{Duration: gotime.Duration(ns), Fsp: 0}))
	}
	dJSON := func(s string) any {
		bj, err := types.ParseBinaryJSONFromString(s)
		must(err)
		return d2DatumInOf(types.NewJSONDatum(bj))
	}

	// 1. FORMAT_BYTES / FORMAT_NANO_TIME (misc5abuild + misc5aclone)
	fmtFts := []any{sfFtIn(realFt), sfFtIn(strFt)}
	fmtRows := []any{
		[]any{dF64(0), dStr("0")},
		[]any{dF64(512), dStr("1024")},
		[]any{dF64(1024), dStr("1536.5")},
		[]any{dF64(1024 * 1024 * 3.25), dStr("-2048")},
		[]any{dF64(1e12), dNull},
		[]any{dF64(1e24), dStr("1000000000")},
		[]any{dF64(-1500), dStr("86400000000000")},
		[]any{dNull, dStr("abc")},
	}
	cloneSteps := []int{0, 1, 0, 1}
	for _, fn := range []string{ast.FormatBytes, ast.FormatNanoTime} {
		for _, variant := range []int{0, 1, 2} {
			for _, colIdx := range []int{0, 1} {
				vg.Add("misc5a_fmt", "misc5abuild", variant, fn, []any{[]any{"col", colIdx}}, nonStrictCtx, fmtFts, fmtRows, nil)
			}
		}
		vg.Add("misc5a_fmt_const", "misc5abuild", 2, fn, []any{[]any{"const", dF64(2048), sfFtIn(realFt)}}, nonStrictCtx, fmtFts, fmtRows, nil)
		vg.Add("misc5a_fmt_strict", "misc5abuild", 1, fn, []any{[]any{"col", 0}}, strictCtx, fmtFts, fmtRows, nil)
		vg.Add("misc5a_fmt_strict", "misc5abuild", 1, fn, []any{[]any{"col", 1}}, strictCtx, fmtFts, fmtRows, nil)
		vg.Add("misc5a_fmt_err", "misc5abuild", 1, fn, []any{}, nonStrictCtx, fmtFts, fmtRows, nil)
		vg.Add("misc5a_fmt_err", "misc5abuild", 1, fn, []any{[]any{"col", 0}, []any{"col", 1}}, nonStrictCtx, fmtFts, fmtRows, nil)
		vg.Add("misc5aclone", "mathclone", 0, fn, []any{[]any{"col", 0}}, nonStrictCtx, fmtFts, fmtRows, nil, cloneSteps)
		vg.Add("misc5aclone", "mathclone", 1, fn, []any{[]any{"col", 0}}, nonStrictCtx, fmtFts, fmtRows, nil, cloneSteps)
	}

	// 2. BENCHMARK (misc5abuild + misc5aclone)
	bmFts := []any{
		sfFtIn(intFt),  // 0: loop count / int expr
		sfFtIn(realFt), // 1: real
		sfFtIn(decFt),  // 2: decimal
		sfFtIn(strFt),  // 3: string
		sfFtIn(dtFt),   // 4: datetime
		sfFtIn(durFt),  // 5: duration
		sfFtIn(jsonFt), // 6: json
		sfFtIn(vecFt),  // 7: vector (unsupported)
	}
	bmRows := []any{
		[]any{
			dInt(2),
			dF64(1.5),
			dDec("12.34"),
			dStr("hi"),
			dTime("2026-01-02 03:04:05"),
			dDur(3600000000000),
			dJSON(`{"a":1}`),
			dNull,
		},
		[]any{
			dInt(0),
			dNull,
			dNull,
			dNull,
			dNull,
			dNull,
			dNull,
			dNull,
		},
		[]any{
			dInt(-1),
			dF64(2.5),
			dDec("-5.00"),
			dStr("x"),
			dNull,
			dNull,
			dNull,
			dNull,
		},
		[]any{
			dNull,
			dF64(3.5),
			dDec("0.00"),
			dStr("y"),
			dNull,
			dNull,
			dNull,
			dNull,
		},
	}
	for _, loopConst := range []int64{3, 0, -2} {
		cntArg := []any{"const", dInt(loopConst), sfFtIn(intFt)}
		for colIdx := 0; colIdx <= 7; colIdx++ {
			vg.Add("misc5a_bm_const", "misc5abuild", 1, ast.Benchmark, []any{cntArg, []any{"col", colIdx}}, nonStrictCtx, bmFts, bmRows, nil)
		}
	}
	// Non-constant loop count column across all 8 types
	for colIdx := 0; colIdx <= 7; colIdx++ {
		vg.Add("misc5a_bm_col", "misc5abuild", 1, ast.Benchmark, []any{[]any{"col", 0}, []any{"col", colIdx}}, nonStrictCtx, bmFts, bmRows, nil)
	}
	// NULL constant loop count + strict/err arg propagation + wrong arg counts + clone
	vg.Add("misc5a_bm_null", "misc5abuild", 1, ast.Benchmark, []any{[]any{"const", dNull, sfFtIn(intFt)}, []any{"col", 0}}, nonStrictCtx, bmFts, bmRows, nil)
	vg.Add("misc5a_bm_err", "misc5abuild", 1, ast.Benchmark, []any{[]any{"col", 0}}, nonStrictCtx, bmFts, bmRows, nil)
	vg.Add("misc5a_bm_err", "misc5abuild", 1, ast.Benchmark, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, nonStrictCtx, bmFts, bmRows, nil)
	vg.Add("misc5aclone", "mathclone", 0, ast.Benchmark, []any{[]any{"const", dInt(2), sfFtIn(intFt)}, []any{"col", 0}}, nonStrictCtx, bmFts, bmRows, nil, cloneSteps)
	vg.Add("misc5aclone", "mathclone", 1, ast.Benchmark, []any{[]any{"col", 0}, []any{"col", 3}}, nonStrictCtx, bmFts, bmRows, nil, cloneSteps)

	// 3. TIDB_ENCODE_SQL_DIGEST (misc5abuild + misc5aclone)
	sqlFts := []any{sfFtIn(strFt)}
	sqlRows := []any{
		[]any{dStr("SELECT 1")},
		[]any{dStr("select 2")},
		[]any{dStr("SELECT * FROM t WHERE a = 10 AND b IN (1, 2, 3);")},
		[]any{dStr("")},
		[]any{dNull},
	}
	for _, variant := range []int{0, 1, 2} {
		vg.Add("misc5a_enc_digest", "misc5abuild", variant, ast.TiDBEncodeSQLDigest, []any{[]any{"col", 0}}, nonStrictCtx, sqlFts, sqlRows, nil)
	}
	vg.Add("misc5a_enc_digest_const", "misc5abuild", 2, ast.TiDBEncodeSQLDigest, []any{[]any{"const", dStr("select 1 from t where id = 42"), sfFtIn(strFt)}}, nonStrictCtx, sqlFts, sqlRows, nil)
	vg.Add("misc5a_enc_digest_strict", "misc5abuild", 1, ast.TiDBEncodeSQLDigest, []any{[]any{"col", 0}}, strictCtx, sqlFts, sqlRows, nil)
	vg.Add("misc5a_enc_digest_strict", "misc5abuild", 2, ast.TiDBEncodeSQLDigest, []any{[]any{"col", 0}}, strictCtx, sqlFts, sqlRows, nil)
	vg.Add("misc5a_enc_digest_err", "misc5abuild", 1, ast.TiDBEncodeSQLDigest, []any{}, nonStrictCtx, sqlFts, sqlRows, nil)
	vg.Add("misc5aclone", "mathclone", 0, ast.TiDBEncodeSQLDigest, []any{[]any{"col", 0}}, nonStrictCtx, sqlFts, sqlRows, nil, cloneSteps)
	vg.Add("misc5aclone", "mathclone", 1, ast.TiDBEncodeSQLDigest, []any{[]any{"col", 0}}, nonStrictCtx, sqlFts, sqlRows, nil, cloneSteps)

	// 4. Session/environment info functions (misc5aprop "info")
	infoFts := []any{sfFtIn(intFt)}
	infoRows3 := []any{
		[]any{dInt(10)},
		[]any{dNull},
		[]any{dInt(25)},
	}
	infoRowsNull := []any{
		[]any{dNull},
		[]any{dNull},
	}
	infoRowsEmpty := []any{}

	envFull := []any{
		"testdb",
		uint64(42),
		uint64(9001),
		uint64(777),
		int64(-1),
		"default_rg",
		false,
		"",
		false,
		[]any{"alice", "127.0.0.1", "alice_auth", "%"},
		[][]string{{"r_b", "%"}, {"r_a", "localhost"}},
	}
	envAlt := []any{
		"",
		uint64(0),
		uint64(1),
		uint64(0),
		int64(15),
		"default_rg",
		true,
		"hint_rg",
		true,
		nil,
		[][]string{},
	}

	zeroArgInfoFns := []string{
		ast.Database, ast.Schema, ast.FoundRows, ast.CurrentUser, ast.CurrentRole,
		ast.CurrentResourceGroup, ast.User, ast.SessionUser, ast.SystemUser,
		ast.ConnectionID, ast.LastInsertId, ast.Version, ast.TiDBVersion,
		ast.TiDBIsDDLOwner, ast.RowCount,
	}
	for _, fn := range zeroArgInfoFns {
		// Full env + props + clone
		vg.Add("misc5a_info", "misc5aprop", "info", 1, fn, []any{}, nonStrictCtx, infoFts, infoRows3, envFull, true, true)
		// Alt env (empty DB / hint RG / isDDLOwner=true / nil user / empty roles)
		vg.Add("misc5a_info_alt", "misc5aprop", "info", 0, fn, []any{}, nonStrictCtx, infoFts, infoRows3, envAlt, true, false)
		// 0-row chunk (tests Go vec 0-row prop/nil-user checks vs row 0-row empty return)
		vg.Add("misc5a_info_empty", "misc5aprop", "info", 1, fn, []any{}, nonStrictCtx, infoFts, infoRowsEmpty, envAlt, true, false)
		// Missing optional props
		vg.Add("misc5a_info_noprop", "misc5aprop", "info", 1, fn, []any{}, nonStrictCtx, infoFts, infoRows3, envFull, false, false)
		// Wrong arg count (except LastInsertId which takes 0..1)
		if fn != ast.LastInsertId {
			vg.Add("misc5a_info_argerr", "misc5aprop", "info", 1, fn, []any{[]any{"col", 0}}, nonStrictCtx, infoFts, infoRows3, envFull, true, false)
		}
	}
	// LAST_INSERT_ID(expr) 1-arg: non-null reverse scan, all-null, constant, missing prop, 2-arg error
	vg.Add("misc5a_lid1", "misc5aprop", "info", 1, ast.LastInsertId, []any{[]any{"col", 0}}, nonStrictCtx, infoFts, infoRows3, envFull, true, true)
	vg.Add("misc5a_lid1_null", "misc5aprop", "info", 1, ast.LastInsertId, []any{[]any{"col", 0}}, nonStrictCtx, infoFts, infoRowsNull, envFull, true, false)
	vg.Add("misc5a_lid1_const", "misc5aprop", "info", 2, ast.LastInsertId, []any{[]any{"const", dInt(99), sfFtIn(intFt)}}, nonStrictCtx, infoFts, infoRows3, envFull, true, false)
	vg.Add("misc5a_lid1_noprop", "misc5aprop", "info", 1, ast.LastInsertId, []any{[]any{"col", 0}}, nonStrictCtx, infoFts, infoRows3, envFull, false, false)
	vg.Add("misc5a_lid1_argerr", "misc5aprop", "info", 1, ast.LastInsertId, []any{[]any{"col", 0}, []any{"col", 0}}, nonStrictCtx, infoFts, infoRows3, envFull, true, false)

	// 5. TIDB_DECODE_SQL_DIGESTS (misc5aprop "digest_decode")
	decFts := []any{sfFtIn(strFt), sfFtIn(intFt)}
	decRows := []any{
		[]any{dStr(`["d1","d2",null,123,"missing"]`), dInt(0)},
		[]any{dStr(`["d1","d2"]`), dInt(10)},
		[]any{dStr(`null`), dNull},
		[]any{dStr(`not-json`), dInt(5)},
		[]any{dStr(`this_is_a_very_long_invalid_json_array_payload_over_32_bytes`), dInt(5)},
		[]any{dStr(`{"a":1}`), dInt(5)},
		[]any{dNull, dInt(5)},
	}
	localDigests := map[string]string{
		"d1": "select '你好' where a < b & c > d",
	}
	globalDigests := map[string]string{
		"d2": "select * from global_tbl where x = ?",
	}
	// Normal 1-arg and 2-arg with clone
	vg.Add("misc5a_dec", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows, true, true, uint64(0), localDigests, globalDigests, "", true, true)
	vg.Add("misc5a_dec2", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}, []any{"col", 1}}, nonStrictCtx, decFts, decRows, true, true, uint64(5000), localDigests, globalDigests, "", true, false)
	vg.Add("misc5a_dec_strict", "misc5aprop", "digest_decode", 0, []any{[]any{"col", 0}}, strictCtx, decFts, decRows[:1], true, true, uint64(30000), localDigests, globalDigests, "", true, false)
	// ProcessPriv denied at build & denied at eval
	vg.Add("misc5a_dec_nopriv_build", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], false, false, uint64(0), localDigests, globalDigests, "", true, false)
	vg.Add("misc5a_dec_nopriv_eval", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], true, false, uint64(0), localDigests, globalDigests, "", true, false)
	// SQLExecutor errors: generic (warning + NULL), deadline & canceled (error)
	vg.Add("misc5a_dec_execerr", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], true, true, uint64(0), localDigests, globalDigests, "mock sql fail", true, false)
	vg.Add("misc5a_dec_deadline", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], true, true, uint64(0), localDigests, globalDigests, "deadline", true, false)
	vg.Add("misc5a_dec_canceled", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], true, true, uint64(0), localDigests, globalDigests, "canceled", true, false)
	// Missing props & wrong arg count
	vg.Add("misc5a_dec_noprop", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], true, true, uint64(0), localDigests, globalDigests, "", false, false)
	vg.Add("misc5a_dec_argerr", "misc5aprop", "digest_decode", 1, []any{}, nonStrictCtx, decFts, decRows[:1], true, true, uint64(0), localDigests, globalDigests, "", true, false)
	vg.Add("misc5a_dec_argerr", "misc5aprop", "digest_decode", 1, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 0}}, nonStrictCtx, decFts, decRows[:1], true, true, uint64(0), localDigests, globalDigests, "", true, false)

	// 6. P1-1 SQLDigestTextRetriever (misc5aprop "digest_retriever")
	vg.Add("misc5a_ret_empty", "misc5aprop", "digest_retriever", "global", []string{}, localDigests, globalDigests, "")
	vg.Add("misc5a_ret_local", "misc5aprop", "digest_retriever", "local", []string{"d1", "d2"}, localDigests, globalDigests, "")
	vg.Add("misc5a_ret_local_all", "misc5aprop", "digest_retriever", "local", []string{"d1"}, localDigests, globalDigests, "")
	vg.Add("misc5a_ret_global", "misc5aprop", "digest_retriever", "global", []string{"d1", "d2", "d3"}, localDigests, globalDigests, "")
	vg.Add("misc5a_ret_err", "misc5aprop", "digest_retriever", "global", []string{"d1"}, localDigests, globalDigests, "boom")
	_ = g
}

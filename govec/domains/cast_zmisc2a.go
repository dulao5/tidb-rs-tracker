package domains

// Domain "cast", MISC2a miscellaneous functions (D08.9, appended at the end; earlier records unchanged):
// ANY_VALUE (8 EvalType signatures) + INET_ATON / INET_NTOA / INET6_ATON / INET6_NTOA /
// IS_IPV4 / IS_IPV4_COMPAT / IS_IPV4_MAPPED / IS_IPV6 (pkg/expression/builtin_miscellaneous.go
// + builtin_miscellaneous_vec.go, 72 Go funcs).
//   - "misc2abuild": the "arbuild" op under its own op name (NewFunctionBase / NewFunction /
//     NewFunctionTryFold, then EvalExpr with vectorization off and on).
//   - source "misc2aclone" (op "mathclone"): all 16 signatures cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"
	"math"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func misc2aGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_miscellaneous.go:anyValueFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:builtinDecimalAnyValueSig.evalDecimal",
		"pkg/expression/builtin_miscellaneous.go:builtinDurationAnyValueSig.evalDuration",
		"pkg/expression/builtin_miscellaneous.go:builtinInet6AtonSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinInet6NtoaSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinInetAtonSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinInetNtoaSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinIntAnyValueSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv4CompatSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv4MappedSig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv4Sig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv6Sig.evalInt",
		"pkg/expression/builtin_miscellaneous.go:builtinJSONAnyValueSig.evalJSON",
		"pkg/expression/builtin_miscellaneous.go:builtinRealAnyValueSig.evalReal",
		"pkg/expression/builtin_miscellaneous.go:builtinStringAnyValueSig.evalString",
		"pkg/expression/builtin_miscellaneous.go:builtinTimeAnyValueSig.evalTime",
		"pkg/expression/builtin_miscellaneous.go:builtinVectorFloat32AnyValueSig.evalVectorFloat32",
		"pkg/expression/builtin_miscellaneous.go:inet6AtonFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:inet6NtoaFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:inetAtonFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:inetNtoaFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:isIPv4",
		"pkg/expression/builtin_miscellaneous.go:isIPv4CompatFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:isIPv4FunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:isIPv4MappedFunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous.go:isIPv6FunctionClass.getFunction",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinDecimalAnyValueSig.vecEvalDecimal",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinDecimalAnyValueSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinDurationAnyValueSig.vecEvalDuration",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinDurationAnyValueSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInet6AtonSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInet6AtonSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInet6NtoaSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInet6NtoaSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInetAtonSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInetAtonSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInetNtoaSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinInetNtoaSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIntAnyValueSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIntAnyValueSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv4CompatSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv4CompatSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv4MappedSig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv4MappedSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv4Sig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv4Sig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv6Sig.vecEvalInt",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsIPv6Sig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinJSONAnyValueSig.vecEvalJSON",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinJSONAnyValueSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinRealAnyValueSig.vecEvalReal",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinRealAnyValueSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinStringAnyValueSig.vecEvalString",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinStringAnyValueSig.vectorized",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinTimeAnyValueSig.vecEvalTime",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinTimeAnyValueSig.vectorized",
	}
}

func misc2aCloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_miscellaneous.go:builtinDecimalAnyValueSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinDurationAnyValueSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinInet6AtonSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinInet6NtoaSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinInetAtonSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinInetNtoaSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinIntAnyValueSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv4CompatSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv4MappedSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv4Sig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinIsIPv6Sig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinJSONAnyValueSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinRealAnyValueSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinStringAnyValueSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinTimeAnyValueSig.Clone",
		"pkg/expression/builtin_miscellaneous.go:builtinVectorFloat32AnyValueSig.Clone",
	}
}

func castExemptD089Misc2b() map[string]string {
	return map[string]string{
		"pkg/expression/builtin_miscellaneous.go:binToUUIDFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinBinToUUIDSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinBinToUUIDSig.evalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinFreeLockSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinFreeLockSig.RequiredOptionalEvalProps": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinFreeLockSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinIsUUIDSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinIsUUIDSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinLockSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinLockSig.RequiredOptionalEvalProps": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinLockSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDecimalSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDecimalSig.evalDecimal": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDurationSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstDurationSig.evalDuration": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstIntSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstIntSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstJSONSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstJSONSig.evalJSON": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstRealSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstRealSig.evalReal": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstStringSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstStringSig.evalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstTimeSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstTimeSig.evalTime": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstVectorFloat32Sig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinNameConstVectorFloat32Sig.evalVectorFloat32": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseAllLocksSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseAllLocksSig.RequiredOptionalEvalProps": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseAllLocksSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseLockSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseLockSig.RequiredOptionalEvalProps": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinReleaseLockSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinSleepSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinSleepSig.RequiredOptionalEvalProps": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinSleepSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinTidbShardSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinTidbShardSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDSig.evalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDToBinSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinUUIDToBinSig.evalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinUsedLockSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinUsedLockSig.RequiredOptionalEvalProps": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinUsedLockSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinVitessHashSig.Clone": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:builtinVitessHashSig.evalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:defaultFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:isFreeLockFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:isUUIDFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:isUsedLockFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:lockFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:masterPosWaitFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:nameConstFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:releaseAllLocksFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:releaseLockFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:sleepFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:swapBinaryUUID": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:swapStringUUID": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:tidbRowChecksumFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:tidbShardFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:uuidFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:uuidShortFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:uuidToBinFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous.go:vitessHashFunctionClass.getFunction": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinBinToUUIDSig.vecEvalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinBinToUUIDSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsUUIDSig.vecEvalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinIsUUIDSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDecimalSig.vecEvalDecimal": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDecimalSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDurationSig.vecEvalDuration": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstDurationSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstIntSig.vecEvalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstIntSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstJSONSig.vecEvalJSON": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstJSONSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstRealSig.vecEvalReal": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstRealSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstStringSig.vecEvalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstStringSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstTimeSig.vecEvalTime": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinNameConstTimeSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinSleepSig.vecEvalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinSleepSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDSig.vecEvalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDToBinSig.vecEvalString": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinUUIDToBinSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinVitessHashSig.vecEvalInt": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:builtinVitessHashSig.vectorized": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
		"pkg/expression/builtin_miscellaneous_vec.go:doSleep": "D08.9 MISC2b (remaining builtin_miscellaneous functions)",
	}
}

func init() {
	castCoverage["misc2abuild"] = vec.Coverage{Min: 300, GoFuncs: misc2aGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, misc2aCloneGoFuncs()...)
	castCoverage["mathclone"] = c
	d := vec.Lookup("cast")
	d.Files = append(append([]string{}, d.Files...),
		"pkg/expression/builtin_miscellaneous.go",
		"pkg/expression/builtin_miscellaneous_vec.go",
	)
	for k, v := range castExemptD089Misc2b() {
		d.Exempt[k] = v
	}
}

func castExecMisc2a(op string, p []json.RawMessage) any {
	if op != "misc2abuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

func castGenerateMisc2a(vg *vec.Gen, g *castGen) {
	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)

	ftStrCI := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStrCI.SetCharset(charset.CharsetUTF8MB4)
	ftStrCI.SetCollate("utf8mb4_general_ci")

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
	ftNull := castFt(mysql.TypeNull, 0, 0, 0)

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
	vecD := func(s string) []any {
		return []any{types.KindVectorFloat32, s}
	}
	nullD := []any{types.KindNull}

	cStr := func(s string, ft *types.FieldType) any {
		return []any{"const", []any{types.KindString, vec.GoString(s), ft.GetCollate()}, sfFtIn(ft)}
	}
	cBin := func(b []byte) any {
		return []any{"const", binD(b), sfFtIn(ftBin)}
	}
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

	emit := func(src string, v int, fn string, args []any, cols []any, rows [][]any) {
		vg.Add(src, "misc2abuild", v, fn, args, g.mathCtx(), cols, rows, nil)
	}

	dummyCols := colsOf(ftStr)
	dummyRows := [][]any{{strD("1.2.3.4")}}

	// ------------------------------------------------------------------ 1. Arity errors (0 & 2 args)
	for _, fn := range []string{
		ast.AnyValue, ast.InetAton, ast.InetNtoa, ast.Inet6Aton, ast.Inet6Ntoa,
		ast.IsIPv4, ast.IsIPv4Compat, ast.IsIPv4Mapped, ast.IsIPv6,
	} {
		emit("misc2a_err", 0, fn, []any{}, dummyCols, dummyRows)
		emit("misc2a_err", 0, fn, []any{cStr("1.2.3.4", ftStr), cInt(1)}, dummyCols, dummyRows)
	}

	// ------------------------------------------------------------------ 2. ANY_VALUE (all 8 EvalTypes)
	emit("misc2a_anyvalue", 0, ast.AnyValue, []any{colArg(0)}, colsOf(ftInt), [][]any{{intD(-42)}, {intD(0)}, {intD(9223372036854775807)}, {nullD}})
	emit("misc2a_anyvalue", 1, ast.AnyValue, []any{colArg(0)}, colsOf(ftUint), [][]any{{uintD(0)}, {uintD(18446744073709551615)}, {nullD}})
	emit("misc2a_anyvalue", 2, ast.AnyValue, []any{colArg(0)}, colsOf(ftIntNN), [][]any{{intD(7)}, {intD(-1)}})
	emit("misc2a_anyvalue", 0, ast.AnyValue, []any{colArg(0)}, colsOf(ftReal), [][]any{{realD(0.0)}, {realD(-3.14159)}, {realD(1e100)}, {nullD}})
	emit("misc2a_anyvalue", 1, ast.AnyValue, []any{colArg(0)}, colsOf(ftDec), [][]any{{decD("0.0000")}, {decD("-12345.6789")}, {decD("99999999.9999")}, {nullD}})
	emit("misc2a_anyvalue", 0, ast.AnyValue, []any{colArg(0)}, colsOf(ftStr), [][]any{{strD("")}, {strD("hello")}, {strD("日本語")}, {nullD}})
	emit("misc2a_anyvalue", 2, ast.AnyValue, []any{colArg(0)}, colsOf(ftStrCI), [][]any{{strD("AbC")}, {nullD}})
	emit("misc2a_anyvalue", 0, ast.AnyValue, []any{colArg(0)}, colsOf(ftBin), [][]any{{binD([]byte{0, 1, 0xff})}, {nullD}})
	emit("misc2a_anyvalue", 1, ast.AnyValue, []any{colArg(0)}, colsOf(ftTime), [][]any{{timeD("2026-12-15 08:30:00.123456")}, {timeD("1970-01-01 00:00:00.000000")}})
	emit("misc2a_anyvalue", 0, ast.AnyValue, []any{colArg(0)}, colsOf(ftTs), [][]any{{timeD("2026-12-15 08:30:00")}, {nullD}})
	emit("misc2a_anyvalue", 1, ast.AnyValue, []any{colArg(0)}, colsOf(ftDur), [][]any{{durD(3661000000000, 3)}, {durD(-1000000000, 3)}, {nullD}})
	emit("misc2a_anyvalue", 0, ast.AnyValue, []any{colArg(0)}, colsOf(ftJSON), [][]any{{jsonD(`{"a":1,"b":[true,null]}`)}, {jsonD(`"str"`)}, {nullD}})
	emit("misc2a_anyvalue", 1, ast.AnyValue, []any{colArg(0)}, colsOf(ftVec), [][]any{{vecD("[1,2.5,-3]")}, {vecD("[]")}, {nullD}})
	// Constant ANY_VALUE across all 8 types + TypeNull
	for _, arg := range []any{
		cInt(123), cUint(18446744073709551615), cReal(2.5), cDec("42.1250"),
		cStr("tidb", ftStr), cBin([]byte{1, 2, 3}), cTime("2026-01-02 03:04:05.123456"),
		cDur(5000000000, 3), cJSON(`[1,2,3]`), cVec("[0.5,-1.5]"),
		cNull(ftNull), cNull(ftInt), cNull(ftStr), cNull(ftTime), cNull(ftJSON), cNull(ftVec),
	} {
		for v := 0; v < 3; v++ {
			emit("misc2a_anyvalue", v, ast.AnyValue, []any{arg}, dummyCols, dummyRows)
		}
	}

	// ------------------------------------------------------------------ 3. INET_ATON
	inetAtonValid := []string{
		"0.0.0.0", "255.255.255.255", "127.0.0.1", "113.14.22.3",
		"127", "0", "255", "127.255", "127.2.1", "10.0.5.9",
		"01.02.03.04", "0001.0002.0003.0004", "1..2", ".1",
	}
	inetAtonInvalid := []string{
		"", "0.0.0.256", "256", "127,256", "123.2.1.", "127.0.0.1.1",
		"abc", "::1", "127.0.0.1 ", " 127.0.0.1", "1.2.3.-1", string([]byte{0xff, 0xfe}),
	}
	// Valid column chunk + NULLs
	rows := make([][]any, 0, len(inetAtonValid)+2)
	for _, s := range inetAtonValid {
		rows = append(rows, []any{strD(s)})
	}
	rows = append(rows, []any{nullD}, []any{strD("192.168.0.1")})
	for v := 0; v < 3; v++ {
		emit("misc2a_inet_aton", v, ast.InetAton, []any{colArg(0)}, colsOf(ftStr), rows)
	}
	// Mixed valid + invalid + NULL (tests row error vs vec NULL parity)
	for _, bad := range inetAtonInvalid {
		emit("misc2a_inet_aton", 0, ast.InetAton, []any{colArg(0)}, colsOf(ftStr), [][]any{{strD("127.0.0.1")}, {strD(bad)}, {nullD}})
		emit("misc2a_inet_aton", g.pick(3), ast.InetAton, []any{cStr(bad, ftStr)}, dummyCols, dummyRows)
	}
	for _, ok := range inetAtonValid {
		emit("misc2a_inet_aton", g.pick(3), ast.InetAton, []any{cStr(ok, ftStr)}, dummyCols, dummyRows)
	}
	emit("misc2a_inet_aton", 1, ast.InetAton, []any{cNull(ftStr)}, dummyCols, dummyRows)
	emit("misc2a_inet_aton", 0, ast.InetAton, []any{colArg(0)}, colsOf(ftInt), [][]any{{intD(127)}, {intD(-1)}, {nullD}})

	// ------------------------------------------------------------------ 4. INET_NTOA
	inetNtoaVals := []int64{0, 1, 127, 167773449, 2063728641, 2130706433, math.MaxUint32, math.MaxUint32 + 1, 545460846593, -1, -100, math.MinInt64, math.MaxInt64}
	ntoaRows := make([][]any, 0, len(inetNtoaVals)+1)
	for _, x := range inetNtoaVals {
		ntoaRows = append(ntoaRows, []any{intD(x)})
	}
	ntoaRows = append(ntoaRows, []any{nullD})
	for v := 0; v < 3; v++ {
		emit("misc2a_inet_ntoa", v, ast.InetNtoa, []any{colArg(0)}, colsOf(ftInt), ntoaRows)
	}
	emit("misc2a_inet_ntoa", 0, ast.InetNtoa, []any{colArg(0)}, colsOf(ftUint), [][]any{{uintD(0)}, {uintD(math.MaxUint32)}, {uintD(math.MaxUint32 + 1)}, {uintD(math.MaxUint64)}, {nullD}})
	for _, x := range inetNtoaVals {
		emit("misc2a_inet_ntoa", g.pick(3), ast.InetNtoa, []any{cInt(x)}, dummyCols, dummyRows)
	}
	emit("misc2a_inet_ntoa", 1, ast.InetNtoa, []any{cUint(math.MaxUint64)}, dummyCols, dummyRows)
	emit("misc2a_inet_ntoa", 2, ast.InetNtoa, []any{cNull(ftInt)}, dummyCols, dummyRows)

	// ------------------------------------------------------------------ 5. INET6_ATON
	// Non-R83 chunks: separate IPv4/mapped-IPv6 from full-IPv6 chunks so non-R83 chunks do not
	// trigger Go v8.5.8 vecEvalString's resv6[0..10] reuse corruption (R83).
	inet6V4AndMapped := []string{
		"0.0.0.0", "10.0.5.9", "255.255.255.255",
		"::ffff:0.0.0.0", "::ffff:1.2.3.4", "::FFFF:255.255.255.255",
		"::ffff:0102:0304", "0:0:0:0:0:ffff:1.2.3.4",
	}
	inet6Full := []string{
		"::", "::1", "::0", "::1.2.3.4", "::0.0.0.0", "::0.0.0.1",
		"::ffff:0:1.2.3.4", "0:0:0:0:0:0:1.2.3.4",
		"2001:db8::1", "2001:0db8:0:0:0:0:0:1", "2001:db8:0:1:0:0:0:1",
		"fdfe::5a55:caff:fefa:9089", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
	}
	inet6Invalid := []string{
		"", "Not IP address", "01.2.3.4", "1.0002.3.4", "1.2.256",
		"::ffff:01.2.3.4", "fe80::1%eth0", "1::2::3", ":::1", "1:2:3:4:5:6:7:8:9",
		string([]byte{0xff, 0x00}),
	}
	mappedRows := make([][]any, 0, len(inet6V4AndMapped)+1)
	for _, s := range inet6V4AndMapped {
		mappedRows = append(mappedRows, []any{strD(s)})
	}
	mappedRows = append(mappedRows, []any{nullD})
	fullRows := make([][]any, 0, len(inet6Full)+1)
	for _, s := range inet6Full {
		fullRows = append(fullRows, []any{strD(s)})
	}
	fullRows = append(fullRows, []any{nullD})
	for v := 0; v < 3; v++ {
		emit("misc2a_inet6_aton", v, ast.Inet6Aton, []any{colArg(0)}, colsOf(ftStr), mappedRows)
		emit("misc2a_inet6_aton", v, ast.Inet6Aton, []any{colArg(0)}, colsOf(ftStr), fullRows)
	}
	for _, bad := range inet6Invalid {
		emit("misc2a_inet6_aton", 0, ast.Inet6Aton, []any{colArg(0)}, colsOf(ftStr), [][]any{{strD("10.0.5.9")}, {strD(bad)}, {nullD}})
		emit("misc2a_inet6_aton", g.pick(3), ast.Inet6Aton, []any{cStr(bad, ftStr)}, dummyCols, dummyRows)
	}
	for _, ok := range append(append([]string{}, inet6V4AndMapped...), inet6Full...) {
		emit("misc2a_inet6_aton", g.pick(3), ast.Inet6Aton, []any{cStr(ok, ftStr)}, dummyCols, dummyRows)
	}
	emit("misc2a_inet6_aton", 1, ast.Inet6Aton, []any{cNull(ftStr)}, dummyCols, dummyRows)

	// Directed Ruling R83 (#1143) records: full IPv6 row followed by IPv4-mapped IPv6 row in same chunk.
	emit("misc2a_inet6_aton_r83", 0, ast.Inet6Aton, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{strD("2001:db8::1")},
		{strD("::ffff:1.2.3.4")},
	})
	emit("misc2a_inet6_aton_r83", 0, ast.Inet6Aton, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{strD("fdfe::5a55:caff:fefa:9089")},
		{strD("::ffff:0102:0304")},
		{strD("::ffff:0.0.0.0")},
	})
	emit("misc2a_inet6_aton_r83", 0, ast.Inet6Aton, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{strD("2001:db8:0:1::1")},
		{nullD},
		{strD("0:0:0:0:0:ffff:10.0.0.1")},
		{strD("1.2.3.4")},
	})

	// ------------------------------------------------------------------ 6. INET6_NTOA
	inet6NtoaBins := [][]byte{
		{0x00, 0x00, 0x00, 0x00},
		{0x0a, 0x00, 0x05, 0x09},
		{0xff, 0xff, 0xff, 0xff},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 1, 2, 3, 4},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		{0xfd, 0xfe, 0, 0, 0, 0, 0, 0, 0x5a, 0x55, 0xca, 0xff, 0xfe, 0xfa, 0x90, 0x89},
		{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1},
		{0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1},
		{0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 0, 0, 4},
		{},
		{0x0a, 0x00, 0x05},
		{1, 2, 3, 4, 5},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff, 0xff},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4, 5},
	}
	ntoa6Rows := make([][]any, 0, len(inet6NtoaBins)+1)
	for _, b := range inet6NtoaBins {
		ntoa6Rows = append(ntoa6Rows, []any{binD(b)})
	}
	ntoa6Rows = append(ntoa6Rows, []any{nullD})
	for v := 0; v < 3; v++ {
		emit("misc2a_inet6_ntoa", v, ast.Inet6Ntoa, []any{colArg(0)}, colsOf(ftBin), ntoa6Rows)
	}
	for _, b := range inet6NtoaBins {
		emit("misc2a_inet6_ntoa", g.pick(3), ast.Inet6Ntoa, []any{cBin(b)}, dummyCols, dummyRows)
	}
	emit("misc2a_inet6_ntoa", 1, ast.Inet6Ntoa, []any{cNull(ftBin)}, dummyCols, dummyRows)

	// ------------------------------------------------------------------ 7. IS_IPV4 / IS_IPV6
	isIPStrs := []string{
		"192.168.1.1", "0.0.0.0", "255.255.255.255", "01.02.03.04", "000.000.000.000",
		"18446744073709551616.0.0.1", "10.t.255.255", "10.1.2.3.4", "1...1",
		"192.168.1.", ".168.1.2", "168.1.2", "256.0.0.1", "",
		"::", "::1", "::1.2.3.4", "::ffff:1.2.3.4", "::ffff:0102:0304",
		"2001:250:207:0:0:eef2::1", "2001:0250:0207:0001:0000:0000:0000:ff02",
		"2001:250:207::eff2::1，", "fe80::1%eth0", "1::2::3", string([]byte{0xff}),
	}
	isIPRows := make([][]any, 0, len(isIPStrs)+1)
	for _, s := range isIPStrs {
		isIPRows = append(isIPRows, []any{strD(s)})
	}
	isIPRows = append(isIPRows, []any{nullD})
	for _, fn := range []string{ast.IsIPv4, ast.IsIPv6} {
		for v := 0; v < 3; v++ {
			emit("misc2a_is_ip", v, fn, []any{colArg(0)}, colsOf(ftStr), isIPRows)
		}
		for _, s := range isIPStrs {
			emit("misc2a_is_ip", g.pick(3), fn, []any{cStr(s, ftStr)}, dummyCols, dummyRows)
		}
		emit("misc2a_is_ip", 0, fn, []any{cNull(ftStr)}, dummyCols, dummyRows)
		emit("misc2a_is_ip", 1, fn, []any{cNull(ftNull)}, dummyCols, dummyRows)
	}

	// ------------------------------------------------------------------ 8. IS_IPV4_COMPAT / IS_IPV4_MAPPED
	compatMappedBins := [][]byte{
		{},
		{0x10, 0x10, 0x10, 0x10},
		{0, 1, 2, 3, 4, 5, 6},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 1, 2, 3, 4},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 1, 2, 3, 4},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 0, 0},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0xff, 0xff, 1, 2, 3, 4},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xfe, 1, 2, 3, 4},
		{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4, 5},
	}
	cmRows := make([][]any, 0, len(compatMappedBins)+1)
	for _, b := range compatMappedBins {
		cmRows = append(cmRows, []any{binD(b)})
	}
	cmRows = append(cmRows, []any{nullD})
	for _, fn := range []string{ast.IsIPv4Compat, ast.IsIPv4Mapped} {
		for v := 0; v < 3; v++ {
			emit("misc2a_is_ip_bin", v, fn, []any{colArg(0)}, colsOf(ftBin), cmRows)
		}
		for _, b := range compatMappedBins {
			emit("misc2a_is_ip_bin", g.pick(3), fn, []any{cBin(b)}, dummyCols, dummyRows)
		}
		emit("misc2a_is_ip_bin", 0, fn, []any{cNull(ftBin)}, dummyCols, dummyRows)
		emit("misc2a_is_ip_bin", 1, fn, []any{cNull(ftNull)}, dummyCols, dummyRows)
	}

	// ------------------------------------------------------------------ 9. Clone coverage ("misc2aclone")
	// Exercises Clone() on all 16 MISC2a signatures.
	steps := []int{0, 1, 0, 1}
	cloneCases := []struct {
		fn   string
		ft   *types.FieldType
		rows [][]any
	}{
		{ast.AnyValue, ftInt, [][]any{{intD(1)}, {nullD}, {intD(-2)}}},
		{ast.AnyValue, ftReal, [][]any{{realD(1.5)}, {nullD}}},
		{ast.AnyValue, ftDec, [][]any{{decD("12.3400")}, {nullD}}},
		{ast.AnyValue, ftStr, [][]any{{strD("abc")}, {nullD}}},
		{ast.AnyValue, ftTime, [][]any{{timeD("2026-12-15 08:30:00.000000")}}},
		{ast.AnyValue, ftDur, [][]any{{durD(1000000000, 3)}, {nullD}}},
		{ast.AnyValue, ftJSON, [][]any{{jsonD(`{"k":1}`)}, {nullD}}},
		{ast.AnyValue, ftVec, [][]any{{vecD("[1,2]")}, {nullD}}},
		{ast.InetAton, ftStr, [][]any{{strD("127.0.0.1")}, {strD("10.0.0.1")}, {nullD}}},
		{ast.InetNtoa, ftInt, [][]any{{intD(2130706433)}, {intD(-1)}, {nullD}}},
		{ast.Inet6Aton, ftStr, [][]any{{strD("10.0.5.9")}, {strD("::ffff:1.2.3.4")}, {nullD}}},
		{ast.Inet6Ntoa, ftBin, [][]any{{binD([]byte{10, 0, 5, 9})}, {nullD}}},
		{ast.IsIPv4, ftStr, [][]any{{strD("1.2.3.4")}, {strD("bad")}, {nullD}}},
		{ast.IsIPv4Compat, ftBin, [][]any{{binD([]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4})}, {nullD}}},
		{ast.IsIPv4Mapped, ftBin, [][]any{{binD([]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 1, 2, 3, 4})}, {nullD}}},
		{ast.IsIPv6, ftStr, [][]any{{strD("::1")}, {strD("1.2.3.4")}, {nullD}}},
	}
	for i, cc := range cloneCases {
		vg.Add("misc2aclone", "mathclone", i%2, cc.fn, []any{colArg(0)}, g.mathCtx(), colsOf(cc.ft), cc.rows, nil, steps)
	}
}

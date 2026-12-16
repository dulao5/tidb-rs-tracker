package domains

// castExemptD089Info: the unported functions of pkg/expression/builtin_info.go and
// pkg/expression/builtin_info_vec.go (block D08.9 MISC5b-2: plan decode, MVCC info,
// NEXTVAL/SETVAL write-path exclusions, plus 2 permanent novec vecEvalString stubs from MISC5b-1).
func castExemptD089Info() map[string]string {
	const later = "a later part of D08.9 (MISC5b-2: plan decode, MVCC info, sequence NEXTVAL/SETVAL), not ported yet"
	const novec = "vecEvalString returns errors.Errorf(\"not implemented\"); tidb-rs ports it as novec"
	m := map[string]string{
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeIndexKeySig.vecEvalString":  novec,
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeRecordKeySig.vecEvalString": novec,
	}
	for _, f := range []string{
		"pkg/expression/builtin_info.go:builtinNextValSig.Clone",
		"pkg/expression/builtin_info.go:builtinNextValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinNextValSig.evalInt",
		"pkg/expression/builtin_info.go:builtinSetValSig.Clone",
		"pkg/expression/builtin_info.go:builtinSetValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinSetValSig.evalInt",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeBinaryPlanSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeBinaryPlanSig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBDecodePlanSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodePlanSig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.evalString",
		"pkg/expression/builtin_info.go:nextValFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:setValFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:tidbDecodePlanFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:tidbMVCCInfoFunctionClass.getFunction",
		"pkg/expression/builtin_info_vec.go:builtinTiDBMVCCInfoSig.vecEvalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBMVCCInfoSig.vectorized",
	} {
		m[f] = later
	}
	return m
}

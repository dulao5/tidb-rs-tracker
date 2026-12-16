package domains

// castExemptD089Info: the unported functions of pkg/expression/builtin_info.go and
// pkg/expression/builtin_info_vec.go (block D08.9 MISC5b, the remaining information functions).
func castExemptD089Info() map[string]string {
	const later = "a later part of D08.9 (MISC5b: key codec, plan decode, MVCC info, sequence functions), not ported yet"
	m := map[string]string{}
	for _, f := range []string{
		"pkg/expression/builtin_info.go:builtinLastValSig.Clone",
		"pkg/expression/builtin_info.go:builtinLastValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinLastValSig.evalInt",
		"pkg/expression/builtin_info.go:builtinNextValSig.Clone",
		"pkg/expression/builtin_info.go:builtinNextValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinNextValSig.evalInt",
		"pkg/expression/builtin_info.go:builtinSetValSig.Clone",
		"pkg/expression/builtin_info.go:builtinSetValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinSetValSig.evalInt",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeBinaryPlanSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeBinaryPlanSig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeKeySig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeKeySig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBDecodeKeySig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBDecodePlanSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBDecodePlanSig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeIndexKeySig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeIndexKeySig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeIndexKeySig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeRecordKeySig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeRecordKeySig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBEncodeRecordKeySig.evalString",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.Clone",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinTiDBMVCCInfoSig.evalString",
		"pkg/expression/builtin_info.go:getSchemaAndSequence",
		"pkg/expression/builtin_info.go:lastValFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:nextValFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:setValFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:tidbDecodeKeyFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:tidbDecodePlanFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:tidbEncodeIndexKeyClass.getFunction",
		"pkg/expression/builtin_info.go:tidbEncodeRecordKeyClass.getFunction",
		"pkg/expression/builtin_info.go:tidbMVCCInfoFunctionClass.getFunction",
		"pkg/expression/builtin_info_vec.go:builtinTiDBDecodeKeySig.vecEvalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBDecodeKeySig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeIndexKeySig.vecEvalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeIndexKeySig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeRecordKeySig.vecEvalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeRecordKeySig.vectorized",
		"pkg/expression/builtin_info_vec.go:builtinTiDBMVCCInfoSig.vecEvalString",
		"pkg/expression/builtin_info_vec.go:builtinTiDBMVCCInfoSig.vectorized",
	} {
		m[f] = later
	}
	return m
}

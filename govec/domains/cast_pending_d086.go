// Block D08.6 functions of builtin_string.go and builtin_string_vec.go without vectors
// after SUBSTRING / SUBSTR / MID, with the reason (generated from data/func_blocks.tsv;
// regenerate when a later part of D08.6 adds records).

package domains

func castExemptD086() map[string]string {
	const later = "a later part of D08.6 (the string functions), not ported yet"
	m := map[string]string{}
	for _, f := range []string{
		"pkg/expression/builtin_string.go:buildTranslateMap4Binary",
		"pkg/expression/builtin_string.go:buildTranslateMap4UTF8",
		"pkg/expression/builtin_string.go:builtinConvertSig.Clone",
		"pkg/expression/builtin_string.go:builtinConvertSig.evalString",
		"pkg/expression/builtin_string.go:builtinExportSet3ArgSig.Clone",
		"pkg/expression/builtin_string.go:builtinExportSet3ArgSig.evalString",
		"pkg/expression/builtin_string.go:builtinExportSet4ArgSig.Clone",
		"pkg/expression/builtin_string.go:builtinExportSet4ArgSig.evalString",
		"pkg/expression/builtin_string.go:builtinExportSet5ArgSig.Clone",
		"pkg/expression/builtin_string.go:builtinExportSet5ArgSig.evalString",
		"pkg/expression/builtin_string.go:builtinInsertSig.Clone",
		"pkg/expression/builtin_string.go:builtinInsertSig.evalString",
		"pkg/expression/builtin_string.go:builtinInsertUTF8Sig.Clone",
		"pkg/expression/builtin_string.go:builtinInsertUTF8Sig.evalString",
		"pkg/expression/builtin_string.go:builtinLoadFileSig.Clone",
		"pkg/expression/builtin_string.go:builtinLoadFileSig.evalString",
		"pkg/expression/builtin_string.go:builtinMakeSetSig.Clone",
		"pkg/expression/builtin_string.go:builtinMakeSetSig.evalString",
		"pkg/expression/builtin_string.go:builtinStrcmpSig.Clone",
		"pkg/expression/builtin_string.go:builtinStrcmpSig.evalInt",
		"pkg/expression/builtin_string.go:builtinTranslateBinarySig.Clone",
		"pkg/expression/builtin_string.go:builtinTranslateBinarySig.evalString",
		"pkg/expression/builtin_string.go:builtinTranslateUTF8Sig.Clone",
		"pkg/expression/builtin_string.go:builtinTranslateUTF8Sig.evalString",
		"pkg/expression/builtin_string.go:convertFunctionClass.getFunction",
		"pkg/expression/builtin_string.go:exportSet",
		"pkg/expression/builtin_string.go:exportSetFunctionClass.getFunction",
		"pkg/expression/builtin_string.go:insertFunctionClass.getFunction",
		"pkg/expression/builtin_string.go:loadFileFunctionClass.getFunction",
		"pkg/expression/builtin_string.go:makeSetFunctionClass.getFlen",
		"pkg/expression/builtin_string.go:makeSetFunctionClass.getFunction",
		"pkg/expression/builtin_string.go:strcmpFunctionClass.getFunction",
		"pkg/expression/builtin_string.go:translateFunctionClass.getFunction",
		"pkg/expression/builtin_string_vec.go:builtinConvertSig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinConvertSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinExportSet3ArgSig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinExportSet3ArgSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinExportSet4ArgSig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinExportSet4ArgSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinExportSet5ArgSig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinExportSet5ArgSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinInsertSig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinInsertSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinInsertUTF8Sig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinInsertUTF8Sig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinMakeSetSig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinMakeSetSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinStrcmpSig.vecEvalInt",
		"pkg/expression/builtin_string_vec.go:builtinStrcmpSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinStringIsNullSig.vecEvalInt",
		"pkg/expression/builtin_string_vec.go:builtinStringIsNullSig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinTranslateBinarySig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinTranslateBinarySig.vectorized",
		"pkg/expression/builtin_string_vec.go:builtinTranslateUTF8Sig.vecEvalString",
		"pkg/expression/builtin_string_vec.go:builtinTranslateUTF8Sig.vectorized",
		"pkg/expression/builtin_string_vec.go:vecEvalStringConvertBinary",
	} {
		m[f] = later
	}
	return m
}

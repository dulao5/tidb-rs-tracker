// Block D08.6 functions of builtin_regexp.go without vectors yet (STR6b: REGEXP_REPLACE).

package domains

func castExemptD086() map[string]string {
	const str6b = "D08.6 STR6b: REGEXP_REPLACE (remaining slice before D08.6 close-out)"
	const rg = "pkg/expression/builtin_regexp.go:"
	return map[string]string{
		rg + "regexpReplaceFunctionClass.getFunction":                str6b,
		rg + "Instruction.getCaptureGroupStr":                        str6b,
		rg + "builtinRegexpReplaceFuncSig.copyReplacement":           str6b,
		rg + "builtinRegexpReplaceFuncSig.vectorized":                str6b,
		rg + "builtinRegexpReplaceFuncSig.Clone":                     str6b,
		rg + "builtinRegexpReplaceFuncSig.replaceAllMatchedBinStr":   str6b,
		rg + "builtinRegexpReplaceFuncSig.replaceOneMatchedBinStr":   str6b,
		rg + "builtinRegexpReplaceFuncSig.replaceAllMatchedStr":      str6b,
		rg + "builtinRegexpReplaceFuncSig.replaceOneMatchedStr":      str6b,
		rg + "builtinRegexpReplaceFuncSig.getReplacedBinStr":         str6b,
		rg + "builtinRegexpReplaceFuncSig.getReplacedStr":            str6b,
		rg + "getInstructions":                                       str6b,
		rg + "builtinRegexpReplaceFuncSig.canInstructionsMemorized":  str6b,
		rg + "builtinRegexpReplaceFuncSig.getInstructions":           str6b,
		rg + "builtinRegexpReplaceFuncSig.evalString":                str6b,
		rg + "builtinRegexpReplaceFuncSig.vecEvalString":             str6b,
	}
}

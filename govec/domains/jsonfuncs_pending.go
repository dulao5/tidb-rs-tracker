// Block D08.10 functions of builtin_json*.go deferred to slice JSON4.

package domains

func jsonfuncsExemptAll() map[string]string {
	const pending = "D08.10 JSON4"
	m := map[string]string{}
	for _, f := range []string{
		"pkg/expression/builtin_json.go:builtinJSONArrayAppendSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONArrayAppendSig.appendJSONArray",
		"pkg/expression/builtin_json.go:builtinJSONArrayAppendSig.evalJSON",
		"pkg/expression/builtin_json.go:builtinJSONArrayInsertSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONArrayInsertSig.evalJSON",
		"pkg/expression/builtin_json.go:builtinJSONInsertSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONInsertSig.evalJSON",
		"pkg/expression/builtin_json.go:builtinJSONRemoveSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONRemoveSig.evalJSON",
		"pkg/expression/builtin_json.go:builtinJSONReplaceSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONReplaceSig.evalJSON",
		"pkg/expression/builtin_json.go:builtinJSONSchemaValidSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONSchemaValidSig.evalInt",
		"pkg/expression/builtin_json.go:builtinJSONSetSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONSetSig.evalJSON",
		"pkg/expression/builtin_json.go:jsonArrayAppendFunctionClass.getFunction",
		"pkg/expression/builtin_json.go:jsonArrayAppendFunctionClass.verifyArgs",
		"pkg/expression/builtin_json.go:jsonArrayInsertFunctionClass.getFunction",
		"pkg/expression/builtin_json.go:jsonInsertFunctionClass.getFunction",
		"pkg/expression/builtin_json.go:jsonModify",
		"pkg/expression/builtin_json.go:jsonRemoveFunctionClass.getFunction",
		"pkg/expression/builtin_json.go:jsonReplaceFunctionClass.getFunction",
		"pkg/expression/builtin_json.go:jsonSchemaValidFunctionClass.getFunction",
		"pkg/expression/builtin_json.go:jsonSchemaValidFunctionClass.verifyArgs",
		"pkg/expression/builtin_json.go:jsonSetFunctionClass.getFunction",
		"pkg/expression/builtin_json_vec.go:builtinJSONArrayAppendSig.vecEvalJSON",
		"pkg/expression/builtin_json_vec.go:builtinJSONArrayAppendSig.vectorized",
		"pkg/expression/builtin_json_vec.go:builtinJSONArrayInsertSig.vecEvalJSON",
		"pkg/expression/builtin_json_vec.go:builtinJSONArrayInsertSig.vectorized",
		"pkg/expression/builtin_json_vec.go:builtinJSONInsertSig.vecEvalJSON",
		"pkg/expression/builtin_json_vec.go:builtinJSONInsertSig.vectorized",
		"pkg/expression/builtin_json_vec.go:builtinJSONRemoveSig.vecEvalJSON",
		"pkg/expression/builtin_json_vec.go:builtinJSONRemoveSig.vectorized",
		"pkg/expression/builtin_json_vec.go:builtinJSONReplaceSig.vecEvalJSON",
		"pkg/expression/builtin_json_vec.go:builtinJSONReplaceSig.vectorized",
		"pkg/expression/builtin_json_vec.go:builtinJSONSetSig.vecEvalJSON",
		"pkg/expression/builtin_json_vec.go:builtinJSONSetSig.vectorized",
		"pkg/expression/builtin_json_vec.go:vecJSONModify",
	} {
		m[f] = pending
	}
	return m
}

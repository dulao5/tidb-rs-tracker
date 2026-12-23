// Block D08.10 JSON_SCHEMA_VALID (4 Go functions, ported with Go v8.5.8 differential tests).

package domains

func jsonfuncsExemptAll() map[string]string {
	const reason = "ported (tidb-rs crates/expression/src/builtin_json.rs + json_schema.rs): Draft 2019-09 validator matching Go v8.5.8 qri-io/jsonschema v0.2.1; covered by unit tests and 196-case Go v8.5.8 differential suite in crates/expression/tests/json_schema_valid.rs"
	m := map[string]string{}
	for _, f := range []string{
		"pkg/expression/builtin_json.go:builtinJSONSchemaValidSig.Clone",
		"pkg/expression/builtin_json.go:builtinJSONSchemaValidSig.evalInt",
		"pkg/expression/builtin_json.go:jsonSchemaValidFunctionClass.getFunction",
		"pkg/expression/builtin_json.go:jsonSchemaValidFunctionClass.verifyArgs",
	} {
		m[f] = reason
	}
	return m
}

// Block D08.10 JSON_SCHEMA_VALID narrow stub (4 Go functions).

package domains

func jsonfuncsExemptAll() map[string]string {
	const reason = "narrow 1235 stub (specs/exceptions/A4-json/spec.md §8): Go v8.5.8 uses third-party qri-io/jsonschema v0.2.1; matching its validation and error text byte-for-byte deferred to separate evaluation"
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

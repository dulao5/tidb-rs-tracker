package domains

// castExemptD089Info: permanent exemptions for block D08.9 after MISC5b-2 closes the block
// (671/679 ported + 8 write-path X exceptions):
//   - 3 unreachable novec vecEvalString stubs (Go returns errors.Errorf("not implemented"));
//   - 8 write-path sequence allocator functions (NEXTVAL/SETVAL, excluded from read-only stage);
//   - 1 store/helper wrapper (Helper.GetMvccByEncodedKey, verified via tidb-store unit test + TiKV E2E).
func castExemptD089Info() map[string]string {
	const novec = "permanent: vecEvalString returns errors.Errorf(\"not implemented\"); tidb-rs ports it as novec"
	const writeSeq = "permanent (X): write path mutates TiKV sequence allocator, excluded from read-only compute node"
	m := map[string]string{
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeIndexKeySig.vecEvalString":  novec,
		"pkg/expression/builtin_info_vec.go:builtinTiDBEncodeRecordKeySig.vecEvalString": novec,
		"pkg/expression/builtin_info_vec.go:builtinTiDBMVCCInfoSig.vecEvalString":        novec,
		"pkg/store/helper/helper.go:Helper.GetMvccByEncodedKey": "ported (crates/store/src/driver/helper.rs): " +
			"1-line wrapper delegating to GetMvccByEncodedKeyWithTS(key, 0); verified by tidb-store unit test and live TiKV E2E",
	}
	for _, f := range []string{
		"pkg/expression/builtin_info.go:builtinNextValSig.Clone",
		"pkg/expression/builtin_info.go:builtinNextValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinNextValSig.evalInt",
		"pkg/expression/builtin_info.go:builtinSetValSig.Clone",
		"pkg/expression/builtin_info.go:builtinSetValSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_info.go:builtinSetValSig.evalInt",
		"pkg/expression/builtin_info.go:nextValFunctionClass.getFunction",
		"pkg/expression/builtin_info.go:setValFunctionClass.getFunction",
	} {
		m[f] = writeSeq
	}
	return m
}

// Block D08.7 functions of builtin_time*.go exempt from the timefuncs domain:
// - the 76 EXTRACT and DATE_ADD/DATE_SUB functions covered by the cast domain (tidb-rs#714),
//   plus builtinExtractDatetimeFromStringSig.vecEvalInt (unreachable in v8.5.8);
// - builtinTiDBBoundedStalenessSig.Clone (go-bug-fixed, tidb-rs#999 / R74).

package domains

func timefuncsExemptAll() map[string]string {
	const inCast = "covered by the cast domain (tidb-rs#714)"
	m := map[string]string{
		"pkg/expression/builtin_time_vec.go:builtinExtractDatetimeFromStringSig.vecEvalInt": "unreachable in v8.5.8: " +
			"builtinExtractDatetimeFromStringSig.vectorized() is false, so EvalExpr runs the row version",
	}
	for _, f := range []string{
		"pkg/expression/builtin_time.go:addDuration",
		"pkg/expression/builtin_time.go:addSubDateFunctionClass.getFunction",
		"pkg/expression/builtin_time.go:addTime",
		"pkg/expression/builtin_time.go:baseDateArithmetical.add",
		"pkg/expression/builtin_time.go:baseDateArithmetical.addDate",
		"pkg/expression/builtin_time.go:baseDateArithmetical.addDuration",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getDateFromDatetime",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getDateFromDecimal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getDateFromInt",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getDateFromReal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getDateFromString",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getIntervalFromDecimal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getIntervalFromInt",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getIntervalFromReal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.getIntervalFromString",
		"pkg/expression/builtin_time.go:baseDateArithmetical.intervalDecimalToString",
		"pkg/expression/builtin_time.go:baseDateArithmetical.intervalReformatString",
		"pkg/expression/builtin_time.go:baseDateArithmetical.opDuration",
		"pkg/expression/builtin_time.go:baseDateArithmetical.sub",
		"pkg/expression/builtin_time.go:baseDateArithmetical.subDuration",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetDateFromDatetime",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetDateFromDecimal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetDateFromInt",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetDateFromReal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetDateFromString",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetIntervalFromDecimal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetIntervalFromInt",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetIntervalFromReal",
		"pkg/expression/builtin_time.go:baseDateArithmetical.vecGetIntervalFromString",
		"pkg/expression/builtin_time.go:builtinAddSubDateAsStringSig.Clone",
		"pkg/expression/builtin_time.go:builtinAddSubDateAsStringSig.evalString",
		"pkg/expression/builtin_time.go:builtinAddSubDateDatetimeAnySig.Clone",
		"pkg/expression/builtin_time.go:builtinAddSubDateDatetimeAnySig.evalTime",
		"pkg/expression/builtin_time.go:builtinAddSubDateDurationAnySig.Clone",
		"pkg/expression/builtin_time.go:builtinAddSubDateDurationAnySig.evalDuration",
		"pkg/expression/builtin_time.go:builtinAddSubDateDurationAnySig.evalTime",
		"pkg/expression/builtin_time.go:builtinExtractDatetimeFromStringSig.Clone",
		"pkg/expression/builtin_time.go:builtinExtractDatetimeFromStringSig.evalInt",
		"pkg/expression/builtin_time.go:builtinExtractDatetimeSig.Clone",
		"pkg/expression/builtin_time.go:builtinExtractDatetimeSig.evalInt",
		"pkg/expression/builtin_time.go:builtinExtractDurationSig.Clone",
		"pkg/expression/builtin_time.go:builtinExtractDurationSig.evalInt",
		"pkg/expression/builtin_time.go:extractFunctionClass.getFunction",
		"pkg/expression/builtin_time.go:getDateFromDecimal",
		"pkg/expression/builtin_time.go:getDateFromInt",
		"pkg/expression/builtin_time.go:getDateFromReal",
		"pkg/expression/builtin_time.go:getDateFromString",
		"pkg/expression/builtin_time.go:getIntervalFromDecimal",
		"pkg/expression/builtin_time.go:getIntervalFromInt",
		"pkg/expression/builtin_time.go:getIntervalFromReal",
		"pkg/expression/builtin_time.go:getIntervalFromString",
		"pkg/expression/builtin_time.go:newDateArithmeticalUtil",
		"pkg/expression/builtin_time.go:setAdd",
		"pkg/expression/builtin_time.go:setSub",
		"pkg/expression/builtin_time.go:subDuration",
		"pkg/expression/builtin_time.go:subTime",
		"pkg/expression/builtin_time.go:vecGetDateFromDecimal",
		"pkg/expression/builtin_time.go:vecGetDateFromInt",
		"pkg/expression/builtin_time.go:vecGetDateFromReal",
		"pkg/expression/builtin_time.go:vecGetDateFromString",
		"pkg/expression/builtin_time.go:vecGetIntervalFromDecimal",
		"pkg/expression/builtin_time.go:vecGetIntervalFromInt",
		"pkg/expression/builtin_time.go:vecGetIntervalFromReal",
		"pkg/expression/builtin_time.go:vecGetIntervalFromString",
		"pkg/expression/builtin_time_vec.go:builtinAddSubDateAsStringSig.vecEvalString",
		"pkg/expression/builtin_time_vec.go:builtinAddSubDateAsStringSig.vectorized",
		"pkg/expression/builtin_time_vec.go:builtinAddSubDateDatetimeAnySig.vecEvalTime",
		"pkg/expression/builtin_time_vec.go:builtinAddSubDateDatetimeAnySig.vectorized",
		"pkg/expression/builtin_time_vec.go:builtinAddSubDateDurationAnySig.vecEvalDuration",
		"pkg/expression/builtin_time_vec.go:builtinAddSubDateDurationAnySig.vecEvalTime",
		"pkg/expression/builtin_time_vec.go:builtinAddSubDateDurationAnySig.vectorized",
		"pkg/expression/builtin_time_vec.go:builtinExtractDatetimeFromStringSig.vectorized",
		"pkg/expression/builtin_time_vec.go:builtinExtractDatetimeSig.vecEvalInt",
		"pkg/expression/builtin_time_vec.go:builtinExtractDatetimeSig.vectorized",
		"pkg/expression/builtin_time_vec.go:builtinExtractDurationSig.vecEvalInt",
		"pkg/expression/builtin_time_vec.go:builtinExtractDurationSig.vectorized",
	} {
		m[f] = inCast
	}
	m["pkg/expression/builtin_time.go:builtinTiDBBoundedStalenessSig.Clone"] = "go-bug-fixed (tidb-rs#999 / R74): " +
		"Go v8.5.8 returns &builtinTidbParseTsoSig{}; pinned in builtin_unit::tidb_bounded_staleness_clone_preserves_signature"
	return m
}

package domains

// Domain "cast", LOCATE / POSITION / INSTR (D08.6 STR3b + D08.12 locateStringWithCollation,
// appended at the end; earlier records are unchanged):
//   - "locatebuild": the "arbuild" op under its own op name covering locateFunctionClass,
//     instrFunctionClass, builtinLocate{2,3}Args{,UTF8}Sig, builtinInstr{,UTF8}Sig, and
//     D08.12 locateStringWithCollation (27 Go functions across util.go, builtin_string.go,
//     and builtin_string_vec.go).
//     Under Constitution Art. 9.3 (dulao5/tidb-rs#970, ruling R67), Go v8.5.8's
//     builtinLocate{2,3}ArgsUTF8Sig.vecEvalInt ignores locateStringWithCollation and uses
//     strings.ToLower + strings.Index; when Go's row and vec results diverge on those two
//     signatures, "locatebuild" records Go's row-path output as "vec" so replay pins the
//     correct collation-aware behavior (matching Go's row path, TiKV, and MySQL).
//   - source "locateedge" (op "locatebuild"): directed edge cases including #970
//     (utf8mb4_unicode_ci / utf8mb4_0900_ai_ci accent & eszett matches) and
//     locate('i', 'İxi', 2) = 3 (ToLower before 3-arg rune slice).
//   - source "locateclone" (op "mathclone"): all 6 signatures cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"
	"reflect"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

func locateGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const vg = "pkg/expression/builtin_string_vec.go:"
	return []string{
		"pkg/expression/util.go:locateStringWithCollation",
		sg + "locateFunctionClass.getFunction",
		sg + "builtinLocate2ArgsSig.evalInt",
		vg + "builtinLocate2ArgsSig.vecEvalInt",
		vg + "builtinLocate2ArgsSig.vectorized",
		sg + "builtinLocate2ArgsUTF8Sig.evalInt",
		vg + "builtinLocate2ArgsUTF8Sig.vecEvalInt",
		vg + "builtinLocate2ArgsUTF8Sig.vectorized",
		sg + "builtinLocate3ArgsSig.evalInt",
		vg + "builtinLocate3ArgsSig.vecEvalInt",
		vg + "builtinLocate3ArgsSig.vectorized",
		sg + "builtinLocate3ArgsUTF8Sig.evalInt",
		vg + "builtinLocate3ArgsUTF8Sig.vecEvalInt",
		vg + "builtinLocate3ArgsUTF8Sig.vectorized",
		sg + "instrFunctionClass.getFunction",
		sg + "builtinInstrSig.evalInt",
		vg + "builtinInstrSig.vecEvalInt",
		vg + "builtinInstrSig.vectorized",
		sg + "builtinInstrUTF8Sig.evalInt",
		vg + "builtinInstrUTF8Sig.vecEvalInt",
		vg + "builtinInstrUTF8Sig.vectorized",
	}
}

func locateCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinLocate2ArgsSig.Clone",
		sg + "builtinLocate2ArgsUTF8Sig.Clone",
		sg + "builtinLocate3ArgsSig.Clone",
		sg + "builtinLocate3ArgsUTF8Sig.Clone",
		sg + "builtinInstrSig.Clone",
		sg + "builtinInstrUTF8Sig.Clone",
	}
}

func init() {
	castCoverage["locatebuild"] = vec.Coverage{Min: 900, GoFuncs: locateGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, locateCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func castExecLocate(op string, p []json.RawMessage) any {
	if op != "locatebuild" {
		return nil
	}
	res := castExecD085("arbuild", p)
	// Under Art. 9.3 (dulao5/tidb-rs#970, ruling R67): Go's builtinLocate{2,3}ArgsUTF8Sig
	// vecEvalInt ignores locateStringWithCollation (uses strings.ToLower + strings.Index).
	// Record Go's row-path output as "vec" when Go's row and vec results diverge on those
	// two signatures so replay pins the correct collation-aware behavior.
	m, ok := res.(map[string]any)
	if !ok {
		return res
	}
	resObj, _ := m["res"].(map[string]any)
	fArr, _ := resObj["f"].([]any)
	if len(fArr) >= 3 {
		sigName, _ := fArr[2].(string)
		if sigName == "builtinLocate2ArgsUTF8Sig" || sigName == "builtinLocate3ArgsUTF8Sig" {
			rowOut, okR := m["row"].(map[string]any)
			vecOut, okV := m["vec"].(map[string]any)
			if okR && okV && rowOut["err"] == nil && vecOut["err"] == nil && !reflect.DeepEqual(rowOut, vecOut) {
				m["vec"] = rowOut
			}
		}
	}
	return res
}

var locateStrs = []string{
	"",
	"a",
	"A",
	"e",
	"E",
	"é",
	"i",
	"I",
	"İ",
	"ss",
	"ß",
	"abc",
	"ABC",
	"café",
	"aßb",
	"İxi",
	"中文测试",
	"文",
	"a😀b",
	"😀",
	"foo bar foo",
	"a\xff\xfeB",
}

var locateColls = [][2]string{
	{charset.CharsetUTF8MB4, charset.CollationUTF8MB4},
	{charset.CharsetUTF8MB4, "utf8mb4_general_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_unicode_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_0900_ai_ci"},
	{charset.CharsetUTF8MB4, "utf8mb4_0900_bin"},
	{charset.CharsetUTF8, charset.CollationUTF8},
	{charset.CharsetLatin1, charset.CollationLatin1},
	{charset.CharsetGBK, charset.CollationGBKChineseCI},
}

func (g *castGen) locateCol(kind int) (*types.FieldType, func() []any) {
	switch kind {
	case 0: // binary string
		ft := castFt(mysql.TypeVarString, mysql.BinaryFlag, 32, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := locateStrs[g.pick(len(locateStrs))]
			return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
		}
	case 1: // non-binary string across diverse collations
		pair := locateColls[g.pick(len(locateColls))]
		ft := castFt(mysql.TypeVarString, 0, 32, 0)
		ft.SetCharset(pair[0])
		ft.SetCollate(pair[1])
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			s := locateStrs[g.pick(len(locateStrs))]
			if pair[0] == charset.CharsetGBK || pair[0] == charset.CharsetLatin1 {
				s = []string{"", "a", "A", "abc", "ABC", "foo bar foo"}[g.pick(6)]
			}
			return []any{types.KindString, vec.GoString(s), pair[1]}
		}
	default: // int position column
		ft := castFt(mysql.TypeLonglong, 0, 20, 0)
		return ft, func() []any {
			if g.pick(6) == 0 {
				return []any{types.KindNull}
			}
			v := []int64{-5, -1, 0, 1, 2, 3, 4, 5, 10, 100}[g.pick(10)]
			return []any{types.KindInt64, v}
		}
	}
}

func castGenerateLocate(vg *vec.Gen, g *castGen) {
	variant := func() int { return []int{0, 1, 2, 1, 2}[g.pick(5)] }

	// 1,020 randomized records across LOCATE (2 & 3 args), POSITION (2 args), and INSTR (2 args),
	// covering binary & non-binary collations, CI/AI/unicode/0900/GBK/Latin1, edge positions,
	// NULLs, constants, and wrong arg counts.
	for i := 0; i < 1020; i++ {
		mode := i % 4 // 0=locate2, 1=locate3, 2=position, 3=instr
		name := ast.Locate
		argc := 2
		switch mode {
		case 1:
			argc = 3
		case 2:
			name = ast.Position
		case 3:
			name = ast.Instr
		}

		// Use same kind (binary vs non-binary) on both string args most of the time so both
		// binary and UTF-8 collation paths get dense coverage.
		strKind := 1
		if g.pick(3) == 0 {
			strKind = 0
		}
		ft0, gen0 := g.locateCol(strKind)
		ft1 := ft0.Clone()
		gen1 := gen0
		if g.pick(3) == 0 {
			ft1, gen1 = g.locateCol(strKind)
		}
		cols := []any{sfFtIn(ft0), sfFtIn(ft1)}
		gens := []func() []any{gen0, gen1}
		if argc == 3 {
			ft2, gen2 := g.locateCol(2)
			cols = append(cols, sfFtIn(ft2))
			gens = append(gens, gen2)
		}
		n := 1 + g.pick(5)
		rows := g.arRows(gens, n)

		var args []any
		if i%41 == 0 {
			// Wrong arg counts: 0, 1, or 3 (for position/instr) / 4 (for locate).
			switch g.pick(3) {
			case 0:
				args = []any{}
			case 1:
				args = []any{[]any{"col", 0}}
			default:
				if name == ast.Locate {
					args = []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 0}, []any{"col", 1}}
				} else {
					args = []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 0}}
				}
			}
		} else {
			args = make([]any, argc)
			for a := 0; a < argc; a++ {
				if g.pick(9) == 0 {
					args[a] = likeInNull()
				} else {
					args[a] = []any{"col", a}
				}
			}
		}
		vg.Add("locate", "locatebuild", variant(), name, args, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// Directed edge records:
	// 1) #970 / R67: LOCATE 2-arg and 3-arg under utf8mb4_unicode_ci and utf8mb4_0900_ai_ci
	//    ('ss' in 'aßb', 'e' in 'café', 'E' in 'café' from pos 3, empty substr at len+1).
	// 2) Lucky spec note: locate('i', 'İxi', 2) = 3 under utf8mb4_general_ci (ToLower before
	//    3-arg rune slicing).
	for _, coll := range []string{"utf8mb4_unicode_ci", "utf8mb4_0900_ai_ci", "utf8mb4_general_ci"} {
		ftS := castFt(mysql.TypeVarString, 0, 32, 0)
		ftS.SetCharset(charset.CharsetUTF8MB4)
		ftS.SetCollate(coll)
		ftI := castFt(mysql.TypeLonglong, 0, 20, 0)
		sd := func(s string) any { return []any{types.KindString, vec.GoString(s), coll} }
		id := func(v int64) any { return []any{types.KindInt64, v} }

		cols2 := []any{sfFtIn(ftS), sfFtIn(ftS)}
		rows2 := [][]any{
			{sd("ss"), sd("aßb")},
			{sd("e"), sd("café")},
			{sd("i"), sd("İxi")},
			{sd(""), sd("abc")},
		}
		vg.Add("locateedge", "locatebuild", 1, ast.Locate, []any{[]any{"col", 0}, []any{"col", 1}}, g.mathCtx(), cols2, rows2, nil)
		vg.Add("locateedge", "locatebuild", 1, ast.Position, []any{[]any{"col", 0}, []any{"col", 1}}, g.mathCtx(), cols2, rows2, nil)

		cols3 := []any{sfFtIn(ftS), sfFtIn(ftS), sfFtIn(ftI)}
		rows3 := [][]any{
			{sd("ss"), sd("aßb"), id(1)},
			{sd("e"), sd("café"), id(1)},
			{sd("E"), sd("café"), id(3)},
			{sd("i"), sd("İxi"), id(2)},
			{sd(""), sd("abc"), id(4)},
			{sd(""), sd("abc"), id(5)},
			{sd("a"), sd("abc"), id(0)},
		}
		vg.Add("locateedge", "locatebuild", 1, ast.Locate, []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}}, g.mathCtx(), cols3, rows3, nil)
	}

	// Clone coverage for all 6 signatures (uses utf8mb4_bin / binary so mathclone steps 2-3
	// do not trigger Go's #970 CI vec bug).
	ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 32, 0)
	ftBin.SetCharset(charset.CharsetBin)
	ftBin.SetCollate(charset.CollationBin)
	ftU8 := castFt(mysql.TypeVarString, 0, 32, 0)
	ftU8.SetCharset(charset.CharsetUTF8MB4)
	ftU8.SetCollate(charset.CollationUTF8MB4)
	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)

	cloneSpecs := []struct {
		name string
		argc int
		bin  bool
	}{
		{ast.Locate, 2, true},
		{ast.Locate, 2, false},
		{ast.Locate, 3, true},
		{ast.Locate, 3, false},
		{ast.Instr, 2, true},
		{ast.Instr, 2, false},
	}
	for i := 0; i < 120; i++ {
		sp := cloneSpecs[i%len(cloneSpecs)]
		sft := ftU8
		sgen := func() []any {
			if g.pick(5) == 0 {
				return []any{types.KindNull}
			}
			s := []string{"", "a", "abc", "中文", "文"}[g.pick(5)]
			return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4}
		}
		if sp.bin {
			sft = ftBin
			sgen = func() []any {
				if g.pick(5) == 0 {
					return []any{types.KindNull}
				}
				s := []string{"", "a", "abc", "中文", "文"}[g.pick(5)]
				return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
			}
		}
		cols := []any{sfFtIn(sft), sfFtIn(sft)}
		gens := []func() []any{sgen, sgen}
		args := []any{[]any{"col", 0}, []any{"col", 1}}
		if sp.argc == 3 {
			cols = append(cols, sfFtIn(ftInt))
			gens = append(gens, func() []any {
				return []any{types.KindInt64, []int64{0, 1, 2, 3}[g.pick(4)]}
			})
			args = append(args, []any{"col", 2})
		}
		n := 1 + g.pick(4)
		rows := g.arRows(gens, n)
		steps := []int{0, 1, 2, 3}
		vg.Add("locateclone", "mathclone", g.pick(2), sp.name, args, g.mathCtx(), cols, rows, g.arSel(n), steps)
	}
}

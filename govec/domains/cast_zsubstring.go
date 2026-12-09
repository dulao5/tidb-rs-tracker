package domains

// Domain "cast", SUBSTRING / SUBSTR / MID (appended at the end; earlier records are unchanged):
// the function class of SUBSTRING (builtin_string.go:172-183, 1138-1337 and
// builtin_string_vec.go:1558-1655, 1990-2060, 2780-2850, block D08.6, the string functions).
//   - "substringbuild": the "arbuild" op of D08.5 batch 1 under its own op name
//     (NewFunctionBase / NewFunction / NewFunctionTryFold of substring/substr/mid, then
//     EvalExpr with vectorization off and on). Covers 2-arg and 3-arg calls, binary vs
//     non-binary strings, multibyte UTF-8 (CJK, 4-byte emoji, accented) and invalid UTF-8
//     bytes, non-string / ENUM / SET first arguments (all SetBinFlagOrBinStr branches),
//     positive / zero / negative / out-of-range / MinInt64 / MaxInt64 positions and lengths
//     (including wrapping pos+length overflow), NULLs in every argument position, and wrong
//     argument counts (0, 1, 4).
//   - source "substringclone" (op "mathclone"): all four signatures cloned and evaluated.

import (
	"encoding/hex"
	"encoding/json"
	"math"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
)

var substringFiles = []string{
	"pkg/expression/builtin_string.go",
	"pkg/expression/builtin_string_vec.go",
	"pkg/expression/builtin_string_vec_generated.go",
}

func substringGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	const sv = "pkg/expression/builtin_string_vec.go:"
	return []string{
		sg + "SetBinFlagOrBinStr",
		sg + "substringFunctionClass.getFunction",
		sg + "builtinSubstring2ArgsSig.evalString",
		sg + "builtinSubstring2ArgsUTF8Sig.evalString",
		sg + "builtinSubstring3ArgsSig.evalString",
		sg + "builtinSubstring3ArgsUTF8Sig.evalString",
		sv + "builtinSubstring2ArgsSig.vectorized",
		sv + "builtinSubstring2ArgsSig.vecEvalString",
		sv + "builtinSubstring2ArgsUTF8Sig.vectorized",
		sv + "builtinSubstring2ArgsUTF8Sig.vecEvalString",
		sv + "builtinSubstring3ArgsSig.vectorized",
		sv + "builtinSubstring3ArgsSig.vecEvalString",
		sv + "builtinSubstring3ArgsUTF8Sig.vectorized",
		sv + "builtinSubstring3ArgsUTF8Sig.vecEvalString",
	}
}

func substringCloneGoFuncs() []string {
	const sg = "pkg/expression/builtin_string.go:"
	return []string{
		sg + "builtinSubstring2ArgsSig.Clone",
		sg + "builtinSubstring2ArgsUTF8Sig.Clone",
		sg + "builtinSubstring3ArgsSig.Clone",
		sg + "builtinSubstring3ArgsUTF8Sig.Clone",
	}
}

func init() {
	castCoverage["substringbuild"] = vec.Coverage{Min: 1000, GoFuncs: substringGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, substringCloneGoFuncs()...)
	castCoverage["mathclone"] = c
	d := vec.Lookup("cast")
	d.Files = append(append([]string{}, d.Files...), substringFiles...)
	for k, v := range castExemptD086() {
		d.Exempt[k] = v
	}
}

func castExecSubstring(op string, p []json.RawMessage) any {
	if op != "substringbuild" {
		return nil
	}
	return castExecD085("arbuild", p)
}

var substringStrs = []string{
	"",
	"a",
	"abcdef",
	"13-727-687-7367",
	"hello world",
	"中文测试字符串",
	"a😀b🚀c🎉d",
	"caféßnaïve",
	"日本語テスト123",
	"\x00\x01\x02\x03\x04",
	"\xff\xfeabc",
	"a\x80\xc0b",
	"\xf0\x9f",
	"中\xff文",
	"  spaces  ",
}

var substringPositions = []int64{
	0, 1, 2, 3, 5, 10, 100,
	-1, -2, -3, -5, -10, -100,
	math.MinInt64, math.MaxInt64,
}

var substringLengths = []int64{
	0, 1, 2, 3, 5, 10, 100,
	-1, -2, -10,
	math.MinInt64, math.MaxInt64,
}

func (g *castGen) substringStrCol(binary bool) (*types.FieldType, func() []any) {
	if binary {
		tp := []byte{mysql.TypeVarString, mysql.TypeBlob, mysql.TypeString}[g.pick(3)]
		ft := castFt(tp, mysql.BinaryFlag, 32, 0)
		ft.SetCharset(charset.CharsetBin)
		ft.SetCollate(charset.CollationBin)
		return ft, func() []any {
			if g.pick(7) == 0 {
				return []any{types.KindNull}
			}
			s := substringStrs[g.pick(len(substringStrs))]
			return []any{types.KindBytes, hex.EncodeToString([]byte(s))}
		}
	}
	cs := []struct {
		cs   string
		coll string
		flag uint
	}{
		{charset.CharsetUTF8MB4, charset.CollationUTF8MB4, 0},
		{charset.CharsetUTF8MB4, "utf8mb4_general_ci", 0},
		{charset.CharsetUTF8MB4, "utf8mb4_0900_ai_ci", 0},
		{charset.CharsetUTF8MB4, "utf8mb4_bin", mysql.BinaryFlag},
		{charset.CharsetUTF8MB4, "utf8mb4_0900_bin", mysql.BinaryFlag},
		{charset.CharsetLatin1, "latin1_bin", mysql.BinaryFlag},
	}[g.pick(6)]
	ft := castFt(mysql.TypeVarchar, cs.flag, 32, 0)
	ft.SetCharset(cs.cs)
	ft.SetCollate(cs.coll)
	return ft, func() []any {
		if g.pick(7) == 0 {
			return []any{types.KindNull}
		}
		s := substringStrs[g.pick(len(substringStrs))]
		return []any{types.KindString, vec.GoString(s), cs.coll}
	}
}

func (g *castGen) substringIntCol(pool []int64) (*types.FieldType, func() []any) {
	ft := castFt(mysql.TypeLonglong, 0, 20, 0)
	return ft, func() []any {
		if g.pick(7) == 0 {
			return []any{types.KindNull}
		}
		return []any{types.KindInt64, pool[g.pick(len(pool))]}
	}
}

func substringIntConst(v int64) any {
	return []any{"const", []any{types.KindInt64, v}, sfFtIn(castFt(mysql.TypeLonglong, 0, 20, 0))}
}

func castGenerateSubstring(vg *vec.Gen, g *castGen) {
	names := []string{ast.Substring, ast.Substr, ast.Mid}
	variant := func() int { return []int{0, 0, 1, 2}[g.pick(4)] }

	for i := 0; i < 1200; i++ {
		name := names[g.pick(len(names))]
		threeArgs := i%2 == 1
		var ft0 *types.FieldType
		var gen0 func() []any
		switch g.pick(10) {
		case 0, 1, 2, 3:
			ft0, gen0 = g.substringStrCol(false)
		case 4, 5, 6:
			ft0, gen0 = g.substringStrCol(true)
		case 7:
			ft0, gen0 = g.fromCol() // INT, DECIMAL, TIME, ENUM, SET, BIT, etc.
		default:
			ft0, gen0 = g.arCol()
		}
		ft1, gen1 := g.substringIntCol(substringPositions)
		ft2, gen2 := g.substringIntCol(substringLengths)

		cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
		gens := []func() []any{gen0, gen1, gen2}
		n := 1 + g.pick(7)
		if g.pick(12) == 0 {
			n = 0
		}
		rows := g.arRows(gens, n)

		var args []any
		switch {
		case i < 15:
			// Wrong argument count: 0, 1, or 4 args -> ErrIncorrectParameterCount.
			switch i % 3 {
			case 0:
				args = []any{}
			case 1:
				args = []any{[]any{"col", 0}}
			default:
				args = []any{[]any{"col", 0}, []any{"col", 1}, []any{"col", 2}, substringIntConst(1)}
			}
		default:
			arg0 := any([]any{"col", 0})
			if g.pick(8) == 0 {
				arg0 = likeInNull()
			} else if g.pick(6) == 0 {
				s := substringStrs[g.pick(len(substringStrs))]
				if g.pick(2) == 0 {
					ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 32, 0)
					ftBin.SetCharset(charset.CharsetBin)
					ftBin.SetCollate(charset.CollationBin)
					arg0 = []any{"const", []any{types.KindBytes, hex.EncodeToString([]byte(s))}, sfFtIn(ftBin)}
				} else {
					arg0 = likeInStrConst(s, charset.CollationUTF8MB4)
				}
			}
			arg1 := any([]any{"col", 1})
			if g.pick(5) == 0 {
				arg1 = substringIntConst(substringPositions[g.pick(len(substringPositions))])
			} else if g.pick(10) == 0 {
				arg1 = likeInNull()
			}
			if threeArgs {
				arg2 := any([]any{"col", 2})
				if g.pick(5) == 0 {
					arg2 = substringIntConst(substringLengths[g.pick(len(substringLengths))])
				} else if g.pick(10) == 0 {
					arg2 = likeInNull()
				}
				args = []any{arg0, arg1, arg2}
			} else {
				args = []any{arg0, arg1}
			}
		}

		vg.Add("substring", "substringbuild", variant(), name, args, g.mathCtx(), cols, rows, g.arSel(n))
	}

	// Directed overflow + multibyte + invalid UTF-8 + NULL cases (all 4 signatures).
	for _, binary := range []bool{false, true} {
		for _, threeArgs := range []bool{false, true} {
			ft0, gen0 := g.substringStrCol(binary)
			ft1, gen1 := g.substringIntCol(substringPositions)
			ft2, gen2 := g.substringIntCol(substringLengths)
			cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
			// Build deterministic rows hitting every string & edge pos/len.
			rows := make([][]any, 0, len(substringStrs))
			for idx, s := range substringStrs {
				var v0 any
				if binary {
					v0 = []any{types.KindBytes, hex.EncodeToString([]byte(s))}
				} else {
					v0 = []any{types.KindString, vec.GoString(s), ft0.GetCollate()}
				}
				pos := substringPositions[idx%len(substringPositions)]
				length := substringLengths[idx%len(substringLengths)]
				rows = append(rows, []any{v0, []any{types.KindInt64, pos}, []any{types.KindInt64, length}})
			}
			// Explicit overflow row: pos = 2, length = MaxInt64 -> pos + length wraps negative.
			var vOver any
			if binary {
				vOver = []any{types.KindBytes, hex.EncodeToString([]byte("abcdef"))}
			} else {
				vOver = []any{types.KindString, vec.GoString("a😀b🚀c"), ft0.GetCollate()}
			}
			rows = append(rows, []any{vOver, []any{types.KindInt64, int64(2)}, []any{types.KindInt64, int64(math.MaxInt64)}})
			rows = append(rows, []any{vOver, []any{types.KindInt64, int64(math.MinInt64)}, []any{types.KindInt64, int64(3)}})
			rows = append(rows, []any{[]any{types.KindNull}, []any{types.KindInt64, int64(1)}, []any{types.KindInt64, int64(2)}})
			rows = append(rows, []any{vOver, []any{types.KindNull}, []any{types.KindInt64, int64(2)}})
			rows = append(rows, []any{vOver, []any{types.KindInt64, int64(1)}, []any{types.KindNull}})
			_ = gen0
			_ = gen1
			_ = gen2
			args := []any{[]any{"col", 0}, []any{"col", 1}}
			if threeArgs {
				args = append(args, []any{"col", 2})
			}
			vg.Add("substringedge", "substringbuild", 1, ast.Substring, args, g.mathCtx(), cols, rows, nil)
		}
	}

	// Clone coverage for all 4 signatures.
	for i := 0; i < 160; i++ {
		binary := i%2 == 0
		threeArgs := (i/2)%2 == 1
		name := names[g.pick(len(names))]
		ft0, gen0 := g.substringStrCol(binary)
		ft1, gen1 := g.substringIntCol(substringPositions)
		ft2, gen2 := g.substringIntCol(substringLengths)
		cols := []any{sfFtIn(ft0), sfFtIn(ft1), sfFtIn(ft2)}
		n := 1 + g.pick(5)
		rows := g.arRows([]func() []any{gen0, gen1, gen2}, n)
		args := []any{[]any{"col", 0}, []any{"col", 1}}
		if threeArgs {
			args = append(args, []any{"col", 2})
		}
		steps := []int{0, 1, 2, 3}
		vg.Add("substringclone", "mathclone", g.pick(2), name, args, g.mathCtx(), cols, rows, g.arSel(n), steps)
	}
}

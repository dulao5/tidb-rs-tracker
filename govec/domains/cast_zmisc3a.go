package domains

// Domain "cast", MISC3a encryption/hash functions (D08.9, appended at the end; earlier records unchanged):
// 41 D08.9 Go functions across pkg/expression/builtin_encryption.go + builtin_encryption_vec.go:
// DES_DECRYPT, DES_ENCRYPT, ENCRYPT, OLD_PASSWORD (ErrFunctionNotExists stubs),
// MD5, SHA1 / SHA, SHA2, SM3, PASSWORD, RANDOM_BYTES, VALIDATE_PASSWORD_STRENGTH.
//   - "misc3abuild": the "arbuild" op for deterministic pure/error builtins (MD5, SHA1/SHA, SHA2, SM3,
//     PASSWORD, DES_DECRYPT, DES_ENCRYPT, ENCRYPT, OLD_PASSWORD). Includes directed "misc3a_password_r85"
//     records exercising PASSWORD(NULL) in vectorized mode (R85 / #1150).
//   - "misc3aprop": builds & evaluates RANDOM_BYTES (deterministic length/distinctness/overflow checks)
//     and VALIDATE_PASSWORD_STRENGTH (deterministic mock GlobalVarAccessor + CurrentUserPropProvider,
//     RequiredOptionalEvalProps, Clone, and directed "misc3a_validate_pwd_r86" records exercising <4-rune
//     inputs in vectorized mode under R86 / #1151).
//   - source "misc3aclone" (op "mathclone"): deterministic non-prop signatures cloned and evaluated.

import (
	"context"
	"encoding/json"
	"strings"
	gotime "time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/auth"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
)

func misc3aBuildGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_encryption.go:builtinMD5Sig.evalString",
		"pkg/expression/builtin_encryption.go:builtinPasswordSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinSHA1Sig.evalString",
		"pkg/expression/builtin_encryption.go:builtinSHA2Sig.evalString",
		"pkg/expression/builtin_encryption.go:builtinSM3Sig.evalString",
		"pkg/expression/builtin_encryption.go:desDecryptFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:desEncryptFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:encryptFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:md5FunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:oldPasswordFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:passwordFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:sha1FunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:sha2FunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:sm3FunctionClass.getFunction",
		"pkg/expression/builtin_encryption_vec.go:builtinMD5Sig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinMD5Sig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinPasswordSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinPasswordSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinSHA1Sig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinSHA1Sig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinSHA2Sig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinSHA2Sig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinSM3Sig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinSM3Sig.vectorized",
	}
}

func misc3aPropGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_encryption.go:builtinRandomBytesSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinRandomBytesSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinValidatePasswordStrengthSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinValidatePasswordStrengthSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_encryption.go:builtinValidatePasswordStrengthSig.evalInt",
		"pkg/expression/builtin_encryption.go:builtinValidatePasswordStrengthSig.validateStr",
		"pkg/expression/builtin_encryption.go:randomBytesFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:validatePasswordStrengthFunctionClass.getFunction",
		"pkg/expression/builtin_encryption_vec.go:builtinRandomBytesSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinRandomBytesSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinValidatePasswordStrengthSig.vecEvalInt",
		"pkg/expression/builtin_encryption_vec.go:builtinValidatePasswordStrengthSig.vectorized",
	}
}

func misc3aCloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_encryption.go:builtinMD5Sig.Clone",
		"pkg/expression/builtin_encryption.go:builtinPasswordSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinSHA1Sig.Clone",
		"pkg/expression/builtin_encryption.go:builtinSHA2Sig.Clone",
		"pkg/expression/builtin_encryption.go:builtinSM3Sig.Clone",
	}
}

func castExemptD089Misc3b() map[string]string {
	const reason = "D08.9 MISC3b (remaining builtin_encryption functions: AES, ENCODE/DECODE, COMPRESS/UNCOMPRESS/UNCOMPRESSED_LENGTH)"
	return map[string]string{
		"pkg/expression/builtin_encryption.go:aesDecryptFunctionClass.getFunction":          reason,
		"pkg/expression/builtin_encryption.go:aesEncryptFunctionClass.getFunction":          reason,
		"pkg/expression/builtin_encryption.go:builtinAesDecryptIVSig.Clone":                 reason,
		"pkg/expression/builtin_encryption.go:builtinAesDecryptIVSig.evalString":            reason,
		"pkg/expression/builtin_encryption.go:builtinAesDecryptSig.Clone":                   reason,
		"pkg/expression/builtin_encryption.go:builtinAesDecryptSig.evalString":              reason,
		"pkg/expression/builtin_encryption.go:builtinAesEncryptIVSig.Clone":                 reason,
		"pkg/expression/builtin_encryption.go:builtinAesEncryptIVSig.evalString":            reason,
		"pkg/expression/builtin_encryption.go:builtinAesEncryptSig.Clone":                   reason,
		"pkg/expression/builtin_encryption.go:builtinAesEncryptSig.evalString":              reason,
		"pkg/expression/builtin_encryption.go:builtinCompressSig.Clone":                     reason,
		"pkg/expression/builtin_encryption.go:builtinCompressSig.evalString":                reason,
		"pkg/expression/builtin_encryption.go:builtinDecodeSig.Clone":                       reason,
		"pkg/expression/builtin_encryption.go:builtinDecodeSig.evalString":                  reason,
		"pkg/expression/builtin_encryption.go:builtinEncodeSig.Clone":                       reason,
		"pkg/expression/builtin_encryption.go:builtinEncodeSig.evalString":                  reason,
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.Clone":                   reason,
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.RequiredOptionalEvalProps": reason,
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.evalString":              reason,
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.getMemTracker":           reason,
		"pkg/expression/builtin_encryption.go:builtinUncompressedLengthSig.Clone":           reason,
		"pkg/expression/builtin_encryption.go:builtinUncompressedLengthSig.evalInt":         reason,
		"pkg/expression/builtin_encryption.go:compressFunctionClass.getFunction":            reason,
		"pkg/expression/builtin_encryption.go:decodeFunctionClass.getFunction":              reason,
		"pkg/expression/builtin_encryption.go:deflate":                                      reason,
		"pkg/expression/builtin_encryption.go:encodeFunctionClass.getFunction":              reason,
		"pkg/expression/builtin_encryption.go:inflate":                                      reason,
		"pkg/expression/builtin_encryption.go:limitedBuffer.Write":                          reason,
		"pkg/expression/builtin_encryption.go:uncompressFunctionClass.getFunction":          reason,
		"pkg/expression/builtin_encryption.go:uncompressedLengthFunctionClass.getFunction":  reason,
		"pkg/expression/builtin_encryption_vec.go:allocByteSlice":                           reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptIVSig.vecEvalString":     reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptIVSig.vectorized":        reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptSig.vecEvalString":       reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptSig.vectorized":          reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptIVSig.vecEvalString":     reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptIVSig.vectorized":        reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptSig.vecEvalString":       reason,
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptSig.vectorized":          reason,
		"pkg/expression/builtin_encryption_vec.go:builtinCompressSig.vecEvalString":         reason,
		"pkg/expression/builtin_encryption_vec.go:builtinCompressSig.vectorized":            reason,
		"pkg/expression/builtin_encryption_vec.go:builtinDecodeSig.vecEvalString":           reason,
		"pkg/expression/builtin_encryption_vec.go:builtinDecodeSig.vectorized":              reason,
		"pkg/expression/builtin_encryption_vec.go:builtinEncodeSig.vecEvalString":           reason,
		"pkg/expression/builtin_encryption_vec.go:builtinEncodeSig.vectorized":              reason,
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressSig.vecEvalString":       reason,
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressSig.vectorized":          reason,
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressedLengthSig.vecEvalInt":  reason,
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressedLengthSig.vectorized":  reason,
		"pkg/expression/builtin_encryption_vec.go:deallocateByteSlice":                      reason,
	}
}

func init() {
	castCoverage["misc3abuild"] = vec.Coverage{Min: 120, GoFuncs: misc3aBuildGoFuncs()}
	castCoverage["misc3aprop"] = vec.Coverage{Min: 20, GoFuncs: misc3aPropGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, misc3aCloneGoFuncs()...)
	castCoverage["mathclone"] = c
	d := vec.Lookup("cast")
	d.Files = append(append([]string{}, d.Files...),
		"pkg/expression/builtin_encryption.go",
		"pkg/expression/builtin_encryption_vec.go",
	)
	for k, v := range castExemptD089Misc3b() {
		d.Exempt[k] = v
	}
}

// ---------------------------------------------------------------- deterministic mock global sysvars

type misc3aGlobalAccessor struct {
	vals map[string]string
}

func (m *misc3aGlobalAccessor) GetGlobalSysVar(name string) (string, error) {
	if v, ok := m.vals[strings.ToLower(name)]; ok {
		return v, nil
	}
	if sv := variable.GetSysVar(name); sv != nil {
		return sv.Value, nil
	}
	return "", variable.ErrUnknownSystemVar.GenWithStackByArgs(name)
}

func (m *misc3aGlobalAccessor) SetGlobalSysVar(_ context.Context, name, value string) error {
	m.vals[strings.ToLower(name)] = value
	return nil
}

func (m *misc3aGlobalAccessor) SetGlobalSysVarOnly(_ context.Context, name, value string, _ bool) error {
	m.vals[strings.ToLower(name)] = value
	return nil
}

func (m *misc3aGlobalAccessor) GetTiDBTableValue(_ string) (string, error) {
	return "", nil
}

func (m *misc3aGlobalAccessor) SetTiDBTableValue(_, _, _ string) error {
	return nil
}

func misc3aPropCtx(ctxRaw, globalsRaw, userRaw json.RawMessage, withProps bool) (*exprstatic.ExprContext, *exprstatic.EvalContext) {
	if !withProps {
		return castCtx(ctxRaw)
	}
	vals := map[string]string{}
	if len(globalsRaw) > 0 && string(globalsRaw) != "null" {
		var entries []json.RawMessage
		must(json.Unmarshal(globalsRaw, &entries))
		for _, e := range entries {
			a := exArr(e)
			vals[strings.ToLower(arg[string](a, 0))] = arg[string](a, 1)
		}
	}
	sv := variable.NewSessionVars(nil)
	sv.GlobalVarsAccessor = &misc3aGlobalAccessor{vals: vals}
	sv.TimeZone = gotime.UTC
	_ = sv.SetSystemVar(variable.CharacterSetConnection, charset.CharsetUTF8MB4)
	_ = sv.SetSystemVar(variable.CollationConnection, charset.CollationUTF8MB4)

	var user *auth.UserIdentity
	if len(userRaw) > 0 && string(userRaw) != "null" {
		a := exArr(userRaw)
		user = &auth.UserIdentity{
			Username:     arg[string](a, 0),
			Hostname:     arg[string](a, 1),
			AuthUsername: arg[string](a, 2),
			AuthHostname: arg[string](a, 3),
		}
	}

	return castCtx(
		ctxRaw,
		exprstatic.WithOptionalProperty(
			expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}),
			expropt.CurrentUserPropProvider(func() (*auth.UserIdentity, []*auth.RoleIdentity) {
				return user, nil
			}),
		),
	)
}

func castExecMisc3a(op string, p []json.RawMessage) any {
	switch op {
	case "misc3abuild":
		return castExecD085("arbuild", p)
	case "misc3aprop":
		// p: [variant, fn, args, ctxRaw, cols, rows, globals, userSpec, withProps]
		variant := arg[int](p, 0)
		fn := arg[string](p, 1)
		withProps := arg[bool](p, 8)

		ctxRow, evRow := misc3aPropCtx(p[3], p[6], p[7], withProps)
		fts, input := evInput(p[4], p[5], json.RawMessage("null"))
		m := map[string]any{}
		var args []expression.Expression
		m["args"] = exTry(func() any {
			args = evExprs(ctxRow, p[2], fts)
			evRow.TruncateWarnings(0)
			return nil
		})
		if args == nil {
			return m
		}
		var e expression.Expression
		m["res"] = exTry(func() any {
			var err error
			tp := types.NewFieldType(mysql.TypeUnspecified)
			switch variant {
			case 0:
				e, err = expression.NewFunctionBase(ctxRow, fn, tp, args...)
			case 1:
				e, err = expression.NewFunction(ctxRow, fn, tp, args...)
			default:
				e, err = expression.NewFunctionTryFold(ctxRow, fn, tp, args...)
			}
			if err != nil {
				e = nil
				return exErr(err)
			}
			return sfDump(e)
		})
		m["bwarns"] = ecWarns(evRow.TruncateWarnings(0))
		if e == nil {
			return m
		}
		if sf, ok := e.(*expression.ScalarFunction); ok {
			m["props"] = uint64(sf.Function.RequiredOptionalEvalProps())
		}
		cloned := e.Clone()
		m["clone"] = sfDump(cloned)

		tp := e.GetType(evRow)
		_, evVec := misc3aPropCtx(p[3], p[6], p[7], withProps)
		if fn == ast.RandomBytes {
			for _, mode := range []struct {
				key  string
				on   bool
				ev   *exprstatic.EvalContext
				expr expression.Expression
			}{{"row", false, evRow, e}, {"vec", true, evVec, cloned}} {
				m[mode.key] = exTry(func() any {
					col := chunk.NewColumn(tp, input.NumRows())
					err := expression.EvalExpr(mode.ev, mode.on, mode.expr, tp.EvalType(), input, col)
					o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(mode.ev.TruncateWarnings(0))}
					if err == nil {
						lens := make([]any, 0, col.Rows())
						seen := map[string]struct{}{}
						allDistinct := true
						for i := 0; i < col.Rows(); i++ {
							if col.IsNull(i) {
								lens = append(lens, nil)
								continue
							}
							b := col.GetBytes(i)
							lens = append(lens, len(b))
							if len(b) >= 16 {
								s := string(b)
								if _, dup := seen[s]; dup {
									allDistinct = false
								}
								seen[s] = struct{}{}
							}
						}
						o["lens"] = lens
						o["distinct"] = allDistinct
					}
					return o
				})
			}
			return m
		}

		// VALIDATE_PASSWORD_STRENGTH: deterministic row + vec outputs.
		for _, mode := range []struct {
			key  string
			on   bool
			ev   *exprstatic.EvalContext
			expr expression.Expression
		}{{"row", false, evRow, e}, {"vec", true, evVec, cloned}} {
			m[mode.key] = exTry(func() any {
				col := chunk.NewColumn(tp, input.NumRows())
				err := expression.EvalExpr(mode.ev, mode.on, mode.expr, tp.EvalType(), input, col)
				o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(mode.ev.TruncateWarnings(0))}
				if err == nil {
					o["v"] = evColumn(col, tp, col.Rows())
				}
				return o
			})
		}
		return m
	default:
		return nil
	}
}

func castGenerateMisc3a(vg *vec.Gen, g *castGen) {
	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)
	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)
	ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
	ftBin.SetCharset(charset.CharsetBin)
	ftBin.SetCollate(charset.CollationBin)
	ftLatin := castFt(mysql.TypeVarString, 0, 64, 0)
	ftLatin.SetCharset(charset.CharsetLatin1)
	ftLatin.SetCollate(charset.CollationLatin1)

	strD := func(s string) []any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	intD := func(v int64) []any { return []any{types.KindInt64, v} }
	nullD := []any{types.KindNull}

	cInt := func(v int64) any { return []any{"const", intD(v), sfFtIn(ftInt)} }
	cStr := func(v string, ft *types.FieldType) any {
		return []any{"const", []any{types.KindString, vec.GoString(v), ft.GetCollate()}, sfFtIn(ft)}
	}
	cNull := func(ft *types.FieldType) any { return []any{"const", nullD, sfFtIn(ft)} }
	colArg := func(i int) any { return []any{"col", i} }
	colsOf := func(fts ...*types.FieldType) []any {
		out := make([]any, len(fts))
		for i, ft := range fts {
			out[i] = sfFtIn(ft)
		}
		return out
	}

	dummyCols := colsOf(ftStr)
	dummyRows := [][]any{{strD("x")}}

	emitBuild := func(src string, variant int, fn string, args []any, cols []any, rows [][]any) {
		vg.Add(src, "misc3abuild", variant, fn, args, g.mathCtx(), cols, rows, nil)
	}
	emitBuildCtx := func(src string, variant int, fn string, args []any, ctx any, cols []any, rows [][]any) {
		vg.Add(src, "misc3abuild", variant, fn, args, ctx, cols, rows, nil)
	}

	// ------------------------------------------------------------------ 1. Error-only stubs (1305)
	for _, fn := range []string{ast.DesDecrypt, ast.DesEncrypt, ast.Encrypt} {
		for v := 0; v <= 2; v++ {
			emitBuild("misc3a_stub", v, fn, []any{cStr("abc", ftStr)}, dummyCols, dummyRows)
			emitBuild("misc3a_stub", v, fn, []any{cStr("abc", ftStr), cStr("key", ftStr)}, dummyCols, dummyRows)
		}
	}
	for v := 0; v <= 2; v++ {
		emitBuild("misc3a_stub", v, ast.OldPassword, []any{cStr("abc", ftStr)}, dummyCols, dummyRows)
	}

	// ------------------------------------------------------------------ 2. MD5, SHA1, SHA, SM3
	hashStrings := []string{
		"",
		"a",
		"abc",
		"hello world",
		"1234567890",
		"你好世界",
		"with\x00nul\xffbytes",
		strings.Repeat("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq", 2),
	}
	for _, fn := range []string{ast.MD5, ast.SHA1, ast.SHA, ast.SM3} {
		for _, s := range hashStrings {
			emitBuild("misc3a_hash", 0, fn, []any{cStr(s, ftStr)}, dummyCols, dummyRows)
		}
		emitBuild("misc3a_hash", 1, fn, []any{cStr("abc", ftBin)}, dummyCols, dummyRows)
		emitBuild("misc3a_hash", 2, fn, []any{cStr("abc", ftLatin)}, dummyCols, dummyRows)
		emitBuild("misc3a_hash", 0, fn, []any{cNull(ftStr)}, dummyCols, dummyRows)
		emitBuild("misc3a_hash", 1, fn, []any{cInt(12345)}, dummyCols, dummyRows)
		// Multi-row column chunk (both row and vec).
		rows := [][]any{{nullD}}
		for _, s := range hashStrings {
			rows = append(rows, []any{strD(s)})
		}
		emitBuild("misc3a_hash", 0, fn, []any{colArg(0)}, colsOf(ftStr), rows)
		emitBuild("misc3a_hash", 0, fn, []any{colArg(0)}, colsOf(ftBin), rows)
		// Empty chunk (0 rows).
		emitBuild("misc3a_hash", 0, fn, []any{colArg(0)}, colsOf(ftStr), [][]any{})
		// Additional randomized EvalContext (charset/collation/sql_mode).
		emitBuildCtx("misc3a_hash", 0, fn, []any{cStr("abc", ftStr)}, g.mathCtx(), dummyCols, dummyRows)
		// Wrong arity error.
		emitBuild("misc3a_hash", 0, fn, []any{}, dummyCols, dummyRows)
	}

	// ------------------------------------------------------------------ 3. SHA2
	sha2Lens := []int64{0, 224, 256, 384, 512, -1, 1, 128, 255, 513, 1024}
	for _, l := range sha2Lens {
		emitBuild("misc3a_sha2", 0, ast.SHA2, []any{cStr("abc", ftStr), cInt(l)}, dummyCols, dummyRows)
	}
	emitBuild("misc3a_sha2", 1, ast.SHA2, []any{cStr("", ftStr), cInt(256)}, dummyCols, dummyRows)
	emitBuild("misc3a_sha2", 2, ast.SHA2, []any{cStr("你好\x00world", ftStr), cInt(512)}, dummyCols, dummyRows)
	emitBuild("misc3a_sha2", 0, ast.SHA2, []any{cNull(ftStr), cInt(256)}, dummyCols, dummyRows)
	emitBuild("misc3a_sha2", 0, ast.SHA2, []any{cStr("abc", ftStr), cNull(ftInt)}, dummyCols, dummyRows)
	emitBuild("misc3a_sha2", 0, ast.SHA2, []any{cNull(ftStr), cNull(ftInt)}, dummyCols, dummyRows)
	sha2Rows := [][]any{
		{strD(""), intD(0)},
		{strD("abc"), intD(224)},
		{strD("abc"), intD(256)},
		{strD("abc"), intD(384)},
		{strD("abc"), intD(512)},
		{strD("abc"), intD(128)},
		{strD("abc"), intD(-256)},
		{nullD, intD(256)},
		{strD("abc"), nullD},
		{nullD, nullD},
		{strD("with\x00nul"), intD(0)},
	}
	emitBuild("misc3a_sha2", 0, ast.SHA2, []any{colArg(0), colArg(1)}, colsOf(ftStr, ftInt), sha2Rows)
	emitBuild("misc3a_sha2", 0, ast.SHA2, []any{colArg(0), colArg(1)}, colsOf(ftStr, ftInt), [][]any{})
	emitBuild("misc3a_sha2", 0, ast.SHA2, []any{cStr("abc", ftStr)}, dummyCols, dummyRows)

	// ------------------------------------------------------------------ 4. PASSWORD
	// Non-NULL inputs (zero divergence between Go row & vec).
	for _, s := range []string{"", "a", "abc", "mypass", "你好", "bin\x00pass"} {
		emitBuild("misc3a_password", 0, ast.PasswordFunc, []any{cStr(s, ftStr)}, dummyCols, dummyRows)
	}
	emitBuild("misc3a_password", 1, ast.PasswordFunc, []any{cStr("abc", ftStr)}, dummyCols, dummyRows)
	emitBuild("misc3a_password", 2, ast.PasswordFunc, []any{cStr("", ftStr)}, dummyCols, dummyRows)
	emitBuild("misc3a_password", 2, ast.PasswordFunc, []any{cNull(ftStr)}, dummyCols, dummyRows)
	emitBuild("misc3a_password", 0, ast.PasswordFunc, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{strD("")},
		{strD("abc")},
		{strD("mypass")},
		{strD("")},
		{strD("bin\x00pass")},
	})
	emitBuild("misc3a_password", 0, ast.PasswordFunc, []any{colArg(0)}, colsOf(ftStr), [][]any{})
	emitBuild("misc3a_password", 0, ast.PasswordFunc, []any{}, dummyCols, dummyRows)
	// Directed R85 (#1150) records: PASSWORD(NULL) in vectorized evaluation (Go vec returns "", Rust returns NULL).
	emitBuild("misc3a_password_r85", 0, ast.PasswordFunc, []any{cNull(ftStr)}, dummyCols, dummyRows)
	emitBuild("misc3a_password_r85", 0, ast.PasswordFunc, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{nullD},
		{strD("")},
		{strD("abc")},
		{nullD},
	})

	// ------------------------------------------------------------------ 5. RANDOM_BYTES (misc3aprop)
	emitProp := func(src string, variant int, fn string, args []any, cols []any, rows [][]any, globals any, userSpec any, withProps bool) {
		vg.Add(src, "misc3aprop", variant, fn, args, g.mathCtx(), cols, rows, globals, userSpec, withProps)
	}
	for _, l := range []int64{1, 16, 64, 1024, 0, -1, 1025} {
		emitProp("misc3a_random_bytes", 0, ast.RandomBytes, []any{cInt(l)}, dummyCols, dummyRows, nil, nil, false)
	}
	emitProp("misc3a_random_bytes", 1, ast.RandomBytes, []any{cNull(ftInt)}, dummyCols, dummyRows, nil, nil, false)
	emitProp("misc3a_random_bytes", 2, ast.RandomBytes, []any{cInt(0)}, dummyCols, dummyRows, nil, nil, false)
	emitProp("misc3a_random_bytes", 0, ast.RandomBytes, []any{cNull(ftInt)}, dummyCols, dummyRows, nil, nil, false)
	emitProp("misc3a_random_bytes", 0, ast.RandomBytes, []any{colArg(0)}, colsOf(ftInt), [][]any{
		{nullD},
		{intD(1)},
		{intD(16)},
		{intD(16)},
		{intD(32)},
		{intD(1024)},
	}, nil, nil, false)
	emitProp("misc3a_random_bytes", 0, ast.RandomBytes, []any{colArg(0)}, colsOf(ftInt), [][]any{
		{intD(16)},
		{intD(0)},
	}, nil, nil, false)
	emitProp("misc3a_random_bytes", 0, ast.RandomBytes, []any{colArg(0)}, colsOf(ftInt), [][]any{
		{intD(1025)},
	}, nil, nil, false)
	emitProp("misc3a_random_bytes", 0, ast.RandomBytes, []any{colArg(0)}, colsOf(ftInt), [][]any{}, nil, nil, false)
	emitProp("misc3a_random_bytes", 0, ast.RandomBytes, []any{}, dummyCols, dummyRows, nil, nil, false)

	// ------------------------------------------------------------------ 6. VALIDATE_PASSWORD_STRENGTH (misc3aprop)
	userAlice := []any{"alice", "localhost", "authbob", "%"}
	globalsOff := []any{
		[]any{variable.ValidatePasswordEnable, "OFF"},
	}
	globalsOn := []any{
		[]any{variable.ValidatePasswordEnable, "ON"},
		[]any{variable.ValidatePasswordCheckUserName, "ON"},
		[]any{variable.ValidatePasswordLength, "8"},
		[]any{variable.ValidatePasswordMixedCaseCount, "1"},
		[]any{variable.ValidatePasswordNumberCount, "1"},
		[]any{variable.ValidatePasswordSpecialCharCount, "1"},
		[]any{variable.ValidatePasswordDictionary, "secret;forbidden;abc;" + strings.Repeat("x", 101)},
	}
	globalsNoUserCheck := []any{
		[]any{variable.ValidatePasswordEnable, "ON"},
		[]any{variable.ValidatePasswordCheckUserName, "OFF"},
		[]any{variable.ValidatePasswordLength, "8"},
		[]any{variable.ValidatePasswordMixedCaseCount, "2"},
		[]any{variable.ValidatePasswordNumberCount, "2"},
		[]any{variable.ValidatePasswordSpecialCharCount, "2"},
		[]any{variable.ValidatePasswordDictionary, "SecretWord"},
	}

	// Missing optional props -> error.
	emitProp("misc3a_validate_pwd", 0, ast.ValidatePasswordStrength, []any{cStr("Abcd1234!", ftStr)}, dummyCols, dummyRows, nil, nil, false)
	// Wrong arity.
	emitProp("misc3a_validate_pwd", 0, ast.ValidatePasswordStrength, []any{}, dummyCols, dummyRows, globalsOn, userAlice, true)
	// Disabled (OFF) -> 0 for any non-null, NULL for NULL.
	emitProp("misc3a_validate_pwd", 0, ast.ValidatePasswordStrength, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{nullD},
		{strD("")},
		{strD("abc")},
		{strD("Abcd1234!")},
	}, globalsOff, userAlice, true)
	// Enabled (ON): all >= 4-rune cases (0: username/reversed, 25: low, 50: medium, 75: dict, 100: strong).
	emitProp("misc3a_validate_pwd", 0, ast.ValidatePasswordStrength, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{nullD},
		{strD("xxalicexx1A!")},   // contains Username -> 0
		{strD("xxecilaxx1A!")},   // contains reversed Username -> 0
		{strD("xxauthbob1A!")},   // contains AuthUsername -> 0
		{strD("xxbobhtua1A!")},   // contains reversed AuthUsername -> 0
		{strD("Ab1!")},           // 4 runes (< 8) -> 25
		{strD("你好世界1A!")},        // 7 runes (< 8) -> 25
		{strD("abcdefgh")},       // >= 8, no upper -> 50
		{strD("ABCDEFGH")},       // >= 8, no lower -> 50
		{strD("Abcdefgh")},       // >= 8, no digit -> 50
		{strD("Abcdefg1")},       // >= 8, no special -> 50
		{strD("Ab1!SeCrEt")},     // dict match case-insensitive -> 75
		{strD("Ab1!ForBidDen")},  // dict match -> 75
		{strD("Ab1!abcXYZ")},     // 'abc' len 3 < 4 ignored -> 100
		{strD("Ab1!" + strings.Repeat("x", 101))}, // dict word len 101 > 100 ignored -> 100
		{strD("StrongP@ss1")},    // strong -> 100
		{strD("Ää٢!1234")},       // Unicode Lu/Ll/Nd/special >= 8 -> 100
		{strD("Pa٣sword!")},      // Non-ASCII Unicode digit (U+0663) only, no ASCII digits -> 100
		{strD("Ää٢!€ßðþ")},       // Non-ASCII Lu/Ll/Nd/special only, zero ASCII alnum -> 100
		{strD("Àßµ×÷ªº1")},       // Latin-1 Lu/Ll/other edge runes + digit -> 100
		{strD("\xff\xfeA1!a")},   // invalid UTF-8 bytes (each decoded as U+FFFD -> special; 6 runes < 8) -> 25
		{strD("\xff\xfe\xfd\xfcA1!a")}, // invalid UTF-8 bytes >= 8 runes -> 100
		{strD("ALICE123!a")},     // username check is case-sensitive -> 100
	}, globalsOn, userAlice, true)
	// Custom thresholds (mixed_case=2, number=2, special=2, check_user_name=OFF, nil user).
	emitProp("misc3a_validate_pwd", 1, ast.ValidatePasswordStrength, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{strD("aliceA1!b2@")},    // check_user_name=OFF, passes all -> 100
		{strD("aAB12!@x")},       // only 1 lower (< 2) -> 50
		{strD("abA12!@x")},       // only 1 upper (< 2) -> 50
		{strD("abAB1!@x")},       // only 1 digit (< 2) -> 50
		{strD("abAB12!x")},       // only 1 special (< 2) -> 50
		{strD("ABab12!@secretword")}, // dict match -> 75
	}, globalsNoUserCheck, nil, true)
	// Empty chunk (0 rows).
	emitProp("misc3a_validate_pwd", 0, ast.ValidatePasswordStrength, []any{colArg(0)}, colsOf(ftStr), [][]any{}, globalsOn, userAlice, true)
	// Directed R86 (#1151) records: < 4 runes with enable=ON in vectorized evaluation (Go vec returns 25, Rust returns 0).
	emitProp("misc3a_validate_pwd_r86", 0, ast.ValidatePasswordStrength, []any{cStr("abc", ftStr)}, dummyCols, dummyRows, globalsOn, userAlice, true)
	emitProp("misc3a_validate_pwd_r86", 0, ast.ValidatePasswordStrength, []any{colArg(0)}, colsOf(ftStr), [][]any{
		{nullD},
		{strD("")},
		{strD("a")},
		{strD("abc")},
		{strD("你好啊")},
		{strD("Abcd1234!")},
	}, globalsOn, userAlice, true)

	// ------------------------------------------------------------------ 7. Clone coverage (mathclone)
	cloneSteps := []int{0, 1, 0, 1}
	cloneIdx := 0
	cloneCols := func(fn string, args []any, fts []*types.FieldType, rows [][]any) {
		vg.Add("misc3aclone", "mathclone", cloneIdx%2, fn, args, g.mathCtx(), colsOf(fts...), rows, nil, cloneSteps)
		cloneIdx++
	}
	cloneCols(ast.MD5, []any{colArg(0)}, []*types.FieldType{ftStr}, [][]any{{strD("abc")}, {nullD}})
	cloneCols(ast.SHA1, []any{colArg(0)}, []*types.FieldType{ftStr}, [][]any{{strD("abc")}, {nullD}})
	cloneCols(ast.SHA2, []any{colArg(0), colArg(1)}, []*types.FieldType{ftStr, ftInt}, [][]any{{strD("abc"), intD(256)}, {strD("abc"), intD(512)}, {nullD, intD(256)}})
	cloneCols(ast.SM3, []any{colArg(0)}, []*types.FieldType{ftStr}, [][]any{{strD("abc")}, {nullD}})
	cloneCols(ast.PasswordFunc, []any{colArg(0)}, []*types.FieldType{ftStr}, [][]any{{strD("")}, {strD("abc")}})
}

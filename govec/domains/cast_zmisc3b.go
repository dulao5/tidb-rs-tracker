package domains

// Domain "cast", MISC3b encryption & zlib functions (D08.9, appended at the end; earlier records unchanged):
// 50 D08.9 Go functions completing pkg/expression/builtin_encryption.go + builtin_encryption_vec.go (91/91, 0 exemptions):
// AES_DECRYPT, AES_ENCRYPT (ECB + IV modes), DECODE, ENCODE, COMPRESS, UNCOMPRESS, UNCOMPRESSED_LENGTH.
//   - "misc3bbuild": the "arbuild" op for default-context exact-byte builtins (AES_ENCRYPT/AES_DECRYPT in default
//     aes-128-ecb mode including 2-arg and 3-arg IV warning, ENCODE, DECODE, UNCOMPRESSED_LENGTH).
//   - "misc3bprop": builds & evaluates:
//       (a) AES_ENCRYPT / AES_DECRYPT across all 12 block_encryption_mode values (ecb/cbc/ofb/cfb x 128/192/256),
//           unsupported mode error, missing-IV error, short-IV error, long-IV truncation, and Clone;
//       (b) COMPRESS under R87 (verifies build metadata, NULL/empty exact match, and for non-empty outputs verifies
//           4-byte LE uncompressed length header, trailing '.' rule when Adler-32 ends in 0x20, and zlib round-trip
//           back to the original bytes rather than comparing raw DEFLATE bitstreams);
//       (c) UNCOMPRESS with and without OptPropSessionVars + MemTracker (verifying RequiredOptionalEvalProps,
//           getMemTracker, tracker release to 0, valid MySQL & Go zlib streams, trailing '.' payloads,
//           errZlibZData 1259, and errZlibZBuf 1258).
//   - source "misc3bclone" (op "mathclone"): deterministic default-context signatures cloned and evaluated.

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	gotime "time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/expression/expropt"
	"github.com/pingcap/tidb/pkg/expression/exprstatic"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/charset"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/encrypt"
	"github.com/pingcap/tidb/pkg/util/memory"
)

func misc3bBuildGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_encryption.go:aesDecryptFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:aesEncryptFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:builtinAesDecryptSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinAesEncryptSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinDecodeSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinEncodeSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinUncompressedLengthSig.evalInt",
		"pkg/expression/builtin_encryption.go:decodeFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:encodeFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:uncompressedLengthFunctionClass.getFunction",
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinDecodeSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinDecodeSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinEncodeSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinEncodeSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressedLengthSig.vecEvalInt",
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressedLengthSig.vectorized",
	}
}

func misc3bPropGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_encryption.go:builtinAesDecryptIVSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinAesDecryptIVSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinAesEncryptIVSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinAesEncryptIVSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinCompressSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinCompressSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.RequiredOptionalEvalProps",
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.evalString",
		"pkg/expression/builtin_encryption.go:builtinUncompressSig.getMemTracker",
		"pkg/expression/builtin_encryption.go:compressFunctionClass.getFunction",
		"pkg/expression/builtin_encryption.go:deflate",
		"pkg/expression/builtin_encryption.go:inflate",
		"pkg/expression/builtin_encryption.go:limitedBuffer.Write",
		"pkg/expression/builtin_encryption.go:uncompressFunctionClass.getFunction",
		"pkg/expression/builtin_encryption_vec.go:allocByteSlice",
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptIVSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinAesDecryptIVSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptIVSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinAesEncryptIVSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinCompressSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinCompressSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressSig.vecEvalString",
		"pkg/expression/builtin_encryption_vec.go:builtinUncompressSig.vectorized",
		"pkg/expression/builtin_encryption_vec.go:deallocateByteSlice",
	}
}

func misc3bCloneGoFuncs() []string {
	return []string{
		"pkg/expression/builtin_encryption.go:builtinAesDecryptSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinAesEncryptSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinDecodeSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinEncodeSig.Clone",
		"pkg/expression/builtin_encryption.go:builtinUncompressedLengthSig.Clone",
	}
}

func init() {
	castCoverage["misc3bbuild"] = vec.Coverage{Min: 60, GoFuncs: misc3bBuildGoFuncs()}
	castCoverage["misc3bprop"] = vec.Coverage{Min: 40, GoFuncs: misc3bPropGoFuncs()}
	c := castCoverage["mathclone"]
	c.GoFuncs = append(c.GoFuncs, misc3bCloneGoFuncs()...)
	castCoverage["mathclone"] = c
}

func misc3bPropCtx(ctxRaw json.RawMessage, blockMode string, withProps bool, memLimit int64) (*exprstatic.ExprContext, *exprstatic.EvalContext, *memory.Tracker) {
	var extra []exprstatic.EvalCtxOption
	var tracker *memory.Tracker
	if withProps {
		sv := variable.NewSessionVars(nil)
		sv.TimeZone = gotime.UTC
		_ = sv.SetSystemVar(variable.CharacterSetConnection, charset.CharsetUTF8MB4)
		_ = sv.SetSystemVar(variable.CollationConnection, charset.CollationUTF8MB4)
		if memLimit != 0 {
			tracker = memory.NewTracker(100, memLimit)
			sv.StmtCtx.MemTracker = tracker
		}
		extra = append(extra, exprstatic.WithOptionalProperty(
			expropt.NewSessionVarsProvider(uvSessVarsProvider{sv: sv}),
		))
	}
	_, ev := castCtx(ctxRaw, extra...)
	exprOpts := []exprstatic.ExprCtxOption{
		exprstatic.WithEvalCtx(ev),
		exprstatic.WithCharset(charset.CharsetUTF8MB4, charset.CollationUTF8MB4),
		exprstatic.WithDefaultCollationForUTF8MB4(charset.CollationUTF8MB4),
	}
	if blockMode != "" {
		exprOpts = append(exprOpts, exprstatic.WithBlockEncryptionMode(blockMode))
	}
	ctx := exprstatic.NewExprContext(exprOpts...)
	return ctx, ev, tracker
}

func misc3bCompressInvariant(b []byte) any {
	if len(b) == 0 {
		return ""
	}
	if len(b) <= 4 {
		return map[string]any{"short": len(b)}
	}
	hdrLen := binary.LittleEndian.Uint32(b[:4])
	endsDot := b[len(b)-1] == '.'
	r, err := zlib.NewReader(bytes.NewReader(b[4:]))
	if err != nil {
		return map[string]any{"hdr_len": hdrLen, "ends_dot": endsDot, "inflate_err": err.Error()}
	}
	defer r.Close()
	raw, err := io.ReadAll(r)
	if err != nil {
		return map[string]any{"hdr_len": hdrLen, "ends_dot": endsDot, "inflate_err": err.Error()}
	}
	return map[string]any{
		"hdr_len":   hdrLen,
		"ends_dot":  endsDot,
		"roundtrip": vec.GoString(string(raw)),
	}
}

func castExecMisc3b(op string, p []json.RawMessage) any {
	switch op {
	case "misc3bbuild":
		return castExecD085("arbuild", p)
	case "misc3bprop":
		// p: [variant, fn, args, ctxRaw, cols, rows, blockMode, withProps, memLimit]
		variant := arg[int](p, 0)
		fn := arg[string](p, 1)
		blockMode := arg[string](p, 6)
		withProps := arg[bool](p, 7)
		memLimit := arg[int64](p, 8)

		ctxRow, evRow, trackerRow := misc3bPropCtx(p[3], blockMode, withProps, memLimit)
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
		_, evVec, trackerVec := misc3bPropCtx(p[3], blockMode, withProps, memLimit)

		for _, mode := range []struct {
			key     string
			on      bool
			ev      *exprstatic.EvalContext
			expr    expression.Expression
			tracker *memory.Tracker
		}{
			{"row", false, evRow, e, trackerRow},
			{"vec", true, evVec, cloned, trackerVec},
		} {
			m[mode.key] = exTry(func() any {
				col := chunk.NewColumn(tp, input.NumRows())
				err := expression.EvalExpr(mode.ev, mode.on, mode.expr, tp.EvalType(), input, col)
				o := map[string]any{"err": evErrOrNil(err), "warns": ecWarns(mode.ev.TruncateWarnings(0))}
				if err == nil {
					if fn == ast.Compress {
						vals := make([]any, 0, col.Rows())
						for i := 0; i < col.Rows(); i++ {
							if col.IsNull(i) {
								vals = append(vals, nil)
								continue
							}
							vals = append(vals, misc3bCompressInvariant(col.GetBytes(i)))
						}
						o["v"] = vals
					} else {
						o["v"] = evColumn(col, tp, col.Rows())
					}
				}
				if mode.tracker != nil {
					o["mem_after"] = mode.tracker.BytesConsumed()
				}
				return o
			})
		}
		return m
	default:
		return nil
	}
}

func castGenerateMisc3b(vg *vec.Gen, g *castGen) {
	ftInt := castFt(mysql.TypeLonglong, 0, 20, 0)
	ftTiny := castFt(mysql.TypeTiny, 0, 4, 0)
	ftDouble := castFt(mysql.TypeDouble, 0, 22, -1)
	ftDec := castFt(mysql.TypeNewDecimal, 0, 10, 2)
	ftStr := castFt(mysql.TypeVarString, 0, 64, 0)
	ftStr.SetCharset(charset.CharsetUTF8MB4)
	ftStr.SetCollate(charset.CollationUTF8MB4)
	ftStrUnspec := castFt(mysql.TypeVarString, 0, types.UnspecifiedLength, 0)
	ftStrUnspec.SetCharset(charset.CharsetUTF8MB4)
	ftStrUnspec.SetCollate(charset.CollationUTF8MB4)
	ftStrHuge := castFt(mysql.TypeLongBlob, mysql.BinaryFlag, mysql.MaxBlobWidth+1000, 0)
	ftStrHuge.SetCharset(charset.CharsetBin)
	ftStrHuge.SetCollate(charset.CollationBin)
	ftBin := castFt(mysql.TypeVarString, mysql.BinaryFlag, 64, 0)
	ftBin.SetCharset(charset.CharsetBin)
	ftBin.SetCollate(charset.CollationBin)
	ftLatin := castFt(mysql.TypeVarString, 0, 64, 0)
	ftLatin.SetCharset(charset.CharsetLatin1)
	ftLatin.SetCollate(charset.CollationLatin1)

	strD := func(s string) []any { return []any{types.KindString, vec.GoString(s), charset.CollationUTF8MB4} }
	binD := func(b []byte) []any { return []any{types.KindBytes, hex.EncodeToString(b)} }
	intD := func(v int64) []any { return []any{types.KindInt64, v} }
	nullD := []any{types.KindNull}

	cStr := func(v string, ft *types.FieldType) any {
		return []any{"const", []any{types.KindString, vec.GoString(v), ft.GetCollate()}, sfFtIn(ft)}
	}
	cBin := func(b []byte) any {
		return []any{"const", binD(b), sfFtIn(ftBin)}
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

	mustHex := func(h string) []byte {
		b, err := hex.DecodeString(h)
		if err != nil {
			panic(err)
		}
		return b
	}
	mustAesECB := func(plain, key string, keySize int) []byte {
		k := encrypt.DeriveKeyMySQL([]byte(key), keySize)
		ct, err := encrypt.AESEncryptWithECB([]byte(plain), k)
		if err != nil {
			panic(err)
		}
		return ct
	}
	mustAesIV := func(mode, plain, key, iv string, keySize int) []byte {
		k := encrypt.DeriveKeyMySQL([]byte(key), keySize)
		iv16 := []byte(iv)[:16]
		var (
			ct  []byte
			err error
		)
		switch mode {
		case "cbc":
			ct, err = encrypt.AESEncryptWithCBC([]byte(plain), k, iv16)
		case "ofb":
			ct, err = encrypt.AESEncryptWithOFB([]byte(plain), k, iv16)
		case "cfb":
			ct, err = encrypt.AESEncryptWithCFB([]byte(plain), k, iv16)
		default:
			panic(mode)
		}
		if err != nil {
			panic(err)
		}
		return ct
	}
	mustEncode := func(s, pw string) []byte {
		out, err := encrypt.SQLEncode(s, pw)
		if err != nil {
			panic(err)
		}
		return []byte(out)
	}
	makeZlibPayload := func(declared uint32, raw []byte, appendDot bool) []byte {
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		_, _ = w.Write(raw)
		_ = w.Close()
		z := buf.Bytes()
		out := make([]byte, 4+len(z))
		binary.LittleEndian.PutUint32(out, declared)
		copy(out[4:], z)
		if appendDot {
			out = append(out, '.')
		}
		return out
	}

	dummyCols := colsOf(ftStr)
	dummyRows := [][]any{{strD("x")}}

	emitBuild := func(src string, variant int, fn string, args []any, cols []any, rows [][]any) {
		vg.Add(src, "misc3bbuild", variant, fn, args, g.mathCtx(), cols, rows, nil)
	}
	emitProp := func(src string, variant int, fn string, args []any, cols []any, rows [][]any, blockMode string, withProps bool, memLimit int64) {
		vg.Add(src, "misc3bprop", variant, fn, args, g.mathCtx(), cols, rows, blockMode, withProps, memLimit)
	}
	cloneSteps := []int{0, 1, 0, 1}
	cloneIdx := 0
	emitClone := func(fn string, args []any, cols []any, rows [][]any) {
		vg.Add("misc3bclone", "mathclone", cloneIdx%2, fn, args, g.mathCtx(), cols, rows, nil, cloneSteps)
		cloneIdx++
	}

	// ---- 1. AES_ENCRYPT & AES_DECRYPT in default aes-128-ecb mode (misc3bbuild + misc3bclone) ----
	ecbCols := colsOf(ftStr, ftStr, ftStr)
	ecbRows := [][]any{
		{strD(""), strD("key"), strD("ignored-iv")},
		{strD("hello world"), strD("my-secret-key"), strD("0123456789abcdef")},
		{strD("0123456789abcdef"), strD("0123456789abcdef012345"), strD("x")},
		{strD("你好世界"), strD(""), nullD},
		{nullD, strD("key"), strD("iv")},
		{strD("abc"), nullD, strD("iv")},
	}
	for _, variant := range []int{0, 1, 2} {
		// 2-arg column + column, column + const key, const + const.
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), colArg(1)}, ecbCols, ecbRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), cStr("constkey", ftStr)}, ecbCols, ecbRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{cStr("pingcap", ftStr), cStr("123", ftStr)}, dummyCols, dummyRows)
		// 3-arg ECB (IV ignored with warning 1618; args[2] never evaluated).
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), colArg(1), colArg(2)}, ecbCols, ecbRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), cStr("constkey", ftStr), cNull(ftStr)}, ecbCols, ecbRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{cStr("pingcap", ftStr), cStr("123", ftStr), cStr("ignored", ftStr)}, dummyCols, dummyRows)
		// Flen with UnspecifiedLength (-1 -> 16) and non-string args wrapped with CAST AS CHAR
		// (TINYINT 4 -> 20, DOUBLE 22 -> -1, DECIMAL(10,2) 10 -> 13).
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), cStr("k", ftStr)}, colsOf(ftStrUnspec), [][]any{{strD("a")}, {nullD}})
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), cStr("k", ftStr)}, colsOf(ftInt), [][]any{{intD(12345)}, {nullD}})
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), cStr("k", ftStr)}, colsOf(ftTiny), [][]any{{intD(7)}, {nullD}})
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), cStr("k", ftStr)}, colsOf(ftDouble), [][]any{{[]any{types.KindFloat64, uint64(0x3ff8000000000000)}}, {nullD}})
		emitBuild("misc3b_aes_ecb", variant, ast.AesEncrypt, []any{colArg(0), cStr("k", ftStr)}, colsOf(ftDec), [][]any{{[]any{types.KindMysqlDecimal, "12.34"}}, {nullD}})
	}
	// Wrong arity (1 arg, 4 args).
	emitBuild("misc3b_aes_err", 0, ast.AesEncrypt, []any{cStr("a", ftStr)}, dummyCols, dummyRows)
	emitBuild("misc3b_aes_err", 0, ast.AesDecrypt, []any{cStr("a", ftStr)}, dummyCols, dummyRows)

	ecbDecCols := colsOf(ftBin, ftStr, ftStr)
	ecbDecRows := [][]any{
		{binD(mustAesECB("", "key", 16)), strD("key"), strD("iv")},
		{binD(mustAesECB("hello world", "my-secret-key", 16)), strD("my-secret-key"), strD("iv")},
		{binD(mustAesECB("0123456789abcdef", "0123456789abcdef012345", 16)), strD("0123456789abcdef012345"), nullD},
		{binD([]byte("corrupt-not-16")), strD("key"), strD("iv")},
		{binD(make([]byte, 16)), strD("wrong-key"), strD("iv")}, // invalid padding -> NULL
		{binD(nil), strD("key"), strD("iv")},                     // empty ciphertext -> NULL
		{nullD, strD("key"), strD("iv")},
		{binD(mustAesECB("a", "k", 16)), nullD, strD("iv")},
	}
	for _, variant := range []int{0, 1, 2} {
		emitBuild("misc3b_aes_ecb", variant, ast.AesDecrypt, []any{colArg(0), colArg(1)}, ecbDecCols, ecbDecRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesDecrypt, []any{colArg(0), cStr("key", ftStr)}, ecbDecCols, ecbDecRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesDecrypt, []any{colArg(0), colArg(1), colArg(2)}, ecbDecCols, ecbDecRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesDecrypt, []any{cBin(mustAesECB("pingcap", "123", 16)), cStr("123", ftStr)}, dummyCols, dummyRows)
		emitBuild("misc3b_aes_ecb", variant, ast.AesDecrypt, []any{cBin(mustAesECB("pingcap", "123", 16)), cStr("123", ftStr), cStr("iv", ftStr)}, dummyCols, dummyRows)
		// Post-cast Flen on non-string args[0] (TINYINT, DOUBLE).
		emitBuild("misc3b_aes_ecb", variant, ast.AesDecrypt, []any{colArg(0), cStr("k", ftStr)}, colsOf(ftTiny), [][]any{{intD(7)}, {nullD}})
		emitBuild("misc3b_aes_ecb", variant, ast.AesDecrypt, []any{colArg(0), cStr("k", ftStr)}, colsOf(ftDouble), [][]any{{[]any{types.KindFloat64, uint64(0x3ff8000000000000)}}, {nullD}})
	}
	emitClone(ast.AesEncrypt, []any{colArg(0), colArg(1)}, ecbCols, ecbRows)
	emitClone(ast.AesEncrypt, []any{colArg(0), colArg(1), colArg(2)}, ecbCols, ecbRows)
	emitClone(ast.AesDecrypt, []any{colArg(0), colArg(1)}, ecbDecCols, ecbDecRows)
	emitClone(ast.AesDecrypt, []any{colArg(0), colArg(1), colArg(2)}, ecbDecCols, ecbDecRows)

	// ---- 2. ENCODE & DECODE (misc3bbuild + misc3bclone) ----
	encCols := colsOf(ftStr, ftStr)
	encRows := [][]any{
		{strD(""), strD("")},
		{strD(""), strD("pass")},
		{strD("hello"), strD("pass")},
		{strD("hello"), strD("p a\ts s")},
		{strD("hello world 1234567890!@#"), strD("long-password-with\ttabs and spaces")},
		{strD("你好世界"), strD("密钥")},
		{nullD, strD("pass")},
		{strD("hello"), nullD},
	}
	decCols := colsOf(ftBin, ftStr)
	decRows := [][]any{
		{binD(mustEncode("", "")), strD("")},
		{binD(mustEncode("hello", "pass")), strD("pass")},
		{binD(mustEncode("hello", "pass")), strD("p a\ts s")},
		{binD(mustEncode("hello world 1234567890!@#", "long-password-with\ttabs and spaces")), strD("long-password-with\ttabs and spaces")},
		{binD(mustEncode("你好世界", "密钥")), strD("密钥")},
		{nullD, strD("pass")},
		{binD(mustEncode("hello", "pass")), nullD},
	}
	for _, variant := range []int{0, 1, 2} {
		emitBuild("misc3b_encode", variant, ast.Encode, []any{colArg(0), colArg(1)}, encCols, encRows)
		emitBuild("misc3b_encode", variant, ast.Encode, []any{colArg(0), cStr("pass", ftLatin)}, colsOf(ftLatin), [][]any{{strD("abc")}, {nullD}})
		emitBuild("misc3b_encode", variant, ast.Encode, []any{colArg(0), cStr("pass", ftStr)}, colsOf(ftTiny), [][]any{{intD(7)}, {nullD}})
		emitBuild("misc3b_encode", variant, ast.Encode, []any{colArg(0), cStr("pass", ftStr)}, colsOf(ftDouble), [][]any{{[]any{types.KindFloat64, uint64(0x3ff8000000000000)}}, {nullD}})
		emitBuild("misc3b_encode", variant, ast.Encode, []any{cStr("hello", ftStr), cStr("pass", ftStr)}, dummyCols, dummyRows)
		emitBuild("misc3b_encode", variant, ast.Encode, []any{cNull(ftStr), cStr("pass", ftStr)}, dummyCols, dummyRows)

		emitBuild("misc3b_decode", variant, ast.Decode, []any{colArg(0), colArg(1)}, decCols, decRows)
		emitBuild("misc3b_decode", variant, ast.Decode, []any{colArg(0), cStr("pass", ftStr)}, colsOf(ftTiny), [][]any{{intD(7)}, {nullD}})
		emitBuild("misc3b_decode", variant, ast.Decode, []any{colArg(0), cStr("pass", ftStr)}, colsOf(ftDouble), [][]any{{[]any{types.KindFloat64, uint64(0x3ff8000000000000)}}, {nullD}})
		emitBuild("misc3b_decode", variant, ast.Decode, []any{cBin(mustEncode("hello", "pass")), cStr("pass", ftStr)}, dummyCols, dummyRows)
		emitBuild("misc3b_decode", variant, ast.Decode, []any{cBin(mustEncode("hello", "pass")), cNull(ftStr)}, dummyCols, dummyRows)
	}
	emitBuild("misc3b_encode_err", 0, ast.Encode, []any{cStr("a", ftStr)}, dummyCols, dummyRows)
	emitBuild("misc3b_decode_err", 0, ast.Decode, []any{cStr("a", ftStr)}, dummyCols, dummyRows)
	emitClone(ast.Encode, []any{colArg(0), colArg(1)}, encCols, encRows)
	emitClone(ast.Decode, []any{colArg(0), colArg(1)}, decCols, decRows)

	// ---- 3. UNCOMPRESSED_LENGTH (misc3bbuild + misc3bclone) ----
	mysqlHello := mustHex("0B000000789CCB48CDC9C95728CF2FCA4901001A0B045D")
	goHello := mustHex("0B000000789CCA48CDC9C95728CF2FCA4901040000FFFF1A0B045D")
	emptyZlib := mustHex("00000000789C030000000001")
	maxU32Payload := append([]byte{0xff, 0xff, 0xff, 0xff}, 0x00)
	ulenCols := colsOf(ftBin)
	ulenRows := [][]any{
		{binD(mysqlHello)},
		{binD(goHello)},
		{binD(emptyZlib)},
		{binD(maxU32Payload)},
		{binD([]byte(""))},
		{binD([]byte("1"))},
		{binD([]byte("1234"))},
		{binD([]byte("12345"))},
		{nullD},
	}
	for _, variant := range []int{0, 1, 2} {
		emitBuild("misc3b_ulen", variant, ast.UncompressedLength, []any{colArg(0)}, ulenCols, ulenRows)
		emitBuild("misc3b_ulen", variant, ast.UncompressedLength, []any{cBin(mysqlHello)}, dummyCols, dummyRows)
		emitBuild("misc3b_ulen", variant, ast.UncompressedLength, []any{cStr("1234", ftStr)}, dummyCols, dummyRows)
		emitBuild("misc3b_ulen", variant, ast.UncompressedLength, []any{cStr("", ftStr)}, dummyCols, dummyRows)
		emitBuild("misc3b_ulen", variant, ast.UncompressedLength, []any{cNull(ftStr)}, dummyCols, dummyRows)
	}
	emitBuild("misc3b_ulen_err", 0, ast.UncompressedLength, []any{}, dummyCols, dummyRows)
	emitClone(ast.UncompressedLength, []any{colArg(0)}, ulenCols, ulenRows)

	// ---- 4. AES all 12 block_encryption_mode values + IV errors (misc3bprop) ----
	allModes := []struct {
		name    string
		kind    string
		keySize int
		ivReq   bool
	}{
		{"aes-128-ecb", "ecb", 16, false},
		{"aes-192-ecb", "ecb", 24, false},
		{"aes-256-ecb", "ecb", 32, false},
		{"AES-128-CBC", "cbc", 16, true},
		{"aes-192-cbc", "cbc", 24, true},
		{"aes-256-cbc", "cbc", 32, true},
		{"aes-128-ofb", "ofb", 16, true},
		{"aes-192-ofb", "ofb", 24, true},
		{"aes-256-ofb", "ofb", 32, true},
		{"aes-128-cfb", "cfb", 16, true},
		{"aes-192-cfb", "cfb", 24, true},
		{"aes-256-cfb", "cfb", 32, true},
	}
	ivCols := colsOf(ftStr, ftStr, ftStr)
	ivEncRows := [][]any{
		{strD(""), strD("k"), strD("0123456789abcdef")},
		{strD("hello world"), strD("secret-key-0123456789abcdef0123456789"), strD("0123456789abcdefEXTRA")},
		{strD("0123456789abcdef0123456789abcdef"), strD(""), strD("fedcba9876543210")},
		{nullD, strD("k"), strD("short")}, // NULL before short IV check -> NULL
		{strD("x"), nullD, strD("short")}, // NULL before short IV check -> NULL
		{strD("x"), strD("k"), nullD},
	}
	for _, m := range allModes {
		if !m.ivReq {
			emitProp("misc3b_aes_modes", 0, ast.AesEncrypt, []any{colArg(0), colArg(1)}, ecbCols, ecbRows, m.name, false, 0)
			emitProp("misc3b_aes_modes", 0, ast.AesEncrypt, []any{colArg(0), cStr("key", ftStr), colArg(2)}, ecbCols, ecbRows, m.name, false, 0)
			decR := [][]any{
				{binD(mustAesECB("", "key", m.keySize)), strD("key")},
				{binD(mustAesECB("hello world", "key", m.keySize)), strD("key")},
				{binD([]byte("bad")), strD("key")},
				{nullD, strD("key")},
			}
			emitProp("misc3b_aes_modes", 0, ast.AesDecrypt, []any{colArg(0), colArg(1)}, colsOf(ftBin, ftStr), decR, m.name, false, 0)
			continue
		}
		// IV modes: column key + const key for Encrypt & Decrypt.
		emitProp("misc3b_aes_iv", 0, ast.AesEncrypt, []any{colArg(0), colArg(1), colArg(2)}, ivCols, ivEncRows, m.name, false, 0)
		emitProp("misc3b_aes_iv", 1, ast.AesEncrypt, []any{colArg(0), cStr("const-key", ftStr), colArg(2)}, ivCols, ivEncRows, m.name, false, 0)
		emitProp("misc3b_aes_iv", 2, ast.AesEncrypt, []any{cStr("hello", ftStr), cStr("key", ftStr), cStr("0123456789abcdef", ftStr)}, dummyCols, dummyRows, m.name, false, 0)

		ivDecRows := [][]any{
			{binD(mustAesIV(m.kind, "", "k", "0123456789abcdef", m.keySize)), strD("k"), strD("0123456789abcdef")},
			{binD(mustAesIV(m.kind, "hello world", "secret-key-0123456789abcdef0123456789", "0123456789abcdefEXTRA", m.keySize)), strD("secret-key-0123456789abcdef0123456789"), strD("0123456789abcdefEXTRA")},
			{binD(mustAesIV(m.kind, "0123456789abcdef0123456789abcdef!", "multi-block-key", "fedcba9876543210", m.keySize)), strD("multi-block-key"), strD("fedcba9876543210")},
			{binD([]byte("bad-len")), strD("k"), strD("0123456789abcdef")},
			{nullD, strD("k"), strD("short")},
			{binD(mustAesIV(m.kind, "a", "k", "0123456789abcdef", m.keySize)), nullD, strD("short")},
			{binD(mustAesIV(m.kind, "a", "k", "0123456789abcdef", m.keySize)), strD("k"), nullD},
		}
		emitProp("misc3b_aes_iv", 0, ast.AesDecrypt, []any{colArg(0), colArg(1), colArg(2)}, colsOf(ftBin, ftStr, ftStr), ivDecRows, m.name, false, 0)
		emitProp("misc3b_aes_iv", 1, ast.AesDecrypt, []any{colArg(0), cStr("k", ftStr), colArg(2)}, colsOf(ftBin, ftStr, ftStr), ivDecRows, m.name, false, 0)
		emitProp("misc3b_aes_iv", 2, ast.AesDecrypt, []any{cBin(mustAesIV(m.kind, "hello", "key", "0123456789abcdef", m.keySize)), cStr("key", ftStr), cStr("0123456789abcdef", ftStr)}, dummyCols, dummyRows, m.name, false, 0)
	}
	// Unsupported mode, missing IV, short IV error paths.
	emitProp("misc3b_aes_err", 0, ast.AesEncrypt, []any{colArg(0), colArg(1)}, ecbCols, ecbRows, "aes-999-ecb", false, 0)
	emitProp("misc3b_aes_err", 0, ast.AesDecrypt, []any{colArg(0), colArg(1)}, ecbCols, ecbRows, "aes-999-ecb", false, 0)
	emitProp("misc3b_aes_err", 0, ast.AesEncrypt, []any{colArg(0), colArg(1)}, ecbCols, ecbRows, "aes-128-cbc", false, 0)
	emitProp("misc3b_aes_err", 0, ast.AesDecrypt, []any{colArg(0), colArg(1)}, ecbCols, ecbRows, "aes-128-cbc", false, 0)
	shortIvRows := [][]any{{strD("hello"), strD("key"), strD("too-short")}}
	emitProp("misc3b_aes_err", 0, ast.AesEncrypt, []any{colArg(0), colArg(1), colArg(2)}, ivCols, shortIvRows, "aes-128-cbc", false, 0)
	emitProp("misc3b_aes_err", 0, ast.AesDecrypt, []any{colArg(0), colArg(1), colArg(2)}, ivCols, shortIvRows, "aes-128-cbc", false, 0)

	// ---- 5. COMPRESS (misc3bprop, R87 invariants) ----
	compRows := [][]any{
		{strD("")},
		{strD("hello world")},
		{strD("aa]")}, // Adler-32 ends with 0x20 (' ') -> appends '.'
		{strD(string([]byte{0x1f}))},
		{strD("你好世界")},
		{strD(string(bytes.Repeat([]byte("abcd1234"), 200)))}, // > 1024 bytes (allocByteSlice non-pooled branch)
		{nullD},
	}
	for _, variant := range []int{0, 1} {
		emitProp("misc3b_compress", variant, ast.Compress, []any{colArg(0)}, colsOf(ftStr), compRows, "", false, 0)
		emitProp("misc3b_compress", variant, ast.Compress, []any{colArg(0)}, colsOf(ftStrUnspec), [][]any{{strD("a")}, {nullD}}, "", false, 0)
		emitProp("misc3b_compress", variant, ast.Compress, []any{colArg(0)}, colsOf(ftStrHuge), [][]any{{strD("b")}, {nullD}}, "", false, 0)
		emitProp("misc3b_compress", variant, ast.Compress, []any{colArg(0)}, colsOf(ftTiny), [][]any{{intD(7)}, {nullD}}, "", false, 0)
		emitProp("misc3b_compress", variant, ast.Compress, []any{colArg(0)}, colsOf(ftDouble), [][]any{{[]any{types.KindFloat64, uint64(0x3ff8000000000000)}}, {nullD}}, "", false, 0)
		emitProp("misc3b_compress", variant, ast.Compress, []any{colArg(0)}, colsOf(ftDec), [][]any{{[]any{types.KindMysqlDecimal, "12.34"}}, {nullD}}, "", false, 0)
	}
	// Constant folding on "" and NULL (identical across all zlib encoders).
	emitProp("misc3b_compress", 2, ast.Compress, []any{cStr("", ftStr)}, dummyCols, dummyRows, "", false, 0)
	emitProp("misc3b_compress", 2, ast.Compress, []any{cNull(ftStr)}, dummyCols, dummyRows, "", false, 0)
	emitProp("misc3b_compress_err", 0, ast.Compress, []any{}, dummyCols, dummyRows, "", false, 0)

	// ---- 6. UNCOMPRESS with and without OptPropSessionVars + MemTracker (misc3bprop) ----
	spaceDot := makeZlibPayload(3, []byte("aa]"), true)
	oversized := makeZlibPayload(2, []byte("hello world"), false) // declared 2 < actual 11 -> errZlibZBuf (1258)
	generous := makeZlibPayload(100, []byte("hello world"), false)
	badChecksum := append([]byte(nil), mysqlHello...)
	badChecksum[len(badChecksum)-1] ^= 0x01
	truncTrailer := mustHex("23000000789CCB48CDC9C95728CF2FCA4951C8C0CE0600EF") // missing last 3 bytes of Adler-32 trailer
	truncMid := truncTrailer[:10]                                              // first 10 bytes (mid-DEFLATE truncation)
	uncompRows := [][]any{
		{binD(mysqlHello)},
		{binD(goHello)},
		{binD(spaceDot)},
		{binD(emptyZlib)},
		{binD(generous)},
		{binD(oversized)},
		{binD(badChecksum)},
		{binD(truncTrailer)},
		{binD(truncMid)},
		{binD([]byte(""))},
		{binD([]byte("1"))},
		{binD([]byte("1234"))},
		{binD([]byte("12345"))},
		{nullD},
	}
	for _, withProps := range []bool{false, true} {
		memLimit := int64(0)
		if withProps {
			memLimit = -1 // unlimited tracker to exercise getMemTracker + Consume/release
		}
		for _, variant := range []int{0, 1, 2} {
			emitProp("misc3b_uncompress", variant, ast.Uncompress, []any{colArg(0)}, colsOf(ftBin), uncompRows, "", withProps, memLimit)
		}
		emitProp("misc3b_uncompress", 2, ast.Uncompress, []any{cBin(mysqlHello)}, dummyCols, dummyRows, "", withProps, memLimit)
		emitProp("misc3b_uncompress", 2, ast.Uncompress, []any{cBin(oversized)}, dummyCols, dummyRows, "", withProps, memLimit)
		emitProp("misc3b_uncompress", 2, ast.Uncompress, []any{cStr("1234", ftStr)}, dummyCols, dummyRows, "", withProps, memLimit)
		emitProp("misc3b_uncompress", 2, ast.Uncompress, []any{cStr("", ftStr)}, dummyCols, dummyRows, "", withProps, memLimit)
		emitProp("misc3b_uncompress", 2, ast.Uncompress, []any{cNull(ftStr)}, dummyCols, dummyRows, "", withProps, memLimit)
	}
	// SessionVars present but MemTracker == nil.
	emitProp("misc3b_uncompress", 0, ast.Uncompress, []any{colArg(0)}, colsOf(ftBin), uncompRows, "", true, 0)
	emitProp("misc3b_uncompress_err", 0, ast.Uncompress, []any{}, dummyCols, dummyRows, "", false, 0)
}

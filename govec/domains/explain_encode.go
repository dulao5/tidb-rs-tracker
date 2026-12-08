package domains

// Records of domain "explain" for the encoded plan of the slow log and the statements summary
// (tidb-rs spec D14.2 §5, part "plan encoding"). They come after every other explain record,
// so the earlier records do not change.
//   - "plan_encode": [ddls, sql, opts(, stats)] -> optimizes the statement as the
//     "plan_digest" op does, then EncodeFlatPlan(FlattenPhysicalPlan(p, false)) (the
//     executor's getEncodedPlan path): {"enc": the encoded plan, "text": its uncompressed
//     text, "dec": plancodec.DecodePlan(enc)}, or {"err", "code"}. With stats (the "analyze"
//     records' runtime stats, applied to FlattenPhysicalPlan(p, true) as there) the statement
//     context has a runtime stats collector and memory / disk trackers, so every node carries
//     the runtime columns (getRuntimeInfoStr).
//   - "plan_encode_execute": the same arguments without stats; the plan is wrapped in an
//     Execute (FlatPhysicalPlan.InExecute): the encoded plan is "".
//   - "snappy": [kind, n, hexData] -> snappy.Encode(nil, input) of golang/snappy v1.0.0 (the
//     module TiDB v8.5.8 links; amd64 and arm64 run its assembly encoder):
//     {"len", "sha256" of the encoded bytes, "hex" when at most 8192 bytes, "max":
//     MaxEncodedLen(n)}, and for the module's golden input "golden": whether the output
//     equals testdata/Isaac.Newton-Opticks.txt.rawsnappy. The input of kind
//     "hex" is hexData; "hex_rep" repeats hexData to n bytes; "rep" is byte(i%10)+'a';
//     "zero" is n zero bytes; "lcg" is x = x*1103515245+12345 (uint32, x0 = 1),
//     byte(x>>16) per byte (incompressible).
//   - "snappy_decode": [hex] -> snappy.Decode(nil, input): {"hex"} or {"err"} (the inputs of
//     golang/snappy's TestDecode and the encodings of the "snappy" records).

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/golang/snappy"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/planner"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/execdetails"
	"github.com/pingcap/tidb/pkg/util/memory"
	"github.com/pingcap/tidb/pkg/util/plancodec"
)

// The golden input of golang/snappy v1.0.0 (testdata/, BSD license in testdata/snappy/LICENSE)
// and its expected encoding (TestEncodeGoldenInput).
//
//go:embed testdata/snappy/Isaac.Newton-Opticks.txt
var snappyGoldenInput []byte

//go:embed testdata/snappy/Isaac.Newton-Opticks.txt.rawsnappy
var snappyGoldenOutput []byte

// explainEncodeCoverage: the ops of the plan encoding records (merged into explainCoverage).
var explainEncodeCoverage = map[string]vec.Coverage{
	"plan_encode": {Min: 100, GoFuncs: []string{
		"EncodeFlatPlan",
		"encodeFlatPlanTree",
		"pkg/util/plancodec/codec.go:EncodePlanNode",
		"pkg/util/plancodec/codec.go:escapeString",
		"pkg/util/plancodec/codec.go:encodeID",
		"pkg/util/plancodec/codec.go:EncodeTaskType",
		"pkg/util/plancodec/codec.go:Compress",
		"pkg/util/plancodec/codec.go:DecodePlan",
		"pkg/util/plancodec/codec.go:planDecoder.decode",
		"pkg/util/plancodec/codec.go:planDecoder.buildPlanTree",
		"pkg/util/plancodec/codec.go:planDecoder.addPlanHeader",
		"pkg/util/plancodec/codec.go:planDecoder.initPlanTreeIndents",
		"pkg/util/plancodec/codec.go:planDecoder.findParentIndex",
		"pkg/util/plancodec/codec.go:planDecoder.fillIndent",
		"pkg/util/plancodec/codec.go:planDecoder.alignFields",
		"pkg/util/plancodec/codec.go:planDecoder.getMaxFieldLength",
		"pkg/util/plancodec/codec.go:planDecoder.getPlanFieldLen",
		"pkg/util/plancodec/codec.go:decodePlanInfo",
		"pkg/util/plancodec/codec.go:decodeTaskType",
		"pkg/util/plancodec/codec.go:decompress",
	}},
	"plan_encode_execute": {Min: 5, GoFuncs: []string{"EncodeFlatPlan"}},
	"snappy":              {Min: 50},
	"snappy_decode":       {Min: 20},
}

// exExecPlanEncode: the "plan_encode" op, and the "plan_encode_execute" op when wrapExecute
// (see the file comment).
func exExecPlanEncode(p []json.RawMessage, wrapExecute bool) (any, error) {
	return exExecFlatPlan(p, wrapExecute, exEncodeFlat)
}

// exExecFlatPlan optimizes the statement of a "plan_encode" / "binary_plan" record (see the
// file comment), sets the statement context's runtime stats when the record has them, and
// returns out(flat) of the flattened plan (wrapped in an Execute when wrapExecute).
func exExecFlatPlan(p []json.RawMessage, wrapExecute bool, out func(sctx base.PlanContext, flat *core.FlatPhysicalPlan) (any, error)) (any, error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)

	ddls := arg[[]string](p, 0)
	sql := arg[string](p, 1)
	opts := arg[exPlanOpts](p, 2)

	is, err := rbISWith(ddls, opts.TiFlash)
	if err != nil {
		return sbErr(err), nil
	}
	sctx, restore := fbSession()
	defer restore()
	restoreTF, err := tfApply(sctx, opts.tfOpts)
	if err != nil {
		return nil, err
	}
	defer restoreTF()
	vars := sctx.GetSessionVars()
	if opts.Join != nil {
		prevMulti, prevIMJ := vars.EnableINLJoinInnerMultiPattern, vars.EnableIndexMergeJoin
		vars.EnableINLJoinInnerMultiPattern = opts.Join.InlMulti
		vars.EnableIndexMergeJoin = opts.Join.IndexMergeJoin
		defer func() {
			vars.EnableINLJoinInnerMultiPattern, vars.EnableIndexMergeJoin = prevMulti, prevIMJ
		}()
	}

	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return sbErr(err), nil
	}
	sc := vars.StmtCtx
	prevInExplain, prevFmt := sc.InExplainStmt, sc.ExplainFormat
	prevIgnoreSuffix, prevVerbose := sc.IgnoreExplainIDSuffix, sc.InVerboseExplain
	prevColl, prevMem, prevDisk := sc.RuntimeStatsColl, sc.MemTracker, sc.DiskTracker
	defer func() {
		sc.InExplainStmt, sc.ExplainFormat = prevInExplain, prevFmt
		sc.IgnoreExplainIDSuffix, sc.InVerboseExplain = prevIgnoreSuffix, prevVerbose
		sc.RuntimeStatsColl, sc.MemTracker, sc.DiskTracker = prevColl, prevMem, prevDisk
	}()
	if explainStmt, ok := stmt.(*ast.ExplainStmt); ok {
		// As ResetContextOfStmt (no EXPLAIN ANALYZE records).
		sc.InExplainStmt = true
		sc.ExplainFormat = explainStmt.Format
		fmtLower := strings.ToLower(explainStmt.Format)
		sc.IgnoreExplainIDSuffix = fmtLower == types.ExplainFormatBrief
		sc.InVerboseExplain = fmtLower == types.ExplainFormatVerbose
	}

	nodeW := resolve.NewNodeW(stmt)
	ret := &core.PreprocessorReturn{InfoSchema: is}
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(ret)); err != nil {
		return sbErr(err), nil
	}
	plan, _, err := planner.Optimize(context.Background(), sctx, nodeW, is)
	if err != nil {
		return sbErr(err), nil
	}
	if len(p) > 3 {
		stats := arg[[]exOpStats](p, 3)
		sc.RuntimeStatsColl = execdetails.NewRuntimeStatsColl(nil)
		sc.MemTracker = memory.NewTracker(memory.LabelForSQLText, -1)
		sc.DiskTracker = memory.NewTracker(memory.LabelForSQLText, -1)
		exApplyStats(core.FlattenPhysicalPlan(plan, true), stats, sc.RuntimeStatsColl, sc.MemTracker, sc.DiskTracker)
	} else {
		// No runtime stats collector: no runtime columns.
		sc.RuntimeStatsColl = nil
	}
	var flat *core.FlatPhysicalPlan
	if wrapExecute {
		flat = core.FlattenPhysicalPlan(&core.Execute{Plan: plan}, false)
	} else {
		flat = core.FlattenPhysicalPlan(plan, false)
	}
	return out(sctx.GetPlanCtx(), flat)
}

// exEncodeFlat: the output of a "plan_encode" record.
func exEncodeFlat(_ base.PlanContext, flat *core.FlatPhysicalPlan) (any, error) {
	enc := core.EncodeFlatPlan(flat)
	out := map[string]any{"enc": enc}
	if enc != "" {
		raw, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return nil, err
		}
		text, err := snappy.Decode(nil, raw)
		if err != nil {
			return nil, err
		}
		out["text"] = vec.GoString(string(text))
	}
	dec, err := plancodec.DecodePlan(enc)
	if err != nil {
		return nil, err
	}
	out["dec"] = vec.GoString(dec)
	return out, nil
}

// snappyInput builds the input of a "snappy" record (see the file comment).
func snappyInput(kind string, n int, data []byte) []byte {
	switch kind {
	case "hex":
		return data
	case "hex_rep":
		out := make([]byte, 0, n)
		for len(out) < n {
			out = append(out, data[:min(len(data), n-len(out))]...)
		}
		return out
	case "rep":
		out := make([]byte, n)
		for i := range out {
			out[i] = byte(i%10) + 'a'
		}
		return out
	case "zero":
		return make([]byte, n)
	case "lcg":
		out := make([]byte, n)
		x := uint32(1)
		for i := range out {
			x = x*1103515245 + 12345
			out[i] = byte(x >> 16)
		}
		return out
	}
	panic("snappy: unknown input kind " + kind)
}

// exExecSnappy: the "snappy" op.
func exExecSnappy(p []json.RawMessage) (any, error) {
	kind := arg[string](p, 0)
	n := arg[int](p, 1)
	data, err := hex.DecodeString(arg[string](p, 2))
	if err != nil {
		return nil, err
	}
	in := snappyInput(kind, n, data)
	enc := snappy.Encode(nil, in)
	sum := sha256.Sum256(enc)
	out := map[string]any{
		"len":    len(enc),
		"sha256": hex.EncodeToString(sum[:]),
		"max":    snappy.MaxEncodedLen(len(in)),
	}
	if len(enc) <= 8192 {
		out["hex"] = hex.EncodeToString(enc)
	}
	if bytes.Equal(in, snappyGoldenInput) {
		out["golden"] = bytes.Equal(enc, snappyGoldenOutput)
	}
	return out, nil
}

// exExecSnappyDecode: the "snappy_decode" op.
func exExecSnappyDecode(p []json.RawMessage) (any, error) {
	in, err := hex.DecodeString(arg[string](p, 0))
	if err != nil {
		return nil, err
	}
	dec, err := snappy.Decode(nil, in)
	if err != nil {
		return map[string]any{"err": err.Error()}, nil
	}
	return map[string]any{"hex": hex.EncodeToString(dec)}, nil
}

// explainEncodeGenerate appends the plan encoding records. baseQueries and joinQueries are
// the SELECTs of the "plan" records, analyzeQueries those of the "analyze" records; genStats
// draws runtime stats as for the "analyze" records.
func explainEncodeGenerate(g *vec.Gen, baseQueries, joinQueries, analyzeQueries []string, genStats func() []exOpStats) {
	defJoin := &exJoinVars{InlMulti: true}
	imJoin := &exJoinVars{InlMulti: true, IndexMergeJoin: true}
	g.Add("sys/plan_encode", "tables", exDDLs)
	for _, q := range baseQueries {
		g.Add("sys/plan_encode", "plan_encode", exDDLs, q, exPlanOpts{})
	}
	for _, q := range joinQueries {
		g.Add("sys/plan_encode", "plan_encode", exDDLs, q, exPlanOpts{Join: defJoin})
	}
	for _, q := range joinQueries[15:23] {
		g.Add("sys/plan_encode", "plan_encode", exDDLs, q, exPlanOpts{Join: imJoin})
	}
	// EXPLAIN: the flattened Explain operator (not a physical plan: its estimated rows come
	// from its stats info).
	for _, q := range baseQueries[:6] {
		g.Add("sys/plan_encode", "plan_encode", exDDLs, "EXPLAIN "+q, exPlanOpts{})
		g.Add("sys/plan_encode", "plan_encode", exDDLs, "EXPLAIN FORMAT = 'brief' "+q, exPlanOpts{})
	}
	// The runtime columns: the statement context's runtime stats and trackers.
	for _, q := range analyzeQueries {
		g.Add("sys/plan_encode", "plan_encode", exDDLs, q, exPlanOpts{}, genStats())
		g.Add("sys/plan_encode", "plan_encode", exDDLs, q, exPlanOpts{}, []exOpStats{})
	}
	for _, q := range joinQueries[:12] {
		g.Add("sys/plan_encode", "plan_encode", exDDLs, q, exPlanOpts{Join: defJoin}, genStats())
	}
	// The plan of an EXECUTE: not encoded (InExecute).
	for _, q := range []string{
		"SELECT a, b FROM t WHERE id = 7",
		"SELECT * FROM t WHERE id IN (1, 2, 3)",
		"SELECT c FROM sbtest1 WHERE id BETWEEN 1 AND 100",
		"SELECT k FROM sbtest1 WHERE k BETWEEN 10 AND 50",
		"SELECT c FROM sbtest1 WHERE k = 5 ORDER BY id LIMIT 2, 3",
		"SELECT 1, 2 + 3",
	} {
		g.Add("sys/plan_encode_execute", "plan_encode_execute", exDDLs, q, exPlanOpts{})
	}

	// Snappy: the golden input, edge sizes (the literal tags at 60 / 256 bytes, the smallest
	// block encodeBlock takes (17 bytes), the 64 KiB block size), and incompressible input.
	g.Add("sys/snappy", "snappy", "hex", len(snappyGoldenInput), hex.EncodeToString(snappyGoldenInput))
	g.Add("sys/snappy", "snappy", "hex_rep", 100000, hex.EncodeToString(snappyGoldenInput))
	g.Add("sys/snappy", "snappy", "hex_rep", 65536, hex.EncodeToString(snappyGoldenInput))
	sizes := []int{0, 1, 2, 3, 4, 15, 16, 17, 18, 32, 59, 60, 61, 62, 63, 64, 65, 67, 68, 69, 100,
		255, 256, 257, 1000, 2047, 2048, 2049, 4096, 65535, 65536, 65537, 65552, 65553, 131072, 131073, 200000}
	for _, kind := range []string{"rep", "zero", "lcg"} {
		for _, n := range sizes {
			g.Add("sys/snappy", "snappy", kind, n, "")
		}
	}
	for _, s := range []string{"a", "ab", "abc", "abcd", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "SELECT * FROM t WHERE a = 1",
		"0\t6_5\t0\t1\tfuncs:count(Column#6)->Column#4\n1\t31_6\t0\t3.50\tdata:HashAgg_6\n"} {
		g.Add("sys/snappy", "snappy", "hex", len(s), hex.EncodeToString([]byte(s)))
	}
	// Decode: golang/snappy's TestDecode inputs, then encodings of the inputs above.
	lit40 := strings.Repeat("0123456789", 4)
	for _, s := range []string{
		"\x00",
		"\x03" + "\x08\xff\xff\xff",
		"\x02" + "\x08\xff\xff\xff",
		"\x03" + "\x08\xff\xff",
		"\x28" + "\x9c" + lit40,
		"\x01" + "\xf0",
		"\x03" + "\xf0\x02\xff\xff\xff",
		"\x01" + "\xf4\x00",
		"\x03" + "\xf4\x02\x00\xff\xff\xff",
		"\x01" + "\xf8\x00\x00",
		"\x03" + "\xf8\x02\x00\x00\xff\xff\xff",
		"\x01" + "\xfc\x00\x00\x00",
		"\x01" + "\xfc\x02\x00\x00\x00\xff\xff\xff",
		"\x04" + "\xfc\x02\x00\x00\x00\xff",
		"\x03" + "\xfc\x02\x00\x00\x00\xff\xff\xff",
		"\x04" + "\x01",
		"\x04" + "\x02\x00",
		"\x04" + "\x03\x00\x00\x00",
		"\x04" + "\x0cabcd",
		"\x0d" + "\x0cabcd" + "\x15\x04",
		"\x08" + "\x0cabcd" + "\x01\x04",
		"\x08" + "\x0cabcd" + "\x01\x02",
		"\x08" + "\x0cabcd" + "\x01\x01",
		"\x08" + "\x0cabcd" + "\x01\x00",
		"\x09" + "\x0cabcd" + "\x01\x04",
		"\x08" + "\x0cabcd" + "\x01\x05",
		"\x06" + "\x0cabcd" + "\x06\x03\x00",
		"\x06" + "\x0cabcd" + "\x07\x03\x00\x00\x00",
		"",
		"\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff",
		"\x80\x80\x80\x80\x10",
	} {
		g.Add("sys/snappy_decode", "snappy_decode", hex.EncodeToString([]byte(s)))
	}
	for _, kind := range []string{"rep", "lcg"} {
		for _, n := range []int{1, 17, 61, 300, 5000} {
			g.Add("sys/snappy_decode", "snappy_decode", hex.EncodeToString(snappy.Encode(nil, snappyInput(kind, n, nil))))
		}
	}
	g.Add("sys/snappy_decode", "snappy_decode", hex.EncodeToString(snappyGoldenOutput))
}

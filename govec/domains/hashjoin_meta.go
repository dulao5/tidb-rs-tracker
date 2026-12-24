package domains

// Domain "hashjoin_meta": Hash Join v2 row-table metadata (pkg/executor/join/join_table_meta.go,
// block D12.6 Slice S1).
//
// Op "meta": calls newTableMeta (via join.GovecNewTableMeta) and records every field of
// joinTableMeta plus isReadNullMapThreadSafe(0..35).
//
// Args: [build_key_index, build_types, build_key_types, probe_key_types,
//        other_cond_cols, output_cols, need_used_flag]
//   - build_types / build_key_types / probe_key_types: chunk type specs ([tp, flag, collate, flen]);
//   - output_cols: null for Go nil (save all build columns), [] for empty (0 output columns),
//     or a list of build column indices.

import (
	"encoding/json"
	"math/rand/v2"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/executor/join"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/collate"
)

const hashjoinMetaSeed = 202612231
const joinTableMetaFile = "pkg/executor/join/join_table_meta.go"

func init() {
	vec.Register(&vec.Domain{
		Name:     "hashjoin_meta",
		Seed:     hashjoinMetaSeed,
		Files:    []string{joinTableMetaFile},
		Coverage: hashjoinMetaCoverage,
		Exempt:   hashjoinMetaExempt(),
		Gzip:     true,
		Generate: hashjoinMetaGenerate,
		Exec:     hashjoinMetaExec,
	})
}

var hashjoinMetaCoverage = map[string]vec.Coverage{
	"meta": {
		Min: 80,
		GoFuncs: []string{
			joinTableMetaFile + ":newTableMeta",
			joinTableMetaFile + ":getKeyProp",
			joinTableMetaFile + ":joinTableMeta.isReadNullMapThreadSafe",
		},
	},
}

func hashjoinMetaExempt() map[string]string {
	rowAccessor := "row-byte accessor exercised by hashjoin_rowtable and unit tests"
	usedBitmap := "probe-phase atomic used-flag bitmap: Rust replaces Go in-band null_map bit with independent per-segment AtomicU64 bitmap (verified by join_row_table/outer_join_probe unit and live E2E tests)"
	return map[string]string{
		joinTableMetaFile + ":joinTableMeta.advanceToRowData":         rowAccessor,
		joinTableMetaFile + ":joinTableMeta.getKeyBytes":              rowAccessor,
		joinTableMetaFile + ":joinTableMeta.getSerializedKeyLength":   rowAccessor,
		joinTableMetaFile + ":joinTableMeta.isColumnNull":             rowAccessor,
		joinTableMetaFile + ":joinTableMeta.isColumnNullThreadSafe":   rowAccessor,
		joinTableMetaFile + ":joinTableMeta.setUsedFlag":              usedBitmap,
		joinTableMetaFile + ":joinTableMeta.isCurrentRowUsed":         usedBitmap,
	}
}

func hjTypeSpec(tp byte, flag uint, coll string, flen int) chunkTypeSpec {
	return chunkTypeSpec{Tp: tp, Flag: flag, Collate: coll, Flen: flen}
}

func hashjoinMetaArgs(
	keyIdx []int,
	buildTps, buildKeyTps, probeKeyTps []chunkTypeSpec,
	otherCols []int,
	outputCols []int,
	needUsed bool,
) []any {
	var outArg any
	if outputCols != nil {
		outArg = outputCols
	}
	if otherCols == nil {
		otherCols = []int{}
	}
	return []any{keyIdx, buildTps, buildKeyTps, probeKeyTps, otherCols, outArg, needUsed}
}

func hashjoinMetaGenerate(g *vec.Gen, r *rand.Rand) {
	tiny := hjTypeSpec(mysql.TypeTiny, 0, "binary", 4)
	intT := hjTypeSpec(mysql.TypeLonglong, 0, "binary", 20)
	uintT := hjTypeSpec(mysql.TypeLonglong, mysql.UnsignedFlag, "binary", 20)
	nnInt := hjTypeSpec(mysql.TypeLonglong, mysql.NotNullFlag, "binary", 20)
	yearT := hjTypeSpec(mysql.TypeYear, 0, "binary", 4)
	durT := hjTypeSpec(mysql.TypeDuration, 0, "binary", 10)
	enumStr := hjTypeSpec(mysql.TypeEnum, 0, "utf8mb4_bin", 10)
	enumInt := hjTypeSpec(mysql.TypeEnum, mysql.EnumSetAsIntFlag, "utf8mb4_bin", 10)
	setT := hjTypeSpec(mysql.TypeSet, 0, "utf8mb4_bin", 10)
	bitT := hjTypeSpec(mysql.TypeBit, 0, "binary", 8)
	jsonT := hjTypeSpec(mysql.TypeJSON, 0, "binary", -1)
	fltT := hjTypeSpec(mysql.TypeFloat, 0, "binary", 12)
	dblT := hjTypeSpec(mysql.TypeDouble, 0, "binary", 22)
	strBin := hjTypeSpec(mysql.TypeVarString, 0, "utf8mb4_bin", 64)
	strCI := hjTypeSpec(mysql.TypeVarString, 0, "utf8mb4_general_ci", 64)
	str0900 := hjTypeSpec(mysql.TypeVarString, 0, "utf8mb4_0900_ai_ci", 64)
	blobT := hjTypeSpec(mysql.TypeBlob, 0, "binary", 64)
	dtT := hjTypeSpec(mysql.TypeDatetime, 0, "binary", 19)
	tsT := hjTypeSpec(mysql.TypeTimestamp, 0, "binary", 19)
	dateT := hjTypeSpec(mysql.TypeDate, 0, "binary", 10)
	decT := hjTypeSpec(mysql.TypeNewDecimal, 0, "binary", 10)

	add := func(src string, keyIdx []int, buildTps, buildKeyTps, probeKeyTps []chunkTypeSpec, otherCols, outCols []int, needUsed bool) {
		g.Add(src, "meta", hashjoinMetaArgs(keyIdx, buildTps, buildKeyTps, probeKeyTps, otherCols, outCols, needUsed)...)
	}

	// 1. KeyMode & key property edge cases across all MySQL key types.
	singleTypes := []chunkTypeSpec{
		tiny, intT, uintT, nnInt, yearT, durT, enumStr, enumInt, setT, bitT,
		jsonT, fltT, dblT, strBin, strCI, str0900, blobT, dtT, tsT, dateT, decT,
	}
	for _, t := range singleTypes {
		add("edge-single-nil-out", []int{0}, []chunkTypeSpec{t}, []chunkTypeSpec{t}, []chunkTypeSpec{t}, nil, nil, false)
		add("edge-single-empty-out", []int{0}, []chunkTypeSpec{t}, []chunkTypeSpec{t}, []chunkTypeSpec{t}, nil, []int{}, true)
	}

	// 2. Signed/unsigned mismatch (NeedSignFlag) + KeepVarColumnLength -> Normal downgrade.
	add("edge-need-sign-i-u", []int{0}, []chunkTypeSpec{intT}, []chunkTypeSpec{intT}, []chunkTypeSpec{uintT}, nil, nil, false)
	add("edge-need-sign-u-i", []int{0}, []chunkTypeSpec{uintT}, []chunkTypeSpec{uintT}, []chunkTypeSpec{intT}, nil, []int{}, true)
	add("edge-need-sign-year-int", []int{0}, []chunkTypeSpec{yearT}, []chunkTypeSpec{yearT}, []chunkTypeSpec{intT}, nil, nil, false)
	add("edge-need-sign-dur-uint", []int{0}, []chunkTypeSpec{durT}, []chunkTypeSpec{durT}, []chunkTypeSpec{uintT}, nil, nil, false)
	add("edge-need-sign-bit-int", []int{0}, []chunkTypeSpec{bitT}, []chunkTypeSpec{bitT}, []chunkTypeSpec{intT}, nil, nil, false)
	add("edge-downgrade-single-var", []int{0, 1}, []chunkTypeSpec{intT, blobT}, []chunkTypeSpec{intT, blobT}, []chunkTypeSpec{uintT, blobT}, nil, []int{}, false)
	add("edge-inlined-var-keep", []int{0, 1}, []chunkTypeSpec{intT, blobT}, []chunkTypeSpec{intT, blobT}, []chunkTypeSpec{intT, blobT}, nil, []int{}, false)
	add("edge-multi-var-keep", []int{0, 1}, []chunkTypeSpec{strCI, decT}, []chunkTypeSpec{strCI, decT}, []chunkTypeSpec{strCI, decT}, nil, nil, false)
	add("edge-4-var-keep", []int{0, 1, 2, 3}, []chunkTypeSpec{setT, jsonT, decT, enumStr}, []chunkTypeSpec{setT, jsonT, decT, enumStr}, []chunkTypeSpec{setT, jsonT, decT, enumStr}, nil, []int{}, true)
	add("edge-enumint-enumstr", []int{0, 1}, []chunkTypeSpec{enumInt, enumStr}, []chunkTypeSpec{enumInt, enumStr}, []chunkTypeSpec{enumInt, enumStr}, nil, []int{}, false)
	add("edge-set-enumint", []int{0, 1}, []chunkTypeSpec{setT, enumInt}, []chunkTypeSpec{setT, enumInt}, []chunkTypeSpec{setT, enumInt}, nil, []int{}, false)

	// 3. Duplicate build key indices (forces !isJoinKeysInlined).
	add("edge-dup-int-key", []int{0, 0}, []chunkTypeSpec{intT, strBin}, []chunkTypeSpec{intT, intT}, []chunkTypeSpec{intT, intT}, nil, []int{1}, false)
	add("edge-dup-blob-key", []int{1, 1}, []chunkTypeSpec{intT, blobT}, []chunkTypeSpec{blobT, blobT}, []chunkTypeSpec{blobT, blobT}, nil, []int{0}, true)

	// 4. Column ordering with inlined keys + other_condition + output_columns (nil vs [] vs subset).
	fiveCols := []chunkTypeSpec{strCI, strBin, dtT, decT, intT}
	add("edge-order-inlined-other-out", []int{4}, fiveCols, []chunkTypeSpec{intT}, []chunkTypeSpec{intT}, []int{2, 0}, []int{0, 1, 2, 3, 4}, false)
	add("edge-order-noninlined-other-out", []int{0}, fiveCols, []chunkTypeSpec{strCI}, []chunkTypeSpec{strCI}, []int{3, 2}, []int{0, 1, 2, 3}, false)
	add("edge-order-noninlined-other-empty", []int{0}, fiveCols, []chunkTypeSpec{strCI}, []chunkTypeSpec{strCI}, []int{3, 2}, []int{}, true)
	add("edge-order-reordered-out", []int{0}, fiveCols, []chunkTypeSpec{strCI}, []chunkTypeSpec{strCI}, nil, []int{4, 1, 0, 2, 3}, false)
	add("edge-order-nil-out", []int{0}, fiveCols, []chunkTypeSpec{strCI}, []chunkTypeSpec{strCI}, nil, nil, false)

	// 5. Null map byte boundaries (7, 8, 9, 31, 32, 33 columns with needUsedFlag false/true).
	for _, n := range []int{7, 8, 9, 31, 32, 33} {
		cols := make([]chunkTypeSpec, n)
		for i := range cols {
			cols[i] = intT
		}
		add("edge-nullmap-boundary", []int{0}, cols, []chunkTypeSpec{intT}, []chunkTypeSpec{intT}, nil, nil, false)
		add("edge-nullmap-boundary-used", []int{0}, cols, []chunkTypeSpec{intT}, []chunkTypeSpec{intT}, nil, nil, true)
	}

	// 6. Randomized combinations.
	intGroup := []chunkTypeSpec{tiny, intT, uintT, yearT, durT, enumInt, bitT, dtT}
	allPool := []chunkTypeSpec{tiny, intT, uintT, yearT, durT, enumStr, enumInt, setT, bitT, jsonT, fltT, dblT, strBin, strCI, str0900, blobT, dtT, decT}
	for i := 0; i < 60; i++ {
		numCols := 1 + r.IntN(6)
		buildTps := make([]chunkTypeSpec, numCols)
		for c := 0; c < numCols; c++ {
			buildTps[c] = allPool[r.IntN(len(allPool))]
		}
		numKeys := 1 + r.IntN(3)
		keyIdx := make([]int, numKeys)
		buildKeyTps := make([]chunkTypeSpec, numKeys)
		probeKeyTps := make([]chunkTypeSpec, numKeys)
		for k := 0; k < numKeys; k++ {
			ci := r.IntN(numCols)
			keyIdx[k] = ci
			bt := buildTps[ci]
			buildKeyTps[k] = bt
			// Keep integer-ness consistent between build and probe key types (Go panics otherwise).
			isInt := false
			for _, it := range intGroup {
				if it.Tp == bt.Tp && it.Flag == bt.Flag {
					isInt = true
					break
				}
			}
			if isInt && r.IntN(3) == 0 {
				probeKeyTps[k] = intGroup[r.IntN(len(intGroup))]
			} else {
				probeKeyTps[k] = bt
			}
		}
		var otherCols []int
		if r.IntN(2) == 0 {
			cnt := 1 + r.IntN(numCols)
			for j := 0; j < cnt; j++ {
				otherCols = append(otherCols, r.IntN(numCols))
			}
		}
		var outCols []int
		switch r.IntN(3) {
		case 0:
			outCols = nil
		case 1:
			outCols = []int{}
		case 2:
			cnt := 1 + r.IntN(numCols)
			outCols = make([]int, cnt)
			for j := 0; j < cnt; j++ {
				outCols[j] = r.IntN(numCols)
			}
		}
		add("rand", keyIdx, buildTps, buildKeyTps, probeKeyTps, otherCols, outCols, r.IntN(2) == 0)
	}
}

func decodeTypeSpecs(raw json.RawMessage) []*types.FieldType {
	var specs []chunkTypeSpec
	must(json.Unmarshal(raw, &specs))
	out := make([]*types.FieldType, len(specs))
	for i, s := range specs {
		out[i] = s.ft()
	}
	return out
}

func hashjoinMetaExec(op string, args []json.RawMessage) (any, error) {
	collate.SetNewCollationEnabledForTest(true)
	if op != "meta" {
		panic("hashjoin_meta: unknown op " + op)
	}
	var keyIdx []int
	must(json.Unmarshal(args[0], &keyIdx))
	buildTps := decodeTypeSpecs(args[1])
	buildKeyTps := decodeTypeSpecs(args[2])
	probeKeyTps := decodeTypeSpecs(args[3])
	var otherCols []int
	must(json.Unmarshal(args[4], &otherCols))
	var outCols []int
	if string(args[5]) != "null" {
		must(json.Unmarshal(args[5], &outCols))
		if outCols == nil {
			outCols = []int{}
		}
	}
	var needUsed bool
	must(json.Unmarshal(args[6], &needUsed))

	out := join.GovecNewTableMeta(keyIdx, buildTps, buildKeyTps, probeKeyTps, otherCols, outCols, needUsed)
	return out, nil
}

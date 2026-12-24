package domains

// Domain "hashjoin_rowtable": Hash Join v2 row-table builder (pkg/executor/join/row_table_builder.go,
// block D12.6 Slice S1).
//
// Op "build": runs rowTableBuilder.processOneChunk + appendRemainingRowLocations on one chunk
// (with optional Sel, optional build filter `col[0] > threshold`, multiple partitions, segment
// splitting, NULLs, float/decimal/collation/ENUM/SET/BIT/datetime/JSON/large-var columns,
// keepFilteredRows, and needUsedFlag).
//
// Out: {partition_number, partition_mask_offset, partitions: [{segments: [{hash_values,
// valid_join_key_pos, rows}]}]} where each row is hex(rowBytes[8:]) (stripping the 8-byte
// next-row header, sampled right after build before probe, spec §9.2).

import (
	"encoding/json"
	"math/rand/v2"
	"strconv"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/executor/join"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/collate"
	"github.com/pingcap/tidb/pkg/util/mock"
)

const hashjoinRowTableSeed = 202612232
const rowTableBuilderFile = "pkg/executor/join/row_table_builder.go"

func init() {
	vec.Register(&vec.Domain{
		Name:     "hashjoin_rowtable",
		Seed:     hashjoinRowTableSeed,
		Files:    []string{rowTableBuilderFile},
		Coverage: hashjoinRowTableCoverage,
		Exempt:   hashjoinRowTableExempt(),
		Gzip:     true,
		Generate: hashjoinRowTableGenerate,
		Exec:     hashjoinRowTableExec,
	})
}

var hashjoinRowTableCoverage = map[string]vec.Coverage{
	"build": {
		Min: 35,
		GoFuncs: []string{
			rowTableBuilderFile + ":createRowTableBuilder",
			rowTableBuilderFile + ":fillNextRowPtr",
			rowTableBuilderFile + ":fillNullMap",
			rowTableBuilderFile + ":fillRowData",
			rowTableBuilderFile + ":resizeSlice",
			rowTableBuilderFile + ":rowTableBuilder.ResetBuffer",
			rowTableBuilderFile + ":rowTableBuilder.appendRemainingRowLocations",
			rowTableBuilderFile + ":rowTableBuilder.appendToRowTable",
			rowTableBuilderFile + ":rowTableBuilder.fillSerializedKeyAndKeyLengthIfNeeded",
			rowTableBuilderFile + ":rowTableBuilder.initHashValueAndPartIndexForOneChunk",
			rowTableBuilderFile + ":rowTableBuilder.processOneChunk",
		},
	},
}

func hashjoinRowTableExempt() map[string]string {
	restore := "spill restore-round rehash and 3-column chunk re-partitioning: depends on runtime DataInDiskByChunks I/O (verified by hash_join_v2_s5_tests and live multi-round spill E2E vs Go v8.5.8)"
	return map[string]string{
		rowTableBuilderFile + ":rowTableBuilder.initRehashUtil":                   restore,
		rowTableBuilderFile + ":rowTableBuilder.processOneRestoredChunk":          restore,
		rowTableBuilderFile + ":rowTableBuilder.regenerateHashValueAndPartIndex":  restore,
	}
}

type hjRowTableCfg struct {
	BuildKeyIndex    []int           `json:"build_key_index"`
	BuildTypes       []chunkTypeSpec `json:"build_types"`
	BuildKeyTypes    []chunkTypeSpec `json:"build_key_types"`
	ProbeKeyTypes    []chunkTypeSpec `json:"probe_key_types"`
	OtherCondCols    []int           `json:"other_cond_cols"`
	OutputCols       []int           `json:"output_cols"` // nil = all columns
	OutputColsIsNil  bool            `json:"output_cols_is_nil"`
	NeedUsedFlag     bool            `json:"need_used_flag"`
	KeepFilteredRows bool            `json:"keep_filtered_rows"`
	FilterCol0GT     *int64          `json:"filter_col0_gt,omitempty"`
	Concurrency      uint            `json:"concurrency"`
	MaxSegRows       int64           `json:"max_seg_rows"`
	Sel              []int           `json:"sel,omitempty"`
}

func hjGenVal(r *rand.Rand, spec chunkTypeSpec, rowIdx int, largeBlob bool) any {
	nullable := !mysql.HasNotNullFlag(spec.Flag)
	if nullable && r.IntN(5) == 0 {
		return nil
	}
	switch spec.Tp {
	case mysql.TypeTiny:
		return strconv.FormatInt(int64(r.IntN(40)-20), 10)
	case mysql.TypeLonglong:
		if mysql.HasUnsignedFlag(spec.Flag) {
			return strconv.FormatUint(uint64(r.IntN(5000)), 10)
		}
		return strconv.FormatInt(int64(r.IntN(5000)-2500), 10)
	case mysql.TypeFloat:
		// Canonical finite floats (incl. -0.0 and +0.0) as uint32 bits string.
		vals := []uint32{0x00000000, 0x80000000, 0x3f800000, 0xbf800000, 0x40490fdb, 0x42c80000}
		return strconv.FormatUint(uint64(vals[r.IntN(len(vals))]), 10)
	case mysql.TypeDouble:
		vals := []uint64{0x0000000000000000, 0x8000000000000000, 0x3ff0000000000000, 0xbff0000000000000, 0x400921fb54442d18}
		return strconv.FormatUint(vals[r.IntN(len(vals))], 10)
	case mysql.TypeNewDecimal:
		decs := []string{"0", "0.00", "-0.00", "123.45", "-99999.9900", "42", "100000000000000000.01"}
		return decs[r.IntN(len(decs))]
	case mysql.TypeDatetime, mysql.TypeDate, mysql.TypeTimestamp:
		days := []int{1, 15, 28}
		d := days[r.IntN(len(days))]
		ct := types.FromDate(2024, 6, d, r.IntN(24), r.IntN(60), r.IntN(60), 0)
		return []any{strconv.FormatUint(uint64(ct), 10), int(spec.Tp), 0}
	case mysql.TypeDuration:
		return []any{strconv.FormatInt(int64(r.IntN(3600))*1e9, 10), 0}
	case mysql.TypeEnum:
		names := []string{"a", "b", "c"}
		idx := r.IntN(len(names))
		return []any{hexEncode([]byte(names[idx])), uint64(idx + 1)}
	case mysql.TypeSet:
		names := []string{"x", "y", "x,y"}
		idx := r.IntN(len(names))
		return []any{hexEncode([]byte(names[idx])), uint64(idx + 1)}
	case mysql.TypeJSON:
		jsons := []string{`1`, `"hi"`, `{"a":2}`, `[1,2,3]`, `true`}
		return jsons[r.IntN(len(jsons))]
	case mysql.TypeBit:
		return "0" + strconv.FormatInt(int64(r.IntN(9)+1), 16)
	case mysql.TypeBlob:
		if largeBlob && rowIdx%2 == 0 {
			// 512 bytes repeated pattern (tests multi-byte variable columns cleanly).
			buf := make([]byte, 512)
			for i := range buf {
				buf[i] = byte((rowIdx + i) & 0xff)
			}
			return hexEncode(buf)
		}
		n := r.IntN(12)
		buf := make([]byte, n)
		for i := range buf {
			buf[i] = byte(r.IntN(256))
		}
		return hexEncode(buf)
	default:
		// VarString / Varchar: include case-variant & trailing-space strings for collation tests.
		strs := []string{"", "abc", "ABC", "Abc  ", "hello", "HELLO ", "日本語", "foo_bar"}
		return hexEncode([]byte(strs[r.IntN(len(strs))]))
	}
}

func hexEncode(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, x := range b {
		out[i*2] = digits[x>>4]
		out[i*2+1] = digits[x&0x0f]
	}
	return string(out)
}

func hjGenRows(r *rand.Rand, specs []chunkTypeSpec, n int, largeBlob bool) [][]any {
	rows := make([][]any, n)
	for i := 0; i < n; i++ {
		row := make([]any, len(specs))
		for c, s := range specs {
			row[c] = hjGenVal(r, s, i, largeBlob)
		}
		rows[i] = row
	}
	return rows
}

func hashjoinRowTableGenerate(g *vec.Gen, r *rand.Rand) {
	intT := hjTypeSpec(mysql.TypeLonglong, 0, "binary", 20)
	nnInt := hjTypeSpec(mysql.TypeLonglong, mysql.NotNullFlag, "binary", 20)
	uintT := hjTypeSpec(mysql.TypeLonglong, mysql.UnsignedFlag, "binary", 20)
	strCI := hjTypeSpec(mysql.TypeVarString, 0, "utf8mb4_general_ci", 64)
	strBin := hjTypeSpec(mysql.TypeVarString, 0, "utf8mb4_bin", 64)
	blobT := hjTypeSpec(mysql.TypeBlob, 0, "binary", 64)
	decT := hjTypeSpec(mysql.TypeNewDecimal, 0, "binary", 10)
	fltT := hjTypeSpec(mysql.TypeFloat, 0, "binary", 12)
	dblT := hjTypeSpec(mysql.TypeDouble, 0, "binary", 22)
	dtT := hjTypeSpec(mysql.TypeDatetime, 0, "binary", 19)
	enumStr := hjTypeSpec(mysql.TypeEnum, 0, "utf8mb4_bin", 10)
	enumInt := hjTypeSpec(mysql.TypeEnum, mysql.EnumSetAsIntFlag, "utf8mb4_bin", 10)
	setT := hjTypeSpec(mysql.TypeSet, 0, "utf8mb4_bin", 10)
	bitT := hjTypeSpec(mysql.TypeBit, 0, "binary", 8)
	jsonT := hjTypeSpec(mysql.TypeJSON, 0, "binary", -1)

	add := func(src string, cfg hjRowTableCfg, n int, largeBlob bool) {
		rows := hjGenRows(r, cfg.BuildTypes, n, largeBlob)
		g.Add(src, "build", cfg, rows)
	}
	gt0 := int64(0)
	gtBig := int64(100000)

	// 1. Inlined fixed key (OneInt64), single & multi partition, keepFilteredRows false/true, needUsedFlag false/true.
	for _, keep := range []bool{false, true} {
		for _, used := range []bool{false, true} {
			add("inlined-int64", hjRowTableCfg{
				BuildKeyIndex:    []int{0},
				BuildTypes:       []chunkTypeSpec{intT, strCI, uintT},
				BuildKeyTypes:    []chunkTypeSpec{intT},
				ProbeKeyTypes:    []chunkTypeSpec{intT},
				OutputColsIsNil:  true,
				NeedUsedFlag:     used,
				KeepFilteredRows: keep,
				Concurrency:      4,
				MaxSegRows:       4,
			}, 20, false)
		}
	}

	// 2. Sel + build filter + nullable & not-null keys + keepFilteredRows.
	sel := []int{1, 2, 4, 5, 7, 8, 10, 11, 13, 14, 16, 17}
	for _, keep := range []bool{false, true} {
		add("sel-filter-nullable", hjRowTableCfg{
			BuildKeyIndex:    []int{0},
			BuildTypes:       []chunkTypeSpec{intT, blobT, strBin},
			BuildKeyTypes:    []chunkTypeSpec{intT},
			ProbeKeyTypes:    []chunkTypeSpec{intT},
			OtherCondCols:    []int{2},
			OutputCols:       []int{1, 0},
			NeedUsedFlag:     true,
			KeepFilteredRows: keep,
			FilterCol0GT:     &gt0,
			Concurrency:      4,
			MaxSegRows:       3,
			Sel:              sel,
		}, 20, false)
		add("sel-filter-notnull", hjRowTableCfg{
			BuildKeyIndex:    []int{0},
			BuildTypes:       []chunkTypeSpec{nnInt, uintT},
			BuildKeyTypes:    []chunkTypeSpec{nnInt},
			ProbeKeyTypes:    []chunkTypeSpec{nnInt},
			OutputCols:       []int{1},
			NeedUsedFlag:     false,
			KeepFilteredRows: keep,
			FilterCol0GT:     &gt0,
			Concurrency:      2,
			MaxSegRows:       5,
			Sel:              sel,
		}, 20, false)
	}

	// 3. Impossible filter + keepFilteredRows=true -> verifies round-robin fakePartIndex balance across 4 partitions.
	add("impossible-filter-balance", hjRowTableCfg{
		BuildKeyIndex:    []int{0},
		BuildTypes:       []chunkTypeSpec{intT, strBin},
		BuildKeyTypes:    []chunkTypeSpec{intT},
		ProbeKeyTypes:    []chunkTypeSpec{intT},
		OutputCols:       []int{},
		NeedUsedFlag:     false,
		KeepFilteredRows: true,
		FilterCol0GT:     &gtBig,
		Concurrency:      4,
		MaxSegRows:       16,
	}, 24, false)

	// 4. Signed/unsigned mismatch (NeedSignFlag -> FixedSerializedKey, non-inlined, fakeKeyByte on NULL/filtered).
	for _, keep := range []bool{false, true} {
		add("need-sign-flag", hjRowTableCfg{
			BuildKeyIndex:    []int{0},
			BuildTypes:       []chunkTypeSpec{intT, uintT},
			BuildKeyTypes:    []chunkTypeSpec{intT},
			ProbeKeyTypes:    []chunkTypeSpec{uintT},
			OutputCols:       []int{1},
			NeedUsedFlag:     true,
			KeepFilteredRows: keep,
			Concurrency:      2,
			MaxSegRows:       6,
		}, 18, false)
	}

	// 5. Float, Double, Decimal, Collation (utf8mb4_general_ci), Datetime, Enum, EnumInt, Set, Bit, JSON keys.
	keyCases := []struct {
		name string
		kt   chunkTypeSpec
	}{
		{"float-key", fltT},
		{"double-key", dblT},
		{"decimal-key", decT},
		{"ci-string-key", strCI},
		{"bin-string-key", strBin},
		{"blob-inlined-key", blobT},
		{"datetime-key", dtT},
		{"enum-str-key", enumStr},
		{"enum-int-key", enumInt},
		{"set-key", setT},
		{"bit-key", bitT},
		{"json-key", jsonT},
	}
	for _, kc := range keyCases {
		add(kc.name, hjRowTableCfg{
			BuildKeyIndex:    []int{0},
			BuildTypes:       []chunkTypeSpec{kc.kt, intT, strBin},
			BuildKeyTypes:    []chunkTypeSpec{kc.kt},
			ProbeKeyTypes:    []chunkTypeSpec{kc.kt},
			OtherCondCols:    []int{1},
			OutputColsIsNil:  true,
			NeedUsedFlag:     r.IntN(2) == 0,
			KeepFilteredRows: r.IntN(2) == 0,
			Concurrency:      4,
			MaxSegRows:       5,
		}, 16, false)
	}

	// 6. Multi-key combinations (inlined var, non-inlined multi-var, duplicate key, empty output cols).
	add("multi-inlined-var", hjRowTableCfg{
		BuildKeyIndex:    []int{0, 1},
		BuildTypes:       []chunkTypeSpec{blobT, intT, uintT},
		BuildKeyTypes:    []chunkTypeSpec{blobT, intT},
		ProbeKeyTypes:    []chunkTypeSpec{blobT, intT},
		OutputCols:       []int{2},
		NeedUsedFlag:     false,
		KeepFilteredRows: true,
		Concurrency:      4,
		MaxSegRows:       6,
	}, 18, false)
	add("multi-noninlined-var", hjRowTableCfg{
		BuildKeyIndex:    []int{2, 0, 1},
		BuildTypes:       []chunkTypeSpec{strCI, decT, blobT, intT},
		BuildKeyTypes:    []chunkTypeSpec{blobT, strCI, decT},
		ProbeKeyTypes:    []chunkTypeSpec{blobT, strCI, decT},
		OutputCols:       []int{3},
		NeedUsedFlag:     true,
		KeepFilteredRows: true,
		Concurrency:      8,
		MaxSegRows:       4,
	}, 24, false)
	add("dup-key-empty-output", hjRowTableCfg{
		BuildKeyIndex:    []int{0, 0},
		BuildTypes:       []chunkTypeSpec{intT, strCI},
		BuildKeyTypes:    []chunkTypeSpec{intT, intT},
		ProbeKeyTypes:    []chunkTypeSpec{intT, intT},
		OutputCols:       []int{},
		NeedUsedFlag:     false,
		KeepFilteredRows: true,
		Concurrency:      1,
		MaxSegRows:       8,
	}, 16, false)

	// 7. Large variable-length column with multi-segment split & 8-byte padding.
	add("large-var-col", hjRowTableCfg{
		BuildKeyIndex:    []int{0, 1},
		BuildTypes:       []chunkTypeSpec{intT, blobT},
		BuildKeyTypes:    []chunkTypeSpec{intT, blobT},
		ProbeKeyTypes:    []chunkTypeSpec{intT, blobT},
		OutputCols:       []int{1},
		NeedUsedFlag:     true,
		KeepFilteredRows: false,
		Concurrency:      2,
		MaxSegRows:       4,
	}, 16, true)

	// 8. 16-partition fan-out (concurrency=16 -> partitionNumber=16, partitionMaskOffset=60).
	add("16-partitions", hjRowTableCfg{
		BuildKeyIndex:    []int{0, 1},
		BuildTypes:       []chunkTypeSpec{intT, strCI, decT, dtT},
		BuildKeyTypes:    []chunkTypeSpec{intT, strCI},
		ProbeKeyTypes:    []chunkTypeSpec{intT, strCI},
		OtherCondCols:    []int{2},
		OutputCols:       []int{3, 0},
		NeedUsedFlag:     true,
		KeepFilteredRows: true,
		Concurrency:      16,
		MaxSegRows:       3,
	}, 40, false)

	// 9. Extra randomized cases to clear Min=35 with wide coverage.
	for i := 0; i < 12; i++ {
		concs := []uint{1, 2, 3, 4, 5, 8, 9, 16}
		add("rand", hjRowTableCfg{
			BuildKeyIndex:    []int{0},
			BuildTypes:       []chunkTypeSpec{intT, strCI, blobT, decT},
			BuildKeyTypes:    []chunkTypeSpec{intT},
			ProbeKeyTypes:    []chunkTypeSpec{intT},
			OtherCondCols:    []int{1},
			OutputCols:       []int{2, 3},
			NeedUsedFlag:     r.IntN(2) == 0,
			KeepFilteredRows: r.IntN(2) == 0,
			Concurrency:      concs[r.IntN(len(concs))],
			MaxSegRows:       int64(2 + r.IntN(6)),
		}, 12+r.IntN(15), false)
	}
}

func hjApplyElems(ft *types.FieldType) *types.FieldType {
	switch ft.GetType() {
	case mysql.TypeEnum:
		ft.SetElems([]string{"a", "b", "c"})
	case mysql.TypeSet:
		ft.SetElems([]string{"x", "y"})
	}
	return ft
}

func hashjoinRowTableExec(op string, args []json.RawMessage) (any, error) {
	collate.SetNewCollationEnabledForTest(true)
	if op != "build" {
		panic("hashjoin_rowtable: unknown op " + op)
	}
	var cfg hjRowTableCfg
	must(json.Unmarshal(args[0], &cfg))
	var rows [][]json.RawMessage
	must(json.Unmarshal(args[1], &rows))

	buildTps := make([]*types.FieldType, len(cfg.BuildTypes))
	for i, s := range cfg.BuildTypes {
		buildTps[i] = hjApplyElems(s.ft())
	}
	buildKeyTps := make([]*types.FieldType, len(cfg.BuildKeyTypes))
	for i, s := range cfg.BuildKeyTypes {
		buildKeyTps[i] = hjApplyElems(s.ft())
	}
	probeKeyTps := make([]*types.FieldType, len(cfg.ProbeKeyTypes))
	for i, s := range cfg.ProbeKeyTypes {
		probeKeyTps[i] = hjApplyElems(s.ft())
	}

	chk := chunk.NewChunkWithCapacity(buildTps, max(len(rows), 1))
	for _, row := range rows {
		for c, cell := range row {
			chunkAppend(chk, buildTps[c], c, cell, false)
		}
	}
	if len(cfg.Sel) > 0 {
		chk.SetSel(cfg.Sel)
	}

	ctx := mock.NewContext()
	var buildFilter expression.CNFExprs
	if cfg.FilterCol0GT != nil {
		col0 := &expression.Column{Index: 0, RetType: buildTps[0]}
		var d types.Datum
		d.SetInt64(*cfg.FilterCol0GT)
		cst := &expression.Constant{RetType: types.NewFieldType(mysql.TypeLonglong), Value: d}
		sf, err := expression.NewFunction(ctx, ast.GT, types.NewFieldType(mysql.TypeTiny), col0, cst)
		must(err)
		buildFilter = expression.CNFExprs{sf}
	}

	var outCols []int
	if !cfg.OutputColsIsNil {
		outCols = cfg.OutputCols
		if outCols == nil {
			outCols = []int{}
		}
	}

	out, err := join.GovecBuildRowTable(
		ctx,
		cfg.BuildKeyIndex,
		buildTps,
		buildKeyTps,
		probeKeyTps,
		cfg.OtherCondCols,
		outCols,
		cfg.NeedUsedFlag,
		cfg.KeepFilteredRows,
		buildFilter,
		cfg.Concurrency,
		cfg.MaxSegRows,
		chk,
	)
	if err != nil {
		return nil, err
	}
	return out, nil
}

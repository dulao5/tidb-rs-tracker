package domains

// Part 2 of domain "cardinality" (VS2-05): D11.1 part 2 (CMSketch, TopN, FMSketch,
// Histogram part 2, EnumRangeValues, eviction/load-needed helpers) and D10.6 part 2
// (real-statistics column/index row counts v1 & v2, out-of-range, exponential backoff,
// GetSelectivityByFilter, correlation-based cross estimation, recordUsedItemStatsStatus).

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser/ast"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/cardinality"
	"github.com/pingcap/tidb/pkg/planner/planctx"
	"github.com/pingcap/tidb/pkg/planner/property"
	"github.com/pingcap/tidb/pkg/planner/util"
	"github.com/pingcap/tidb/pkg/planner/util/fixcontrol"
	"github.com/pingcap/tidb/pkg/sessionctx/stmtctx"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/statistics"
	"github.com/pingcap/tidb/pkg/tablecodec"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/codec"
	"github.com/pingcap/tidb/pkg/util/hack"
	"github.com/pingcap/tipb/go-tipb"
)

func init() {
	cardinalityCoverage["cms_topn_fm"] = vec.Coverage{
		Min: 150,
		GoFuncs: []string{
			"NewCMSketch", "CMSketch.MemoryUsage", "CMSketch.considerDefVal",
			"QueryValue", "CMSketch.QueryBytes", "CMSketch.queryHashValue",
			"CMSketchAndTopNFromProto", "TopNFromProto",
			"DecodeCMSketchAndTopN", "DecodeTopN", "DecodeCMSketch",
			"CMSketch.TotalCount", "CMSketch.Equal", "CMSketch.Copy", "CMSketch.GetWidthAndDepth",
			"TopN.AppendTopN", "TopN.String", "TopN.DecodedString",
			"TopN.QueryTopN", "TopN.FindTopN", "TopN.LowerBound", "TopN.BetweenCount",
			"TopN.Sort", "TopN.Equal", "TopN.RemoveVal",
			"NewTopN", "SortTopnMeta", "TopnMetaCompare",
			"NewDatumMapCache", "DatumMapCache.Get", "DatumMapCache.Put", "topNMetaToDatum",
			"NewFMSketch", "FMSketch.Copy", "FMSketch.NDV",
			"FMSketchFromProto", "DecodeFMSketch", "FMSketch.MemoryUsage",
		},
	}
	cardinalityCoverage["hist_p2"] = vec.Coverage{
		Min: 150,
		GoFuncs: []string{
			"Histogram.DecodeTo", "Histogram.ConvertTo", "HistogramEqual",
			"Histogram.GetIncreaseFactor", "validRange", "checkKind",
			"Histogram.typeMatch", "Histogram.SplitRange", "DeepSlice",
			"HistogramFromProto", "Histogram.IsIndexHist",
			"Histogram.AvgCountPerNotNullValue", "Histogram.OutOfRange",
			"Histogram.OutOfRangeRowCount", "Histogram.TruncateHistogram",
			"GetIndexPrefixLens", "EnumRangeValues",
			"pkg/statistics/column.go:Column.DropUnnecessaryData",
			"pkg/statistics/index.go:Index.DropUnnecessaryData",
			"HistColl.SetAllIndexFullLoadForBootstrap", "HistColl.DropEvicted",
			"Table.ColumnIsLoadNeeded", "Table.IndexIsLoadNeeded",
			"CheckAnalyzeVerOnTable",
		},
	}
	cardinalityCoverage["real_col_rc"] = vec.Coverage{
		Min: 200,
		GoFuncs: []string{
			"equalRowCountOnColumn", "GetColumnRowCount", "betweenRowCountOnColumn",
			"recordUsedItemStatsStatus",
		},
	}
	cardinalityCoverage["real_idx_rc"] = vec.Coverage{
		Min: 250,
		GoFuncs: []string{
			"getIndexRowCountForStatsV1", "isSingleColIdxNullRange",
			"getIndexRowCountForStatsV2", "estimateRowCountWithUniformDistribution",
			"equalRowCountOnIndex", "expBackoffEstimation",
			"outOfRangeOnIndex", "matchPrefix", "betweenRowCountOnIndex",
			"getOrdinalOfRangeCond", "getEqualCondSelectivity",
			"crossValidationSelectivity", "outOfRangeEQSelectivity",
		},
	}
	cardinalityCoverage["filter_sel"] = vec.Coverage{
		Min: 120,
		GoFuncs: []string{
			"GetSelectivityByFilter", "findAvailableStatsForCol",
		},
	}
	cardinalityCoverage["cross_est"] = vec.Coverage{
		Min: 120,
		GoFuncs: []string{
			"AdjustRowCountForTableScanByLimit", "crossEstimateTableRowCount",
			"AdjustRowCountForIndexScanByLimit", "crossEstimateIndexRowCount",
			"crossEstimateRowCount", "getColumnRangeCounts",
			"convertRangeFromExpectedCnt", "getMostCorrCol4Index",
			"getMostCorrCol4Handle",
		},
	}
}

// ---------------------------------------------------------------- exec helpers

func cardinalityExecP2(op string, args []json.RawMessage) (any, bool, error) {
	switch op {
	case "cms_topn_fm":
		res, err := cdCMSTopNFM(args)
		return res, true, err
	case "hist_p2":
		res, err := cdHistP2(args)
		return res, true, err
	case "real_col_rc":
		res, err := cdRealColRC(args)
		return res, true, err
	case "real_idx_rc":
		res, err := cdRealIdxRC(args)
		return res, true, err
	case "filter_sel":
		res, err := cdFilterSel(args)
		return res, true, err
	case "cross_est":
		res, err := cdCrossEst(args)
		return res, true, err
	default:
		return nil, false, nil
	}
}

type cdCMSInput struct {
	Depth      int32      `json:"d"`
	Width      int32      `json:"w"`
	DefaultVal uint64     `json:"def"`
	Rows       [][]uint32 `json:"rows"`
}

func cdBuildCMSFromInput(in *cdCMSInput) (*statistics.CMSketch, []byte) {
	if in == nil {
		return nil, nil
	}
	p := &tipb.CMSketch{
		DefaultValue: in.DefaultVal,
		Rows:         make([]*tipb.CMSketchRow, len(in.Rows)),
	}
	for i, r := range in.Rows {
		p.Rows[i] = &tipb.CMSketchRow{Counters: r}
	}
	data, err := p.Marshal()
	if err != nil {
		panic(err)
	}
	cm, err := statistics.DecodeCMSketch(data)
	if err != nil {
		panic(err)
	}
	return cm, data
}

func cdBuildTopNChunkRows(items [][2]json.RawMessage) []chunk.Row {
	if len(items) == 0 {
		return nil
	}
	ft0 := types.NewFieldType(mysql.TypeBlob)
	ft1 := types.NewFieldType(mysql.TypeLonglong)
	ft1.AddFlag(mysql.UnsignedFlag)
	chk := chunk.NewChunkWithCapacity([]*types.FieldType{ft0, ft1}, len(items))
	for _, it := range items {
		b, err := hex.DecodeString(cdStr(it[0]))
		if err != nil {
			panic(err)
		}
		var cnt uint64
		mustUnmarshal(it[1], &cnt)
		chk.AppendBytes(0, b)
		chk.AppendUint64(1, cnt)
	}
	rows := make([]chunk.Row, len(items))
	for i := range items {
		rows[i] = chk.GetRow(i)
	}
	return rows
}

func cdCMSTopNFM(args []json.RawMessage) (any, error) {
	// args: [cmsInput, topNItems, queryDatums, queryBytesHex, fmMask, fmHashset, cacheTp, isIndex]
	var cmsIn *cdCMSInput
	mustUnmarshal(args[0], &cmsIn)
	var topItems [][2]json.RawMessage
	mustUnmarshal(args[1], &topItems)
	qDatums := cdDatums(args[2])
	var qHexes []string
	mustUnmarshal(args[3], &qHexes)
	var fmMask uint64
	mustUnmarshal(args[4], &fmMask)
	var fmHashes []uint64
	mustUnmarshal(args[5], &fmHashes)
	cacheTp := byte(cdInt(args[6]))
	isIndex := cdBool(args[7])

	cm, cmData := cdBuildCMSFromInput(cmsIn)
	topNRows := cdBuildTopNChunkRows(topItems)

	// DecodeCMSketchAndTopN, DecodeCMSketch, DecodeTopN
	decCM, decTop, err := statistics.DecodeCMSketchAndTopN(cmData, topNRows)
	if err != nil {
		return nil, err
	}

	// CMSketchAndTopNFromProto & TopNFromProto
	protoCMS := &tipb.CMSketch{}
	if len(cmData) > 0 {
		if err := protoCMS.Unmarshal(cmData); err != nil {
			return nil, err
		}
	}
	if decTop != nil {
		for _, m := range decTop.TopN {
			protoCMS.TopN = append(protoCMS.TopN, &tipb.CMSketchTopN{Data: m.Encoded, Count: m.Count})
		}
	}
	pCM, pTop := statistics.CMSketchAndTopNFromProto(protoCMS)

	out := map[string]any{}
	if cm != nil {
		w, d := cm.GetWidthAndDepth()
		cp := cm.Copy()
		out["cms_wd"] = []int32{w, d}
		out["cms_mem"] = cm.MemoryUsage()
		out["cms_tot"] = cm.TotalCount()
		out["cms_eq"] = cm.Equal(cp) && cm.Equal(decCM) && cm.Equal(pCM)
		qb := make([]uint64, len(qHexes))
		for i, hx := range qHexes {
			b, _ := hex.DecodeString(hx)
			qb[i] = cm.QueryBytes(b)
		}
		out["cms_qb"] = qb
		sctx := cdSctx()
		qv := make([]any, len(qDatums))
		for i, dv := range qDatums {
			v, e := statistics.QueryValue(sctx, cm, decTop, dv)
			if e != nil {
				qv[i] = cdErr(e)
			} else {
				qv[i] = v
			}
		}
		out["cms_qv"] = qv
	}

	// TopN ops
	out["topn_str"] = vec.GoString(decTop.String())
	out["topn_eq_proto"] = decTop.Equal(pTop)
	if decTop != nil {
		sctx := cdSctx()
		colTypes := []byte{}
		if isIndex {
			colTypes = []byte{cacheTp}
		}
		ds, err := decTop.DecodedString(sctx, colTypes)
		if err != nil {
			out["topn_dec"] = cdErr(err)
		} else {
			out["topn_dec"] = vec.GoString(ds)
		}
		qres := make([][]any, len(qHexes))
		lbres := make([][]any, len(qHexes))
		for i, hx := range qHexes {
			b, _ := hex.DecodeString(hx)
			c, ok := decTop.QueryTopN(sctx, b)
			qres[i] = []any{c, ok}
			idx, match := decTop.LowerBound(b)
			lbres[i] = []any{idx, match}
		}
		out["topn_q"] = qres
		out["topn_lb"] = lbres
		if len(qHexes) >= 2 {
			b0, _ := hex.DecodeString(qHexes[0])
			b1, _ := hex.DecodeString(qHexes[1])
			out["topn_btw"] = decTop.BetweenCount(nil, b0, b1)
		}
		// SortTopnMeta + TopnMetaCompare + RemoveVal
		metas := make([]statistics.TopNMeta, len(decTop.TopN))
		copy(metas, decTop.TopN)
		statistics.SortTopnMeta(metas)
		sortedCnts := make([]uint64, len(metas))
		for i, m := range metas {
			sortedCnts[i] = m.Count
		}
		out["topn_sorted_cnts"] = sortedCnts
		if len(metas) >= 2 {
			out["topn_cmp01"] = statistics.TopnMetaCompare(metas[0], metas[1])
		}
		cp := decTop.Copy()
		if len(decTop.TopN) > 0 {
			cp.RemoveVal(decTop.TopN[0].Encoded)
		}
		out["topn_after_rm"] = []any{cp.Num(), cp.TotalCount()}

		// DatumMapCache
		dmc := statistics.NewDatumMapCache()
		dmcOut := make([]any, 0, len(decTop.TopN))
		for _, m := range decTop.TopN {
			key := hack.MutableString(m.Encoded)
			if _, ok := dmc.Get(key); ok {
				dmcOut = append(dmcOut, "hit")
				continue
			}
			d, err := dmc.Put(m, key, cacheTp, isIndex, time.UTC)
			if err != nil {
				dmcOut = append(dmcOut, cdErr(err))
			} else {
				d2, ok2 := dmc.Get(key)
				dmcOut = append(dmcOut, []any{ok2, d.Kind(), d2.Kind()})
			}
		}
		out["dmc"] = dmcOut
	}

	// FMSketch ops
	fmProto := &tipb.FMSketch{Mask: fmMask, Hashset: fmHashes}
	fmData, err := fmProto.Marshal()
	if err != nil {
		return nil, err
	}
	fm, err := statistics.DecodeFMSketch(fmData)
	if err != nil {
		return nil, err
	}
	fmCp := fm.Copy()
	out["fm"] = []any{fm.NDV(), fm.MemoryUsage(), fmCp.NDV(), fmCp.MemoryUsage()}
	emptyFM := statistics.NewFMSketch(100)
	out["fm_empty"] = []any{emptyFM.NDV(), emptyFM.MemoryUsage()}

	return out, nil
}

func cdHistP2(args []json.RawMessage) (any, error) {
	// args: [tp, buckets, ndv, nullCount, rc, mc, optObj, oorRanges, splitRanges, enumLow, enumHigh, enumLE, enumHE, convTp, statsVer]
	tpName := cdStr(args[0])
	tp := cdFieldType(tpName)
	var bkts [][]json.RawMessage
	mustUnmarshal(args[1], &bkts)
	ndv := cdInt(args[2])
	nullCnt := cdInt(args[3])
	rc := cdInt(args[4])
	mc := cdInt(args[5])
	optObj := cdStr(args[6])
	oorRanges := cdRanges(args[7])
	splitRanges := cdRanges(args[8])
	enumLow := cdDatum(args[9])
	enumHigh := cdDatum(args[10])
	enumLE := cdBool(args[11])
	enumHE := cdBool(args[12])
	convTpName := cdStr(args[13])
	statsVer := cdInt(args[14])

	sctx := cdSctx()
	sctx.GetSessionVars().OptObjective = optObj

	// Build histogram via HistogramFromProto + DecodeTo (tests proto round-trip & DecodeTo)
	protoHg := &tipb.Histogram{Ndv: ndv}
	cumCount := int64(0)
	for _, b := range bkts {
		lo, hi := cdDatum(b[0]), cdDatum(b[1])
		cnt, rep, bndv := cdInt(b[2]), cdInt(b[3]), cdInt(b[4])
		cumCount += cnt
		loB, err := tablecodec.EncodeValue(time.UTC, nil, lo)
		if err != nil {
			return nil, err
		}
		hiB, err := tablecodec.EncodeValue(time.UTC, nil, hi)
		if err != nil {
			return nil, err
		}
		bndvCopy := bndv
		protoHg.Buckets = append(protoHg.Buckets, &tipb.Bucket{
			Count:      cumCount,
			LowerBound: loB,
			UpperBound: hiB,
			Repeats:    rep,
			Ndv:        &bndvCopy,
		})
	}
	hg := statistics.HistogramFromProto(protoHg)
	isIdxBefore := hg.IsIndexHist()
	if err := hg.DecodeTo(tp, time.UTC); err != nil {
		return nil, err
	}
	hg.ID = 7
	hg.NullCount = nullCnt
	hg.PreCalculateScalar()
	isIdxAfter := hg.IsIndexHist()

	out := map[string]any{
		"is_idx":      []bool{isIdxBefore, isIdxAfter},
		"inc_factor":  cdF(hg.GetIncreaseFactor(rc)),
		"avg_not_nul": cdF(hg.AvgCountPerNotNullValue(rc)),
		"hist_eq":     []bool{statistics.HistogramEqual(hg, hg.Copy(), false), statistics.HistogramEqual(hg, hg.Copy(), true)},
		"deep_slice":  statistics.DeepSlice([]int{1, 2, 3}),
	}

	if hg.Len() > 1 {
		tr := hg.TruncateHistogram(hg.Len() - 1)
		out["trunc_len"] = tr.Len()
		out["trunc_eq"] = statistics.HistogramEqual(hg, tr, false)
	}

	// ConvertTo
	convTp := cdFieldType(convTpName)
	convHg, convErr := hg.ConvertTo(sctx.GetSessionVars().StmtCtx.TypeCtx(), convTp)
	if convErr != nil {
		out["conv"] = cdErr(convErr)
	} else {
		out["conv"] = convHg.ToString(0)
	}

	// OutOfRange + OutOfRangeRowCount
	oorOut := make([][]any, len(oorRanges))
	for i, r := range oorRanges {
		oorLo := hg.OutOfRange(r.LowVal[0])
		oorHi := hg.OutOfRange(r.HighVal[0])
		oorCnt := hg.OutOfRangeRowCount(sctx, &r.LowVal[0], &r.HighVal[0], rc, mc, ndv)
		oorOut[i] = []any{oorLo, oorHi, cdF(oorCnt)}
	}
	out["oor"] = oorOut

	// SplitRange (validRange, checkKind, typeMatch)
	if hg.Len() > 0 {
		sp, ok := hg.SplitRange(sctx.GetSessionVars().StmtCtx, splitRanges, false)
		spStrs := make([]string, len(sp))
		for i, r := range sp {
			spStrs[i] = r.String()
		}
		out["split"] = []any{ok, spStrs}
	}

	// GetIndexPrefixLens
	if len(bkts) > 0 {
		encIdx, err := codec.EncodeKey(time.UTC, nil, cdDatum(bkts[0][0]), cdDatum(bkts[0][1]))
		if err == nil {
			pl, err := statistics.GetIndexPrefixLens(encIdx, 2)
			if err == nil {
				out["pfx_lens"] = pl
			}
		}
	}

	// EnumRangeValues
	enumVals := statistics.EnumRangeValues(enumLow, enumHigh, enumLE, enumHE)
	if enumVals == nil {
		out["enum"] = nil
	} else {
		es := make([]string, len(enumVals))
		for i, d := range enumVals {
			s, _ := d.ToString()
			es[i] = s
		}
		out["enum"] = es
	}

	// DropUnnecessaryData, SetAllIndexFullLoadForBootstrap, DropEvicted, ColumnIsLoadNeeded, IndexIsLoadNeeded, CheckAnalyzeVerOnTable
	tblInfo := &model.TableInfo{
		ID: 100, Name: pmodel.NewCIStr("t"), State: model.StatePublic,
		Columns: []*model.ColumnInfo{
			{ID: 1, Name: pmodel.NewCIStr("a"), FieldType: *tp, State: model.StatePublic},
			{ID: 2, Name: pmodel.NewCIStr("b"), FieldType: *tp, State: model.StatePublic},
		},
		Indices: []*model.IndexInfo{
			{ID: 1, Name: pmodel.NewCIStr("idx_a"), Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("a"), Offset: 0, Length: types.UnspecifiedLength}}, State: model.StatePublic},
		},
	}
	tbl := statistics.PseudoTable(tblInfo, false, true)
	tbl.Pseudo = false
	tbl.StatsVer = int(statsVer)
	tbl.ColAndIdxExistenceMap.InsertCol(1, true)
	tbl.ColAndIdxExistenceMap.InsertCol(2, false)
	tbl.ColAndIdxExistenceMap.InsertIndex(1, true)
	col1 := tbl.GetCol(1)
	col1.Histogram = *hg.Copy()
	col1.StatsVer = statsVer
	col1.StatsLoadedStatus = statistics.NewStatsFullLoadStatus()
	idx1 := tbl.GetIdx(1)
	idx1.StatsVer = statsVer
	idx1.StatsLoadedStatus = statistics.NewStatsAllEvictedStatus()

	_, c1NeedFull, c1Has := tbl.ColumnIsLoadNeeded(1, true)
	_, c2NeedFull, c2Has := tbl.ColumnIsLoadNeeded(2, true)
	_, c99NeedFull, c99Has := tbl.ColumnIsLoadNeeded(99, false)
	_, i1NeedBefore := tbl.IndexIsLoadNeeded(1)
	tbl.HistColl.SetAllIndexFullLoadForBootstrap()
	_, i1NeedAfter := tbl.IndexIsLoadNeeded(1)
	tbl.HistColl.DropEvicted()
	_, c1NeedEvicted, _ := tbl.ColumnIsLoadNeeded(1, true)
	_, i1NeedEvicted := tbl.IndexIsLoadNeeded(1)
	ver := 1
	verMatch := statistics.CheckAnalyzeVerOnTable(tbl, &ver)

	out["tbl_lifecycle"] = []any{
		c1NeedFull, c1Has, c2NeedFull, c2Has, c99NeedFull, c99Has,
		i1NeedBefore, i1NeedAfter, c1NeedEvicted, i1NeedEvicted,
		verMatch, ver,
	}

	return out, nil
}

type cdRealColSpec struct {
	ID          int64                `json:"id"`
	UID         int64                `json:"uid"`
	Tp          string               `json:"tp"`
	IsHandle    bool                 `json:"handle"`
	StatsVer    int64                `json:"ver"`
	NDV         int64                `json:"ndv"`
	NullCnt     int64                `json:"null"`
	Buckets     [][]json.RawMessage  `json:"bkts"`
	TopN        [][2]json.RawMessage `json:"topn"`
	CMS         *cdCMSInput          `json:"cms"`
	Corr        float64              `json:"corr"`
	Evicted     bool                 `json:"evicted"`
	OmitCol     bool                 `json:"omitCol,omitempty"`
	PreSeed     bool                 `json:"preSeed,omitempty"`
	HasAnalyzed bool                 `json:"hasAnalyzed,omitempty"`
}

func cdBuildRealColumn(spec *cdRealColSpec) *statistics.Column {
	tp := cdFieldType(spec.Tp)
	hg := statistics.NewHistogram(spec.ID, spec.NDV, spec.NullCnt, 1, tp, len(spec.Buckets), 0)
	hg.Correlation = spec.Corr
	cum := int64(0)
	for _, b := range spec.Buckets {
		lo, hi := cdDatum(b[0]), cdDatum(b[1])
		cnt, rep, bndv := cdInt(b[2]), cdInt(b[3]), cdInt(b[4])
		cum += cnt
		hg.AppendBucketWithNDV(&lo, &hi, cum, rep, bndv)
	}
	hg.PreCalculateScalar()
	topN := cdTopNFromItems(spec.TopN)
	cm, _ := cdBuildCMSFromInput(spec.CMS)
	st := statistics.NewStatsFullLoadStatus()
	if spec.Evicted {
		st = statistics.NewStatsAllEvictedStatus()
	}
	return &statistics.Column{
		PhysicalID:        100,
		Histogram:         *hg,
		TopN:              topN,
		CMSketch:          cm,
		StatsVer:          spec.StatsVer,
		IsHandle:          spec.IsHandle,
		StatsLoadedStatus: st,
		Info: &model.ColumnInfo{
			ID:        spec.ID,
			Name:      pmodel.NewCIStr(fmt.Sprintf("c%d", spec.ID)),
			FieldType: *tp,
			State:     model.StatePublic,
		},
	}
}

func cdTopNFromItems(items [][2]json.RawMessage) *statistics.TopN {
	if len(items) == 0 {
		return nil
	}
	t := statistics.NewTopN(len(items))
	for _, it := range items {
		b, err := hex.DecodeString(cdStr(it[0]))
		if err != nil {
			panic(err)
		}
		var cnt uint64
		mustUnmarshal(it[1], &cnt)
		t.AppendTopN(b, cnt)
	}
	t.Sort()
	return t
}

func cdUsedStatsSummary(sc *stmtctx.StatementContext) (int, string, string) {
	cnt := sc.RecordedStatsLoadStatusCnt()
	used := sc.GetUsedStatsInfo(false)
	if used == nil {
		return cnt, "", ""
	}
	info := used.GetUsedInfo(100)
	if info == nil {
		return cnt, "", ""
	}
	var sb strings.Builder
	info.WriteToSlowLog(&sb)
	return cnt, info.FormatForExplain(), sb.String()
}

func cdRealColRC(args []json.RawMessage) (any, error) {
	// args: [colSpec, rc, mc, ranges, pkIsHandle, fix47400, optObj, eqDatum]
	var spec cdRealColSpec
	mustUnmarshal(args[0], &spec)
	rc := cdInt(args[1])
	mc := cdInt(args[2])
	ranges := cdRanges(args[3])
	pkIsHandle := cdBool(args[4])
	fix47400 := cdBool(args[5])
	optObj := cdStr(args[6])
	eqDatum := cdDatum(args[7])

	col := cdBuildRealColumn(&spec)
	coll := statistics.NewHistColl(100, true, rc, mc, 1, 0)
	if !spec.OmitCol {
		coll.SetCol(spec.UID, col)
	}
	coll.UniqueID2colInfoID = map[int64]int64{spec.UID: spec.ID}

	sctx := cdSctx()
	cardinality.GetTblInfoForUsedStatsByPhysicalID = func(_ planctx.PlanContext, id int64) (string, *model.TableInfo) {
		return fmt.Sprintf("tableID %d", id), nil
	}
	if spec.PreSeed {
		em := statistics.NewColAndIndexExistenceMap(1, 0)
		if spec.HasAnalyzed {
			em.InsertCol(spec.ID, true)
		}
		sctx.GetSessionVars().StmtCtx.GetUsedStatsInfo(true).RecordUsedInfo(100, &stmtctx.UsedStatsInfoForTable{
			Name:          "t1",
			Version:       42,
			RealtimeCount: rc,
			ModifyCount:   mc,
			TblInfo: &model.TableInfo{
				ID:      100,
				Name:    pmodel.NewCIStr("t1"),
				Columns: []*model.ColumnInfo{col.Info},
			},
			ColAndIdxStatus: em,
		})
	}
	sctx.GetSessionVars().OptObjective = optObj
	if fix47400 {
		sctx.GetSessionVars().OptimizerFixControl = map[uint64]string{fixcontrol.Fix47400: "ON"}
	}

	var res float64
	var err error
	if pkIsHandle {
		res, err = cardinality.GetRowCountByIntColumnRanges(sctx, coll, spec.UID, ranges)
	} else {
		res, err = cardinality.GetRowCountByColumnRanges(sctx, coll, spec.UID, ranges)
	}
	if err != nil {
		return nil, err
	}

	tbl := &statistics.Table{HistColl: *coll}
	eqRes, err := cardinality.ColumnEqualRowCount(sctx, tbl, eqDatum, spec.UID)
	if err != nil {
		return nil, err
	}
	usedCnt, explainFmt, slowLog := cdUsedStatsSummary(sctx.GetSessionVars().StmtCtx)
	return []any{cdF(res), cdF(eqRes), usedCnt, explainFmt, slowLog}, nil
}

type cdRealIdxSpec struct {
	ID          int64                `json:"id"`
	Unique      bool                 `json:"unique"`
	ColIDs      []int64              `json:"cids"`
	StatsVer    int64                `json:"ver"`
	NDV         int64                `json:"ndv"`
	NullCnt     int64                `json:"null"`
	Buckets     [][]json.RawMessage  `json:"bkts"` // [loHex, hiHex, cnt, rep, ndv]
	TopN        [][2]json.RawMessage `json:"topn"`
	CMS         *cdCMSInput          `json:"cms"`
	Evicted     bool                 `json:"evicted,omitempty"`
	OmitIdx     bool                 `json:"omitIdx,omitempty"`
	PreSeed     bool                 `json:"preSeed,omitempty"`
	HasAnalyzed bool                 `json:"hasAnalyzed,omitempty"`
}

func cdBuildRealIndex(spec *cdRealIdxSpec) *statistics.Index {
	tp := types.NewFieldType(mysql.TypeBlob)
	hg := statistics.NewHistogram(spec.ID, spec.NDV, spec.NullCnt, 1, tp, len(spec.Buckets), 0)
	cum := int64(0)
	for _, b := range spec.Buckets {
		loB, _ := hex.DecodeString(cdStr(b[0]))
		hiB, _ := hex.DecodeString(cdStr(b[1]))
		lo, hi := types.NewBytesDatum(loB), types.NewBytesDatum(hiB)
		cnt, rep, bndv := cdInt(b[2]), cdInt(b[3]), cdInt(b[4])
		cum += cnt
		hg.AppendBucketWithNDV(&lo, &hi, cum, rep, bndv)
	}
	hg.PreCalculateScalar()
	idxCols := make([]*model.IndexColumn, len(spec.ColIDs))
	for i := range spec.ColIDs {
		idxCols[i] = &model.IndexColumn{
			Name:   pmodel.NewCIStr(fmt.Sprintf("c%d", i+1)),
			Offset: i,
			Length: types.UnspecifiedLength,
		}
	}
	topN := cdTopNFromItems(spec.TopN)
	cm, _ := cdBuildCMSFromInput(spec.CMS)
	st := statistics.NewStatsFullLoadStatus()
	if spec.Evicted {
		st = statistics.NewStatsAllEvictedStatus()
	}
	return &statistics.Index{
		PhysicalID:        100,
		Histogram:         *hg,
		TopN:              topN,
		CMSketch:          cm,
		StatsVer:          spec.StatsVer,
		StatsLoadedStatus: st,
		Info: &model.IndexInfo{
			ID:      spec.ID,
			Name:    pmodel.NewCIStr(fmt.Sprintf("idx%d", spec.ID)),
			Unique:  spec.Unique,
			Columns: idxCols,
			State:   model.StatePublic,
		},
	}
}

func cdRealIdxRC(args []json.RawMessage) (any, error) {
	// args: [idxSpec, colSpecs, rc, mc, ranges, fix47400, optObj]
	var idxSpec cdRealIdxSpec
	mustUnmarshal(args[0], &idxSpec)
	var colSpecs []cdRealColSpec
	mustUnmarshal(args[1], &colSpecs)
	rc := cdInt(args[2])
	mc := cdInt(args[3])
	ranges := cdRanges(args[4])
	fix47400 := cdBool(args[5])
	optObj := cdStr(args[6])

	idx := cdBuildRealIndex(&idxSpec)
	coll := statistics.NewHistColl(100, true, rc, mc, len(colSpecs), 1)
	if !idxSpec.OmitIdx {
		coll.SetIdx(idxSpec.ID, idx)
	}
	coll.Idx2ColUniqueIDs = map[int64][]int64{idxSpec.ID: idxSpec.ColIDs}
	coll.ColUniqueID2IdxIDs = map[int64][]int64{}
	if len(idxSpec.ColIDs) > 0 {
		coll.ColUniqueID2IdxIDs[idxSpec.ColIDs[0]] = []int64{idxSpec.ID}
	}
	coll.UniqueID2colInfoID = map[int64]int64{}
	var tblCols []*model.ColumnInfo
	for i := range colSpecs {
		c := cdBuildRealColumn(&colSpecs[i])
		coll.SetCol(colSpecs[i].UID, c)
		coll.UniqueID2colInfoID[colSpecs[i].UID] = colSpecs[i].ID
		tblCols = append(tblCols, c.Info)
	}

	sctx := cdSctx()
	cardinality.GetTblInfoForUsedStatsByPhysicalID = func(_ planctx.PlanContext, id int64) (string, *model.TableInfo) {
		return fmt.Sprintf("tableID %d", id), nil
	}
	if idxSpec.PreSeed {
		em := statistics.NewColAndIndexExistenceMap(len(tblCols), 1)
		if idxSpec.HasAnalyzed {
			em.InsertIndex(idxSpec.ID, true)
		}
		sctx.GetSessionVars().StmtCtx.GetUsedStatsInfo(true).RecordUsedInfo(100, &stmtctx.UsedStatsInfoForTable{
			Name:          "t1",
			Version:       42,
			RealtimeCount: rc,
			ModifyCount:   mc,
			TblInfo: &model.TableInfo{
				ID:      100,
				Name:    pmodel.NewCIStr("t1"),
				Columns: tblCols,
				Indices: []*model.IndexInfo{idx.Info},
			},
			ColAndIdxStatus: em,
		})
	}
	sctx.GetSessionVars().OptObjective = optObj
	if fix47400 {
		sctx.GetSessionVars().OptimizerFixControl = map[uint64]string{fixcontrol.Fix47400: "ON"}
	}

	res, err := cardinality.GetRowCountByIndexRanges(sctx, coll, idxSpec.ID, ranges, nil)
	if err != nil {
		return nil, err
	}
	usedCnt, explainFmt, slowLog := cdUsedStatsSummary(sctx.GetSessionVars().StmtCtx)
	return []any{cdF(res), usedCnt, explainFmt, slowLog}, nil
}

func cdFilterSel(args []json.RawMessage) (any, error) {
	// args: [colSpec, useIdxOnly, rc, mc, exprSpec]
	var spec cdRealColSpec
	mustUnmarshal(args[0], &spec)
	useIdxOnly := cdBool(args[1])
	rc := cdInt(args[2])
	mc := cdInt(args[3])

	sctx := cdSctx()
	sctx.GetSessionVars().DefaultStrMatchSelectivity = 0
	tp := cdFieldType(spec.Tp)
	col := &expression.Column{
		ID:       spec.ID,
		UniqueID: spec.UID,
		Index:    3, // non-zero to verify index=0 remapping without mutating caller
		RetType:  tp,
	}
	coll := statistics.NewHistColl(100, true, rc, mc, 1, 1)
	if useIdxOnly {
		// Put stats on a single-column index instead of column to exercise findAvailableStatsForCol index path
		c := cdBuildRealColumn(&spec)
		idx := &statistics.Index{
			PhysicalID:        100,
			Histogram:         *c.Histogram.Copy(),
			TopN:              c.TopN.Copy(),
			StatsVer:          c.StatsVer,
			StatsLoadedStatus: statistics.NewStatsFullLoadStatus(),
			Info: &model.IndexInfo{
				ID: 1, Name: pmodel.NewCIStr("idx_c"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("c1"), Offset: 0, Length: types.UnspecifiedLength}},
				State:   model.StatePublic,
			},
		}
		coll.SetIdx(1, idx)
		coll.Idx2ColUniqueIDs = map[int64][]int64{1: {spec.UID}}
		coll.ColUniqueID2IdxIDs = map[int64][]int64{spec.UID: {1}}
	} else {
		coll.SetCol(spec.UID, cdBuildRealColumn(&spec))
	}

	expr := cdExpr(sctx, []*expression.Column{col}, args[4])
	if expr == nil {
		return "nilexpr", nil
	}
	ok, sel, err := cardinality.GetSelectivityByFilter(sctx, coll, []expression.Expression{expr})
	if err != nil {
		return []any{ok, cdF(sel), cdErr(err)}, nil
	}
	return []any{ok, cdF(sel), nil}, nil
}

func cdCrossEst(args []json.RawMessage) (any, error) {
	// args: [isIndex, colSpecs, extCorr, rc, mc, dsRowCount, pathCountAfterAccess, expectedCnt, desc, filterExprs, orderRatio, corrThreshold, corrExpFactor]
	isIndex := cdBool(args[0])
	var colSpecs []cdRealColSpec
	mustUnmarshal(args[1], &colSpecs)
	extCorr := parseGoFloat(cdStr(args[2]))
	rc := cdInt(args[3])
	mc := cdInt(args[4])
	dsRowCount := parseGoFloat(cdStr(args[5]))
	countAfterAccess := parseGoFloat(cdStr(args[6]))
	expectedCnt := parseGoFloat(cdStr(args[7]))
	desc := cdBool(args[8])
	var es []json.RawMessage
	mustUnmarshal(args[9], &es)
	orderRatio := parseGoFloat(cdStr(args[10]))
	corrThreshold := parseGoFloat(cdStr(args[11]))
	corrExpFactor := cdInt(args[12])

	sctx := cdSctx()
	sctx.GetSessionVars().EnableCorrelationAdjustment = true
	sctx.GetSessionVars().EnableExtendedStats = true
	sctx.GetSessionVars().CorrelationThreshold = corrThreshold
	sctx.GetSessionVars().CorrelationExpFactor = int(corrExpFactor)
	sctx.GetSessionVars().OptOrderingIdxSelRatio = orderRatio

	coll := statistics.NewHistColl(100, true, rc, mc, len(colSpecs), 0)
	coll.UniqueID2colInfoID = map[int64]int64{}
	exprCols := make([]*expression.Column, len(colSpecs))
	for i := range colSpecs {
		c := cdBuildRealColumn(&colSpecs[i])
		coll.SetCol(colSpecs[i].ID, c)
		coll.UniqueID2colInfoID[colSpecs[i].UID] = colSpecs[i].ID
		exprCols[i] = &expression.Column{
			ID:       colSpecs[i].ID,
			UniqueID: colSpecs[i].UID,
			Index:    i,
			RetType:  cdFieldType(colSpecs[i].Tp),
		}
	}
	tbl := &statistics.Table{HistColl: *coll}
	if isIndex && len(colSpecs) >= 2 {
		ext := statistics.NewExtendedStatsColl()
		ext.Stats["corr_1_2"] = &statistics.ExtendedStatsItem{
			ColIDs:     []int64{colSpecs[0].ID, colSpecs[1].ID},
			Tp:         ast.StatsTypeCorrelation,
			ScalarVals: extCorr,
		}
		tbl.ExtendedStats = ext
	}

	// Query HistColl keyed by UniqueID
	qColl := statistics.NewHistColl(100, true, rc, mc, len(colSpecs), 0)
	qColl.UniqueID2colInfoID = map[int64]int64{}
	for i := range colSpecs {
		qColl.SetCol(colSpecs[i].UID, tbl.GetCol(colSpecs[i].ID))
		qColl.UniqueID2colInfoID[colSpecs[i].UID] = colSpecs[i].ID
	}

	filters := make([]expression.Expression, 0, len(es))
	for _, e := range es {
		x := cdExpr(sctx, exprCols, e)
		if x == nil {
			return "nilexpr", nil
		}
		filters = append(filters, x)
	}
	dsStats := &property.StatsInfo{RowCount: dsRowCount, HistColl: qColl}
	tblStats := &property.StatsInfo{RowCount: float64(rc), HistColl: qColl}
	path := &util.AccessPath{
		CountAfterAccess: countAfterAccess,
		TableFilters:     filters,
	}
	if isIndex {
		path.FullIdxCols = exprCols[:1]
		res := cardinality.AdjustRowCountForIndexScanByLimit(sctx, dsStats, tblStats, tbl, path, expectedCnt, desc)
		return cdF(res), nil
	}
	res := cardinality.AdjustRowCountForTableScanByLimit(sctx, dsStats, tblStats, tbl, path, expectedCnt, desc)
	return cdF(res), nil
}

// ---------------------------------------------------------------- generators

func cdEncodeKeyHex(ds ...types.Datum) string {
	b, err := codec.EncodeKey(time.UTC, nil, ds...)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func cdMakeCMSInput(rng *rand.Rand, d, w int32, defVal uint64, samples [][]byte) *cdCMSInput {
	cm := statistics.NewCMSketch(d, w)
	for _, s := range samples {
		cm.InsertBytesByCount(s, uint64(1+rng.IntN(20)))
	}
	proto := statistics.CMSketchToProto(cm, nil)
	rows := make([][]uint32, len(proto.Rows))
	for i, r := range proto.Rows {
		rows[i] = r.Counters
	}
	return &cdCMSInput{Depth: d, Width: w, DefaultVal: defVal, Rows: rows}
}

func cardinalityGenerateP2(g *vec.Gen, rng *rand.Rand) {
	// 1. cms_topn_fm: CMSketch, TopN, FMSketch, DatumMapCache
	for i := 0; i < 160; i++ {
		w := int32([]int{8, 16, 32}[rng.IntN(3)])
		d := int32([]int{3, 5}[rng.IntN(2)])
		defVal := uint64([]int{0, 1, 5, 25}[rng.IntN(4)])
		var samples [][]byte
		var topItems [][2]any
		var qDatums []any
		var qHexes []string
		isIndex := i%3 == 0
		cacheTp := []byte{mysql.TypeLonglong, mysql.TypeVarchar, mysql.TypeFloat, mysql.TypeDatetime}[i%4]
		for k := 0; k < 4; k++ {
			var dv types.Datum
			switch cacheTp {
			case mysql.TypeLonglong:
				dv = types.NewIntDatum(int64(rng.IntN(40) - 10))
			case mysql.TypeVarchar:
				dv = types.NewStringDatum(fmt.Sprintf("s%02d", rng.IntN(30)))
			case mysql.TypeFloat:
				dv = types.NewFloat32Datum(float32(rng.IntN(50)) / 2.0)
			case mysql.TypeDatetime:
				t := types.NewTime(types.FromDate(2024, 1+rng.IntN(12), 1+rng.IntN(28), rng.IntN(24), rng.IntN(60), 0, 0), mysql.TypeDatetime, 0)
				dv = types.NewTimeDatum(t)
			}
			enc, err := codec.EncodeKey(time.UTC, nil, dv)
			if err != nil {
				panic(err)
			}
			samples = append(samples, enc)
			if k < 3 {
				topItems = append(topItems, [2]any{hex.EncodeToString(enc), uint64(5 + rng.IntN(50))})
			}
			qHexes = append(qHexes, hex.EncodeToString(enc))
			switch dv.Kind() {
			case types.KindInt64:
				qDatums = append(qDatums, cdD("i", dv.GetInt64()))
			case types.KindString:
				qDatums = append(qDatums, cdD("s", dv.GetString()))
			case types.KindFloat32:
				qDatums = append(qDatums, cdD("f", fstr(float64(dv.GetFloat32()))))
			case types.KindMysqlTime:
				qDatums = append(qDatums, cdD("dt", dv.GetMysqlTime().String()))
			}
		}
		qHexes = append(qHexes, hex.EncodeToString([]byte{0x00, 0x01, 0xff}))
		var cmsIn *cdCMSInput
		if i%5 != 0 {
			cmsIn = cdMakeCMSInput(rng, d, w, defVal, samples)
		}
		fmMask := uint64([]uint64{0, 1, 3, 7, 15}[rng.IntN(5)])
		fmHashes := make([]uint64, rng.IntN(6))
		for j := range fmHashes {
			fmHashes[j] = rng.Uint64() &^ fmMask
		}
		g.Add("rand/cms_topn_fm", "cms_topn_fm", cmsIn, topItems, qDatums, qHexes, fmMask, fmHashes, int64(cacheTp), isIndex)
	}

	// 2. hist_p2: DecodeTo, ConvertTo, OutOfRangeRowCount, SplitRange, EnumRangeValues, lifecycle helpers
	histTypes := []string{"int", "uint", "double", "varchar", "decimal", "datetime", "duration"}
	for i := 0; i < 160; i++ {
		tp := histTypes[i%len(histTypes)]
		bkts := [][]any{}
		switch tp {
		case "int":
			base := int64(rng.IntN(20) - 10)
			for b := 0; b < 3; b++ {
				lo := base + int64(b*20)
				hi := lo + 10 + int64(rng.IntN(8))
				bkts = append(bkts, []any{cdD("i", lo), cdD("i", hi), int64(10 + rng.IntN(30)), int64(1 + rng.IntN(5)), int64(2 + rng.IntN(5))})
			}
		case "uint":
			base := uint64(rng.IntN(20))
			for b := 0; b < 3; b++ {
				lo := base + uint64(b*20)
				hi := lo + 10 + uint64(rng.IntN(8))
				bkts = append(bkts, []any{cdD("u", lo), cdD("u", hi), int64(10 + rng.IntN(30)), int64(1 + rng.IntN(5)), int64(2 + rng.IntN(5))})
			}
		case "double":
			for b := 0; b < 3; b++ {
				lo := float64(b*10) + 0.5
				hi := lo + 8.5
				bkts = append(bkts, []any{cdD("f", fstr(lo)), cdD("f", fstr(hi)), int64(15 + rng.IntN(20)), int64(2), int64(4)})
			}
		case "varchar":
			for b := 0; b < 3; b++ {
				lo := fmt.Sprintf("k%02d", b*10)
				hi := fmt.Sprintf("k%02d", b*10+8)
				bkts = append(bkts, []any{cdD("s", lo), cdD("s", hi), int64(15 + rng.IntN(20)), int64(2), int64(4)})
			}
		case "decimal":
			for b := 0; b < 3; b++ {
				lo := fmt.Sprintf("%d.25", b*10)
				hi := fmt.Sprintf("%d.75", b*10+8)
				bkts = append(bkts, []any{cdD("dec", lo), cdD("dec", hi), int64(15 + rng.IntN(20)), int64(2), int64(4)})
			}
		case "datetime":
			for b := 0; b < 3; b++ {
				lo := fmt.Sprintf("2024-0%d-01 00:00:00", 1+b*2)
				hi := fmt.Sprintf("2024-0%d-15 00:00:00", 1+b*2)
				bkts = append(bkts, []any{cdD("dt", lo), cdD("dt", hi), int64(15 + rng.IntN(20)), int64(2), int64(4)})
			}
		case "duration":
			for b := 0; b < 3; b++ {
				lo := fmt.Sprintf("0%d:00:00", 1+b*2)
				hi := fmt.Sprintf("0%d:30:00", 1+b*2)
				bkts = append(bkts, []any{cdD("dur", lo), cdD("dur", hi), int64(15 + rng.IntN(20)), int64(2), int64(4)})
			}
		}
		var oorRanges, splitRanges []any
		var enumLo, enumHi any
		switch tp {
		case "int":
			oorRanges = []any{
				[]any{[]any{cdD("i", -100)}, []any{cdD("i", -20)}, false, false, []string{"binary"}},
				[]any{[]any{cdD("i", 60)}, []any{cdD("i", 200)}, false, false, []string{"binary"}},
				[]any{[]any{cdD("i", -50)}, []any{cdD("i", 150)}, false, false, []string{"binary"}},
			}
			splitRanges = []any{[]any{[]any{cdD("i", -5)}, []any{cdD("i", 55)}, false, false, []string{"binary"}}}
			enumLo, enumHi = cdD("i", int64(rng.IntN(10)-5)), cdD("i", int64(rng.IntN(15)-2))
		case "uint":
			oorRanges = []any{
				[]any{[]any{cdD("min", nil)}, []any{cdD("u", uint64(5))}, false, false, []string{"binary"}},
				[]any{[]any{cdD("u", uint64(80))}, []any{cdD("u", uint64(200))}, false, false, []string{"binary"}},
			}
			splitRanges = []any{[]any{[]any{cdD("u", uint64(0))}, []any{cdD("u", uint64(70))}, false, false, []string{"binary"}}}
			enumLo, enumHi = cdD("u", uint64(rng.IntN(5))), cdD("u", uint64(rng.IntN(12)))
		case "double":
			oorRanges = []any{[]any{[]any{cdD("f", "-20.0")}, []any{cdD("f", "50.0")}, false, false, []string{"binary"}}}
			splitRanges = []any{[]any{[]any{cdD("f", "0.0")}, []any{cdD("f", "35.0")}, false, false, []string{"binary"}}}
			enumLo, enumHi = cdD("f", "1.0"), cdD("f", "5.0")
		case "varchar":
			oorRanges = []any{[]any{[]any{cdD("s", "a00")}, []any{cdD("s", "z99")}, false, false, []string{"utf8mb4_bin"}}}
			splitRanges = []any{[]any{[]any{cdD("s", "k00")}, []any{cdD("s", "k25")}, false, false, []string{"utf8mb4_bin"}}}
			enumLo, enumHi = cdD("s", "a"), cdD("s", "d")
		case "decimal":
			oorRanges = []any{[]any{[]any{cdD("dec", "-10.00")}, []any{cdD("dec", "60.00")}, false, false, []string{"binary"}}}
			splitRanges = []any{[]any{[]any{cdD("dec", "0.00")}, []any{cdD("dec", "30.00")}, false, false, []string{"binary"}}}
			enumLo, enumHi = cdD("dec", "1.0"), cdD("dec", "5.0")
		case "datetime":
			oorRanges = []any{[]any{[]any{cdD("dt", "2023-01-01 00:00:00")}, []any{cdD("dt", "2025-12-31 00:00:00")}, false, false, []string{"binary"}}}
			splitRanges = []any{[]any{[]any{cdD("dt", "2024-01-01 00:00:00")}, []any{cdD("dt", "2024-06-01 00:00:00")}, false, false, []string{"binary"}}}
			enumLo, enumHi = cdD("dt", "2024-01-01 00:00:00"), cdD("dt", "2024-01-01 00:00:04")
		case "duration":
			oorRanges = []any{[]any{[]any{cdD("dur", "00:00:00")}, []any{cdD("dur", "10:00:00")}, false, false, []string{"binary"}}}
			splitRanges = []any{[]any{[]any{cdD("dur", "01:00:00")}, []any{cdD("dur", "06:00:00")}, false, false, []string{"binary"}}}
			enumLo, enumHi = cdD("dur", "01:00:00"), cdD("dur", "01:00:05")
		}
		optObj := variable.OptObjectiveModerate
		if i%4 == 0 {
			optObj = variable.OptObjectiveDeterminate
		}
		mc := int64([]int{0, 5, 40, 120}[rng.IntN(4)])
		rc := int64(100 + rng.IntN(200))
		convTp := "varchar"
		if tp == "varchar" {
			convTp = "varchar"
		}
		g.Add("rand/hist_p2", "hist_p2", tp, bkts, int64(15+rng.IntN(20)), int64(rng.IntN(10)), rc, mc, optObj,
			oorRanges, splitRanges, enumLo, enumHi, rng.IntN(2) == 0, rng.IntN(2) == 0, convTp, int64(1+i%2))
	}

	// 3. real_col_rc: real column estimation (v1 + v2, CMSketch, TopN, Histogram, OOR, EnumRangeValues, Fix47400)
	for i := 0; i < 220; i++ {
		ver := int64(2)
		if i%3 == 0 {
			ver = 1
		}
		tp := []string{"int", "uint", "varchar", "double"}[i%4]
		if i%5 == 0 {
			tp = "int"
		}
		pkIsHandle := tp == "int" && i%5 == 0
		var bkts [][]any
		var topItems [][2]any
		var samples [][]byte
		var ranges []any
		var eqDatum any
		switch tp {
		case "int":
			for b := 0; b < 4; b++ {
				lo := int64(b * 25)
				hi := lo + 20
				bkts = append(bkts, []any{cdD("i", lo), cdD("i", hi), int64(30 + rng.IntN(20)), int64(2 + rng.IntN(6)), int64(4 + rng.IntN(5))})
				enc, _ := codec.EncodeKey(time.UTC, nil, types.NewIntDatum(lo+3))
				samples = append(samples, enc)
			}
			for _, v := range []int64{5, 35, 65} {
				topItems = append(topItems, [2]any{cdEncodeKeyHex(types.NewIntDatum(v)), uint64(25 + rng.IntN(30))})
			}
			lo1 := int64(rng.IntN(120) - 20)
			hi1 := lo1 + int64([]int{0, 3, 15, 50}[rng.IntN(4)])
			ranges = []any{
				[]any{[]any{cdD("i", lo1)}, []any{cdD("i", hi1)}, rng.IntN(2) == 0, rng.IntN(2) == 0, []string{"binary"}},
			}
			if i%4 == 0 {
				ranges = append(ranges, []any{[]any{cdD("null", nil)}, []any{cdD("i", int64(30))}, false, true, []string{"binary"}})
			}
			eqDatum = cdD("i", []int64{5, 20, 42, 999}[rng.IntN(4)])
		case "uint":
			for b := 0; b < 3; b++ {
				lo := uint64(10 + b*30)
				hi := lo + 25
				bkts = append(bkts, []any{cdD("u", lo), cdD("u", hi), int64(30), int64(3), int64(5)})
				enc, _ := codec.EncodeKey(time.UTC, nil, types.NewUintDatum(lo+1))
				samples = append(samples, enc)
			}
			topItems = append(topItems, [2]any{cdEncodeKeyHex(types.NewUintDatum(15)), uint64(40)})
			lo1 := uint64(rng.IntN(120))
			hi1 := lo1 + uint64([]int{0, 4, 40}[rng.IntN(3)])
			ranges = []any{[]any{[]any{cdD("u", lo1)}, []any{cdD("u", hi1)}, rng.IntN(2) == 0, rng.IntN(2) == 0, []string{"binary"}}}
			eqDatum = cdD("u", uint64([]int{15, 35, 200}[rng.IntN(3)]))
		case "varchar":
			for b := 0; b < 3; b++ {
				lo := fmt.Sprintf("a%02d", b*10)
				hi := fmt.Sprintf("a%02d", b*10+8)
				bkts = append(bkts, []any{cdD("s", lo), cdD("s", hi), int64(25), int64(3), int64(4)})
				enc, _ := codec.EncodeKey(time.UTC, nil, types.NewStringDatum(lo))
				samples = append(samples, enc)
			}
			topItems = append(topItems, [2]any{cdEncodeKeyHex(types.NewStringDatum("a05")), uint64(35)})
			ranges = []any{[]any{[]any{cdD("s", "a02")}, []any{cdD("s", "a25")}, rng.IntN(2) == 0, rng.IntN(2) == 0, []string{"utf8mb4_bin"}}}
			eqDatum = cdD("s", []string{"a05", "a08", "z99"}[rng.IntN(3)])
		case "double":
			for b := 0; b < 3; b++ {
				lo := float64(b * 20)
				hi := lo + 15.0
				bkts = append(bkts, []any{cdD("f", fstr(lo)), cdD("f", fstr(hi)), int64(25), int64(3), int64(5)})
				enc, _ := codec.EncodeKey(time.UTC, nil, types.NewFloat64Datum(lo+1))
				samples = append(samples, enc)
			}
			topItems = append(topItems, [2]any{cdEncodeKeyHex(types.NewFloat64Datum(10.0)), uint64(30)})
			ranges = []any{[]any{[]any{cdD("f", "-10.0")}, []any{cdD("f", "80.0")}, false, false, []string{"binary"}}}
			eqDatum = cdD("f", []string{"10", "15", "99.5"}[rng.IntN(3)])
		}
		var cmsIn *cdCMSInput
		if ver == 1 {
			cmsIn = cdMakeCMSInput(rng, 3, 16, uint64(rng.IntN(5)), samples)
		}
		if i%11 == 0 {
			// Exercise all-NDV-in-TopN branch (empty histogram, TopN only)
			bkts = nil
		}
		ndv := int64(len(topItems) + len(bkts)*4)
		if i%13 == 0 {
			ndv = int64(len(topItems))
		}
		spec := map[string]any{
			"id": 1, "uid": 101, "tp": tp, "handle": pkIsHandle, "ver": ver,
			"ndv": ndv, "null": int64(rng.IntN(15)), "bkts": bkts, "topn": topItems, "cms": cmsIn,
		}
		if i >= 200 {
			switch i % 4 {
			case 0:
				// AllEvicted without pre-seeded UsedStatsInfoForTable (exercises GetUsedInfo == nil + GetTblInfoForUsedStatsByPhysicalID)
				spec["evicted"] = true
			case 1:
				// AllEvicted with pre-seeded UsedStatsInfoForTable (exercises FormatForExplain / WriteToSlowLog)
				spec["evicted"] = true
				spec["preSeed"] = true
			case 2:
				// Missing column with HasAnalyzed == true -> "unInitialized"
				spec["omitCol"] = true
				spec["preSeed"] = true
				spec["hasAnalyzed"] = true
			case 3:
				// Missing column with HasAnalyzed == false -> "missing"
				spec["omitCol"] = true
				spec["preSeed"] = true
			}
		}
		rc := int64(200 + rng.IntN(300))
		mc := int64([]int{0, 10, 60, 150}[rng.IntN(4)])
		optObj := variable.OptObjectiveModerate
		if i%6 == 0 {
			optObj = variable.OptObjectiveDeterminate
		}
		g.Add("rand/real_col_rc", "real_col_rc", spec, rc, mc, ranges, pkIsHandle, i%7 == 0, optObj, eqDatum)
	}

	// 4. real_idx_rc: real index estimation (v1 + v2, single-col & multi-col, unique & non-unique, expBackoff, crossValidation, OOR, matchPrefix)
	for i := 0; i < 260; i++ {
		ver := int64(2)
		if i%3 == 0 {
			ver = 1
		}
		multiCol := i%2 == 1
		unique := i%5 == 0
		var colIDs []int64
		var colSpecs []map[string]any
		var bkts [][]any
		var topItems [][2]any
		var samples [][]byte
		var ranges []any

		if !multiCol {
			colIDs = []int64{101}
			var colBkts [][]any
			for b := 0; b < 3; b++ {
				lo := int64(b * 30)
				hi := lo + 25
				loH := cdEncodeKeyHex(types.NewIntDatum(lo))
				hiH := cdEncodeKeyHex(types.NewIntDatum(hi))
				bkts = append(bkts, []any{loH, hiH, int64(35), int64(3), int64(5)})
				colBkts = append(colBkts, []any{cdD("i", lo), cdD("i", hi), int64(35), int64(3), int64(5)})
				enc, _ := codec.EncodeKey(time.UTC, nil, types.NewIntDatum(lo+2))
				samples = append(samples, enc)
			}
			topItems = append(topItems, [2]any{cdEncodeKeyHex(types.NewIntDatum(10)), uint64(30)})
			colSpecs = append(colSpecs, map[string]any{
				"id": 1, "uid": 101, "tp": "int", "ver": ver, "ndv": int64(20), "null": int64(5),
				"bkts": colBkts, "topn": topItems,
			})
			switch i % 6 {
			case 0: // point
				v := int64([]int{10, 25, 40, 500}[rng.IntN(4)])
				ranges = []any{[]any{[]any{cdD("i", v)}, []any{cdD("i", v)}, false, false, []string{"binary"}}}
			case 1: // [NULL, NULL]
				ranges = []any{[]any{[]any{cdD("null", nil)}, []any{cdD("null", nil)}, false, false, []string{"binary"}}}
			case 2: // small range (v1 enum)
				lo := int64(10 + rng.IntN(30))
				ranges = []any{[]any{[]any{cdD("i", lo)}, []any{cdD("i", lo+3)}, rng.IntN(2) == 0, rng.IntN(2) == 0, []string{"binary"}}}
			default: // wider range / out-of-range
				lo := int64(rng.IntN(120) - 20)
				hi := lo + int64(20+rng.IntN(100))
				ranges = []any{[]any{[]any{cdD("i", lo)}, []any{cdD("i", hi)}, rng.IntN(2) == 0, rng.IntN(2) == 0, []string{"binary"}}}
			}
		} else {
			colIDs = []int64{101, 102, 103}
			for cIdx := 0; cIdx < 3; cIdx++ {
				var colBkts [][]any
				for b := 0; b < 3; b++ {
					lo := int64(b * 20)
					hi := lo + 15
					colBkts = append(colBkts, []any{cdD("i", lo), cdD("i", hi), int64(30), int64(2), int64(4)})
				}
				colSpecs = append(colSpecs, map[string]any{
					"id": int64(cIdx + 1), "uid": int64(101 + cIdx), "tp": "int", "ver": ver,
					"ndv": int64(15 + cIdx*5), "null": int64(2), "bkts": colBkts,
				})
			}
			for b := 0; b < 3; b++ {
				loH := cdEncodeKeyHex(types.NewIntDatum(int64(b*20)), types.NewIntDatum(0), types.NewIntDatum(0))
				hiH := cdEncodeKeyHex(types.NewIntDatum(int64(b*20+15)), types.NewIntDatum(50), types.NewIntDatum(50))
				bkts = append(bkts, []any{loH, hiH, int64(40), int64(2), int64(6)})
				enc, _ := codec.EncodeKey(time.UTC, nil, types.NewIntDatum(int64(b*20)), types.NewIntDatum(5), types.NewIntDatum(5))
				samples = append(samples, enc)
			}
			topItems = append(topItems, [2]any{
				cdEncodeKeyHex(types.NewIntDatum(10), types.NewIntDatum(10), types.NewIntDatum(10)),
				uint64(25),
			})
			switch i % 5 {
			case 0: // 3-col full point
				a, b, c := int64(10), int64(rng.IntN(40)), int64(rng.IntN(40))
				ranges = []any{[]any{
					[]any{cdD("i", a), cdD("i", b), cdD("i", c)},
					[]any{cdD("i", a), cdD("i", b), cdD("i", c)},
					false, false, []string{"binary", "binary", "binary"},
				}}
			case 1: // prefix point (col1=10, col2 in [5, 25]) -> exercises expBackoff & v1 range
				ranges = []any{[]any{
					[]any{cdD("i", int64(10)), cdD("i", int64(5))},
					[]any{cdD("i", int64(10)), cdD("i", int64(25))},
					false, true, []string{"binary", "binary"},
				}}
			case 2: // 3-col prefix point + range -> exercises 3-col expBackoff
				ranges = []any{[]any{
					[]any{cdD("i", int64(10)), cdD("i", int64(15)), cdD("i", int64(5))},
					[]any{cdD("i", int64(10)), cdD("i", int64(15)), cdD("i", int64(35))},
					false, false, []string{"binary", "binary", "binary"},
				}}
			case 3: // prefix match on first col (matchPrefix)
				ranges = []any{[]any{
					[]any{cdD("i", int64(0))},
					[]any{cdD("i", int64(0))},
					false, false, []string{"binary"},
				}}
			default: // out-of-range multi-col
				ranges = []any{[]any{
					[]any{cdD("i", int64(100)), cdD("i", int64(10))},
					[]any{cdD("i", int64(200)), cdD("i", int64(50))},
					false, false, []string{"binary", "binary"},
				}}
			}
		}
		var cmsIn *cdCMSInput
		if ver == 1 {
			cmsIn = cdMakeCMSInput(rng, 3, 16, uint64(rng.IntN(5)), samples)
		}
		idxSpec := map[string]any{
			"id": 1, "unique": unique, "cids": colIDs, "ver": ver,
			"ndv": int64(25), "null": int64(4), "bkts": bkts, "topn": topItems, "cms": cmsIn,
		}
		if i >= 244 {
			switch i % 4 {
			case 0:
				idxSpec["evicted"] = true
			case 1:
				idxSpec["evicted"] = true
				idxSpec["preSeed"] = true
			case 2:
				idxSpec["omitIdx"] = true
				idxSpec["preSeed"] = true
				idxSpec["hasAnalyzed"] = true
			case 3:
				idxSpec["omitIdx"] = true
				idxSpec["preSeed"] = true
			}
		}
		rc := int64(200 + rng.IntN(250))
		mc := int64([]int{0, 15, 80}[rng.IntN(3)])
		optObj := variable.OptObjectiveModerate
		if i%7 == 0 {
			optObj = variable.OptObjectiveDeterminate
		}
		g.Add("rand/real_idx_rc", "real_idx_rc", idxSpec, colSpecs, rc, mc, ranges, i%8 == 0, optObj)
	}

	// 5. filter_sel: GetSelectivityByFilter + findAvailableStatsForCol (column & single-col index)
	for i := 0; i < 130; i++ {
		useIdx := i%3 == 0
		var bkts [][]any
		for b := 0; b < 4; b++ {
			lo := int64(b * 20)
			hi := lo + 15
			bkts = append(bkts, []any{cdD("i", lo), cdD("i", hi), int64(25), int64(2 + rng.IntN(5)), int64(4)})
		}
		topItems := [][2]any{
			{cdEncodeKeyHex(types.NewIntDatum(5)), uint64(30)},
			{cdEncodeKeyHex(types.NewIntDatum(25)), uint64(20)},
			{cdEncodeKeyHex(types.NewIntDatum(65)), uint64(15)},
		}
		ver := int64(2)
		if i%10 == 0 {
			ver = 1 // returns ok=false
		}
		spec := map[string]any{
			"id": 1, "uid": 101, "tp": "int", "ver": ver,
			"ndv": int64(20), "null": int64(rng.IntN(10)), "bkts": bkts, "topn": topItems,
		}
		var expr any
		switch i % 5 {
		case 0:
			expr = []any{"f", "gt", []any{"col", 0}, []any{"const", cdD("i", int64(rng.IntN(70)))}}
		case 1:
			expr = []any{"f", "lt", []any{"col", 0}, []any{"const", cdD("i", int64(rng.IntN(70)))}}
		case 2:
			expr = []any{"f", "eq", []any{"col", 0}, []any{"const", cdD("i", []int64{5, 25, 35, 65}[rng.IntN(4)])}}
		case 3:
			expr = []any{"f", "isnull", []any{"col", 0}}
		default:
			expr = []any{"f", "ne", []any{"col", 0}, []any{"const", cdD("i", int64(25))}}
		}
		g.Add("rand/filter_sel", "filter_sel", spec, useIdx, int64(200), int64(10), expr)
	}

	// 6. cross_est: AdjustRowCountForTableScanByLimit & AdjustRowCountForIndexScanByLimit with real stats & correlations
	for i := 0; i < 130; i++ {
		isIndex := i%2 == 1
		corr := []float64{0.95, -0.95, 0.5, -0.4, 0.99, 0.0}[i%6]
		var colSpecs []map[string]any
		for cIdx := 0; cIdx < 2; cIdx++ {
			var bkts [][]any
			for b := 0; b < 4; b++ {
				lo := int64(b * 25)
				hi := lo + 20
				bkts = append(bkts, []any{cdD("i", lo), cdD("i", hi), int64(50), int64(3), int64(5)})
			}
			cCorr := corr
			if cIdx == 0 && isIndex {
				cCorr = 0.0
			}
			colSpecs = append(colSpecs, map[string]any{
				"id": int64(cIdx + 1), "uid": int64(101 + cIdx), "tp": "int", "ver": int64(2),
				"ndv": int64(30), "null": int64(5), "bkts": bkts, "corr": cCorr,
			})
		}
		targetCol := 0
		if isIndex {
			targetCol = 1
		}
		var filters []any
		switch i % 4 {
		case 0:
			filters = []any{[]any{"f", "gt", []any{"col", targetCol}, []any{"const", cdD("i", int64(20+rng.IntN(50)))}}}
		case 1:
			filters = []any{[]any{"f", "lt", []any{"col", targetCol}, []any{"const", cdD("i", int64(30+rng.IntN(50)))}}}
		case 2:
			filters = []any{[]any{"f", "eq", []any{"col", targetCol}, []any{"const", cdD("i", int64(25))}}}
		default:
			filters = []any{
				[]any{"f", "gt", []any{"col", targetCol}, []any{"const", cdD("i", int64(10))}},
				[]any{"f", "lt", []any{"col", targetCol}, []any{"const", cdD("i", int64(80))}},
			}
		}
		rc := int64(200)
		dsRowCount := float64(50 + rng.IntN(100))
		countAfterAccess := float64(200)
		expectedCnt := float64([]int{1, 5, 25, 180}[rng.IntN(4)])
		orderRatio := []float64{0.0, 0.1, 0.5}[rng.IntN(3)]
		g.Add("rand/cross_est", "cross_est", isIndex, colSpecs, fstr(corr), rc, int64(0),
			fstr(dsRowCount), fstr(countAfterAccess), fstr(expectedCnt), i%3 == 0,
			filters, fstr(orderRatio), fstr(0.9), int64(1))
	}
}

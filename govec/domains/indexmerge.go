package domains

// Domain "indexmerge": block D12.11 (IndexMergeReaderExecutor, buildIndexMergeReader,
// buildNoRangeIndexMergeReader, IndexMergeRuntimeStat, pushedLimitCountingDown,
// partialIndexWorker, partialTableWorker, indexMergeProcessWorker, handleHeap,
// intersectionProcessWorker, intersectionCollectWorker, indexMergeTableScanWorker).
//
// Ops:
//   - "runtime_stat": tests IndexMergeRuntimeStat.{String, Clone, Merge, Tp} including
//     #990 (go-bug-kept L1 WaitTime doubling in Merge).
//   - "pushed_limit": calls Go pushedLimitCountingDown on multi-batch handle sequences.
//   - "index_merge_exec": executes real SQL IndexMerge queries on a bootstrapped mockstore
//     (asserting EXPLAIN uses IndexMerge) across Union, Ordered Union (ASC/DESC + LIMIT/OFFSET,
//     including #988 OFFSET+COUNT>1024 cases flagged by isIndexMerge1024Bug), TableScan partial
//     path (pruneTableWorkerTaskIdxRows), Intersection (2-way + LIMIT/OFFSET + table filter),
//     and dynamic partitioned tables (including all-partitions-pruned).

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"
	_ "unsafe" // go:linkname

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/kv"
	plannercore "github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/session"
	sessiontypes "github.com/pingcap/tidb/pkg/session/types"
	"github.com/pingcap/tidb/pkg/store/mockstore"
)

const indexmergeSeed = 20261209

func init() {
	vec.Register(&vec.Domain{
		Name:              "indexmerge",
		Seed:              indexmergeSeed,
		Coverage:          indexmergeCoverage,
		Blocks:            []string{"D12.11"},
		Exempt:            indexmergeExempt(),
		Gzip:              true,
		BootstrapsSession: true,
		Generate:          indexmergeGenerate,
		Exec:              indexmergeExec,
	})
}

var indexmergeCoverage = map[string]vec.Coverage{
	"runtime_stat": {
		Min: 30,
		GoFuncs: []string{
			"pkg/executor/index_merge_reader.go:IndexMergeRuntimeStat.String",
			"pkg/executor/index_merge_reader.go:IndexMergeRuntimeStat.Clone",
			"pkg/executor/index_merge_reader.go:IndexMergeRuntimeStat.Merge",
			"pkg/executor/index_merge_reader.go:IndexMergeRuntimeStat.Tp",
		},
	},
	"pushed_limit": {
		Min: 40,
		GoFuncs: []string{
			"pkg/executor/index_merge_reader.go:pushedLimitCountingDown",
		},
	},
	"index_merge_exec": {
		Min: 100,
		GoFuncs: []string{
			"pkg/executor/builder.go:buildNoRangeIndexMergeReader",
			"pkg/executor/builder.go:executorBuilder.buildIndexMergeReader",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.Open",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.Next",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.Close",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.buildPartialWorkerKVRanges",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.buildFinalTableReader",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.getPartitalPlanID",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.getTablePlanRootID",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.getResultTask",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.initRuntimeStats",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.startWorkers",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.startPartialIndexWorker",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.startPartialTableWorker",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.startIndexMergeProcessWorker",
			"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.startIndexMergeTableScanWorker",
			"pkg/executor/index_merge_reader.go:partialIndexWorker.fetchHandles",
			"pkg/executor/index_merge_reader.go:partialIndexWorker.extractTaskHandles",
			"pkg/executor/index_merge_reader.go:partialIndexWorker.buildTableTask",
			"pkg/executor/index_merge_reader.go:partialIndexWorker.getRetTpsForIndexScan",
			"pkg/executor/index_merge_reader.go:partialIndexWorker.needPartitionHandle",
			"pkg/executor/index_merge_reader.go:partialTableWorker.fetchHandles",
			"pkg/executor/index_merge_reader.go:partialTableWorker.extractTaskHandles",
			"pkg/executor/index_merge_reader.go:partialTableWorker.buildTableTask",
			"pkg/executor/index_merge_reader.go:partialTableWorker.getRetTpsForTableScan",
			"pkg/executor/index_merge_reader.go:partialTableWorker.needPartitionHandle",
			"pkg/executor/index_merge_reader.go:indexMergeProcessWorker.NewHandleHeap",
			"pkg/executor/index_merge_reader.go:indexMergeProcessWorker.pruneTableWorkerTaskIdxRows",
			"pkg/executor/index_merge_reader.go:indexMergeProcessWorker.fetchLoopUnion",
			"pkg/executor/index_merge_reader.go:indexMergeProcessWorker.fetchLoopUnionWithOrderBy",
			"pkg/executor/index_merge_reader.go:indexMergeProcessWorker.fetchLoopIntersection",
			"pkg/executor/index_merge_reader.go:handleHeap.Len",
			"pkg/executor/index_merge_reader.go:handleHeap.Less",
			"pkg/executor/index_merge_reader.go:handleHeap.Swap",
			"pkg/executor/index_merge_reader.go:handleHeap.Push",
			"pkg/executor/index_merge_reader.go:handleHeap.Pop",
			"pkg/executor/index_merge_reader.go:intersectionProcessWorker.doIntersectionPerPartition",
			"pkg/executor/index_merge_reader.go:intersectionProcessWorker.consumeMemDelta",
			"pkg/executor/index_merge_reader.go:intersectionCollectWorker.doIntersectionLimitAndDispatch",
			"pkg/executor/index_merge_reader.go:indexMergeTableScanWorker.pickAndExecTask",
			"pkg/executor/index_merge_reader.go:indexMergeTableScanWorker.executeTask",
		},
	},
}

func indexmergeExempt() map[string]string {
	return map[string]string{
		"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.Table":                               "trivial accessor (returns e.table); ported in crates/executor/src/index_merge.rs",
		"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.rebuildRangeForCorCol":               "correlated-column range rebuild inside Apply; ported in IndexMergeReaderExecutor::open_impl and verified via live TiKV/integration tests",
		"pkg/executor/index_merge_reader.go:IndexMergeReaderExecutor.waitPartialWorkersAndCloseFetchChan": "Go WaitGroup channel-close helper; replaced in Rust by dropping partial workers' mpsc::Sender clones",
		"pkg/executor/index_merge_reader.go:handleWorkerPanic":                                            "Go goroutine panic recovery wrapper; replaced in Rust by catch_unwind_future and unit-tested in crates/executor/src/index_merge.rs",
		"pkg/executor/index_merge_reader.go:indexMergeTableScanWorker.handleTableScanWorkerPanic":         "Go table-scan worker panic recovery wrapper; replaced in Rust by catch_unwind_future",
		"pkg/executor/index_merge_reader.go:indexMergeProcessWorker.fetchLoopIntersectionWithOrderBy":     "empty TODO stub in Go TiDB v8.5.8 (index_merge_reader.go:1569); startIndexMergeProcessWorker rejects intersection+keepOrder with an error",
		"pkg/executor/index_merge_reader.go:syncErr":                                                      "error channel delivery helper; exercised by Rust unit tests in crates/executor/src/index_merge.rs",
	}
}

//go:linkname imPushedLimitCountingDown github.com/pingcap/tidb/pkg/executor.pushedLimitCountingDown
func imPushedLimitCountingDown(pushedLimit *plannercore.PushedDownLimit, handles []kv.Handle) (bool, []kv.Handle)

// ---------------------------------------------------------------------------
// 1. runtime_stat
// ---------------------------------------------------------------------------

type imStatSpec struct {
	ProcessNs    int64 `json:"process_ns"`
	FetchIdxNs   int64 `json:"fetch_idx_ns"`
	WaitNs       int64 `json:"wait_ns"`
	FetchRowNs   int64 `json:"fetch_row_ns"`
	TableTaskNum int64 `json:"table_task_num"`
	Concurrency  int   `json:"concurrency"`
}

type imStatOut struct {
	Str1      string `json:"str1"`
	CloneStr  string `json:"clone_str"`
	MergedStr string `json:"merged_str"`
	Tp        int    `json:"tp"`
}

func imExecRuntimeStat(args []json.RawMessage) (any, error) {
	var a, b imStatSpec
	if err := json.Unmarshal(args[0], &a); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(args[1], &b); err != nil {
		return nil, err
	}
	s1 := &executor.IndexMergeRuntimeStat{
		IndexMergeProcess: time.Duration(a.ProcessNs),
		FetchIdxTime:      a.FetchIdxNs,
		WaitTime:          a.WaitNs,
		FetchRow:          a.FetchRowNs,
		TableTaskNum:      a.TableTaskNum,
		Concurrency:       a.Concurrency,
	}
	s2 := &executor.IndexMergeRuntimeStat{
		IndexMergeProcess: time.Duration(b.ProcessNs),
		FetchIdxTime:      b.FetchIdxNs,
		WaitTime:          b.WaitNs,
		FetchRow:          b.FetchRowNs,
		TableTaskNum:      b.TableTaskNum,
		Concurrency:       b.Concurrency,
	}
	str1 := s1.String()
	cloned := s1.Clone()
	s1.Merge(s2)
	return imStatOut{
		Str1:      str1,
		CloneStr:  cloned.String(),
		MergedStr: s1.String(),
		Tp:        s1.Tp(),
	}, nil
}

// ---------------------------------------------------------------------------
// 2. pushed_limit
// ---------------------------------------------------------------------------

type imPushedLimitStep struct {
	Next      bool    `json:"next"`
	Handles   []int64 `json:"handles"`
	RemOffset uint64  `json:"rem_offset"`
	RemCount  uint64  `json:"rem_count"`
}

func imExecPushedLimit(args []json.RawMessage) (any, error) {
	var offset, count uint64
	var batches [][]int64
	if err := json.Unmarshal(args[0], &offset); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(args[1], &count); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(args[2], &batches); err != nil {
		return nil, err
	}
	lim := &plannercore.PushedDownLimit{Offset: offset, Count: count}
	steps := make([]imPushedLimitStep, 0, len(batches))
	for _, b := range batches {
		hs := make([]kv.Handle, len(b))
		for i, v := range b {
			hs[i] = kv.IntHandle(v)
		}
		next, out := imPushedLimitCountingDown(lim, hs)
		res := make([]int64, len(out))
		for i, h := range out {
			res[i] = h.IntValue()
		}
		steps = append(steps, imPushedLimitStep{
			Next:      next,
			Handles:   res,
			RemOffset: lim.Offset,
			RemCount:  lim.Count,
		})
	}
	return steps, nil
}

// ---------------------------------------------------------------------------
// 3. index_merge_exec (live Go mockstore oracle)
// ---------------------------------------------------------------------------

type imExecSpec struct {
	Dataset   string `json:"dataset"` // "small60" | "part60" | "big1250"
	Mode      string `json:"mode"`    // "union" | "order_by_union" | "intersection"
	P0Kind    string `json:"p0_kind"` // "ia" | "ib" | "pk"
	P0Lo      int64  `json:"p0_lo"`
	P0Hi      int64  `json:"p0_hi"`
	P1Kind    string `json:"p1_kind"` // "ia" | "ib"
	P1Lo      int64  `json:"p1_lo"`
	P1Hi      int64  `json:"p1_hi"`
	VMin      *int64 `json:"v_min,omitempty"`
	OrderDesc bool   `json:"order_desc,omitempty"`
	HasLimit  bool   `json:"has_limit,omitempty"`
	Offset    uint64 `json:"offset,omitempty"`
	Count     uint64 `json:"count,omitempty"`
	PartMinID *int64 `json:"part_min_id,omitempty"`
	PartMaxID *int64 `json:"part_max_id,omitempty"`
}

type imExecOut struct {
	IDs       []int64 `json:"ids"`
	Is1024Bug bool    `json:"is_1024_bug,omitempty"`
}

// isIndexMerge1024Bug identifies cases affected by Go TiDB v8.5.8 #988:
// indexMergeProcessWorker.NewHandleHeap caps requiredCnt at min(1024, Offset+Count).
func isIndexMerge1024Bug(spec imExecSpec) bool {
	return spec.Mode == "order_by_union" && spec.HasLimit && (spec.Offset+spec.Count) > 1024
}

type imMockEnvT struct {
	store kv.Storage
	dom   *domain.Domain
	se    sessiontypes.Session
}

var (
	imEnvOnce sync.Once
	imEnvInst imMockEnvT
)

func imRowVals(dataset string, id int64) (a, b, v int64) {
	if dataset == "big1250" {
		// a = 0 matches all even ids (625 rows) and b = 0 matches all odd ids (625 rows),
		// plus every 5th row has both a=0 and b=0 (dedup overlap): equality predicates
		// `a = 0 OR b = 0` keep both partial index scans ordered by `id`, pushing
		// ORDER BY id + LIMIT directly into IndexMerge (fetchLoopUnionWithOrderBy -> NewHandleHeap).
		if id%5 == 0 {
			return 0, 0, id * 2
		}
		if id%2 == 0 {
			return 0, 1, id * 2
		}
		return 1, 0, id * 2
	}
	// small60 and part60: 60 rows id = 1..60.
	// Equality `a = 0 OR b = 0` matches ~30 rows ordered by `id` for order_by_union tests.
	a = (id * 7) % 15
	b = (id * 5) % 15
	v = (id * 11) % 30
	return
}

func imEnv() *imMockEnvT {
	imEnvOnce.Do(func() {
		store, err := mockstore.NewMockStore()
		if err != nil {
			panic(err)
		}
		session.SetSchemaLease(500 * time.Millisecond)
		session.DisableStats4Test()
		domain.DisablePlanReplayerBackgroundJob4Test()
		domain.DisableDumpHistoricalStats4Test()
		dom, err := session.BootstrapSession(store)
		if err != nil {
			panic(err)
		}
		se, err := session.CreateSession4Test(store)
		if err != nil {
			panic(err)
		}
		env := imMockEnvT{store: store, dom: dom, se: se}
		env.mustExec("CREATE DATABASE IF NOT EXISTS imvec")
		env.mustExec("USE imvec")
		env.mustExec("SET @@tidb_enable_index_merge = ON")
		env.mustExec("SET @@tidb_partition_prune_mode = 'dynamic'")

		env.mustExec("CREATE TABLE t_small (id INT PRIMARY KEY, a INT, b INT, v INT, KEY ia(a), KEY ib(b))")
		env.mustExec("CREATE TABLE t_part (id INT PRIMARY KEY, a INT, b INT, v INT, KEY ia(a), KEY ib(b)) PARTITION BY RANGE (id) (PARTITION p0 VALUES LESS THAN (21), PARTITION p1 VALUES LESS THAN (41), PARTITION p2 VALUES LESS THAN (100))")
		env.mustExec("CREATE TABLE t_part_global (id INT PRIMARY KEY, a INT, b INT, v INT, KEY ia(a) GLOBAL, KEY ib(b)) PARTITION BY RANGE (id) (PARTITION p0 VALUES LESS THAN (21), PARTITION p1 VALUES LESS THAN (41), PARTITION p2 VALUES LESS THAN (100))")
		env.mustExec("CREATE TABLE t_big (id INT PRIMARY KEY, a INT, b INT, v INT, KEY ia(a), KEY ib(b))")

		var sbSmall, sbPart, sbPartGlobal strings.Builder
		sbSmall.WriteString("INSERT INTO t_small VALUES ")
		sbPart.WriteString("INSERT INTO t_part VALUES ")
		sbPartGlobal.WriteString("INSERT INTO t_part_global VALUES ")
		for id := int64(1); id <= 60; id++ {
			a, b, v := imRowVals("small60", id)
			if id > 1 {
				sbSmall.WriteByte(',')
				sbPart.WriteByte(',')
				sbPartGlobal.WriteByte(',')
			}
			fmt.Fprintf(&sbSmall, "(%d,%d,%d,%d)", id, a, b, v)
			fmt.Fprintf(&sbPart, "(%d,%d,%d,%d)", id, a, b, v)
			fmt.Fprintf(&sbPartGlobal, "(%d,%d,%d,%d)", id, a, b, v)
		}
		env.mustExec(sbSmall.String())
		env.mustExec(sbPart.String())
		env.mustExec(sbPartGlobal.String())

		// Insert 1250 rows in two batches for t_big.
		for start := int64(1); start <= 1250; start += 500 {
			end := min(start+499, int64(1250))
			var sb strings.Builder
			sb.WriteString("INSERT INTO t_big VALUES ")
			for id := start; id <= end; id++ {
				a, b, v := imRowVals("big1250", id)
				if id > start {
					sb.WriteByte(',')
				}
				fmt.Fprintf(&sb, "(%d,%d,%d,%d)", id, a, b, v)
			}
			env.mustExec(sb.String())
		}
		imEnvInst = env
	})
	return &imEnvInst
}

func (e *imMockEnvT) mustExec(sql string) {
	ctx := context.Background()
	rss, err := e.se.Execute(ctx, sql)
	if err != nil {
		panic(fmt.Sprintf("indexmerge SQL %q: %v", sql, err))
	}
	for _, rs := range rss {
		_ = rs.Close()
	}
}

func (e *imMockEnvT) queryInt64s(sql string) ([]int64, error) {
	ctx := context.Background()
	rss, err := e.se.Execute(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, rs := range rss {
			_ = rs.Close()
		}
	}()
	rs := rss[0]
	req := rs.NewChunk(nil)
	var out []int64
	for {
		if err := rs.Next(ctx, req); err != nil {
			return nil, err
		}
		if req.NumRows() == 0 {
			break
		}
		for i := 0; i < req.NumRows(); i++ {
			out = append(out, req.GetRow(i).GetInt64(0))
		}
	}
	return out, nil
}

func (e *imMockEnvT) explainUsesIndexMerge(sql string) (bool, string) {
	ctx := context.Background()
	rss, err := e.se.Execute(ctx, "EXPLAIN "+sql)
	if err != nil {
		return false, err.Error()
	}
	defer func() {
		for _, rs := range rss {
			_ = rs.Close()
		}
	}()
	rs := rss[0]
	req := rs.NewChunk(nil)
	var sb strings.Builder
	found := false
	for {
		if err := rs.Next(ctx, req); err != nil {
			return false, err.Error()
		}
		if req.NumRows() == 0 {
			break
		}
		for i := 0; i < req.NumRows(); i++ {
			op := req.GetRow(i).GetString(0)
			sb.WriteString(op)
			sb.WriteByte('\n')
			if strings.Contains(op, "IndexMerge") {
				found = true
			}
		}
	}
	return found, sb.String()
}

func imBuildSQL(spec imExecSpec) string {
	tbl := "t_small"
	switch spec.Dataset {
	case "part60":
		tbl = "t_part"
	case "partglobal60":
		tbl = "t_part_global"
	case "big1250":
		tbl = "t_big"
	}
	hintIdxs := []string{}
	mkPred := func(col string, lo, hi int64) string {
		if lo == hi {
			return fmt.Sprintf("%s = %d", col, lo)
		}
		return fmt.Sprintf("%s >= %d AND %s <= %d", col, lo, col, hi)
	}
	p0Pred := ""
	switch spec.P0Kind {
	case "ia":
		hintIdxs = append(hintIdxs, "ia")
		p0Pred = mkPred("a", spec.P0Lo, spec.P0Hi)
	case "ib":
		hintIdxs = append(hintIdxs, "ib")
		p0Pred = mkPred("b", spec.P0Lo, spec.P0Hi)
	case "pk":
		hintIdxs = append(hintIdxs, "primary")
		p0Pred = mkPred("id", spec.P0Lo, spec.P0Hi)
	}
	p1Pred := ""
	switch spec.P1Kind {
	case "ia":
		hintIdxs = append(hintIdxs, "ia")
		p1Pred = mkPred("a", spec.P1Lo, spec.P1Hi)
	case "ib":
		hintIdxs = append(hintIdxs, "ib")
		p1Pred = mkPred("b", spec.P1Lo, spec.P1Hi)
	}

	var whereParts []string
	if spec.Mode == "intersection" {
		whereParts = append(whereParts, fmt.Sprintf("(%s) AND (%s)", p0Pred, p1Pred))
	} else {
		whereParts = append(whereParts, fmt.Sprintf("((%s) OR (%s))", p0Pred, p1Pred))
	}
	if spec.VMin != nil {
		whereParts = append(whereParts, fmt.Sprintf("v >= %d", *spec.VMin))
	}
	if spec.PartMinID != nil {
		whereParts = append(whereParts, fmt.Sprintf("id >= %d", *spec.PartMinID))
	}
	if spec.PartMaxID != nil {
		whereParts = append(whereParts, fmt.Sprintf("id <= %d", *spec.PartMaxID))
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "SELECT /*+ USE_INDEX_MERGE(%s, %s) */ id FROM %s WHERE %s",
		tbl, strings.Join(hintIdxs, ", "), tbl, strings.Join(whereParts, " AND "))
	if spec.Mode == "order_by_union" {
		if spec.OrderDesc {
			sb.WriteString(" ORDER BY id DESC")
		} else {
			sb.WriteString(" ORDER BY id ASC")
		}
	}
	if spec.HasLimit {
		fmt.Fprintf(&sb, " LIMIT %d OFFSET %d", spec.Count, spec.Offset)
	}
	return sb.String()
}

var imExecMu sync.Mutex

func imExecSQL(args []json.RawMessage) (any, error) {
	var spec imExecSpec
	if err := json.Unmarshal(args[0], &spec); err != nil {
		return nil, err
	}
	imExecMu.Lock()
	defer imExecMu.Unlock()
	env := imEnv()
	sql := imBuildSQL(spec)
	ok, planStr := env.explainUsesIndexMerge(sql)
	if !ok {
		return nil, fmt.Errorf("expected IndexMerge plan for %q, got:\n%s", sql, planStr)
	}
	ids, err := env.queryInt64s(sql)
	if err != nil {
		return nil, fmt.Errorf("exec %q: %w", sql, err)
	}
	if spec.Mode != "order_by_union" {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	}
	if ids == nil {
		ids = []int64{}
	}
	return imExecOut{
		IDs:       ids,
		Is1024Bug: isIndexMerge1024Bug(spec),
	}, nil
}

// ---------------------------------------------------------------------------
// Generate & Exec dispatch
// ---------------------------------------------------------------------------

func indexmergeGenerate(g *vec.Gen, r *rand.Rand) {
	// 1. runtime_stat (>= 30 vectors)
	statSamples := [][2]imStatSpec{
		{{0, 0, 0, 0, 0, 5}, {0, 0, 0, 0, 0, 5}},
		{{0, 1_000_000, 0, 0, 0, 5}, {500_000, 2_000_000, 0, 0, 0, 5}},
		{{500_000, 1_000_000, 300_000, 2_000_000, 3, 5}, {250_000, 2_000_000, 9_000_000, 4_000_000, 2, 5}},
		{{0, 0, 100_000, 5_000_000, 1, 2}, {0, 0, 700_000, 3_000_000, 4, 2}},
		{{1_500_000_000, 2_500_000_000, 50_000, 120_000, 10, 8}, {500_000_000, 500_000_000, 999_999, 80_000, 5, 8}},
	}
	for _, pair := range statSamples {
		g.Add("sys/indexmerge/stat", "runtime_stat", pair[0], pair[1])
	}
	for i := 0; i < 30; i++ {
		mk := func() imStatSpec {
			var p, fi, w, fr, n int64
			if r.IntN(3) > 0 {
				p = r.Int64N(5_000_000)
			}
			if r.IntN(4) > 0 {
				fi = r.Int64N(10_000_000)
			}
			if r.IntN(3) > 0 {
				w = r.Int64N(2_000_000)
			}
			if r.IntN(4) > 0 {
				fr = r.Int64N(10_000_000)
			}
			n = r.Int64N(20)
			return imStatSpec{p, fi, w, fr, n, 1 + r.IntN(8)}
		}
		g.Add("rand/indexmerge/stat", "runtime_stat", mk(), mk())
	}

	// 2. pushed_limit (>= 40 vectors)
	fixedLimits := []struct {
		off, cnt uint64
		batches  [][]int64
	}{
		{0, 0, [][]int64{{1, 2, 3}}},
		{0, 2, [][]int64{{1, 2, 3, 4}}},
		{2, 2, [][]int64{{1, 2}, {3, 4, 5}, {6}}},
		{5, 3, [][]int64{{1, 2}, {3, 4}, {5, 6, 7, 8, 9}}},
		{10, 5, [][]int64{{1, 2, 3}, {4, 5}}},
		{0, 10, [][]int64{{}, {1, 2}, {3, 4, 5}}},
		{3, 1, [][]int64{{1}, {2}, {3}, {4}, {5}}},
	}
	for _, fl := range fixedLimits {
		g.Add("sys/indexmerge/pushed_limit", "pushed_limit", fl.off, fl.cnt, fl.batches)
	}
	for i := 0; i < 38; i++ {
		off := uint64(r.IntN(12))
		cnt := uint64(r.IntN(15))
		nb := 1 + r.IntN(5)
		batches := make([][]int64, nb)
		nextID := int64(1)
		for bi := 0; bi < nb; bi++ {
			sz := r.IntN(6)
			batches[bi] = make([]int64, sz)
			for j := 0; j < sz; j++ {
				batches[bi][j] = nextID
				nextID++
			}
		}
		g.Add("rand/indexmerge/pushed_limit", "pushed_limit", off, cnt, batches)
	}

	// 3. index_merge_exec (>= 100 vectors)
	vMin10 := int64(10)
	vMin20 := int64(20)

	// 3a. Union (ia OR ib) across small60: overlapping, disjoint, empty, with table filter
	for _, lo := range []int64{0, 3, 7, 12} {
		for _, span := range []int64{0, 2, 5} {
			g.Add("sys/indexmerge/union_ia_ib", "index_merge_exec", imExecSpec{
				Dataset: "small60", Mode: "union",
				P0Kind: "ia", P0Lo: lo, P0Hi: lo + span,
				P1Kind: "ib", P1Lo: (lo + 4) % 15, P1Hi: (lo+4)%15 + span,
			})
		}
	}
	g.Add("sys/indexmerge/union_empty", "index_merge_exec", imExecSpec{
		Dataset: "small60", Mode: "union",
		P0Kind: "ia", P0Lo: 100, P0Hi: 105,
		P1Kind: "ib", P1Lo: 100, P1Hi: 105,
	})
	g.Add("sys/indexmerge/union_vfilter", "index_merge_exec", imExecSpec{
		Dataset: "small60", Mode: "union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 5,
		P1Kind: "ib", P1Lo: 0, P1Hi: 5,
		VMin: &vMin10,
	})

	// 3b. Union with TableScan partial path (pk OR ia) -> exercises partialTableWorker & pruneTableWorkerTaskIdxRows
	for _, desc := range []bool{false, true} {
		g.Add("sys/indexmerge/union_pk_ia", "index_merge_exec", imExecSpec{
			Dataset: "small60", Mode: "union",
			P0Kind: "pk", P0Lo: 1, P0Hi: 15,
			P1Kind: "ia", P1Lo: 0, P1Hi: 4,
			OrderDesc: desc,
		})
		g.Add("sys/indexmerge/order_pk_ia", "index_merge_exec", imExecSpec{
			Dataset: "small60", Mode: "order_by_union",
			P0Kind: "pk", P0Lo: 1, P0Hi: 25,
			P1Kind: "ia", P1Lo: 0, P1Hi: 0,
			OrderDesc: desc, HasLimit: true, Offset: 3, Count: 10,
		})
	}

	// 3c. Ordered Union (a = X OR b = Y ORDER BY id ASC/DESC + LIMIT/OFFSET <= 1024)
	for _, desc := range []bool{false, true} {
		for _, off := range []uint64{0, 2, 5} {
			for _, cnt := range []uint64{1, 4, 12} {
				g.Add("sys/indexmerge/order_union", "index_merge_exec", imExecSpec{
					Dataset: "small60", Mode: "order_by_union",
					P0Kind: "ia", P0Lo: 0, P0Hi: 0,
					P1Kind: "ib", P1Lo: 0, P1Hi: 0,
					OrderDesc: desc, HasLimit: true, Offset: off, Count: cnt,
				})
			}
		}
	}

	// 3d. #988 regression cases (a = 0 OR b = 0 ORDER BY id ASC LIMIT ... on big1250; flagged by isIndexMerge1024Bug)
	g.Add("sys/indexmerge/bug988_limit1200", "index_merge_exec", imExecSpec{
		Dataset: "big1250", Mode: "order_by_union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 0,
		P1Kind: "ib", P1Lo: 0, P1Hi: 0,
		OrderDesc: false, HasLimit: true, Offset: 0, Count: 1200,
	})
	g.Add("sys/indexmerge/bug988_off1000_cnt100", "index_merge_exec", imExecSpec{
		Dataset: "big1250", Mode: "order_by_union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 0,
		P1Kind: "ib", P1Lo: 0, P1Hi: 0,
		OrderDesc: false, HasLimit: true, Offset: 1000, Count: 100,
	})
	g.Add("sys/indexmerge/bug988_off1024_cnt10", "index_merge_exec", imExecSpec{
		Dataset: "big1250", Mode: "order_by_union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 0,
		P1Kind: "ib", P1Lo: 0, P1Hi: 0,
		OrderDesc: false, HasLimit: true, Offset: 1024, Count: 10,
	})
	// Control case right at the 1024 boundary (OFFSET 1000 COUNT 24 -> 1024, matches Go!)
	g.Add("sys/indexmerge/boundary1024_ok", "index_merge_exec", imExecSpec{
		Dataset: "big1250", Mode: "order_by_union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 0,
		P1Kind: "ib", P1Lo: 0, P1Hi: 0,
		OrderDesc: false, HasLimit: true, Offset: 1000, Count: 24,
	})

	// 3e. Intersection (ia AND ib) with and without table filter / LIMIT / OFFSET
	for _, lo := range []int64{0, 2, 5, 8} {
		for _, span := range []int64{3, 6, 10} {
			g.Add("sys/indexmerge/intersect_ia_ib", "index_merge_exec", imExecSpec{
				Dataset: "small60", Mode: "intersection",
				P0Kind: "ia", P0Lo: lo, P0Hi: lo + span,
				P1Kind: "ib", P1Lo: lo, P1Hi: lo + span,
			})
		}
	}
	g.Add("sys/indexmerge/intersect_vfilter", "index_merge_exec", imExecSpec{
		Dataset: "small60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 10,
		P1Kind: "ib", P1Lo: 0, P1Hi: 10,
		VMin: &vMin20,
	})
	g.Add("sys/indexmerge/intersect_empty", "index_merge_exec", imExecSpec{
		Dataset: "small60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 1,
		P1Kind: "ib", P1Lo: 50, P1Hi: 55,
	})

	// 3f. Dynamic partitioned table (part60): Union, OrderBy Union, Intersection, single-partition, all-pruned
	pMin25, pMax55 := int64(25), int64(55)
	pMin200 := int64(200)
	g.Add("sys/indexmerge/part_union_all", "index_merge_exec", imExecSpec{
		Dataset: "part60", Mode: "union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 4,
		P1Kind: "ib", P1Lo: 5, P1Hi: 9,
	})
	g.Add("sys/indexmerge/part_union_pruned", "index_merge_exec", imExecSpec{
		Dataset: "part60", Mode: "union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 6,
		P1Kind: "ib", P1Lo: 0, P1Hi: 6,
		PartMinID: &pMin25, PartMaxID: &pMax55,
	})
	g.Add("sys/indexmerge/part_union_order", "index_merge_exec", imExecSpec{
		Dataset: "part60", Mode: "order_by_union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 0,
		P1Kind: "ib", P1Lo: 0, P1Hi: 0,
		OrderDesc: false, HasLimit: true, Offset: 1, Count: 5,
	})
	g.Add("sys/indexmerge/part_union_order_desc", "index_merge_exec", imExecSpec{
		Dataset: "part60", Mode: "order_by_union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 0,
		P1Kind: "ib", P1Lo: 0, P1Hi: 0,
		OrderDesc: true, HasLimit: true, Offset: 1, Count: 5,
	})
	g.Add("sys/indexmerge/part_intersect_all", "index_merge_exec", imExecSpec{
		Dataset: "part60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 8,
		P1Kind: "ib", P1Lo: 0, P1Hi: 8,
	})
	g.Add("sys/indexmerge/part_intersect_pruned", "index_merge_exec", imExecSpec{
		Dataset: "part60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 10,
		P1Kind: "ib", P1Lo: 0, P1Hi: 10,
		PartMinID: &pMin25, PartMaxID: &pMax55,
	})
	// All partitions pruned on dynamic partitioned table (guards workerCnt == 0 in intersection!)
	g.Add("sys/indexmerge/part_intersect_zero_parts", "index_merge_exec", imExecSpec{
		Dataset: "part60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 10,
		P1Kind: "ib", P1Lo: 0, P1Hi: 10,
		PartMinID: &pMin200,
	})

	// 3f-global. Dynamic partitioned table with Global Index ia + Local Index ib (partglobal60, D09.12 PART5):
	// Union & intersection over all partitions and >1 pruned partition (p1, p2 and p0, p1).
	pMin1, pMax40 := int64(1), int64(40)
	g.Add("sys/indexmerge/part_global_union_all", "index_merge_exec", imExecSpec{
		Dataset: "partglobal60", Mode: "union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 4,
		P1Kind: "ib", P1Lo: 5, P1Hi: 9,
	})
	g.Add("sys/indexmerge/part_global_union_pruned", "index_merge_exec", imExecSpec{
		Dataset: "partglobal60", Mode: "union",
		P0Kind: "ia", P0Lo: 0, P0Hi: 6,
		P1Kind: "ib", P1Lo: 0, P1Hi: 6,
		PartMinID: &pMin25, PartMaxID: &pMax55,
	})
	g.Add("sys/indexmerge/part_global_intersect_all", "index_merge_exec", imExecSpec{
		Dataset: "partglobal60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 8,
		P1Kind: "ib", P1Lo: 0, P1Hi: 8,
	})
	g.Add("sys/indexmerge/part_global_intersect_pruned", "index_merge_exec", imExecSpec{
		Dataset: "partglobal60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 10,
		P1Kind: "ib", P1Lo: 0, P1Hi: 10,
		PartMinID: &pMin25, PartMaxID: &pMax55,
	})
	g.Add("sys/indexmerge/part_global_intersect_vfilter", "index_merge_exec", imExecSpec{
		Dataset: "partglobal60", Mode: "intersection",
		P0Kind: "ia", P0Lo: 0, P0Hi: 10,
		P1Kind: "ib", P1Lo: 0, P1Hi: 10,
		VMin: &vMin10, PartMinID: &pMin1, PartMaxID: &pMax40,
	})

	// 3g. Random small60 queries to exceed 100 records with broad combinations
	for i := 0; i < 50; i++ {
		mode := []string{"union", "order_by_union", "intersection"}[r.IntN(3)]
		p0lo := r.Int64N(12)
		p0hi := p0lo + r.Int64N(6)
		p1lo := r.Int64N(12)
		p1hi := p1lo + r.Int64N(6)
		spec := imExecSpec{
			Dataset:   "small60",
			Mode:      mode,
			P0Kind:    "ia",
			P0Lo:      p0lo,
			P0Hi:      p0hi,
			P1Kind:    "ib",
			P1Lo:      p1lo,
			P1Hi:      p1hi,
			OrderDesc: r.IntN(2) == 1,
		}
		if mode == "order_by_union" {
			spec.HasLimit = true
			spec.Offset = uint64(r.IntN(10))
			spec.Count = uint64(1 + r.IntN(20))
		}
		g.Add("rand/indexmerge/exec", "index_merge_exec", spec)
	}
}

func indexmergeExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "runtime_stat":
		return imExecRuntimeStat(args)
	case "pushed_limit":
		return imExecPushedLimit(args)
	case "index_merge_exec":
		return imExecSQL(args)
	default:
		return nil, fmt.Errorf("indexmerge: unknown op %q", op)
	}
}

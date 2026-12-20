package domains

// Records of domain "explain" for the statements summary v1 (tidb-rs issue 863: the minimal
// statements summary that shows the plan digest of the new stack, like the plan digest records
// of explain_digest.go taken early from block D14.2): the pure functions of
// pkg/util/stmtsummary/statement_summary.go. They use their own random source and come after
// every other explain record, so the earlier records do not change.
//   - "stmtsummary_format_sql": [maxSQLLength, sqlHex] -> SetMaxSQLLength(maxSQLLength), then the hex of
//     formatSQL(sql) (the sample text truncated to the byte length, "(len:N)" appended).
//   - "stmtsummary_format_backoff_types": [[[type, count], ...]] -> formatBackoffTypes(map) (null for an
//     empty map). The counts of one record are distinct: Go sorts by count with an unstable
//     sort over a map's random iteration order, so ties have no fixed order.
//   - "stmtsummary_avg_int": [sum, count] -> avgInt; "stmtsummary_avg_float": [sum, count] -> avgFloat (a float string).
//   - "stmtsummary_convert_empty_to_nil": [s] -> convertEmptyToNil (null or the string).
//   - "stmtsummary_digest_key": [schemaName, digest, prevDigest, planDigest, resourceGroupName] -> the hex
//     of StmtDigestKey.Init(...).Hash().
//
// The map, its elements and the evicted list are state machines over the process-wide map,
// its clock and its options; tidb-rs ports their Go unit tests (statement_summary_test.go)
// as Rust unit tests and compares the reader end to end with a Go server.

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	_ "unsafe" // go:linkname

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/util/stmtsummary"
)

// stmtSummarySeed seeds the random source of these records (independent of explainSeed).
const stmtSummarySeed = 863

//go:linkname ssFormatSQL github.com/pingcap/tidb/pkg/util/stmtsummary.formatSQL
func ssFormatSQL(sql string) string

//go:linkname ssFormatBackoffTypes github.com/pingcap/tidb/pkg/util/stmtsummary.formatBackoffTypes
func ssFormatBackoffTypes(backoffMap map[string]int) any

//go:linkname ssAvgInt github.com/pingcap/tidb/pkg/util/stmtsummary.avgInt
func ssAvgInt(sum int64, count int64) int64

//go:linkname ssAvgFloat github.com/pingcap/tidb/pkg/util/stmtsummary.avgFloat
func ssAvgFloat(sum int64, count int64) float64

//go:linkname ssConvertEmptyToNil github.com/pingcap/tidb/pkg/util/stmtsummary.convertEmptyToNil
func ssConvertEmptyToNil(str string) any

const ssFile = "pkg/util/stmtsummary/statement_summary.go"

// explainStmtSummaryFiles: the Go file whose functions these records cover (domain Files);
// its other functions are in stmtSummaryExempt.
var explainStmtSummaryFiles = []string{ssFile}

// stmtSummaryCoverage: the ops of the statements summary records (merged into explainCoverage).
var stmtSummaryCoverage = map[string]vec.Coverage{
	"stmtsummary_format_sql": {Min: 200, GoFuncs: []string{ssFile + ":formatSQL", ssFile + ":stmtSummaryByDigestMap.SetMaxSQLLength",
		ssFile + ":stmtSummaryByDigestMap.maxSQLLength"}},
	"stmtsummary_format_backoff_types": {Min: 200, GoFuncs: []string{ssFile + ":formatBackoffTypes"}},
	"stmtsummary_avg_int":              {Min: 100, GoFuncs: []string{ssFile + ":avgInt"}},
	"stmtsummary_avg_float":            {Min: 100, GoFuncs: []string{ssFile + ":avgFloat"}},
	"stmtsummary_convert_empty_to_nil": {Min: 5, GoFuncs: []string{ssFile + ":convertEmptyToNil"}},
	"stmtsummary_digest_key":           {Min: 50, GoFuncs: []string{ssFile + ":StmtDigestKey.Init", ssFile + ":StmtDigestKey.Hash"}},
}

func stmtSummaryExempt() map[string]string {
	state := "a state machine over the process-wide map, its clock and options; Go's statement_summary_test.go is ported as Rust unit tests"
	m := map[string]string{}
	for _, f := range []string{
		"newStmtSummaryByDigestMap",
		"stmtSummaryByDigestMap.AddStatement",
		"stmtSummaryByDigestMap.Clear",
		"stmtSummaryByDigestMap.clearInternal",
		"stmtSummaryByDigestMap.SetEnabled",
		"stmtSummaryByDigestMap.Enabled",
		"stmtSummaryByDigestMap.SetEnabledInternalQuery",
		"stmtSummaryByDigestMap.EnabledInternal",
		"stmtSummaryByDigestMap.SetRefreshInterval",
		"stmtSummaryByDigestMap.refreshInterval",
		"stmtSummaryByDigestMap.SetHistorySize",
		"stmtSummaryByDigestMap.historySize",
		"stmtSummaryByDigestMap.SetMaxStmtCount",
		"stmtSummaryByDigestMap.maxStmtCount",
		"stmtSummaryByDigest.init",
		"stmtSummaryByDigest.add",
		"stmtSummaryByDigest.collectHistorySummaries",
		"newStmtSummaryByDigestElement",
		"stmtSummaryByDigestElement.onExpire",
		"stmtSummaryByDigestElement.add",
	} {
		m[ssFile+":"+f] = state
	}
	bind := "SQL plan management (the bindable statements of the binding capture), not ported by the statements summary"
	m[ssFile+":stmtSummaryByDigestMap.GetMoreThanCntBindableStmt"] = bind
	m[ssFile+":GetBindableStmtFromCluster"] = bind
	ru := "owned by D15.2: the request-unit summary of resource control, not collected by the new stack (D14.2 spec §3.4); listed in tidb-rs specs/D15.2-resource-control/tasks.md"
	m[ssFile+":StmtRUSummary.Add"] = ru
	m[ssFile+":StmtRUSummary.Merge"] = ru
	m[ssFile+":avgSumFloat"] = "owned by D15.2: only the request-unit columns use it, not collected by the new stack (D14.2 spec §3.4); listed in tidb-rs specs/D15.2-resource-control/tasks.md"
	return m
}

// stmtSummaryGenerate appends the statements summary records.
func stmtSummaryGenerate(g *vec.Gen) {
	rng := rand.New(rand.NewPCG(stmtSummarySeed, 0))
	// format_sql: the lengths around the limit, multi-byte text cut inside a character.
	sqls := []string{"", "select 1", "SELECT * FROM t WHERE a = '中文'", "select '😆' from dual",
		"select * from `t` where id in (1, 2, 3, 4, 5, 6, 7, 8, 9, 10)"}
	for _, sql := range sqls {
		for _, max := range []int{0, 1, 2, 5, 8, 9, 10, 20, 26, 27, 28, 29, 30, 4096} {
			g.Add("sys/stmtsummary_format_sql", "stmtsummary_format_sql", max, hex.EncodeToString([]byte(sql)))
		}
	}
	for i := 0; i < 200; i++ {
		n := rng.IntN(80)
		b := make([]byte, n)
		for j := range b {
			b[j] = byte(rng.IntN(256))
		}
		g.Add("rand/stmtsummary_format_sql", "stmtsummary_format_sql", rng.IntN(100), hex.EncodeToString(b))
	}

	// format_backoff_types: the backoff names of client-go, distinct counts.
	names := []string{"regionMiss", "tikvRPC", "txnLock", "pdRPC", "regionScheduling", "tikvServerBusy",
		"txnLockFast", "waitLockLeaseForCacheTable", "", "a,b:c"}
	g.Add("sys/stmtsummary_format_backoff_types", "stmtsummary_format_backoff_types", [][2]any{})
	for _, name := range names {
		for _, c := range []int{0, 1, -1, math.MaxInt32, math.MinInt64} {
			g.Add("sys/stmtsummary_format_backoff_types", "stmtsummary_format_backoff_types", [][2]any{{name, c}})
		}
	}
	for i := 0; i < 200; i++ {
		k := 1 + rng.IntN(len(names))
		perm := rng.Perm(len(names))[:k]
		counts := rng.Perm(1000)[:k]
		pairs := make([][2]any, 0, k)
		for j, p := range perm {
			pairs = append(pairs, [2]any{names[p], counts[j] - 300})
		}
		g.Add("rand/stmtsummary_format_backoff_types", "stmtsummary_format_backoff_types", pairs)
	}

	// avg_int / avg_float / avg_sum_float.
	ints := []int64{0, 1, -1, 2, 3, 7, 10, 1000000007, math.MaxInt64, math.MinInt64, math.MaxInt32}
	for _, s := range ints {
		for _, c := range ints {
			g.Add("sys/stmtsummary_avg", "stmtsummary_avg_int", s, c)
			g.Add("sys/stmtsummary_avg", "stmtsummary_avg_float", s, c)
		}
	}
	for i := 0; i < 100; i++ {
		s, c := int64(rng.Uint64()), int64(rng.IntN(1000))-100
		g.Add("rand/stmtsummary_avg", "stmtsummary_avg_int", s, c)
		g.Add("rand/stmtsummary_avg", "stmtsummary_avg_float", s, c)
	}

	// convert_empty_to_nil.
	for _, s := range []string{"", "a", " ", "NULL", "中文"} {
		g.Add("sys/stmtsummary_convert_empty_to_nil", "stmtsummary_convert_empty_to_nil", s)
	}

	// digest_key: the order of the parts, empty parts.
	parts := []string{"", "test", "e1c71d16", "4df89435", "default", "rg1", "中文"}
	for i := 0; i < 60; i++ {
		var a [5]string
		for j := range a {
			a[j] = parts[rng.IntN(len(parts))]
		}
		g.Add("rand/stmtsummary_digest_key", "stmtsummary_digest_key", a[0], a[1], a[2], a[3], a[4])
	}
}

// stmtSummaryExec runs one statements summary op.
func stmtSummaryExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "stmtsummary_format_sql":
		max := arg[int](args, 0)
		sql, err := hex.DecodeString(arg[string](args, 1))
		if err != nil {
			panic(err)
		}
		if err := stmtsummary.StmtSummaryByDigestMap.SetMaxSQLLength(max); err != nil {
			return nil, err
		}
		defer func() { _ = stmtsummary.StmtSummaryByDigestMap.SetMaxSQLLength(4096) }()
		return hex.EncodeToString([]byte(ssFormatSQL(string(sql)))), nil
	case "stmtsummary_format_backoff_types":
		pairs := arg[[][2]json.RawMessage](args, 0)
		m := make(map[string]int, len(pairs))
		for _, p := range pairs {
			var name string
			var count int
			if err := json.Unmarshal(p[0], &name); err != nil {
				panic(err)
			}
			if err := json.Unmarshal(p[1], &count); err != nil {
				panic(err)
			}
			m[name] = count
		}
		return ssFormatBackoffTypes(m), nil
	case "stmtsummary_avg_int":
		return ssAvgInt(arg[int64](args, 0), arg[int64](args, 1)), nil
	case "stmtsummary_avg_float":
		return strconv.FormatFloat(ssAvgFloat(arg[int64](args, 0), arg[int64](args, 1)), 'g', -1, 64), nil
	case "stmtsummary_convert_empty_to_nil":
		return ssConvertEmptyToNil(arg[string](args, 0)), nil
	case "stmtsummary_digest_key":
		var key stmtsummary.StmtDigestKey
		key.Init(arg[string](args, 0), arg[string](args, 1), arg[string](args, 2), arg[string](args, 3), arg[string](args, 4))
		return hex.EncodeToString(key.Hash()), nil
	}
	return nil, fmt.Errorf("stmtsummary: unknown op %q", op)
}

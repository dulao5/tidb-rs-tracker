package domains

// Domain "hintparser": optimizer hint parser (pkg/parser/hintparser.y,
// pkg/parser/hintparserimpl.go, plus TableOptimizerHint / HintTable / LeadingList
// Restore and full SQL SELECT /*+ ... */ parse+restore parity against Go v8.5.8).
//
// Records:
//   - "parse_hint": args [input, sql_mode, line, col, offset] ->
//     parser.ParseHint(input, mysql.SQLMode(sql_mode), parser.Pos{Line, Col, Offset}):
//     {"hints": [...], "warns": [{"code", "msg"}]}.
//     Each hint carries its parsed fields (name, qb, tables, indexes, typed data)
//     plus Restore text under DefaultRestoreFlags and
//     DefaultRestoreFlags|RestoreWithoutSchemaName.
//   - "parse_sql_hint": args [sql, sql_mode] ->
//     parser.New() with sql_mode, ParseOneStmt(sql, "", ""):
//     {"hints": [...], "restore": ..., "warns": [{"code", "msg"}]} or {"err": {"code", "msg"}}.

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/format"
	"github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/parser/terror"
)

const hintparserSeed = 20261208

func init() {
	vec.Register(&vec.Domain{
		Name:     "hintparser",
		Seed:     hintparserSeed,
		Coverage: hintparserCoverage,
		Files: []string{
			"pkg/parser/hintparser.go",
			"pkg/parser/hintparserimpl.go",
		},
		Gzip:     true,
		Generate: hintparserGenerate,
		Exec:     hintparserExec,
	})
}

var hintparserCoverage = map[string]vec.Coverage{
	"parse_hint": {Min: 250, GoFuncs: []string{
		"pkg/parser/hintparserimpl.go:ParseHint",
		"pkg/parser/hintparserimpl.go:newHintParser",
		"pkg/parser/hintparserimpl.go:hintParser.parse",
		"pkg/parser/hintparserimpl.go:hintParser.warnUnsupportedHint",
		"pkg/parser/hintparserimpl.go:hintParser.lastErrorAsWarn",
		"pkg/parser/hintparserimpl.go:hintScanner.Errorf",
		"pkg/parser/hintparserimpl.go:hintScanner.Lex",
		"pkg/parser/hintparser.go:yyhintParse",
		"pkg/parser/hintparser.go:yyhintSymName",
		"pkg/parser/hintparser.go:yyhintlex1",
	}},
	"parse_sql_hint": {Min: 40, GoFuncs: []string{
		"pkg/parser/hintparserimpl.go:ParseHint",
		"pkg/parser/hintparserimpl.go:hintParser.parse",
	}},
}

// HintparserMinedTests lists the Go test functions mined from pkg/parser/hintparser_test.go.
func HintparserMinedTests() []string {
	return []string{"TestParseHint", "TestMaxOptimizerHintDepth"}
}

type hpCIStr struct {
	O vec.GoString `json:"o"`
	L vec.GoString `json:"l"`
}

func hpSerializeCIStr(c model.CIStr) hpCIStr {
	return hpCIStr{O: vec.GoString(c.O), L: vec.GoString(c.L)}
}

type hpTable struct {
	DB    *hpCIStr  `json:"db,omitempty"`
	Tbl   *hpCIStr  `json:"tbl,omitempty"`
	QB    *hpCIStr  `json:"qb,omitempty"`
	Parts []hpCIStr `json:"parts,omitempty"`
}

func hpSerializeTable(t ast.HintTable) hpTable {
	out := hpTable{}
	if t.DBName.O != "" || t.DBName.L != "" {
		c := hpSerializeCIStr(t.DBName)
		out.DB = &c
	}
	if t.TableName.O != "" || t.TableName.L != "" {
		c := hpSerializeCIStr(t.TableName)
		out.Tbl = &c
	}
	if t.QBName.O != "" || t.QBName.L != "" {
		c := hpSerializeCIStr(t.QBName)
		out.QB = &c
	}
	if len(t.PartitionList) > 0 {
		out.Parts = make([]hpCIStr, len(t.PartitionList))
		for i, p := range t.PartitionList {
			out.Parts[i] = hpSerializeCIStr(p)
		}
	}
	return out
}

func hpSerializeLeading(ll *ast.LeadingList) []any {
	if ll == nil {
		return nil
	}
	out := make([]any, 0, len(ll.Items))
	for _, it := range ll.Items {
		switch v := it.(type) {
		case *ast.HintTable:
			out = append(out, map[string]any{"tbl": hpSerializeTable(*v)})
		case *ast.LeadingList:
			out = append(out, map[string]any{"list": hpSerializeLeading(v)})
		default:
			panic(fmt.Sprintf("hintparser: unexpected LeadingList item %T", it))
		}
	}
	return out
}

func hpSerializeHintData(d any) any {
	if d == nil {
		return nil
	}
	switch v := d.(type) {
	case uint64:
		return map[string]any{"u64": v}
	case int64:
		return map[string]any{"i64": v}
	case bool:
		return map[string]any{"bool": v}
	case string:
		return map[string]any{"str": vec.GoString(v)}
	case model.CIStr:
		return map[string]any{"cistr": hpSerializeCIStr(v)}
	case ast.HintSetVar:
		return map[string]any{"set_var": map[string]any{
			"var": vec.GoString(v.VarName),
			"val": vec.GoString(v.Value),
		}}
	case ast.HintTimeRange:
		return map[string]any{"time_range": map[string]any{
			"from": vec.GoString(v.From),
			"to":   vec.GoString(v.To),
		}}
	case *ast.LeadingList:
		return map[string]any{"leading": hpSerializeLeading(v)}
	default:
		panic(fmt.Sprintf("hintparser: unexpected HintData type %T", d))
	}
}

type hpHintOut struct {
	Name            hpCIStr      `json:"name"`
	QB              *hpCIStr     `json:"qb,omitempty"`
	Tables          []hpTable    `json:"tables,omitempty"`
	Indexes         []hpCIStr    `json:"indexes,omitempty"`
	Data            any          `json:"data,omitempty"`
	RestoreDefault  vec.GoString `json:"restore_default"`
	RestoreNoSchema vec.GoString `json:"restore_no_schema"`
}

func hpRestoreHint(h *ast.TableOptimizerHint, flags format.RestoreFlags) string {
	var sb strings.Builder
	ctx := format.NewRestoreCtx(flags, &sb)
	if err := h.Restore(ctx); err != nil {
		panic(fmt.Sprintf("hintparser: TableOptimizerHint.Restore failed: %v", err))
	}
	return sb.String()
}

func hpSerializeHints(hs []*ast.TableOptimizerHint) []hpHintOut {
	if len(hs) == 0 {
		return nil
	}
	out := make([]hpHintOut, 0, len(hs))
	for _, h := range hs {
		item := hpHintOut{
			Name:            hpSerializeCIStr(h.HintName),
			Data:            hpSerializeHintData(h.HintData),
			RestoreDefault:  vec.GoString(hpRestoreHint(h, format.DefaultRestoreFlags)),
			RestoreNoSchema: vec.GoString(hpRestoreHint(h, format.DefaultRestoreFlags|format.RestoreWithoutSchemaName)),
		}
		if h.QBName.O != "" || h.QBName.L != "" {
			c := hpSerializeCIStr(h.QBName)
			item.QB = &c
		}
		if len(h.Tables) > 0 {
			item.Tables = make([]hpTable, len(h.Tables))
			for i, t := range h.Tables {
				item.Tables[i] = hpSerializeTable(t)
			}
		}
		if len(h.Indexes) > 0 {
			item.Indexes = make([]hpCIStr, len(h.Indexes))
			for i, idx := range h.Indexes {
				item.Indexes[i] = hpSerializeCIStr(idx)
			}
		}
		out = append(out, item)
	}
	return out
}

type hpErrOut struct {
	Code uint16       `json:"code"`
	Msg  vec.GoString `json:"msg"`
}

func hpSerializeErr(e error) hpErrOut {
	var code uint16
	if te, ok := errors.Cause(e).(*terror.Error); ok {
		code = uint16(terror.ToSQLError(te).Code)
	}
	return hpErrOut{Code: code, Msg: vec.GoString(e.Error())}
}

func hpSerializeErrs(errs []error) []hpErrOut {
	if len(errs) == 0 {
		return nil
	}
	out := make([]hpErrOut, len(errs))
	for i, e := range errs {
		out[i] = hpSerializeErr(e)
	}
	return out
}

func hpExtractSelectHints(stmt ast.StmtNode) []*ast.TableOptimizerHint {
	if s, ok := stmt.(*ast.SelectStmt); ok {
		return s.TableHints
	}
	return nil
}

func hintparserExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "parse_hint":
		input := arg[string](args, 0)
		mode := mysql.SQLMode(arg[uint64](args, 1))
		line := arg[int](args, 2)
		col := arg[int](args, 3)
		offset := arg[int](args, 4)
		hs, errs := parser.ParseHint(input, mode, parser.Pos{Line: line, Col: col, Offset: offset})
		return map[string]any{
			"hints": hpSerializeHints(hs),
			"warns": hpSerializeErrs(errs),
		}, nil

	case "parse_sql_hint":
		sql := arg[string](args, 0)
		mode := mysql.SQLMode(arg[uint64](args, 1))
		p := parser.New()
		p.SetSQLMode(mode)
		stmts, warns, err := p.ParseSQL(sql)
		if err != nil {
			e := hpSerializeErr(err)
			return map[string]any{
				"err":   e,
				"warns": hpSerializeErrs(warns),
			}, nil
		}
		if len(stmts) != 1 {
			return nil, fmt.Errorf("hintparser: expected 1 stmt, got %d for %q", len(stmts), sql)
		}
		stmt := stmts[0]
		var sb strings.Builder
		ctx := format.NewRestoreCtx(format.DefaultRestoreFlags, &sb)
		if rerr := stmt.Restore(ctx); rerr != nil {
			return map[string]any{
				"restore_err": vec.GoString(rerr.Error()),
				"hints":       hpSerializeHints(hpExtractSelectHints(stmt)),
				"warns":       hpSerializeErrs(warns),
			}, nil
		}
		return map[string]any{
			"hints":   hpSerializeHints(hpExtractSelectHints(stmt)),
			"restore": vec.GoString(sb.String()),
			"warns":   hpSerializeErrs(warns),
		}, nil
	}
	return nil, fmt.Errorf("hintparser: unknown op %q", op)
}

func hintparserGenerate(g *vec.Gen, rng *rand.Rand) {
	addHint := func(src, body string, mode mysql.SQLMode, line, col, off int) {
		g.Add(src, "parse_hint", "/*+"+body+"*/", uint64(mode), line, col, off)
	}
	addRawHint := func(src, raw string, mode mysql.SQLMode, line, col, off int) {
		g.Add(src, "parse_hint", raw, uint64(mode), line, col, off)
	}

	// 1. Mined cases from pkg/parser/hintparser_test.go: TestParseHint.
	minedCases := []struct {
		body string
		mode mysql.SQLMode
	}{
		{"", 0},
		{"MEMORY_QUOTA(8 MB) MEMORY_QUOTA(6 GB)", 0},
		{"QB_NAME(qb1) QB_NAME(`qb2`), QB_NAME(TRUE) QB_NAME(\"ANSI quoted\") QB_NAME(_utf8), QB_NAME(0b10) QB_NAME(0x1a)", mysql.ModeANSIQuotes},
		{"QB_NAME(1)", 0},
		{"QB_NAME('string literal')", 0},
		{"QB_NAME(many identifiers)", 0},
		{"QB_NAME(@qb1)", 0},
		{"QB_NAME(b'10')", 0},
		{"QB_NAME(x'1a')", 0},
		{"JOIN_FIXED_ORDER() BKA()", 0},
		{"HASH_JOIN() TIDB_HJ(@qb1) INL_JOIN(x, `y y`.z) MERGE_JOIN(w@`First QB`)", 0},
		{"USE_INDEX_MERGE(@qb1 tbl1 x, y, z) IGNORE_INDEX(tbl2@qb2) USE_INDEX(tbl3 PRIMARY) FORCE_INDEX(tbl4@qb3 c1) INDEX_LOOKUP_PUSHDOWN(tbl5@qb6 c3)", 0},
		{"USE_INDEX(@qb1 tbl1 partition(p0) x) USE_INDEX_MERGE(@qb2 tbl2@qb2 partition(p0, p1) x, y, z)", 0},
		{`SET_VAR(sbs = 16M) SET_VAR(fkc=OFF) SET_VAR(os="mcb=off") set_var(abc=1) set_var(os2='mcb2=off')`, 0},
		{"USE_TOJA(TRUE) IGNORE_PLAN_CACHE() USE_CASCADES(TRUE) QUERY_TYPE(@qb1 OLAP) QUERY_TYPE(OLTP) NO_INDEX_MERGE() RESOURCE_GROUP(rg1)", 0},
		{"READ_FROM_STORAGE(@foo TIKV[a, b], TIFLASH[c, d]) HASH_AGG() SEMI_JOIN_REWRITE() READ_FROM_STORAGE(TIKV[e])", 0},
		{"WRITE_SLOW_LOG, WRITE_SLOW_LOG", 0},
		{"WRITE_SLOW_LOG()", 0},
		{"unknown_hint()", 0},
		{"set_var(timestamp = 1.5)", 0},
		{"set_var(timestamp = _utf8mb4'1234')", 0},
		{"set_var(timestamp = 9999999999999999999999999999999999999)", 0},
		{"time_range('2020-02-20 12:12:12',456)", 0},
		{"time_range(456,'2020-02-20 12:12:12')", 0},
		{"TIME_RANGE('2020-02-20 12:12:12','2020-02-20 13:12:12')", 0},
		{"LEADING(a,(b,(c,d)))", 0},
		{"LEADING(a,b,c)", 0},
		{"LEADING((a,b),(c,d))", 0},
		{"LEADING(x,(y,z),w)", 0},
	}
	for _, tc := range minedCases {
		addHint("TestParseHint", tc.body, tc.mode, 1, 0, 0)
	}

	// 2. Mined case from TestMaxOptimizerHintDepth (depth 10000 exceeds max, plus boundary 9999).
	defMode, err := mysql.GetSQLMode(mysql.DefaultSQLMode)
	if err != nil {
		panic(err)
	}
	addHint("TestMaxOptimizerHintDepth", "LEADING("+strings.Repeat("(", 10000)+"t"+strings.Repeat(")", 10000)+")", defMode, 1, 0, 0)
	// Also test small nested depth and exact boundary 9999 (valid) vs 10000 (invalid):
	// Note: keep committed vector compact by testing depth 16 valid and 10000 overflow.
	addHint("sys/depth", "LEADING("+strings.Repeat("(", 16)+"t"+strings.Repeat(")", 16)+")", defMode, 1, 0, 0)

	// 3. Every supported table-level hint name + aliases.
	for _, name := range []string{
		"MERGE_JOIN", "NO_MERGE_JOIN", "BROADCAST_JOIN", "SHUFFLE_JOIN",
		"INL_JOIN", "INDEX_JOIN", "NO_INDEX_JOIN", "MERGE",
		"INL_HASH_JOIN", "INDEX_HASH_JOIN", "NO_INDEX_HASH_JOIN",
		"SWAP_JOIN_INPUTS", "NO_SWAP_JOIN_INPUTS",
		"INL_MERGE_JOIN", "INDEX_MERGE_JOIN", "NO_INDEX_MERGE_JOIN",
		"HASH_JOIN", "NO_HASH_JOIN", "HASH_JOIN_BUILD", "HASH_JOIN_PROBE",
		"HYPO_INDEX", "TIDB_HJ", "TIDB_INLJ", "TIDB_SMJ",
		"hash_join", "Tidb_Hj", "Merge_Join",
	} {
		addHint("sys/table_hints", fmt.Sprintf("%s()", name), 0, 1, 0, 0)
		addHint("sys/table_hints", fmt.Sprintf("%s(@qb1)", name), 0, 1, 0, 0)
		addHint("sys/table_hints", fmt.Sprintf("%s(t1, db1.t2@qb2 partition(p0, p1))", name), 0, 1, 0, 0)
		addHint("sys/table_hints", fmt.Sprintf("%s(@qb1 t1, t2)", name), 0, 1, 0, 0)
	}

	// 4. Every unsupported MySQL 8.0 hint name (join order, table-level, index-level, subquery).
	for _, h := range []string{
		"JOIN_FIXED_ORDER()",
		"JOIN_FIXED_ORDER(@qb1)",
		"JOIN_ORDER(t1, t2)",
		"JOIN_ORDER(@qb1 t1, db1.t2)",
		"JOIN_PREFIX(t1, t2@qb2)",
		"JOIN_SUFFIX(t1)",
		"BKA()",
		"BKA(t1, t2)",
		"NO_BKA(@qb1 t1)",
		"BNL()",
		"NO_BNL(t1)",
		"NO_MERGE()",
		"NO_MERGE(@qb1 t1)",
		"INDEX_MERGE(t1 idx1, idx2)",
		"MRR(@qb1 t1 idx1)",
		"NO_MRR(t1)",
		"NO_ICP(db1.t1 idx1)",
		"NO_RANGE_OPTIMIZATION(t1 idx1, idx2)",
		"SKIP_SCAN(t1)",
		"NO_SKIP_SCAN(t1 idx1)",
		"SEMIJOIN()",
		"SEMIJOIN(@qb1)",
		"SEMIJOIN(DUPSWEEDOUT, FIRSTMATCH, LOOSESCAN, MATERIALIZATION)",
		"NO_SEMIJOIN(@qb1 LOOSESCAN, MATERIALIZATION)",
	} {
		addHint("sys/unsupported", h, 0, 1, 0, 0)
	}

	// 5. Every supported index-level hint name (with/without comma, with/without indexes, partitions, db, qb).
	for _, name := range []string{
		"USE_INDEX", "IGNORE_INDEX", "USE_INDEX_MERGE", "FORCE_INDEX",
		"ORDER_INDEX", "NO_ORDER_INDEX", "INDEX_LOOKUP_PUSHDOWN", "NO_INDEX_LOOKUP_PUSHDOWN",
	} {
		addHint("sys/index_hints", fmt.Sprintf("%s(t1)", name), 0, 1, 0, 0)
		addHint("sys/index_hints", fmt.Sprintf("%s(t1, idx1, idx2)", name), 0, 1, 0, 0)
		addHint("sys/index_hints", fmt.Sprintf("%s(@qb1 db1.t1@qb2 partition(p0 p1) idx1, PRIMARY)", name), 0, 1, 0, 0)
	}

	// 6. Every nullary hint name (with and without @qb).
	for _, name := range []string{
		"USE_PLAN_CACHE", "HASH_AGG", "MPP_1PHASE_AGG", "MPP_2PHASE_AGG",
		"STREAM_AGG", "AGG_TO_COP", "LIMIT_TO_COP", "NO_INDEX_MERGE",
		"READ_CONSISTENT_REPLICA", "IGNORE_PLAN_CACHE", "STRAIGHT_JOIN",
		"SEMI_JOIN_REWRITE", "NO_DECORRELATE",
	} {
		addHint("sys/nullary", fmt.Sprintf("%s()", name), 0, 1, 0, 0)
		addHint("sys/nullary", fmt.Sprintf("%s(@qb1)", name), 0, 1, 0, 0)
	}

	// 7. Boolean, numeric, memory quota, query type, resource group, qb_name, time_range, set_var, storage, leading.
	for _, h := range []string{
		// Boolean
		"USE_TOJA(TRUE)", "USE_TOJA(FALSE)", "USE_TOJA(@qb1 TRUE)",
		"USE_CASCADES(TRUE)", "USE_CASCADES(FALSE)", "USE_CASCADES(@qb1 FALSE)",
		// MAX_EXECUTION_TIME & NTH_PLAN (including boundary values)
		"MAX_EXECUTION_TIME(0)", "MAX_EXECUTION_TIME(1000)", "MAX_EXECUTION_TIME(@qb1 18446744073709551615)",
		"MAX_EXECUTION_TIME(18446744073709551616)",
		"NTH_PLAN(0)", "NTH_PLAN(1)", "NTH_PLAN(@qb1 9223372036854775807)",
		"NTH_PLAN(9223372036854775808)", "NTH_PLAN(18446744073709551615)",
		// MEMORY_QUOTA (MB, GB, exact boundary, overflow)
		"MEMORY_QUOTA(0 MB)", "MEMORY_QUOTA(1 MB)", "MEMORY_QUOTA(@qb1 1024 MB)",
		"MEMORY_QUOTA(8796093022207 MB)", // MaxInt64 / (1024*1024)
		"MEMORY_QUOTA(8796093022208 MB)", // overflow
		"MEMORY_QUOTA(8589934591 GB)",    // MaxInt64 / (1024*1024*1024)
		"MEMORY_QUOTA(8589934592 GB)",    // overflow
		"MEMORY_QUOTA(8796093022208 MB) HASH_AGG()",
		// QUERY_TYPE
		"QUERY_TYPE(OLAP)", "QUERY_TYPE(OLTP)", "QUERY_TYPE(@qb1 olap)", "QUERY_TYPE(@qb2 oltp)",
		// RESOURCE_GROUP
		"RESOURCE_GROUP(default)", "RESOURCE_GROUP(`rg-1`)", "RESOURCE_GROUP(HASH_JOIN)",
		// QB_NAME (single and view paths, empty ViewName, @qb in ViewName)
		"QB_NAME(qb1)", "QB_NAME(qb1, v1)", "QB_NAME(qb1, v1.v2)",
		"QB_NAME(qb1, v1@q1.v2@q2)", "QB_NAME(qb1, @q1.v2)", "QB_NAME(qb1, .v1)",
		// TIME_RANGE (with/without comma, escaped quotes)
		"TIME_RANGE('2020-01-01 00:00:00', '2020-01-02 00:00:00')",
		"TIME_RANGE('2020-01-01 00:00:00' '2020-01-02 00:00:00')",
		`TIME_RANGE("2020-01-01", "2020-01-02")`,
		// SET_VAR (all Value forms: string, identifier, uint, +uint, -int, MinInt64, underflow, overflow)
		"SET_VAR(a = 0)",
		"SET_VAR(a = 18446744073709551615)",
		"SET_VAR(a = +42)",
		"SET_VAR(a = +18446744073709551615)",
		"SET_VAR(a = -0)",
		"SET_VAR(a = -1)",
		"SET_VAR(a = -9223372036854775807)",
		"SET_VAR(a = -9223372036854775808)",
		"SET_VAR(a = -9223372036854775809)",
		"SET_VAR(a = -18446744073709551615)",
		"SET_VAR(a = 'it''s ok')",
		"SET_VAR(a = `quoted_val`)",
		"SET_VAR(HASH_JOIN = MERGE_JOIN)",
		"SET_VAR(a = 1e5)",
		// READ_FROM_STORAGE (single, multiple, @qb on hint, @qb on table, db.tbl, partitions)
		"READ_FROM_STORAGE(TIKV[db1.t1 partition(p0), t2@qb2])",
		"READ_FROM_STORAGE(@qb1 TIFLASH[t1], TIKV[t2, db2.t3@qb3 partition(p1, p2)])",
		// LEADING (hint-level @qb, table-level @qb, nested with @qb, db.tbl, partitions)
		"LEADING(@qb1 a, b, c)",
		"LEADING(@qb1 (a, b), c)",
		"LEADING(@qb1 ((a, b), (c, d)))",
		"LEADING(a@qb1, b@qb2, c)",
		"LEADING(@qb1 a@qb2, b)",
		"LEADING(db1.t1 partition(p0), (db2.t2@qb2, t3))",
		// Pseudo hints (all 4 rules -> unsupported hint warning, NOT syntax error!)
		"MY_PSEUDO(42)",
		"MY_PSEUDO(@qb1 42)",
		"MY_PSEUDO(p0, p1)",
		"MY_PSEUDO(p0 p1)",
		"MY_PSEUDO(p0, p1, 7)",
		"MY_PSEUDO(p0 p1 7)",
		"MY_PSEUDO(k = v)",
		"MY_PSEUDO(k = -10)",
		"MY_PSEUDO(42) HASH_AGG()",
		// Keywords as Identifier vs PARTITION rejected as Identifier
		"QB_NAME(HASH_JOIN)",
		"QB_NAME(TIKV)",
		"QB_NAME(LEADING)",
		"QB_NAME(OLAP)",
		"QB_NAME(PARTITION)",
		"USE_INDEX(t1 PARTITION)",
		"USE_INDEX(t1 `PARTITION`)",
		// Whitespace, comments, mixed commas, invalid tokens
		"   ",
		"HASH_AGG(), STREAM_AGG()",
		"HASH_AGG() , , STREAM_AGG()",
		"HASH_AGG() unknown_bad()",
		"SET_VAR(a = 0b101) SET_VAR(b = 0x1f)",
		"SET_VAR(a = b'101')",
		"SET_VAR(a = x'1f')",
		"SET_VAR(a = @foo)",
		"HASH_JOIN(t1) ; HASH_AGG()",
		"HASH_JOIN(t1) $",
	} {
		addHint("sys/grammar", h, 0, 1, 0, 0)
	}

	// 8. ANSIQuotes mode differences (double-quoted strings become identifiers, not string literals).
	for _, h := range []string{
		`TIME_RANGE("2020-01-01", "2020-01-02")`,
		`SET_VAR("var_name" = "val_ident")`,
		`SET_VAR(a = 'single_str')`,
		`HASH_JOIN("db 1"."tbl 1"@"qb 1")`,
		`USE_INDEX("t1" "idx 1")`,
		`QB_NAME("my qb")`,
	} {
		addHint("sys/ansi_quotes", h, mysql.ModeANSIQuotes, 1, 0, 0)
		addHint("sys/ansi_quotes", h, 0, 1, 0, 0)
	}

	// 9. Position reporting (Line, Col, Offset) + raw input variations.
	addHint("sys/pos", "unknown_hint()", 0, 3, 12, 45)
	addHint("sys/pos", "\n  unknown_hint()", 0, 2, 7, 20)
	addHint("sys/pos", "SET_VAR(a = 1.5)", 0, 5, 10, 80)
	addRawHint("sys/pos", "/*+ HASH_AGG() */", 0, 1, 7, 7)
	addRawHint("sys/pos", "/*+HASH_AGG()*/", 0, 1, 7, 7)
	addRawHint("sys/pos", "/*+ \t\n HASH_AGG() \n */", 0, 1, 7, 7)

	// 10. Deterministic randomized valid & edge-case hint combinations.
	tableHintNames := []string{
		"HASH_JOIN", "NO_HASH_JOIN", "HASH_JOIN_BUILD", "HASH_JOIN_PROBE",
		"MERGE_JOIN", "NO_MERGE_JOIN", "INL_JOIN", "NO_INDEX_JOIN",
		"INL_HASH_JOIN", "NO_INDEX_HASH_JOIN", "INL_MERGE_JOIN", "NO_INDEX_MERGE_JOIN",
		"BROADCAST_JOIN", "SHUFFLE_JOIN", "TIDB_HJ", "TIDB_INLJ", "TIDB_SMJ",
		"MERGE", "SWAP_JOIN_INPUTS",
	}
	indexHintNames := []string{
		"USE_INDEX", "IGNORE_INDEX", "USE_INDEX_MERGE", "FORCE_INDEX",
		"ORDER_INDEX", "NO_ORDER_INDEX", "INDEX_LOOKUP_PUSHDOWN", "NO_INDEX_LOOKUP_PUSHDOWN",
	}
	nullaryHintNames := []string{
		"HASH_AGG", "STREAM_AGG", "MPP_1PHASE_AGG", "MPP_2PHASE_AGG",
		"AGG_TO_COP", "LIMIT_TO_COP", "NO_INDEX_MERGE", "READ_CONSISTENT_REPLICA",
		"IGNORE_PLAN_CACHE", "USE_PLAN_CACHE", "STRAIGHT_JOIN", "SEMI_JOIN_REWRITE", "NO_DECORRELATE",
	}
	identPool := []string{"t1", "t2", "t3", "`t 4`", "db1", "a", "b", "c", "PRIMARY", "idx_a", "idx_b", "p0", "p1", "qb1", "qb2", "TRUE", "OLAP"}

	randIdent := func() string { return identPool[rng.IntN(len(identPool))] }
	randTable := func() string {
		var sb strings.Builder
		if rng.IntN(3) == 0 {
			sb.WriteString(randIdent())
			sb.WriteByte('.')
		}
		sb.WriteString(randIdent())
		if rng.IntN(4) == 0 {
			sb.WriteByte('@')
			sb.WriteString(randIdent())
		}
		if rng.IntN(4) == 0 {
			sb.WriteString(" PARTITION(")
			n := 1 + rng.IntN(3)
			for i := 0; i < n; i++ {
				if i > 0 {
					if rng.IntN(2) == 0 {
						sb.WriteString(", ")
					} else {
						sb.WriteByte(' ')
					}
				}
				sb.WriteString(randIdent())
			}
			sb.WriteByte(')')
		}
		return sb.String()
	}
	var randLeading func(depth int) string
	randLeading = func(depth int) string {
		n := 1 + rng.IntN(3)
		parts := make([]string, n)
		for i := 0; i < n; i++ {
			if depth < 2 && rng.IntN(3) == 0 {
				parts[i] = "(" + randLeading(depth+1) + ")"
			} else {
				parts[i] = randTable()
			}
		}
		return strings.Join(parts, ", ")
	}
	randOneHint := func() string {
		switch rng.IntN(12) {
		case 0:
			name := tableHintNames[rng.IntN(len(tableHintNames))]
			qb := ""
			if rng.IntN(3) == 0 {
				qb = "@" + randIdent()
			}
			nt := rng.IntN(4)
			if nt == 0 {
				return fmt.Sprintf("%s(%s)", name, qb)
			}
			ts := make([]string, nt)
			for i := range ts {
				ts[i] = randTable()
			}
			if qb != "" {
				return fmt.Sprintf("%s(%s %s)", name, qb, strings.Join(ts, ", "))
			}
			return fmt.Sprintf("%s(%s)", name, strings.Join(ts, ", "))
		case 1:
			name := indexHintNames[rng.IntN(len(indexHintNames))]
			qb := ""
			if rng.IntN(3) == 0 {
				qb = "@" + randIdent() + " "
			}
			comma := ""
			if rng.IntN(2) == 0 {
				comma = ","
			}
			ni := rng.IntN(4)
			if ni == 0 {
				return fmt.Sprintf("%s(%s%s)", name, qb, randTable())
			}
			idxs := make([]string, ni)
			for i := range idxs {
				idxs[i] = randIdent()
			}
			return fmt.Sprintf("%s(%s%s%s %s)", name, qb, randTable(), comma, strings.Join(idxs, ", "))
		case 2:
			name := nullaryHintNames[rng.IntN(len(nullaryHintNames))]
			if rng.IntN(2) == 0 {
				return fmt.Sprintf("%s(@%s)", name, randIdent())
			}
			return fmt.Sprintf("%s()", name)
		case 3:
			qb := ""
			if rng.IntN(3) == 0 {
				qb = "@" + randIdent() + " "
			}
			return fmt.Sprintf("LEADING(%s%s)", qb, randLeading(0))
		case 4:
			qb := ""
			if rng.IntN(3) == 0 {
				qb = "@" + randIdent() + " "
			}
			n := 1 + rng.IntN(2)
			items := make([]string, n)
			for i := range items {
				st := "TIKV"
				if rng.IntN(2) == 0 {
					st = "TIFLASH"
				}
				items[i] = fmt.Sprintf("%s[%s, %s]", st, randTable(), randTable())
			}
			return fmt.Sprintf("READ_FROM_STORAGE(%s%s)", qb, strings.Join(items, ", "))
		case 5:
			unit := "MB"
			if rng.IntN(2) == 0 {
				unit = "GB"
			}
			return fmt.Sprintf("MEMORY_QUOTA(%d %s)", rng.IntN(1024), unit)
		case 6:
			return fmt.Sprintf("MAX_EXECUTION_TIME(%d)", rng.Uint64N(1000000))
		case 7:
			return fmt.Sprintf("NTH_PLAN(%d)", rng.IntN(100))
		case 8:
			vals := []string{"ON", "OFF", "'16M'", "1024", "-5", "+10", "`v`"}
			return fmt.Sprintf("SET_VAR(%s = %s)", randIdent(), vals[rng.IntN(len(vals))])
		case 9:
			if rng.IntN(2) == 0 {
				return fmt.Sprintf("QB_NAME(%s)", randIdent())
			}
			return fmt.Sprintf("QB_NAME(%s, %s.%s)", randIdent(), randIdent(), randIdent())
		case 10:
			b := "TRUE"
			if rng.IntN(2) == 0 {
				b = "FALSE"
			}
			if rng.IntN(2) == 0 {
				return fmt.Sprintf("USE_TOJA(%s)", b)
			}
			return fmt.Sprintf("USE_CASCADES(%s)", b)
		default:
			if rng.IntN(2) == 0 {
				return "WRITE_SLOW_LOG"
			}
			qt := "OLAP"
			if rng.IntN(2) == 0 {
				qt = "OLTP"
			}
			return fmt.Sprintf("QUERY_TYPE(%s)", qt)
		}
	}
	for i := 0; i < 160; i++ {
		count := 1 + rng.IntN(3)
		parts := make([]string, count)
		for j := range parts {
			parts[j] = randOneHint()
		}
		sep := " "
		if rng.IntN(2) == 0 {
			sep = ", "
		}
		addHint("rand/hints", strings.Join(parts, sep), 0, 1, 0, 0)
	}

	// 11. Full SQL parse + restore with hints (parse_sql_hint).
	sqlCases := []struct {
		sql  string
		mode mysql.SQLMode
	}{
		{"SELECT /*+ HASH_JOIN(t1, t2) */ * FROM t1 JOIN t2 ON t1.a = t2.a", 0},
		{"SELECT /*+ USE_INDEX(t1, idx1) */ /*+ HASH_AGG() */ COUNT(*) FROM t1", 0},
		{"SELECT /*+ USE_INDEX(t1, idx1) HASH_AGG() */ a FROM t1", 0},
		{"SELECT DISTINCT /*+ STREAM_AGG() */ a FROM t1", 0},
		{"SELECT ALL /*+ AGG_TO_COP() */ a FROM t1", 0},
		{"SELECT STRAIGHT_JOIN /*+ MERGE_JOIN(t1, t2) */ * FROM t1 JOIN t2 ON t1.a = t2.a", 0},
		{"SELECT SQL_NO_CACHE /*+ MAX_EXECUTION_TIME(500) */ 1", 0},
		{"SELECT /*+ SET_VAR(tidb_mem_quota_query=1048576) */ 1", 0},
		{"SELECT /*+ MEMORY_QUOTA(16 MB) */ 1", 0},
		{"SELECT /*+ MEMORY_QUOTA(2 GB) */ 1", 0},
		{"SELECT /*+ NTH_PLAN(2) */ a FROM t1", 0},
		{"SELECT /*+ RESOURCE_GROUP(rg1) */ 1", 0},
		{"SELECT /*+ QB_NAME(qb1) */ a FROM t1 WHERE a IN (SELECT /*+ QB_NAME(qb2) HASH_AGG() */ b FROM t2)", 0},
		{"SELECT /*+ LEADING(t1, (t2, t3)) */ * FROM t1, t2, t3", 0},
		{"SELECT /*+ LEADING(@qb1 t1, (t2, t3)) */ * FROM t1, t2, t3", 0},
		{"SELECT /*+ READ_FROM_STORAGE(TIKV[t1], TIFLASH[t2]) */ * FROM t1 JOIN t2 ON t1.a = t2.a", 0},
		{"SELECT /*+ USE_INDEX(db1.t1 partition(p0, p1) idx1, idx2) */ a FROM db1.t1", 0},
		{"SELECT /*+ FORCE_INDEX(t1 PRIMARY) */ a FROM t1", 0},
		{"SELECT /*+ IGNORE_INDEX(t1) */ a FROM t1", 0},
		{"SELECT /*+ ORDER_INDEX(t1, idx1) */ a FROM t1 ORDER BY a", 0},
		{"SELECT /*+ NO_ORDER_INDEX(t1, idx1) */ a FROM t1 ORDER BY a", 0},
		{"SELECT /*+ INDEX_LOOKUP_PUSHDOWN(t1, idx1) */ a FROM t1", 0},
		{"SELECT /*+ NO_INDEX_LOOKUP_PUSHDOWN(t1, idx1) */ a FROM t1", 0},
		{"SELECT /*+ USE_TOJA(TRUE) USE_CASCADES(FALSE) */ 1", 0},
		{"SELECT /*+ QUERY_TYPE(OLAP) */ 1", 0},
		{"SELECT /*+ TIME_RANGE('2020-01-01 00:00:00', '2020-01-02 00:00:00') */ 1", 0},
		{"SELECT /*+ WRITE_SLOW_LOG */ 1", 0},
		{"SELECT /*+ TIDB_HJ(t1, t2) TIDB_INLJ(t3) TIDB_SMJ(t4) */ 1 FROM t1, t2, t3, t4", 0},
		{"SELECT /*+ NO_DECORRELATE() SEMI_JOIN_REWRITE() IGNORE_PLAN_CACHE() */ 1", 0},
		{"SELECT /*+ READ_CONSISTENT_REPLICA() LIMIT_TO_COP() NO_INDEX_MERGE() */ 1 FROM t1 LIMIT 1", 0},
		{"SELECT /*+ HASH_AGG() */ 1 UNION SELECT /*+ STREAM_AGG() */ 2", 0},
		{"WITH cte AS (SELECT /*+ HASH_AGG() */ a FROM t1) SELECT /*+ STREAM_AGG() */ * FROM cte", 0},
		{"SELECT /*+ HASH_JOIN(t1) */ * FROM (SELECT /*+ USE_INDEX(t1, idx1) */ a FROM t1) s", 0},
		// Warnings: unsupported hints, syntax errors, wrong positions, ANSI quotes
		{"SELECT /*+ BKA(t1) */ 1 FROM t1", 0},
		{"SELECT /*+ unknown_hint() */ 1 FROM t1", 0},
		{"SELECT /*+ MEMORY_QUOTA(9999999999999999 MB) */ 1", 0},
		{"SELECT /*+ SET_VAR(a = 1.5) */ 1", 0},
		{"/*+ HASH_AGG() */ SELECT 1", 0},
		{"SELECT a FROM t1 WHERE /*+ HASH_AGG() */ a = 1", 0},
		{"SELECT a FROM t1 FOR UPDATE /*+ HASH_AGG() */", 0},
		{"SELECT /*+ */ 1", 0},
		{"SELECT /*+ HASH_JOIN(\"t1\") */ 1 FROM \"t1\"", mysql.ModeANSIQuotes},
		{"SELECT /*+ QB_NAME(\"my qb\") */ 1", mysql.ModeANSIQuotes},
		{"SELECT /*+ HASH_AGG() */ 1 /*+ STREAM_AGG() */", 0},
	}
	for _, tc := range sqlCases {
		g.Add("sys/sql_hint", "parse_sql_hint", tc.sql, uint64(tc.mode))
	}
}

package domains

// Domain "memtable_extractor": D12.13 IS1 (core 8 INFORMATION_SCHEMA table schemas,
// GetShardingInfo, ExtractHelper LIKE/ILIKE/REGEXP pattern extraction with Go regexp,
// InfoSchemaBaseExtractor, all 8 core table extractors, and LogicalMemTable column pruning).
//
// Ops:
//   - "table_meta": core 8 INFORMATION_SCHEMA table schemas (table ID, column definitions)
//     and infoschema.GetShardingInfo across DB/TableInfo shapes.
//   - "extract": full SQL planning (Preprocess + PlanBuilder.Build + DoOptimize) on
//     SELECT ... FROM information_schema.<core 8 table> WHERE ..., checking PhysicalMemTable
//     pruned columns, residual Selection, Extractor.ExplainInfo, SkipRequest, ColPredicates,
//     LikePatterns, and extractor probe results (including Go-vs-Rust regexp parity:
//     ASCII-only \w on non-ASCII names, Go-accepted octal \141, Rust-only (?x)/(?u),
//     lowercased \Q...\E, non-patternMatchable partition_name/constraint_name, HasPartitionPred,
//     and InfoSchemaColumnsExtractor.ListColumns with hidden columns).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"sync"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/types"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
)

const memtableExtractorSeed = 20261217

var memtableExtractorMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "memtable_extractor",
		Seed:     memtableExtractorSeed,
		Coverage: memtableExtractorCoverage,
		Files:    []string{"pkg/planner/core/memtable_infoschema_extractor.go"},
		Exempt:   memtableExtractorExempt,
		Gzip:     true,
		Generate: memtableExtractorGenerate,
		Exec:     memtableExtractorExec,
	})
}

var memtableExtractorCoverage = map[string]vec.Coverage{
	"table_meta": {Min: 18},
	"extract": {Min: 60, GoFuncs: []string{
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaBaseExtractor.GetBase",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaBaseExtractor.Extract",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaBaseExtractor.ExplainInfo",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaBaseExtractor.filter",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaBaseExtractor.getSchemaObjectNames",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaIndexesExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaTablesExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaTablesExtractor.HasTableName",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaTablesExtractor.HasTableSchema",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaKeyColumnUsageExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaKeyColumnUsageExtractor.HasConstraint",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaKeyColumnUsageExtractor.HasPrimaryKey",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaKeyColumnUsageExtractor.HasConstraintSchema",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaPartitionsExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaPartitionsExtractor.HasPartition",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaPartitionsExtractor.HasPartitionPred",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaStatisticsExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaStatisticsExtractor.HasIndex",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaStatisticsExtractor.HasPrimaryKey",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaSchemataExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaReferConstExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaReferConstExtractor.HasConstraint",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaColumnsExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaColumnsExtractor.ListColumns",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaViewsExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaTableConstraintsExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaTableConstraintsExtractor.HasConstraintSchema",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaTableConstraintsExtractor.HasConstraint",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaTableConstraintsExtractor.HasPrimaryKey",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaCheckConstraintsExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaCheckConstraintsExtractor.HasConstraint",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaTiDBCheckConstraintsExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaTiDBCheckConstraintsExtractor.HasConstraint",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaSequenceExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaDDLExtractor",
		"pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaDDLExtractor.Extract",
	}},
}

var memtableExtractorExempt = func() map[string]string {
	m := map[string]string{}
	const is24 = "async schema/table listing helpers consumed by INFORMATION_SCHEMA retrievers (D12.13 spec IS2/IS4)"
	for _, f := range []string{
		"InfoSchemaBaseExtractor.ListSchemas",
		"InfoSchemaBaseExtractor.listPredicateSchemas",
		"InfoSchemaBaseExtractor.ListSchemasAndTables",
		"InfoSchemaColumnsExtractor.ListTables",
		"findTablesByID",
		"findTablesByPartID",
		"findTableAndSchemaByName",
		"listTablesForEachSchema",
		"findSchemasForTables",
		"parseIDs",
		"extractStrCIStr",
		"extractStrTableInfo",
		"filterSchemaObjectByRegexp",
	} {
		m["pkg/planner/core/memtable_infoschema_extractor.go:"+f] = is24
	}
	const idxUsage = "TIDB_INDEX_USAGE is a permanently unported write/stats-tracking table (X, D12.13 spec §5.1)"
	m["pkg/planner/core/memtable_infoschema_extractor.go:NewInfoSchemaTiDBIndexUsageExtractor"] = idxUsage
	m["pkg/planner/core/memtable_infoschema_extractor.go:InfoSchemaTiDBIndexUsageExtractor.ListIndexes"] = idxUsage
	return m
}()

type mtShardingCase struct {
	Kind       string `json:"kind"`
	DB         string `json:"db,omitempty"`
	TableName  string `json:"table_name,omitempty"`
	IsView     bool   `json:"is_view,omitempty"`
	IsSequence bool   `json:"is_sequence,omitempty"`
	PKIsHandle bool   `json:"pk_is_handle,omitempty"`
	CommonHdl  bool   `json:"common_handle,omitempty"`
	ShardBits  uint64 `json:"shard_bits,omitempty"`
	AutoRand   uint64 `json:"auto_rand_bits,omitempty"`
	AutoRange  uint64 `json:"auto_rand_range_bits,omitempty"`
	PreSplit   uint64 `json:"pre_split_regions,omitempty"`
	NilTable   bool   `json:"nil_table,omitempty"`
}

type mtExtractCase struct {
	SQL        string   `json:"sql"`
	TableNames []string `json:"table_names,omitempty"`
	Schemas    []string `json:"schemas,omitempty"`
	Indexes    []string `json:"indexes,omitempty"`
	Partitions []string `json:"partitions,omitempty"`
	Constrs    []string `json:"constrs,omitempty"`
	ConstrDBs  []string `json:"constr_dbs,omitempty"`
	CheckCols  bool     `json:"check_cols,omitempty"`
}

func memtableExtractorGenerate(g *vec.Gen, _ *rand.Rand) {
	add := func(tag, op string, arg any) {
		g.Add(tag, op, arg)
	}

	// 1. Core 8 INFORMATION_SCHEMA table metadata (ID + column definitions).
	for _, tbl := range []string{
		infoschema.TableSchemata,
		infoschema.TableTables,
		infoschema.TableColumns,
		infoschema.TableStatistics,
		infoschema.TablePartitions,
		infoschema.TableKeyColumn,
		infoschema.TableReferConst,
		infoschema.TableTiDBIndexes,
		// SM3 schema-metadata tables.
		infoschema.TableViews,
		infoschema.TableSequences,
		infoschema.TableConstraints,
		infoschema.TableCheckConstraints,
		infoschema.TableTiDBCheckConstraints,
		infoschema.TablePlacementPolicies,
		// SM4 privilege and user-attributes tables.
		infoschema.TableUserPrivileges,
		infoschema.TableSchemaPrivileges,
		infoschema.TableTablePrivileges,
		infoschema.TableColumnPrivileges,
		infoschema.TableUserAttributes,
		// RL1 runtime-local-diag tables.
		infoschema.TableProcesslist,
		infoschema.TableMemoryUsage,
		infoschema.TableMemoryUsageOpsHistory,
		infoschema.TableClientErrorsSummaryGlobal,
		infoschema.TableClientErrorsSummaryByUser,
		infoschema.TableClientErrorsSummaryByHost,
		// RL3 runtime-local-diag tables.
		infoschema.TableTiDBTrx,
		infoschema.TableTrxSummary,
		// RL5 runtime-local-diag table.
		infoschema.TableDDLJobs,
		// RL4 runtime-local-diag table.
		infoschema.TableDeadlocks,
		// RL6 runtime-local-diag table.
		infoschema.TableRunawayWatches,
		// CSD1 cluster-storage-diag tables.
		infoschema.TableMetricTables,
		infoschema.TableTiDBServersInfo,
		// CSD2a cluster-storage-diag tables.
		infoschema.TableTiKVStoreStatus,
		infoschema.TableTiKVRegionStatus,
	} {
		add("is1/schema", "table_meta", mtShardingCase{Kind: "schema", TableName: tbl})
	}

	// 2. GetShardingInfo across representative DBInfo/TableInfo shapes.
	for _, sc := range []mtShardingCase{
		{Kind: "sharding", DB: "test", NilTable: true},
		{Kind: "sharding", DB: "test", IsView: true},
		{Kind: "sharding", DB: "mysql"},
		{Kind: "sharding", DB: "information_schema"},
		{Kind: "sharding", DB: "performance_schema"},
		{Kind: "sharding", DB: "metrics_schema"},
		{Kind: "sharding", DB: "test"},
		{Kind: "sharding", DB: "test", PKIsHandle: true},
		{Kind: "sharding", DB: "test", CommonHdl: true},
		{Kind: "sharding", DB: "test", ShardBits: 4},
		{Kind: "sharding", DB: "test", ShardBits: 4, PreSplit: 2},
		{Kind: "sharding", DB: "test", AutoRand: 5},
		{Kind: "sharding", DB: "test", AutoRand: 5, AutoRange: 64},
		{Kind: "sharding", DB: "test", AutoRand: 5, AutoRange: 40},
		{Kind: "sharding", DB: "test", IsSequence: true},
	} {
		add("is1/sharding", "table_meta", sc)
	}

	// 3. Extractor cases across all 8 core tables, exact/pattern/regexp/pruning/skip_request.
	extractCases := []mtExtractCase{
		// --- TABLES: exact, IN, OR, LOWER/UPPER, conflicting skip_request, tidb_table_id ---
		{
			SQL:        "SELECT * FROM information_schema.tables",
			TableNames: []string{"t1", "users_1", "表1"},
			Schemas:    []string{"test", "mysql"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_schema = 'test'",
			TableNames: []string{"t1", "t2"},
			Schemas:    []string{"test", "TEST", "mysql"},
		},
		{
			SQL:        "SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema = 'TEST' AND table_name IN ('t1', 'T2')",
			TableNames: []string{"t1", "T1", "t2", "t3"},
			Schemas:    []string{"test", "other"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE LOWER(table_schema) = 'app_db' AND UPPER(table_name) = 'ORDERS'",
			TableNames: []string{"orders", "ORDERS", "other"},
			Schemas:    []string{"app_db", "APP_DB", "test"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name = 'a' OR table_name = 'b'",
			TableNames: []string{"a", "A", "b", "c"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name = 'a' AND table_name = 'b'",
			TableNames: []string{"a", "b"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name = 'a' AND table_name = 'b' AND table_schema LIKE 't%'",
			TableNames: []string{"a", "b"},
			Schemas:    []string{"test", "mysql"},
		},
		{
			SQL:        "SELECT table_name, tidb_table_id FROM information_schema.tables WHERE tidb_table_id = 42",
			TableNames: []string{"t1"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE tidb_table_id IN (10, 20, 30)",
			TableNames: []string{"t1"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE tidb_table_id = 10 AND tidb_table_id = 20",
			TableNames: []string{"t1"},
		},
		// --- TABLES: LIKE / ILIKE / REGEXP / REGEXP_LIKE + Go-vs-Rust regexp parity ---
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE 't%'",
			TableNames: []string{"t1", "T_upper", "users_1", "at1"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE 't_%' AND table_schema LIKE '%db'",
			TableNames: []string{"t1", "t_a", "t"},
			Schemas:    []string{"app_db", "DB", "test"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name ILIKE 'U_E%'",
			TableNames: []string{"users_1", "User", "other"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE '%a%' AND table_name LIKE '%b%'",
			TableNames: []string{"ab", "ba", "a", "b", "CAB"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE 'a%' OR table_name = 'b'",
			TableNames: []string{"a1", "b", "c"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE 'a.b%'",
			TableNames: []string{"a.b", "a.bc", "axb"},
		},
		// Required by D12.13 spec §4: non-ASCII table name + `\w` (Go ASCII-only vs Rust Unicode).
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name REGEXP '^\\w+$'`,
			TableNames: []string{"users_1", "A_9", "表1", "日本語", "a-b", ""},
		},
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE REGEXP_LIKE(table_name, '^\\w+$')`,
			TableNames: []string{"users_1", "表1", "café", "abc_123"},
		},
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name REGEXP '^\\d+$'`,
			TableNames: []string{"123", "１２３", "abc"},
		},
		// Required by D12.13 spec §4: Go-accepted / Rust-rejected octal escape `^\141$` ('a').
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name REGEXP '^\\141$'`,
			TableNames: []string{"a", "A", "b", "141"},
		},
		// Required by D12.13 spec §4: Rust-accepted / Go-rejected flags `(?x)` and `(?u)`.
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name REGEXP '(?x)a b'`,
			TableNames: []string{"ab", "a b"},
		},
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name REGEXP '(?u)^\\w+$'`,
			TableNames: []string{"users_1", "表1"},
		},
		// Lowercased `\Q...\E` -> `\q...\e` rejected by Go regexp -> stays in Selection.
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name REGEXP '^\\Qa.b\\E$'`,
			TableNames: []string{"a.b", "axb"},
		},
		// Invalid regexp `[z-a]` stays in Selection.
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name REGEXP '[z-a]'`,
			TableNames: []string{"a", "z"},
		},
		// Valid regexp combined with invalid regexp on same column: meetError keeps both in remained!
		{
			SQL:        `SELECT table_name FROM information_schema.tables WHERE table_name LIKE 't%' AND table_name REGEXP '(?x)a b'`,
			TableNames: []string{"t1", "ab"},
		},
		// Non-UTF-8 constants (`x'ff'`, `_binary 0xff25`, `REGEXP _binary 0xff`) must stay unextracted.
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name = x'ff'",
			TableNames: []string{"t1"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE _binary 0xff25",
			TableNames: []string{"t1"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name REGEXP _binary 0xff",
			TableNames: []string{"t1"},
		},
		// Go `strings.ToLower` parity: Greek word-final Σ (`ΟΔΟΣ` -> `οδοσ`, not `οδος`) and Turkish `İ` (`i`, not `i\u0307`).
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE 'ΟΔΟΣ'",
			TableNames: []string{"ΟΔΟΣ", "οδοσ", "οδος"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name LIKE 'İ%'",
			TableNames: []string{"i1", "I1", "İ1"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name = 'ΟΔΟΣ'",
			TableNames: []string{"ΟΔΟΣ", "οδοσ", "οδος"},
		},
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name = 'İ'",
			TableNames: []string{"i", "I", "İ"},
		},
		// Non-pattern-matchable column on TABLES (`tidb_table_id` LIKE -> not extracted).
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE tidb_table_id LIKE '1%'",
			TableNames: []string{"t1"},
		},
		// Mixed exact + LIKE + unextractable residual predicate (`table_type = 'BASE TABLE'`).
		{
			SQL:        "SELECT table_name, table_rows FROM information_schema.tables WHERE table_schema = 'test' AND table_name LIKE 't%' AND table_type = 'BASE TABLE'",
			TableNames: []string{"t1", "other"},
			Schemas:    []string{"test", "mysql"},
		},
		// Case-insensitive LIKE + exact on same column.
		{
			SQL:        "SELECT table_name FROM information_schema.tables WHERE table_name = 'T1' AND table_name LIKE 't%'",
			TableNames: []string{"t1", "T1", "t2"},
		},
		// Single-column projection on TABLES (prunes to 1 col) vs multi-column.
		{
			SQL:        "SELECT table_catalog, table_schema, table_name FROM information_schema.tables WHERE table_schema = 'mysql'",
			Schemas:    []string{"mysql", "test"},
		},

		// --- COLUMNS: column_name exact/LIKE/REGEXP + ListColumns with hidden cols + NO pruning ---
		{
			SQL:       "SELECT column_name FROM information_schema.columns",
			CheckCols: true,
		},
		{
			SQL:       "SELECT column_name FROM information_schema.columns WHERE table_schema = 'test' AND table_name = 't1'",
			CheckCols: true,
		},
		{
			SQL:       "SELECT column_name FROM information_schema.columns WHERE column_name = 'c3'",
			CheckCols: true,
		},
		{
			SQL:       "SELECT column_name FROM information_schema.columns WHERE column_name IN ('c1', 'C3')",
			CheckCols: true,
		},
		{
			SQL:       "SELECT column_name FROM information_schema.columns WHERE column_name LIKE 'c%'",
			CheckCols: true,
		},
		{
			SQL:       `SELECT column_name FROM information_schema.columns WHERE column_name REGEXP '^c[13]$'`,
			CheckCols: true,
		},
		{
			SQL:       `SELECT column_name FROM information_schema.columns WHERE column_name REGEXP '^\\w+$'`,
			CheckCols: true,
		},
		{
			SQL:       "SELECT column_name FROM information_schema.columns WHERE column_name = 'c1' AND column_name = 'c2'",
			CheckCols: true,
		},
		{
			SQL:       "SELECT column_name FROM information_schema.columns WHERE table_schema LIKE 'te%' AND column_name LIKE '%2'",
			CheckCols: true,
		},

		// --- PARTITIONS: partition_name non-patternMatchable + HasPartitionPred + NO pruning ---
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions",
			Partitions: []string{"p0", "p1"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE table_schema = 'test' AND table_name = 't1'",
			Partitions: []string{"p0", "p1"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE tidb_partition_id = 1001",
			Partitions: []string{"p0", "p1"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE tidb_partition_id IN (1001, 1002)",
			Partitions: []string{"p0", "p1"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE partition_name = 'P0'",
			Partitions: []string{"p0", "P0", "p1"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE partition_name IN ('p0', 'p2')",
			Partitions: []string{"p0", "p1", "p2"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE partition_name LIKE 'p%'",
			Partitions: []string{"p0", "p1"},
		},
		{
			SQL:        `SELECT partition_name FROM information_schema.partitions WHERE partition_name REGEXP '^p[01]$'`,
			Partitions: []string{"p0", "p1"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE tidb_partition_id LIKE '10%'",
			Partitions: []string{"p0"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE table_name LIKE 'part%' AND partition_name = 'p1'",
			Partitions: []string{"p0", "p1"},
		},
		{
			SQL:        "SELECT partition_name FROM information_schema.partitions WHERE partition_name = 'p0' AND partition_name = 'p1'",
			Partitions: []string{"p0", "p1"},
		},

		// --- STATISTICS: table_schema, table_name, index_name (patternMatchable) + HasPrimaryKey ---
		{
			SQL:     "SELECT index_name FROM information_schema.statistics",
			Indexes: []string{"PRIMARY", "idx_a", "idx_b"},
		},
		{
			SQL:     "SELECT index_name FROM information_schema.statistics WHERE table_schema = 'test' AND index_name = 'PRIMARY'",
			Indexes: []string{"PRIMARY", "primary", "idx_a"},
		},
		{
			SQL:     "SELECT index_name FROM information_schema.statistics WHERE index_name = 'idx_a'",
			Indexes: []string{"PRIMARY", "idx_a", "IDX_A", "idx_b"},
		},
		{
			SQL:     "SELECT index_name FROM information_schema.statistics WHERE index_name LIKE 'idx_%'",
			Indexes: []string{"PRIMARY", "idx_a", "IDX_B", "other"},
		},
		{
			SQL:     `SELECT index_name FROM information_schema.statistics WHERE index_name REGEXP '^pri'`,
			Indexes: []string{"PRIMARY", "primary", "idx_a"},
		},
		{
			SQL:     "SELECT index_name FROM information_schema.statistics WHERE index_name = 'a' AND index_name = 'b'",
			Indexes: []string{"PRIMARY", "a"},
		},

		// --- KEY_COLUMN_USAGE: table_schema, table_name, constraint_name (NOT patternMatchable), constraint_schema (patternMatchable) ---
		{
			SQL:       "SELECT constraint_name FROM information_schema.key_column_usage",
			Constrs:   []string{"PRIMARY", "fk_1", "uk_a"},
			ConstrDBs: []string{"test", "app_db"},
		},
		{
			SQL:       "SELECT constraint_name FROM information_schema.key_column_usage WHERE constraint_name = 'PRIMARY'",
			Constrs:   []string{"PRIMARY", "primary", "fk_1"},
			ConstrDBs: []string{"test"},
		},
		{
			SQL:       "SELECT constraint_name FROM information_schema.key_column_usage WHERE constraint_name = 'fk_1' AND constraint_schema = 'test'",
			Constrs:   []string{"PRIMARY", "fk_1", "FK_1", "fk_2"},
			ConstrDBs: []string{"test", "TEST", "other"},
		},
		{
			SQL:       "SELECT constraint_name FROM information_schema.key_column_usage WHERE constraint_name LIKE 'fk%'",
			Constrs:   []string{"PRIMARY", "fk_1"},
			ConstrDBs: []string{"test"},
		},
		{
			SQL:       "SELECT constraint_name FROM information_schema.key_column_usage WHERE constraint_schema LIKE 'app%'",
			Constrs:   []string{"PRIMARY", "fk_1"},
			ConstrDBs: []string{"app_db", "APP_2", "test"},
		},
		{
			SQL:       "SELECT constraint_name FROM information_schema.key_column_usage WHERE table_schema = 'test' AND table_name LIKE 't%' AND constraint_name = 'uk_a'",
			Constrs:   []string{"PRIMARY", "uk_a", "fk_1"},
			ConstrDBs: []string{"test"},
		},

		// --- REFERENTIAL_CONSTRAINTS: constraint_schema (patternMatchable), table_name (patternMatchable), constraint_name (NOT patternMatchable) ---
		{
			SQL:     "SELECT constraint_name FROM information_schema.referential_constraints",
			Constrs: []string{"fk_1", "fk_2"},
		},
		{
			SQL:     "SELECT constraint_name FROM information_schema.referential_constraints WHERE constraint_schema = 'test' AND table_name = 't1' AND constraint_name = 'fk_1'",
			Constrs: []string{"fk_1", "FK_1", "fk_2"},
		},
		{
			SQL:     "SELECT constraint_name FROM information_schema.referential_constraints WHERE constraint_schema LIKE 'te%' AND table_name LIKE 't%'",
			Constrs: []string{"fk_1", "fk_2"},
		},
		{
			SQL:     "SELECT constraint_name FROM information_schema.referential_constraints WHERE constraint_name LIKE 'fk%'",
			Constrs: []string{"fk_1", "fk_2"},
		},

		// --- SCHEMATA: schema_name (patternMatchable) ---
		{
			SQL: "SELECT schema_name FROM information_schema.schemata",
		},
		{
			SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name = 'mysql'",
		},
		{
			SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name IN ('mysql', 'TEST')",
		},
		{
			SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'm%'",
		},
		{
			SQL: `SELECT schema_name FROM information_schema.schemata WHERE schema_name REGEXP '^\\w+$'`,
		},
		{
			SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name = 'a' AND schema_name = 'b'",
		},

		// --- TIDB_INDEXES: table_schema, table_name (both patternMatchable) ---
		{
			SQL: "SELECT key_name FROM information_schema.tidb_indexes",
		},
		{
			SQL: "SELECT key_name FROM information_schema.tidb_indexes WHERE table_schema = 'test' AND table_name = 't1'",
		},
		{
			SQL: "SELECT key_name FROM information_schema.tidb_indexes WHERE table_schema LIKE 'te%' AND table_name LIKE 't%'",
		},
		{
			SQL: `SELECT key_name FROM information_schema.tidb_indexes WHERE table_name REGEXP '^\\w+$'`,
		},
		{
			SQL: "SELECT key_name FROM information_schema.tidb_indexes WHERE table_name = 'a' AND table_name = 'b'",
		},
		// --- SM3: VIEWS, SEQUENCES, TABLE_CONSTRAINTS, CHECK_CONSTRAINTS, TIDB_CHECK_CONSTRAINTS ---
		{
			SQL: "SELECT table_name FROM information_schema.views WHERE table_schema = 'db_sm3' AND table_name LIKE 'v_%'",
		},
		{
			SQL: "SELECT table_name FROM information_schema.views WHERE table_schema = 'a' AND table_schema = 'b'",
		},
		{
			SQL: "SELECT sequence_name FROM information_schema.sequences WHERE sequence_schema = 'db_sm3' AND sequence_name LIKE 'seq_%'",
		},
		{
			SQL: "SELECT sequence_name FROM information_schema.sequences WHERE sequence_schema = 'a' AND sequence_schema = 'b'",
		},
		{
			SQL:       "SELECT constraint_name FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' AND constraint_name = 'PRIMARY'",
			Constrs:   []string{"PRIMARY", "primary", "u_a"},
			ConstrDBs: []string{"db_sm3", "other"},
		},
		{
			SQL:       "SELECT constraint_name FROM information_schema.table_constraints WHERE table_schema = 'db_sm3' AND constraint_schema = 'other' AND constraint_name LIKE 'u_%'",
			Constrs:   []string{"u_a", "PRIMARY"},
			ConstrDBs: []string{"db_sm3", "other"},
		},
		{
			SQL:     "SELECT constraint_name FROM information_schema.check_constraints WHERE constraint_schema = 'db_sm3' AND constraint_name = 't_base_chk_1'",
			Constrs: []string{"t_base_chk_1", "T_BASE_CHK_1", "other"},
		},
		{
			SQL:     "SELECT constraint_name FROM information_schema.check_constraints WHERE constraint_schema = 'db_sm3' AND constraint_name LIKE '%chk%'",
			Constrs: []string{"t_base_chk_1", "other"},
		},
		{
			SQL:     "SELECT constraint_name FROM information_schema.tidb_check_constraints WHERE constraint_schema = 'db_sm3' AND table_id = 602 AND constraint_name = 't_common_chk_v'",
			Constrs: []string{"t_common_chk_v", "other"},
		},
		{
			SQL:     "SELECT constraint_name FROM information_schema.tidb_check_constraints WHERE constraint_schema = 'db_sm3' AND table_name LIKE 't_%'",
			Constrs: []string{"t_base_chk_1"},
		},
		// --- RL5: DDL_JOBS (InfoSchemaDDLExtractor) ---
		{
			SQL: "SELECT * FROM information_schema.ddl_jobs",
		},
		{
			SQL: "SELECT job_id, db_name, table_name, state FROM information_schema.ddl_jobs WHERE db_name = 'test'",
		},
		{
			SQL: "SELECT job_id, db_name, table_name, state FROM information_schema.ddl_jobs WHERE db_name = 'TEST' AND table_name LIKE 't_%'",
		},
		{
			SQL: "SELECT job_id, db_name, table_name, state FROM information_schema.ddl_jobs WHERE table_name REGEXP '^ord'",
		},
		{
			SQL: "SELECT job_id, db_name, table_name, state FROM information_schema.ddl_jobs WHERE state IN ('synced', 'running')",
		},
		{
			SQL: "SELECT job_id, db_name, table_name, state FROM information_schema.ddl_jobs WHERE LOWER(db_name) = 'test' AND UPPER(table_name) = 'T1'",
		},
		// --- CSD2a: TIKV_REGION_STATUS (TiKVRegionStatusExtractor) ---
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status",
		},
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status WHERE table_id = 42",
		},
		{
			SQL: "SELECT region_id, table_id FROM information_schema.tikv_region_status WHERE table_id = 100 AND region_id = 7",
		},
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status WHERE table_id IN (200, 42, 42)",
		},
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status WHERE table_id = 42 OR table_id = 99",
		},
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status WHERE table_id = 'not_an_int'",
		},
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status WHERE table_id = -5",
		},
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status WHERE table_id = 1 AND table_id IN (1, 2)",
		},
		{
			SQL: "SELECT * FROM information_schema.tikv_region_status WHERE table_id = 1 OR region_id = 2",
		},
	}

	for _, c := range extractCases {
		add("is1/extract", "extract", c)
	}
}

func findPhysicalMemTable(p base.PhysicalPlan) (*core.PhysicalMemTable, bool) {
	hasSel := false
	var walk func(base.PhysicalPlan) *core.PhysicalMemTable
	walk = func(cur base.PhysicalPlan) *core.PhysicalMemTable {
		if _, ok := cur.(*core.PhysicalSelection); ok {
			hasSel = true
		}
		if pm, ok := cur.(*core.PhysicalMemTable); ok {
			return pm
		}
		for _, c := range cur.Children() {
			if pm := walk(c); pm != nil {
				return pm
			}
		}
		return nil
	}
	pm := walk(p)
	return pm, hasSel
}

func memtableExtractorMockIS() infoschema.InfoSchema {
	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), true)
	if err := b.InitWithDBInfos(nil, nil, nil, 1); err != nil {
		panic(err)
	}
	return b.Build(1)
}

func memtableExtractorExec(op string, args []json.RawMessage) (any, error) {
	memtableExtractorMu.Lock()
	defer memtableExtractorMu.Unlock()

	switch op {
	case "table_meta":
		var c mtShardingCase
		mustUnmarshal(args[0], &c)
		switch c.Kind {
		case "schema":
			is := memtableExtractorMockIS()
			tbl, err := is.TableByName(context.Background(), pmodel.NewCIStr("information_schema"), pmodel.NewCIStr(c.TableName))
			if err != nil {
				return nil, fmt.Errorf("table %s: %w", c.TableName, err)
			}
			meta := tbl.Meta()
			cols := make([]map[string]any, 0, len(meta.Columns))
			for _, col := range meta.Columns {
				cols = append(cols, map[string]any{
					"name":    col.Name.O,
					"tp":      int(col.GetType()),
					"flag":    uint32(col.GetFlag()),
					"flen":    col.GetFlen(),
					"decimal": col.GetDecimal(),
					"charset": col.GetCharset(),
					"collate": col.GetCollate(),
					"default": col.GetDefaultValue(),
				})
			}
			return map[string]any{
				"id":   meta.ID,
				"name": meta.Name.O,
				"cols": cols,
			}, nil

		case "sharding":
			var ti *model.TableInfo
			if !c.NilTable {
				ti = &model.TableInfo{
					ID:                  100,
					Name:                pmodel.NewCIStr("t"),
					PKIsHandle:          c.PKIsHandle,
					IsCommonHandle:      c.CommonHdl,
					ShardRowIDBits:      c.ShardBits,
					AutoRandomBits:      c.AutoRand,
					AutoRandomRangeBits: c.AutoRange,
					PreSplitRegions:     c.PreSplit,
				}
				if c.IsView {
					ti.View = &model.ViewInfo{}
				}
				if c.IsSequence {
					ti.Sequence = &model.SequenceInfo{}
				}
			}
			return map[string]any{
				"sharding_info": infoschema.GetShardingInfo(pmodel.NewCIStr(c.DB), ti),
			}, nil
		default:
			return nil, fmt.Errorf("unknown table_meta kind: %s", c.Kind)
		}

	case "extract":
		var c mtExtractCase
		mustUnmarshal(args[0], &c)

		sctx := showNewCtx("test", 0, math.MaxUint64)
		stmt, err := parser.New().ParseOneStmt(c.SQL, "", "")
		if err != nil {
			return nil, fmt.Errorf("parse %q: %w", c.SQL, err)
		}
		is := memtableExtractorMockIS()
		nodeW := resolve.NewNodeW(stmt)
		if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: is})); err != nil {
			return nil, fmt.Errorf("preprocess %q: %w", c.SQL, err)
		}
		hp := utilhint.NewQBHintHandler(sctx.GetSessionVars().StmtCtx)
		nodeW.Node.Accept(hp)
		builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, hp)
		plan, err := builder.Build(context.Background(), nodeW)
		if err != nil {
			return nil, fmt.Errorf("build %q: %w", c.SQL, err)
		}
		lp, ok := plan.(base.LogicalPlan)
		if !ok {
			return nil, fmt.Errorf("expected LogicalPlan for %q, got %T", c.SQL, plan)
		}
		flag := builder.GetOptFlag() & ^(rule.FlagCollectPredicateColumnsPoint | rule.FlagSyncWaitStatsLoadPoint)
		phys, _, err := core.DoOptimize(context.Background(), sctx.GetPlanCtx(), flag, lp)
		if err != nil {
			return nil, fmt.Errorf("optimize %q: %w", c.SQL, err)
		}
		pm, hasSel := findPhysicalMemTable(phys)
		if pm == nil {
			return nil, fmt.Errorf("no PhysicalMemTable in plan for %q", c.SQL)
		}
		prunedCols := make([]string, 0, len(pm.Columns))
		for _, col := range pm.Columns {
			prunedCols = append(prunedCols, col.Name.O)
		}
		out := map[string]any{
			"top_tp":        phys.TP(),
			"has_selection": hasSel,
			"pruned_cols":   prunedCols,
			"explain_info":  pm.Extractor.ExplainInfo(pm),
		}

		// Extract InfoSchemaBaseExtractor common fields.
		type hasBase interface {
			GetBase() *core.InfoSchemaBaseExtractor
		}
		if hb, ok := pm.Extractor.(hasBase); ok {
			b := hb.GetBase()
			out["skip_request"] = b.SkipRequest
			colPreds := make(map[string][]string, len(b.ColPredicates))
			for k, s := range b.ColPredicates {
				vals := make([]string, 0, len(s))
				for v := range s {
					vals = append(vals, v)
				}
				sort.Strings(vals)
				colPreds[k] = vals
			}
			out["col_predicates"] = colPreds
			likePats := make(map[string][]string, len(b.LikePatterns))
			for k, pats := range b.LikePatterns {
				cp := append([]string(nil), pats...)
				sort.Strings(cp)
				likePats[k] = cp
			}
			out["like_patterns"] = likePats
		}

		// Table-specific probes.
		probes := map[string]any{}
		switch ext := pm.Extractor.(type) {
		case *core.InfoSchemaTablesExtractor:
			if len(c.TableNames) > 0 {
				m := make([]bool, len(c.TableNames))
				for i, n := range c.TableNames {
					m[i] = ext.HasTableName(n)
				}
				probes["has_table_name"] = m
			}
			if len(c.Schemas) > 0 {
				m := make([]bool, len(c.Schemas))
				for i, n := range c.Schemas {
					m[i] = ext.HasTableSchema(n)
				}
				probes["has_table_schema"] = m
			}
		case *core.InfoSchemaColumnsExtractor:
			if c.CheckCols {
				sampleTbl := &model.TableInfo{
					ID:   999,
					Name: pmodel.NewCIStr("sample"),
					Columns: []*model.ColumnInfo{
						{ID: 1, Name: pmodel.NewCIStr("c1"), Hidden: false},
						{ID: 2, Name: pmodel.NewCIStr("_hid"), Hidden: true},
						{ID: 3, Name: pmodel.NewCIStr("c2"), Hidden: false},
						{ID: 4, Name: pmodel.NewCIStr("c3"), Hidden: false},
						{ID: 5, Name: pmodel.NewCIStr("列1"), Hidden: false},
					},
				}
				cols, ords := ext.ListColumns(sampleTbl)
				res := make([]map[string]any, len(cols))
				for i, col := range cols {
					res[i] = map[string]any{"name": col.Name.O, "ord": ords[i]}
				}
				probes["list_columns"] = res
			}
		case *core.InfoSchemaStatisticsExtractor:
			probes["has_primary_key"] = ext.HasPrimaryKey()
			if len(c.Indexes) > 0 {
				m := make([]bool, len(c.Indexes))
				for i, n := range c.Indexes {
					m[i] = ext.HasIndex(n)
				}
				probes["has_index"] = m
			}
		case *core.InfoSchemaPartitionsExtractor:
			probes["has_partition_pred"] = ext.HasPartitionPred()
			if len(c.Partitions) > 0 {
				m := make([]bool, len(c.Partitions))
				for i, n := range c.Partitions {
					m[i] = ext.HasPartition(n)
				}
				probes["has_partition"] = m
			}
		case *core.InfoSchemaKeyColumnUsageExtractor:
			probes["has_primary_key"] = ext.HasPrimaryKey()
			if len(c.Constrs) > 0 {
				m := make([]bool, len(c.Constrs))
				for i, n := range c.Constrs {
					m[i] = ext.HasConstraint(n)
				}
				probes["has_constraint"] = m
			}
			if len(c.ConstrDBs) > 0 {
				m := make([]bool, len(c.ConstrDBs))
				for i, n := range c.ConstrDBs {
					m[i] = ext.HasConstraintSchema(n)
				}
				probes["has_constraint_schema"] = m
			}
		case *core.InfoSchemaReferConstExtractor:
			if len(c.Constrs) > 0 {
				m := make([]bool, len(c.Constrs))
				for i, n := range c.Constrs {
					m[i] = ext.HasConstraint(n)
				}
				probes["has_constraint"] = m
			}
		case *core.InfoSchemaTableConstraintsExtractor:
			probes["has_primary_key"] = ext.HasPrimaryKey()
			if len(c.Constrs) > 0 {
				m := make([]bool, len(c.Constrs))
				for i, n := range c.Constrs {
					m[i] = ext.HasConstraint(n)
				}
				probes["has_constraint"] = m
			}
			if len(c.ConstrDBs) > 0 {
				m := make([]bool, len(c.ConstrDBs))
				for i, n := range c.ConstrDBs {
					m[i] = ext.HasConstraintSchema(n)
				}
				probes["has_constraint_schema"] = m
			}
		case *core.InfoSchemaCheckConstraintsExtractor:
			if len(c.Constrs) > 0 {
				m := make([]bool, len(c.Constrs))
				for i, n := range c.Constrs {
					m[i] = ext.HasConstraint(n)
				}
				probes["has_constraint"] = m
			}
		case *core.InfoSchemaTiDBCheckConstraintsExtractor:
			if len(c.Constrs) > 0 {
				m := make([]bool, len(c.Constrs))
				for i, n := range c.Constrs {
					m[i] = ext.HasConstraint(n)
				}
				probes["has_constraint"] = m
			}
		case *core.TiKVRegionStatusExtractor:
			rawIDs := ext.GetTablesID()
			ids := make([]int64, len(rawIDs))
			copy(ids, rawIDs)
			sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
			probes["tables_id"] = ids
			// Go iterates a string set map in TiKVRegionStatusExtractor.Extract, so multi-ID
			// ExplainInfo order is randomized across runs; canonicalize to ascending ID order
			// (matching Rust's deterministic [M-MAPORDER] output) while preserving single/empty
			// ExplainInfo verbatim.
			if len(ids) > 1 {
				var b []byte
				b = append(b, "table_id in {"...)
				for i, id := range ids {
					if i > 0 {
						b = append(b, ',')
					}
					b = fmt.Appendf(b, "%d", id)
				}
				b = append(b, '}')
				out["explain_info"] = string(b)
			}
		}
		if len(probes) > 0 {
			out["probes"] = probes
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unknown memtable_extractor op: %s", op)
	}
}

// Keep unused types import satisfied if needed in future ops.
var _ = types.NewFieldType

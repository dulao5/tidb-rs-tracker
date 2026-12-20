package domains

// Domain "infoschema_reader": D12.13 IS2 (generic MemTableReaderExec + 5 pure InfoSchemaV2
// tables: SCHEMATA, STATISTICS, TIDB_INDEXES, KEY_COLUMN_USAGE, REFERENTIAL_CONSTRAINTS).
//
// Ops:
//   - "query": full SQL execution (Parse -> Preprocess -> PlanBuilder -> DoOptimize ->
//     ExecutorBuilder -> Open -> Next -> Close) against a deterministic multi-schema catalog
//     covering PKIsHandle, clustered common handle, secondary/unique/invisible/global/partial/
//     expression hidden-column indexes, foreign keys with all ReferOptionTypes, views, local
//     temp tables, column projection (adjustColumns), no-ORDER BY row order, cross-table JOIN
//     (KEY_COLUMN_USAGE JOIN REFERENTIAL_CONSTRAINTS), and privilege/role filtering.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/meta/model"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/auth"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/core/rule"
	"github.com/pingcap/tidb/pkg/privilege"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
)

const infoschemaReaderSeed = 20261218

var infoschemaReaderMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "infoschema_reader",
		Seed:     infoschemaReaderSeed,
		Coverage: infoschemaReaderCoverage,
		Files:    []string{"pkg/executor/memtable_reader.go"},
		Exempt:   infoschemaReaderExempt,
		Gzip:     true,
		Generate: infoschemaReaderGenerate,
		Exec:     infoschemaReaderExec,
	})
}

var infoschemaReaderCoverage = map[string]vec.Coverage{
	"query": {Min: 40, GoFuncs: []string{
		"pkg/executor/memtable_reader.go:MemTableReaderExec.Open",
		"pkg/executor/memtable_reader.go:MemTableReaderExec.Next",
		"pkg/executor/memtable_reader.go:MemTableReaderExec.Close",
		"pkg/executor/memtable_reader.go:dummyCloser.close",
		"pkg/executor/memtable_reader.go:dummyCloser.getRuntimeStats",
	}},
}

var infoschemaReaderExempt = func() map[string]string {
	m := map[string]string{}
	const clusterDiag = "cluster diagnostics / log / hot-region / tikv-peers retrievers covered by D12.13 spec §5.1 cluster-storage-diag unit and live E2E tests"
	for _, f := range []string{
		"pkg/executor/memtable_reader.go:MemTableReaderExec.isInspectionCacheableTable",
		"pkg/executor/memtable_reader.go:clusterConfigRetriever.retrieve",
		"pkg/executor/memtable_reader.go:fetchClusterConfig",
		"pkg/executor/memtable_reader.go:clusterServerInfoRetriever.retrieve",
		"pkg/executor/memtable_reader.go:logResponseHeap.Len",
		"pkg/executor/memtable_reader.go:logResponseHeap.Less",
		"pkg/executor/memtable_reader.go:logResponseHeap.Swap",
		"pkg/executor/memtable_reader.go:logResponseHeap.Push",
		"pkg/executor/memtable_reader.go:logResponseHeap.Pop",
		"pkg/executor/memtable_reader.go:clusterLogRetriever.initialize",
		"pkg/executor/memtable_reader.go:clusterLogRetriever.startRetrieving",
		"pkg/executor/memtable_reader.go:clusterLogRetriever.retrieve",
		"pkg/executor/memtable_reader.go:clusterLogRetriever.close",
		"pkg/executor/memtable_reader.go:clusterLogRetriever.getRuntimeStats",
		"pkg/executor/memtable_reader.go:hotRegionsResponseHeap.Len",
		"pkg/executor/memtable_reader.go:hotRegionsResponseHeap.Less",
		"pkg/executor/memtable_reader.go:hotRegionsResponseHeap.Swap",
		"pkg/executor/memtable_reader.go:hotRegionsResponseHeap.Push",
		"pkg/executor/memtable_reader.go:hotRegionsResponseHeap.Pop",
		"pkg/executor/memtable_reader.go:hotRegionsHistoryRetriver.initialize",
		"pkg/executor/memtable_reader.go:hotRegionsHistoryRetriver.startRetrieving",
		"pkg/executor/memtable_reader.go:hotRegionsHistoryRetriver.retrieve",
		"pkg/executor/memtable_reader.go:hotRegionsHistoryRetriver.getHotRegionRowWithSchemaInfo",
		"pkg/executor/memtable_reader.go:tikvRegionPeersRetriever.retrieve",
		"pkg/executor/memtable_reader.go:tikvRegionPeersRetriever.isUnexpectedStoreID",
		"pkg/executor/memtable_reader.go:tikvRegionPeersRetriever.packTiKVRegionPeersRows",
	} {
		m[f] = clusterDiag
	}
	m["pkg/executor/memtable_reader.go:parseFailpointServerInfo"] =
		"failpoint-only test helper in Go memtable_reader.go; permanently exempt (not reachable on production paths)"
	return m
}()

type isReaderCase struct {
	SQL      string `json:"sql"`
	PrivMode string `json:"priv_mode,omitempty"`
}

// sortedMockIS wraps an InfoSchema so SchemaTableInfos returns tables in deterministic
// descending Name.L order (matching InfoSchemaV2.SchemaSimpleTableInfos reverse-dedup order
// used by tidb-rs mock InfoSchemaV2 when no KV Requirement is attached).
type sortedMockIS struct {
	infoschema.InfoSchema
}

func (s *sortedMockIS) SchemaTableInfos(ctx context.Context, schema pmodel.CIStr) ([]*model.TableInfo, error) {
	tbls, err := s.InfoSchema.SchemaTableInfos(ctx, schema)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(tbls, func(a, b *model.TableInfo) int {
		return strings.Compare(b.Name.L, a.Name.L)
	})
	return tbls, nil
}

// mockISPrivMgr models database-, table-, and role-scoped privileges deterministically.
type mockISPrivMgr struct {
	privilege.Manager
	// allowedDBs grants AllPriv on schema (db.L -> true).
	allowedDBs map[string]bool
	// allowedTables grants AllPriv on table ("db.table" -> true).
	allowedTables map[string]bool
	// roleDBs grants AllPriv on schema when a role is active (roleName -> db.L -> true).
	roleDBs map[string]map[string]bool
}

func (m *mockISPrivMgr) RequestVerification(
	activeRoles []*auth.RoleIdentity,
	db, table, _ string,
	_ mysql.PrivilegeType,
) bool {
	dbL := strings.ToLower(db)
	tblL := strings.ToLower(table)
	// information_schema is always readable for SELECT queries on it.
	if dbL == "information_schema" {
		return true
	}
	if m.allowedDBs[dbL] {
		return true
	}
	if tblL == "" {
		// DB-level visibility check (e.g. SCHEMATA): visible if user has any table grant in that DB.
		prefix := dbL + "."
		for k, ok := range m.allowedTables {
			if ok && strings.HasPrefix(k, prefix) {
				return true
			}
		}
	} else if m.allowedTables[dbL+"."+tblL] {
		return true
	}
	for _, r := range activeRoles {
		if dbs := m.roleDBs[r.Username]; dbs != nil && dbs[dbL] {
			return true
		}
	}
	return false
}

func isReaderBuildFixtureIS() infoschema.InfoSchema {
	mkCol := func(id int64, offset int, name string, tp byte, flen int, flag uint, hidden bool, genExpr string) *model.ColumnInfo {
		ft := types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetFlag(flag)
		if tp == mysql.TypeVarchar || tp == mysql.TypeBlob {
			ft.SetCharset(mysql.DefaultCharset)
			ft.SetCollate(mysql.DefaultCollationName)
		}
		return &model.ColumnInfo{
			ID:                  id,
			Name:                pmodel.NewCIStr(name),
			Offset:              offset,
			FieldType:           *ft,
			State:               model.StatePublic,
			Hidden:              hidden,
			GeneratedExprString: genExpr,
		}
	}

	// Table 201: db_alpha.t_pk_handle (PKIsHandle, prefix UK, invisible expr index, partial+global index, write-only index)
	tPkHandle := &model.TableInfo{
		ID:         201,
		DBID:       101,
		Name:       pmodel.NewCIStr("t_pk_handle"),
		Charset:    mysql.DefaultCharset,
		Collate:    mysql.DefaultCollationName,
		State:      model.StatePublic,
		PKIsHandle: true,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag|mysql.PriKeyFlag, false, ""),
			mkCol(2, 1, "name", mysql.TypeVarchar, 64, 0, false, ""),
			mkCol(3, 2, "val", mysql.TypeLong, 11, mysql.NotNullFlag, false, ""),
			mkCol(4, 3, "_V$_expr_0", mysql.TypeLong, 11, 0, true, "(`val` + 1)"),
		},
		Indices: []*model.IndexInfo{
			{
				ID:      1,
				Name:    pmodel.NewCIStr("uk_name_prefix"),
				Table:   pmodel.NewCIStr("t_pk_handle"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("name"), Offset: 1, Length: 16}},
				Unique:  true,
				Comment: "prefix uk",
				State:   model.StatePublic,
			},
			{
				ID:        2,
				Name:      pmodel.NewCIStr("idx_expr_inv"),
				Table:     pmodel.NewCIStr("t_pk_handle"),
				Columns:   []*model.IndexColumn{{Name: pmodel.NewCIStr("_V$_expr_0"), Offset: 3, Length: types.UnspecifiedLength}},
				Invisible: true,
				State:     model.StatePublic,
			},
			{
				ID:                  3,
				Name:                pmodel.NewCIStr("idx_partial_global"),
				Table:               pmodel.NewCIStr("t_pk_handle"),
				Columns:             []*model.IndexColumn{{Name: pmodel.NewCIStr("val"), Offset: 2, Length: types.UnspecifiedLength}},
				Global:              true,
				ConditionExprString: "(`val` > 0)",
				State:               model.StatePublic,
			},
			{
				ID:      4,
				Name:    pmodel.NewCIStr("idx_write_only"),
				Table:   pmodel.NewCIStr("t_pk_handle"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("val"), Offset: 2, Length: types.UnspecifiedLength}},
				State:   model.StateWriteOnly,
			},
		},
	}

	// Table 202: db_alpha.t_common_handle (clustered composite PK, unique index mixing hidden+visible col)
	tCommonHandle := &model.TableInfo{
		ID:             202,
		DBID:           101,
		Name:           pmodel.NewCIStr("t_common_handle"),
		Charset:        mysql.DefaultCharset,
		Collate:        mysql.DefaultCollationName,
		State:          model.StatePublic,
		IsCommonHandle: true,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "k1", mysql.TypeVarchar, 32, mysql.NotNullFlag|mysql.PriKeyFlag, false, ""),
			mkCol(2, 1, "k2", mysql.TypeVarchar, 32, mysql.NotNullFlag|mysql.PriKeyFlag, false, ""),
			mkCol(3, 2, "payload", mysql.TypeBlob, 65535, 0, false, ""),
			mkCol(4, 3, "_V$_uk_hidden", mysql.TypeVarchar, 64, 0, true, "lower(`k1`)"),
		},
		Indices: []*model.IndexInfo{
			{
				ID:      1,
				Name:    pmodel.NewCIStr("PRIMARY"),
				Table:   pmodel.NewCIStr("t_common_handle"),
				Primary: true,
				Unique:  true,
				Columns: []*model.IndexColumn{
					{Name: pmodel.NewCIStr("k1"), Offset: 0, Length: types.UnspecifiedLength},
					{Name: pmodel.NewCIStr("k2"), Offset: 1, Length: types.UnspecifiedLength},
				},
				State: model.StatePublic,
			},
			{
				ID:     2,
				Name:   pmodel.NewCIStr("uk_hidden_mix"),
				Table:  pmodel.NewCIStr("t_common_handle"),
				Unique: true,
				Columns: []*model.IndexColumn{
					{Name: pmodel.NewCIStr("_V$_uk_hidden"), Offset: 3, Length: types.UnspecifiedLength},
					{Name: pmodel.NewCIStr("k2"), Offset: 1, Length: types.UnspecifiedLength},
				},
				State: model.StatePublic,
			},
		},
	}

	// Table 205: db_alpha.t_local_tmp (TempTableLocal — skipped by findTableAndSchemaByName)
	tLocalTmp := &model.TableInfo{
		ID:            205,
		DBID:          101,
		Name:          pmodel.NewCIStr("t_local_tmp"),
		Charset:       mysql.DefaultCharset,
		Collate:       mysql.DefaultCollationName,
		State:         model.StatePublic,
		PKIsHandle:    true,
		TempTableType: model.TempTableLocal,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag|mysql.PriKeyFlag, false, ""),
		},
	}

	// Table 203: db_beta.t_fk_child (PKIsHandle, secondary index, 2 FKs covering CASCADE/SET NULL/default/RESTRICT)
	tFkChild := &model.TableInfo{
		ID:         203,
		DBID:       102,
		Name:       pmodel.NewCIStr("t_fk_child"),
		Charset:    "latin1",
		Collate:    "latin1_bin",
		State:      model.StatePublic,
		PKIsHandle: true,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag|mysql.PriKeyFlag, false, ""),
			mkCol(2, 1, "parent_id", mysql.TypeLonglong, 20, mysql.NotNullFlag, false, ""),
			mkCol(3, 2, "code", mysql.TypeVarchar, 32, 0, false, ""),
		},
		Indices: []*model.IndexInfo{
			{
				ID:      1,
				Name:    pmodel.NewCIStr("idx_parent"),
				Table:   pmodel.NewCIStr("t_fk_child"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("parent_id"), Offset: 1, Length: types.UnspecifiedLength}},
				Comment: "parent ref",
				State:   model.StatePublic,
			},
		},
		ForeignKeys: []*model.FKInfo{
			{
				ID:        1,
				Name:      pmodel.NewCIStr("fk_parent"),
				RefSchema: pmodel.NewCIStr("db_alpha"),
				RefTable:  pmodel.NewCIStr("t_pk_handle"),
				RefCols:   []pmodel.CIStr{pmodel.NewCIStr("id")},
				Cols:      []pmodel.CIStr{pmodel.NewCIStr("parent_id")},
				OnUpdate:  int(pmodel.ReferOptionCascade),
				OnDelete:  int(pmodel.ReferOptionSetNull),
				State:     model.StatePublic,
			},
			{
				ID:        2,
				Name:      pmodel.NewCIStr("fk_default_rule"),
				RefSchema: pmodel.NewCIStr("db_alpha"),
				RefTable:  pmodel.NewCIStr("t_common_handle"),
				RefCols:   []pmodel.CIStr{pmodel.NewCIStr("k2")},
				Cols:      []pmodel.CIStr{pmodel.NewCIStr("code")},
				OnUpdate:  int(pmodel.ReferOptionNoOption),
				OnDelete:  int(pmodel.ReferOptionRestrict),
				State:     model.StatePublic,
			},
		},
	}

	// Table 204: db_beta.v_summary (View — skipped by REFERENTIAL_CONSTRAINTS !IsBaseTable())
	vSummary := &model.TableInfo{
		ID:      204,
		DBID:    102,
		Name:    pmodel.NewCIStr("v_summary"),
		Charset: "latin1",
		Collate: "latin1_bin",
		State:   model.StatePublic,
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			SelectStmt: "SELECT 1",
		},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag, false, ""),
		},
	}

	// Deliberately add DBs in non-sorted order (db_beta, db_alpha, db_gamma) to exercise sorting.
	dbBeta := &model.DBInfo{
		ID:                 102,
		Name:               pmodel.NewCIStr("db_beta"),
		Charset:            "latin1",
		Collate:            "latin1_bin",
		State:              model.StatePublic,
		PlacementPolicyRef: &model.PolicyRefInfo{ID: 501, Name: pmodel.NewCIStr("policy_gold")},
	}
	dbBeta.Deprecated.Tables = []*model.TableInfo{tFkChild, vSummary}
	dbAlpha := &model.DBInfo{
		ID:      101,
		Name:    pmodel.NewCIStr("db_alpha"),
		Charset: "",
		Collate: "",
		State:   model.StatePublic,
	}
	dbAlpha.Deprecated.Tables = []*model.TableInfo{tPkHandle, tCommonHandle, tLocalTmp}
	dbGamma := &model.DBInfo{
		ID:      103,
		Name:    pmodel.NewCIStr("db_gamma"),
		Charset: "utf8mb4",
		Collate: "utf8mb4_general_ci",
		State:   model.StatePublic,
	}

	// Use v1 builder so all DBInfos/TableInfos are resident in memory without a KV store.
	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), false)
	if err := b.InitWithDBInfos([]*model.DBInfo{dbBeta, dbAlpha, dbGamma}, nil, nil, 1); err != nil {
		panic(fmt.Sprintf("isReaderBuildFixtureIS InitWithDBInfos: %v", err))
	}
	return &sortedMockIS{InfoSchema: b.Build(math.MaxUint64)}
}

func infoschemaReaderGenerate(g *vec.Gen, _ *rand.Rand) {
	add := func(tag string, c isReaderCase) {
		g.Add(tag, "query", c)
	}

	// --- SCHEMATA ---
	for _, c := range []isReaderCase{
		{SQL: "SELECT * FROM information_schema.schemata WHERE schema_name LIKE 'db_%'"},
		{SQL: "SELECT * FROM information_schema.schemata WHERE schema_name = 'db_alpha'"},
		{SQL: "SELECT * FROM information_schema.schemata WHERE schema_name IN ('db_gamma', 'db_alpha', 'no_such_db')"},
		{SQL: "SELECT schema_name, default_character_set_name, default_collation_name, tidb_placement_policy_name FROM information_schema.schemata WHERE schema_name REGEXP '^db_[ab]'"},
		{SQL: "SELECT * FROM information_schema.schemata WHERE schema_name = 'db_alpha' AND schema_name = 'db_beta'"},
		{SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'db_%'", PrivMode: "user_alpha"},
		{SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'db_%'", PrivMode: "user_table_only"},
		{SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'db_%'", PrivMode: "role_inactive"},
		{SQL: "SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'db_%'", PrivMode: "role_active"},
	} {
		add("is2/schemata", c)
	}

	// --- STATISTICS ---
	for _, c := range []isReaderCase{
		{SQL: "SELECT * FROM information_schema.statistics WHERE table_schema LIKE 'db_%'"},
		{SQL: "SELECT * FROM information_schema.statistics WHERE table_schema = 'db_alpha'"},
		{SQL: "SELECT * FROM information_schema.statistics WHERE table_name = 't_pk_handle'"},
		{SQL: "SELECT * FROM information_schema.statistics WHERE table_name IN ('t_common_handle', 't_pk_handle')"},
		{SQL: "SELECT * FROM information_schema.statistics WHERE table_schema = 'db_alpha' AND index_name = 'PRIMARY'"},
		{SQL: "SELECT table_name, index_name, seq_in_index, column_name, sub_part, nullable, is_visible, Expression FROM information_schema.statistics WHERE table_schema = 'db_alpha' AND index_name LIKE 'idx_%'"},
		{SQL: "SELECT table_name, index_name, column_name FROM information_schema.statistics WHERE table_schema = 'db_alpha' AND index_name = 'idx_write_only'"},
		{SQL: "SELECT * FROM information_schema.statistics WHERE table_name = 't_local_tmp'"},
		{SQL: "SELECT * FROM information_schema.statistics WHERE table_name = 'a' AND table_name = 'b'"},
		{SQL: "SELECT table_schema, table_name, index_name, column_name FROM information_schema.statistics WHERE table_schema LIKE 'db_%'", PrivMode: "user_alpha"},
		{SQL: "SELECT table_schema, table_name, index_name, column_name FROM information_schema.statistics WHERE table_schema LIKE 'db_%'", PrivMode: "user_table_only"},
		{SQL: "SELECT table_schema, table_name, index_name, column_name FROM information_schema.statistics WHERE table_schema LIKE 'db_%'", PrivMode: "role_inactive"},
		{SQL: "SELECT table_schema, table_name, index_name, column_name FROM information_schema.statistics WHERE table_schema LIKE 'db_%'", PrivMode: "role_active"},
	} {
		add("is2/statistics", c)
	}

	// --- TIDB_INDEXES ---
	for _, c := range []isReaderCase{
		{SQL: "SELECT * FROM information_schema.tidb_indexes WHERE table_schema LIKE 'db_%'"},
		{SQL: "SELECT * FROM information_schema.tidb_indexes WHERE table_schema = 'db_alpha' AND table_name = 't_pk_handle'"},
		{SQL: "SELECT * FROM information_schema.tidb_indexes WHERE table_name = 't_common_handle'"},
		{SQL: "SELECT table_name, key_name, column_name, is_visible, clustered, is_global, predicate FROM information_schema.tidb_indexes WHERE table_name IN ('t_fk_child', 't_pk_handle')"},
		{SQL: "SELECT * FROM information_schema.tidb_indexes WHERE table_name = 't_local_tmp'"},
		{SQL: "SELECT * FROM information_schema.tidb_indexes WHERE table_schema = 'db_alpha' AND table_schema = 'db_beta'"},
		{SQL: "SELECT table_schema, table_name, key_name FROM information_schema.tidb_indexes WHERE table_schema LIKE 'db_%'", PrivMode: "user_alpha"},
		{SQL: "SELECT table_schema, table_name, key_name FROM information_schema.tidb_indexes WHERE table_schema LIKE 'db_%'", PrivMode: "user_table_only"},
		{SQL: "SELECT table_schema, table_name, key_name FROM information_schema.tidb_indexes WHERE table_schema LIKE 'db_%'", PrivMode: "role_active"},
	} {
		add("is2/tidb_indexes", c)
	}

	// --- KEY_COLUMN_USAGE ---
	for _, c := range []isReaderCase{
		{SQL: "SELECT * FROM information_schema.key_column_usage WHERE table_schema LIKE 'db_%'"},
		{SQL: "SELECT * FROM information_schema.key_column_usage WHERE table_schema = 'db_alpha'"},
		{SQL: "SELECT * FROM information_schema.key_column_usage WHERE table_schema = 'db_alpha' AND constraint_name = 'PRIMARY'"},
		{SQL: "SELECT table_name, constraint_name, column_name, ordinal_position, position_in_unique_constraint FROM information_schema.key_column_usage WHERE table_name = 't_common_handle' AND constraint_name = 'uk_hidden_mix'"},
		{SQL: "SELECT * FROM information_schema.key_column_usage WHERE table_name = 't_fk_child'"},
		{SQL: "SELECT * FROM information_schema.key_column_usage WHERE constraint_schema = 'db_beta'"},
		{SQL: "SELECT * FROM information_schema.key_column_usage WHERE constraint_schema = 'db_alpha' AND table_schema = 'db_beta'"},
		{SQL: "SELECT * FROM information_schema.key_column_usage WHERE table_name = 't_local_tmp'"},
		{SQL: "SELECT table_schema, table_name, constraint_name, column_name FROM information_schema.key_column_usage WHERE table_schema LIKE 'db_%'", PrivMode: "user_alpha"},
		{SQL: "SELECT table_schema, table_name, constraint_name, column_name FROM information_schema.key_column_usage WHERE table_schema LIKE 'db_%'", PrivMode: "user_table_only"},
		{SQL: "SELECT table_schema, table_name, constraint_name, column_name FROM information_schema.key_column_usage WHERE table_schema LIKE 'db_%'", PrivMode: "role_inactive"},
		{SQL: "SELECT table_schema, table_name, constraint_name, column_name FROM information_schema.key_column_usage WHERE table_schema LIKE 'db_%'", PrivMode: "role_active"},
	} {
		add("is2/key_column_usage", c)
	}

	// --- REFERENTIAL_CONSTRAINTS + JOIN ---
	for _, c := range []isReaderCase{
		{SQL: "SELECT * FROM information_schema.referential_constraints"},
		{SQL: "SELECT * FROM information_schema.referential_constraints WHERE constraint_schema = 'db_beta'"},
		{SQL: "SELECT * FROM information_schema.referential_constraints WHERE table_name = 't_fk_child' AND constraint_name = 'fk_parent'"},
		{SQL: "SELECT constraint_name, update_rule, delete_rule, referenced_table_name FROM information_schema.referential_constraints WHERE constraint_name = 'fk_default_rule'"},
		{SQL: "SELECT * FROM information_schema.referential_constraints WHERE table_name = 'v_summary'"},
		{SQL: "SELECT * FROM information_schema.referential_constraints WHERE constraint_schema = 'a' AND constraint_schema = 'b'"},
		{SQL: "SELECT constraint_name, table_name FROM information_schema.referential_constraints", PrivMode: "user_alpha"},
		{SQL: "SELECT constraint_name, table_name FROM information_schema.referential_constraints", PrivMode: "user_table_only"},
		{SQL: "SELECT constraint_name, table_name FROM information_schema.referential_constraints", PrivMode: "role_inactive"},
		{SQL: "SELECT constraint_name, table_name FROM information_schema.referential_constraints", PrivMode: "role_active"},
		{SQL: "SELECT k.constraint_name, k.column_name, k.referenced_table_name, r.update_rule, r.delete_rule FROM information_schema.key_column_usage k JOIN information_schema.referential_constraints r ON k.constraint_schema = r.constraint_schema AND k.constraint_name = r.constraint_name ORDER BY k.constraint_name, k.ordinal_position"},
	} {
		add("is2/refer_const", c)
	}
}

func infoschemaReaderExec(op string, args []json.RawMessage) (any, error) {
	infoschemaReaderMu.Lock()
	defer infoschemaReaderMu.Unlock()

	if op != "query" {
		return nil, fmt.Errorf("unknown infoschema_reader op: %s", op)
	}
	var c isReaderCase
	mustUnmarshal(args[0], &c)

	sctx := showNewCtx("", 0, math.MaxUint64)
	sctx.GetSessionVars().TimeZone = time.UTC
	sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)

	is := isReaderBuildFixtureIS()
	sctx.GetSessionVars().SnapshotInfoschema = is

	switch c.PrivMode {
	case "", "none":
		// nil privilege manager
	case "user_alpha":
		privilege.BindPrivilegeManager(sctx, &mockISPrivMgr{
			allowedDBs: map[string]bool{"db_alpha": true},
		})
	case "user_table_only":
		privilege.BindPrivilegeManager(sctx, &mockISPrivMgr{
			allowedTables: map[string]bool{"db_beta.t_fk_child": true},
		})
	case "role_inactive":
		privilege.BindPrivilegeManager(sctx, &mockISPrivMgr{
			roleDBs: map[string]map[string]bool{"r_beta": {"db_beta": true}},
		})
	case "role_active":
		sctx.GetSessionVars().ActiveRoles = []*auth.RoleIdentity{{Username: "r_beta", Hostname: "%"}}
		privilege.BindPrivilegeManager(sctx, &mockISPrivMgr{
			roleDBs: map[string]map[string]bool{"r_beta": {"db_beta": true}},
		})
	default:
		return nil, fmt.Errorf("unknown priv_mode %q", c.PrivMode)
	}

	stmt, err := parser.New().ParseOneStmt(c.SQL, "", "")
	if err != nil {
		return showErrOut(err), nil
	}
	nodeW := resolve.NewNodeW(stmt)
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: is})); err != nil {
		return showErrOut(err), nil
	}
	hp := utilhint.NewQBHintHandler(sctx.GetSessionVars().StmtCtx)
	nodeW.Node.Accept(hp)
	builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, hp)
	plan, err := builder.Build(context.Background(), nodeW)
	if err != nil {
		return showErrOut(err), nil
	}
	lp := plan.(base.LogicalPlan)
	outNames := lp.OutputNames()
	flag := builder.GetOptFlag() & ^(rule.FlagCollectPredicateColumnsPoint | rule.FlagSyncWaitStatsLoadPoint)
	phys, _, err := core.DoOptimize(context.Background(), sctx.GetPlanCtx(), flag, lp)
	if err != nil {
		return showErrOut(err), nil
	}

	eb := executor.NewMockExecutorBuilderForTest(sctx, is, nil)
	e := eb.Build(phys)
	if e == nil {
		if bErr := beBuilderErr(eb); bErr != nil {
			return showErrOut(bErr), nil
		}
		return nil, fmt.Errorf("infoschema_reader: nil executor without error for %s", c.SQL)
	}

	ctx := context.Background()
	if err := e.Open(ctx); err != nil {
		return showErrOut(err), nil
	}
	chk := chunk.NewChunkWithCapacity(e.RetFieldTypes(), 64)
	rows := [][]any{}
	for {
		if err := e.Next(ctx, chk); err != nil {
			_ = e.Close()
			return showErrOut(err), nil
		}
		if chk.NumRows() == 0 {
			break
		}
		for i := 0; i < chk.NumRows(); i++ {
			r := chk.GetRow(i)
			vals := make([]any, 0, e.Schema().Len())
			for colIdx, col := range e.Schema().Columns {
				if r.IsNull(colIdx) {
					vals = append(vals, nil)
				} else {
					vals = append(vals, r.GetDatum(colIdx, col.RetType).String())
				}
			}
			rows = append(rows, vals)
		}
	}
	if err := e.Close(); err != nil {
		return showErrOut(err), nil
	}
	colNames := make([]string, len(e.Schema().Columns))
	for i := range e.Schema().Columns {
		if i < len(outNames) {
			colNames[i] = outNames[i].ColName.O
		}
	}
	return map[string]any{
		"cols": colNames,
		"rows": rows,
	}, nil
}

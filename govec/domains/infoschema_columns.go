package domains

// Domain "infoschema_columns": D12.13 IS4 (hugeMemTableRetriever + INFORMATION_SCHEMA.COLUMNS
// + view/nested-view/broken-view expansion + AllColumnPrivs privilege & role filtering).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/ngaut/pools"
	"github.com/pingcap/tidb/pkg/domain"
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
	"github.com/pingcap/tidb/pkg/sessiontxn"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util"
	"github.com/pingcap/tidb/pkg/util/chunk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/pingcap/tidb/pkg/util/sqlexec"
)

const infoschemaColumnsSeed = 20261220

var infoschemaColumnsMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "infoschema_columns",
		Seed:     infoschemaColumnsSeed,
		Coverage: infoschemaColumnsCoverage,
		Files:    []string{"pkg/executor/infoschema_reader.go"},
		Exempt:   infoschemaColumnsExempt,
		Gzip:     true,
		Generate: infoschemaColumnsGenerate,
		Exec:     infoschemaColumnsExec,
	})
}

var infoschemaColumnsCoverage = map[string]vec.Coverage{
	"query": {Min: 20, GoFuncs: []string{
		"pkg/executor/infoschema_reader.go:hugeMemTableRetriever.retrieve",
		"pkg/executor/infoschema_reader.go:hugeMemTableRetriever.setDataForColumns",
		"pkg/executor/infoschema_reader.go:hugeMemTableRetriever.setDataForColumnsWithOneTable",
		"pkg/executor/infoschema_reader.go:hugeMemTableRetriever.dataForColumnsInTable",
		"pkg/executor/infoschema_reader.go:calcCharOctLength",
		"pkg/executor/infoschema_reader.go:adjustColumns",
	}},
}

var infoschemaColumnsExempt = func() map[string]string {
	m := map[string]string{}
	const otherCore = "covered by infoschema_reader and stats_table_row_cache domains (D12.13 spec §4)"
	for _, fn := range []string{
		"getAutoIncrementID",
		"memtableRetriever.keyColumnUsageInTable",
		"memtableRetriever.retrieve",
		"memtableRetriever.setDataForStatistics",
		"memtableRetriever.setDataForStatisticsInTable",
		"memtableRetriever.setDataFromIndex",
		"memtableRetriever.setDataFromIndexes",
		"memtableRetriever.setDataFromKeyColumnUsage",
		"memtableRetriever.setDataFromOneTable",
		"memtableRetriever.setDataFromPartitions",
		"memtableRetriever.setDataFromReferConst",
		"memtableRetriever.setDataFromSchemata",
		"memtableRetriever.setDataFromTables",
		"memtableRetriever.updateStatsCacheIfNeed",
		"onlySchemaOrTableColPredicates",
		"onlySchemaOrTableColumns",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = otherCore
	}
	const sm1 = "covered by infoschema_static domain (D12.13 spec SM1)"
	for _, fn := range []string{
		"memtableRetriever.dataForCollationCharacterSetApplicability",
		"memtableRetriever.recordMemoryConsume",
		"memtableRetriever.setDataForPseudoProfiling",
		"memtableRetriever.setDataForVariablesInfo",
		"memtableRetriever.setDataFromCharacterSets",
		"memtableRetriever.setDataFromCollations",
		"memtableRetriever.setDataFromEngines",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = sm1
	}
	const sm3 = "covered by infoschema_meta domain (D12.13 spec SM3)"
	for _, fn := range []string{
		"memtableRetriever.setDataFromCheckConstraints",
		"memtableRetriever.setDataFromPlacementPolicies",
		"memtableRetriever.setDataFromSequences",
		"memtableRetriever.setDataFromTableConstraints",
		"memtableRetriever.setDataFromTiDBCheckConstraints",
		"memtableRetriever.setDataFromViews",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = sm3
	}
	const nonCore = "non-core INFORMATION_SCHEMA table retriever deferred outside D12.13 spec §5.1"
	for _, fn := range []string{
		"DDLJobsReaderExec.Close",
		"DDLJobsReaderExec.Next",
		"DDLJobsReaderExec.Open",
		"TiFlashSystemTableRetriever.dataForTiFlashSystemTables",
		"TiFlashSystemTableRetriever.initialize",
		"TiFlashSystemTableRetriever.retrieve",
		"calRemainInfoForAnalyzeStatus",
		"checkRule",
		"dataForAnalyzeStatusHelper",
		"dataLockWaitsTableRetriever.retrieve",
		"deadlocksTableRetriever.nextIndexPair",
		"deadlocksTableRetriever.retrieve",
		"decodeTableIDFromRule",
		"getRemainDurationForAnalyzeStatusHelper",
		"hasPriv",
		"memtableRetriever.dataForTableTiFlashReplica",
		"memtableRetriever.dataForTiDBClusterInfo",
		"memtableRetriever.dataForTiKVStoreStatus",
		"memtableRetriever.getRegionsInfoForSingleTable",
		"memtableRetriever.getRegionsInfoForTable",
		"memtableRetriever.setDataForAnalyzeStatus",
		"memtableRetriever.setDataForAttributes",
		"memtableRetriever.setDataForClientErrorsSummary",
		"memtableRetriever.setDataForClusterMemoryUsage",
		"memtableRetriever.setDataForClusterMemoryUsageOpsHistory",
		"memtableRetriever.setDataForClusterProcessList",
		"memtableRetriever.setDataForClusterTrxSummary",
		"memtableRetriever.setDataForHotRegionByMetrics",
		"memtableRetriever.setDataForMemoryUsage",
		"memtableRetriever.setDataForMemoryUsageOpsHistory",
		"memtableRetriever.setDataForMetricTables",
		"memtableRetriever.setDataForProcessList",
		"memtableRetriever.setDataForServersInfo",
		"memtableRetriever.setDataForTiDBHotRegions",
		"memtableRetriever.setDataForTiKVRegionStatus",
		"memtableRetriever.setDataForTrxSummary",
		"memtableRetriever.setDataForUserAttributes",
		"memtableRetriever.setDataFromClusterIndexUsage",
		"memtableRetriever.setDataFromColumnPrivileges",
		"memtableRetriever.setDataFromIndexUsage",
		"memtableRetriever.setDataFromKeywords",
		"memtableRetriever.setDataFromResourceGroups",
		"memtableRetriever.setDataFromRunawayWatches",
		"memtableRetriever.setDataFromSchemaPrivileges",
		"memtableRetriever.setDataFromTablePrivileges",
		"memtableRetriever.setDataFromUserPrivileges",
		"memtableRetriever.setNewTiKVRegionStatusCol",
		"tableOrPartitionNotExist",
		"tableStorageStatsRetriever.initialize",
		"tableStorageStatsRetriever.retrieve",
		"tableStorageStatsRetriever.setDataForTableStorageStats",
		"tidbTrxTableRetriever.retrieve",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = nonCore
	}
	return m
}()

type is4ColumnsCase struct {
	SQL      string `json:"sql"`
	PrivMode string `json:"priv_mode,omitempty"`
}

// is4SysCtx wraps *mock.Context so runWithSystemSession can check out/return a clean internal
// session from Domain.SysSessionPool() with SnapshotInfoschema set and no PrivilegeManager.
type is4SysCtx struct {
	*mock.Context
	is infoschema.InfoSchema
}

func (c *is4SysCtx) Close() {}

func (c *is4SysCtx) GetSQLExecutor() sqlexec.SQLExecutor { return c }

func (c *is4SysCtx) ExecuteInternal(_ context.Context, _ string, _ ...any) (sqlexec.RecordSet, error) {
	return nil, nil
}

type is4TxnMgr struct {
	sessiontxn.TxnManager
	is infoschema.InfoSchema
}

func (m *is4TxnMgr) GetTxnInfoSchema() infoschema.InfoSchema { return m.is }

func (m *is4TxnMgr) EnterNewTxn(_ context.Context, _ *sessiontxn.EnterNewTxnRequest) error {
	return nil
}

func is4BindMockDomain(sctx *mock.Context, is infoschema.InfoSchema) {
	dom := domain.NewMockDomain()
	dom.InfoCache().Insert(is, 1)
	sctx.BindDomain(dom)
	sctx.GetSessionVars().TxnManager = &is4TxnMgr{TxnManager: sessiontxn.GetTxnManager(sctx), is: is}
	pool := util.NewSessionPool(4, func() (pools.Resource, error) {
		sc := showNewCtx("", 0, math.MaxUint64)
		sc.GetSessionVars().TimeZone = time.UTC
		sc.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)
		sc.GetSessionVars().SnapshotInfoschema = is
		sc.BindDomain(dom)
		sc.GetSessionVars().TxnManager = &is4TxnMgr{TxnManager: sessiontxn.GetTxnManager(sc), is: is}
		return &is4SysCtx{Context: sc, is: is}, nil
	}, nil, nil, nil)
	v := reflect.ValueOf(dom).Elem()
	f := v.FieldByName("sysSessionPool")
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Set(reflect.ValueOf(pool))
}

// is4MockIS wraps v1 InfoSchema with deterministic descending Name.L SchemaTableInfos order
// matching Rust mock InfoSchemaV2.
type is4MockIS struct {
	infoschema.InfoSchema
}

func (m *is4MockIS) SchemaTableInfos(ctx context.Context, schema pmodel.CIStr) ([]*model.TableInfo, error) {
	tbls, err := m.InfoSchema.SchemaTableInfos(ctx, schema)
	if err != nil {
		return nil, err
	}
	cp := make([]*model.TableInfo, len(tbls))
	copy(cp, tbls)
	slices.SortFunc(cp, func(a, b *model.TableInfo) int {
		return strings.Compare(b.Name.L, a.Name.L)
	})
	return cp, nil
}

type is4PrivMgr struct {
	privilege.Manager
	privs     map[string]mysql.PrivilegeType
	rolePrivs map[string]map[string]mysql.PrivilegeType
}

func is4CheckPriv(granted, required mysql.PrivilegeType) bool {
	if granted == 0 {
		return false
	}
	if required == mysql.AllPrivMask {
		return true
	}
	return (granted & required) == required
}

func (m *is4PrivMgr) RequestVerification(
	activeRoles []*auth.RoleIdentity,
	db, table, _ string,
	priv mysql.PrivilegeType,
) bool {
	dbL := strings.ToLower(db)
	tblL := strings.ToLower(table)
	if dbL == "information_schema" {
		return true
	}
	check := func(pm map[string]mysql.PrivilegeType) bool {
		if pm == nil {
			return false
		}
		if is4CheckPriv(pm[dbL], priv) {
			return true
		}
		if tblL != "" && is4CheckPriv(pm[dbL+"."+tblL], priv) {
			return true
		}
		return false
	}
	if check(m.privs) {
		return true
	}
	for _, r := range activeRoles {
		if check(m.rolePrivs[r.Username]) {
			return true
		}
	}
	return false
}

func is4BuildFixtureIS() infoschema.InfoSchema {
	mkCol := func(id int64, offset int, name string, ft *types.FieldType, defVal any, comment string) *model.ColumnInfo {
		c := &model.ColumnInfo{
			ID:           id,
			Name:         pmodel.NewCIStr(name),
			Offset:       offset,
			FieldType:    *ft,
			State:        model.StatePublic,
			DefaultValue: defVal,
			Comment:      comment,
		}
		return c
	}

	ftInt := func(tp byte, flen int, flag uint) *types.FieldType {
		ft := types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetDecimal(0)
		ft.SetFlag(flag)
		return ft
	}
	ftDec := func(flen, dec int, flag uint) *types.FieldType {
		ft := types.NewFieldType(mysql.TypeNewDecimal)
		ft.SetFlen(flen)
		ft.SetDecimal(dec)
		ft.SetFlag(flag)
		return ft
	}
	ftFloat := func(tp byte, flen, dec int) *types.FieldType {
		ft := types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetDecimal(dec)
		return ft
	}
	ftStr := func(tp byte, flen int, cs, coll string, flag uint) *types.FieldType {
		ft := types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetCharset(cs)
		ft.SetCollate(coll)
		ft.SetFlag(flag)
		return ft
	}
	ftBin := func(tp byte, flen int) *types.FieldType {
		ft := types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetCharset("binary")
		ft.SetCollate("binary")
		ft.SetFlag(mysql.BinaryFlag)
		return ft
	}
	ftEnumSet := func(tp byte, elems []string, cs, coll string) *types.FieldType {
		ft := types.NewFieldType(tp)
		ft.SetElems(elems)
		ft.SetCharset(cs)
		ft.SetCollate(coll)
		return ft
	}
	ftTime := func(tp byte, dec int, flag uint) *types.FieldType {
		ft := types.NewFieldType(tp)
		ft.SetDecimal(dec)
		ft.SetFlag(flag)
		return ft
	}

	cGenVirt := mkCol(15, 14, "c_gen_virt", ftInt(mysql.TypeLong, 11, 0), nil, "virtual col")
	cGenVirt.GeneratedExprString = "`id` + 1"
	cGenVirt.GeneratedStored = false

	cGenStored := mkCol(16, 15, "c_gen_stored", ftInt(mysql.TypeLong, 11, 0), nil, "stored col")
	cGenStored.GeneratedExprString = "`id` * 2"
	cGenStored.GeneratedStored = true

	cHidden := mkCol(17, 16, "_V$_hidden_0", ftInt(mysql.TypeLong, 11, 0), nil, "")
	cHidden.Hidden = true
	cHidden.GeneratedExprString = "`id` + 10"

	cTsExprNow := mkCol(21, 20, "c_ts_expr_now", ftTime(mysql.TypeTimestamp, 0, mysql.OnUpdateNowFlag), "CURRENT_TIMESTAMP", "expr default ts")
	cTsExprNow.DefaultIsExpr = true

	tTypes := &model.TableInfo{
		ID:         401,
		DBID:       101,
		Name:       pmodel.NewCIStr("t_types"),
		Charset:    mysql.DefaultCharset,
		Collate:    mysql.DefaultCollationName,
		State:      model.StatePublic,
		PKIsHandle: true,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", ftInt(mysql.TypeLonglong, 20, mysql.NotNullFlag|mysql.PriKeyFlag|mysql.AutoIncrementFlag), nil, "pk id"),
			mkCol(2, 1, "c_uint", ftInt(mysql.TypeLonglong, 20, mysql.UnsignedFlag|mysql.UniqueKeyFlag), "7", ""),
			mkCol(3, 2, "c_dec", ftDec(10, 2, mysql.MultipleKeyFlag), "12.34", "decimal col"),
			mkCol(4, 3, "c_flt", ftFloat(mysql.TypeFloat, types.UnspecifiedLength, types.UnspecifiedLength), nil, ""),
			mkCol(5, 4, "c_dbl_fixed", ftFloat(mysql.TypeDouble, 12, 4), nil, ""),
			mkCol(6, 5, "c_vchar", ftStr(mysql.TypeVarchar, 64, "utf8mb4", "utf8mb4_bin", 0), "abc", "utf8mb4 varchar"),
			mkCol(7, 6, "c_latin", ftStr(mysql.TypeString, 8, "latin1", "latin1_bin", 0), nil, ""),
			mkCol(8, 7, "c_varbin", ftBin(mysql.TypeVarchar, 16), nil, ""),
			mkCol(9, 8, "c_blob", ftBin(mysql.TypeBlob, 65535), nil, ""),
			mkCol(10, 9, "c_enum", ftEnumSet(mysql.TypeEnum, []string{"a", "ab", "cdef"}, "utf8mb4", "utf8mb4_bin"), "ab", ""),
			mkCol(11, 10, "c_set", ftEnumSet(mysql.TypeSet, []string{"a", "bc", "def", "ghij"}, "utf8mb4", "utf8mb4_bin"), nil, ""),
			mkCol(12, 11, "c_ts_lit", ftTime(mysql.TypeTimestamp, 0, mysql.NotNullFlag), "2020-01-01 00:00:00", ""),
			mkCol(13, 12, "c_ts_now", ftTime(mysql.TypeTimestamp, 3, mysql.OnUpdateNowFlag), "CURRENT_TIMESTAMP", ""),
			mkCol(14, 13, "c_ts_zero", ftTime(mysql.TypeTimestamp, 0, 0), types.ZeroDatetimeStr, ""),
			cGenVirt,
			cGenStored,
			cHidden,
			mkCol(18, 17, "c_dt3", ftTime(mysql.TypeDatetime, 3, 0), nil, ""),
			mkCol(19, 18, "c_bit", func() *types.FieldType {
				ft := types.NewFieldType(mysql.TypeBit)
				ft.SetFlen(8)
				ft.SetDecimal(0)
				return ft
			}(), "\x05", ""),
			mkCol(20, 19, "c_json", func() *types.FieldType {
				ft := types.NewFieldType(mysql.TypeJSON)
				ft.SetCharset("binary")
				ft.SetCollate("binary")
				return ft
			}(), nil, ""),
			cTsExprNow,
		},
	}

	// View 402: v_simple (valid view referencing db_is4.t_types with expression column)
	vSimple := &model.TableInfo{
		ID:      402,
		DBID:    101,
		Name:    pmodel.NewCIStr("v_simple"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			SelectStmt: "SELECT `id`, `c_vchar`, (`id` + 1) AS `next_id` FROM `db_is4`.`t_types`",
			Cols:       []pmodel.CIStr{pmodel.NewCIStr("id"), pmodel.NewCIStr("c_vchar"), pmodel.NewCIStr("next_id")},
		},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", types.NewFieldType(mysql.TypeNull), nil, ""),
			mkCol(2, 1, "c_vchar", types.NewFieldType(mysql.TypeNull), nil, ""),
			mkCol(3, 2, "next_id", types.NewFieldType(mysql.TypeNull), nil, ""),
		},
	}

	// View 403: v_nested (valid nested view over v_simple)
	vNested := &model.TableInfo{
		ID:      403,
		DBID:    101,
		Name:    pmodel.NewCIStr("v_nested"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			SelectStmt: "SELECT `id`, `next_id` FROM `db_is4`.`v_simple`",
			Cols:       []pmodel.CIStr{pmodel.NewCIStr("id"), pmodel.NewCIStr("next_id")},
		},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", types.NewFieldType(mysql.TypeNull), nil, ""),
			mkCol(2, 1, "next_id", types.NewFieldType(mysql.TypeNull), nil, ""),
		},
	}

	// View 404: v_broken_a (broken view: missing base table)
	vBrokenA := &model.TableInfo{
		ID:      404,
		DBID:    101,
		Name:    pmodel.NewCIStr("v_broken_a"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			SelectStmt: "SELECT `x` FROM `db_is4`.`missing_base_tbl`",
			Cols:       []pmodel.CIStr{pmodel.NewCIStr("x")},
		},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "x", types.NewFieldType(mysql.TypeNull), nil, ""),
		},
	}

	// View 405: v_broken_b (broken view: missing column in existing table)
	vBrokenB := &model.TableInfo{
		ID:      405,
		DBID:    101,
		Name:    pmodel.NewCIStr("v_broken_b"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			SelectStmt: "SELECT `missing_col` FROM `db_is4`.`t_types`",
			Cols:       []pmodel.CIStr{pmodel.NewCIStr("missing_col")},
		},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "missing_col", types.NewFieldType(mysql.TypeNull), nil, ""),
		},
	}

	dbIs4 := &model.DBInfo{
		ID:      101,
		Name:    pmodel.NewCIStr("db_is4"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
	}
	dbIs4.Deprecated.Tables = []*model.TableInfo{tTypes, vSimple, vNested, vBrokenA, vBrokenB}

	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), false)
	if err := b.InitWithDBInfos([]*model.DBInfo{dbIs4}, nil, nil, 1); err != nil {
		panic(fmt.Sprintf("is4BuildFixtureIS InitWithDBInfos: %v", err))
	}
	return &is4MockIS{InfoSchema: b.Build(math.MaxUint64)}
}

func infoschemaColumnsGenerate(g *vec.Gen, _ *rand.Rand) {
	for _, c := range []is4ColumnsCase{
		// Full types table + column filters + projection
		{SQL: "SELECT * FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 't_types'"},
		{SQL: "SELECT column_name, ordinal_position, data_type, column_type, character_maximum_length, character_octet_length, numeric_precision, numeric_scale, datetime_precision, character_set_name, collation_name, column_default, is_nullable, column_key, extra, privileges, column_comment, generation_expression FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 't_types'"},
		{SQL: "SELECT column_name, ordinal_position, data_type FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 't_types' AND column_name = 'c_vchar'"},
		{SQL: "SELECT column_name, ordinal_position, data_type FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 't_types' AND column_name LIKE 'c_ts_%'"},
		{SQL: "SELECT column_name, ordinal_position, data_type FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 't_types' AND column_name REGEXP '^(id|c_enum|c_set)$'"},
		{SQL: "SELECT column_name, ordinal_position FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 't_types' AND column_name = '_V$_hidden_0'"},
		// Views: simple, nested, broken (warning order!)
		{SQL: "SELECT * FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 'v_simple'"},
		{SQL: "SELECT * FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 'v_nested'"},
		{SQL: "SELECT * FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 'v_broken_a'"},
		{SQL: "SELECT * FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 'v_broken_b'"},
		{SQL: "SELECT table_name, column_name, ordinal_position, data_type, column_type FROM information_schema.columns WHERE table_schema = 'db_is4'"},
		{SQL: "SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name LIKE 'v_%'"},
		// SkipRequest
		{SQL: "SELECT * FROM information_schema.columns WHERE table_schema = 'a' AND table_schema = 'b'"},
		// Privileges & roles
		{SQL: "SELECT table_name, column_name, privileges FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name = 't_types'", PrivMode: "all_privs"},
		{SQL: "SELECT table_name, column_name, data_type, privileges FROM information_schema.columns WHERE table_schema = 'db_is4'", PrivMode: "insert_only_view"},
		{SQL: "SELECT table_name, column_name, data_type, privileges FROM information_schema.columns WHERE table_schema = 'db_is4'", PrivMode: "select_no_broken"},
		{SQL: "SELECT table_name, column_name, privileges FROM information_schema.columns WHERE table_schema = 'db_is4'", PrivMode: "role_inactive"},
		{SQL: "SELECT table_name, column_name, privileges FROM information_schema.columns WHERE table_schema = 'db_is4'", PrivMode: "role_active"},
		{SQL: "SELECT table_name, column_name, privileges FROM information_schema.columns WHERE table_schema = 'db_is4'", PrivMode: "select_with_broken"},
		// Multiple tables via IN
		{SQL: "SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema = 'db_is4' AND table_name IN ('v_nested', 'v_simple')"},
	} {
		g.Add("is4/columns", "query", c)
	}
}

func infoschemaColumnsExec(op string, args []json.RawMessage) (any, error) {
	infoschemaColumnsMu.Lock()
	defer infoschemaColumnsMu.Unlock()

	if op != "query" {
		return nil, fmt.Errorf("unknown infoschema_columns op: %s", op)
	}
	var c is4ColumnsCase
	mustUnmarshal(args[0], &c)

	sctx := showNewCtx("", 0, math.MaxUint64)
	sctx.GetSessionVars().TimeZone = time.UTC
	sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)

	is := is4BuildFixtureIS()
	sctx.GetSessionVars().SnapshotInfoschema = is
	is4BindMockDomain(sctx, is)

	switch c.PrivMode {
	case "", "none":
	case "all_privs":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{
				"db_is4": mysql.SelectPriv | mysql.InsertPriv | mysql.UpdatePriv | mysql.ReferencesPriv,
			},
		})
	case "insert_only_view":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{
				"db_is4.v_simple": mysql.InsertPriv,
			},
		})
	case "select_no_broken":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{
				"db_is4.t_types":  mysql.SelectPriv,
				"db_is4.v_nested": mysql.SelectPriv,
			},
		})
	case "select_with_broken":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			privs: map[string]mysql.PrivilegeType{
				"db_is4.v_simple":   mysql.SelectPriv,
				"db_is4.v_broken_a": mysql.SelectPriv,
				"db_is4.v_broken_b": mysql.SelectPriv,
			},
		})
	case "role_inactive":
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			rolePrivs: map[string]map[string]mysql.PrivilegeType{
				"r_col": {"db_is4.t_types": mysql.SelectPriv | mysql.UpdatePriv},
			},
		})
	case "role_active":
		sctx.GetSessionVars().ActiveRoles = []*auth.RoleIdentity{{Username: "r_col", Hostname: "%"}}
		privilege.BindPrivilegeManager(sctx, &is4PrivMgr{
			rolePrivs: map[string]map[string]mysql.PrivilegeType{
				"r_col": {"db_is4.t_types": mysql.SelectPriv | mysql.UpdatePriv},
			},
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
		return nil, fmt.Errorf("infoschema_columns: nil executor without error for %s", c.SQL)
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
	warns := []string{}
	for _, w := range sctx.GetSessionVars().StmtCtx.GetWarnings() {
		warns = append(warns, w.Err.Error())
	}
	return map[string]any{
		"cols":     colNames,
		"rows":     rows,
		"warnings": warns,
	}, nil
}

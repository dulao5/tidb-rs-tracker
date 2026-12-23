package domains

// Domain "infoschema_privs": D12.13 SM4 (USER_PRIVILEGES, SCHEMA_PRIVILEGES,
// TABLE_PRIVILEGES, COLUMN_PRIVILEGES, and UserAttrFilter for USER_ATTRIBUTES).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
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
	"github.com/pingcap/tidb/pkg/privilege/privileges"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/sqlexec"
)

const infoschemaPrivsSeed = 20261225

var infoschemaPrivsMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "infoschema_privs",
		Seed:     infoschemaPrivsSeed,
		Coverage: infoschemaPrivsCoverage,
		Files: []string{
			"pkg/executor/infoschema_reader.go",
			"pkg/privilege/privileges/user_attributes_filter.go",
		},
		Exempt:   infoschemaPrivsExempt,
		Gzip:     true,
		Generate: infoschemaPrivsGenerate,
		Exec:     infoschemaPrivsExec,
	})
}

var infoschemaPrivsCoverage = map[string]vec.Coverage{
	"query": {Min: 20, GoFuncs: []string{
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromUserPrivileges",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromSchemaPrivileges",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromTablePrivileges",
		"pkg/executor/infoschema_reader.go:memtableRetriever.setDataFromColumnPrivileges",
	}},
	"user_attr_filter": {Min: 10, GoFuncs: []string{
		"pkg/privilege/privileges/user_attributes_filter.go:NewUserAttrFilter",
		"pkg/privilege/privileges/user_attributes_filter.go:userAttrFilter.Visible",
	}},
}

var infoschemaPrivsExempt = func() map[string]string {
	m := map[string]string{}
	const otherDomains = "covered by infoschema_reader, infoschema_columns, infoschema_static, infoschema_meta, infoschema_runtime_local, or stats_table_row_cache domains"
	for _, fn := range []string{
		"adjustColumns",
		"calcCharOctLength",
		"getAutoIncrementID",
		"hugeMemTableRetriever.dataForColumnsInTable",
		"hugeMemTableRetriever.retrieve",
		"hugeMemTableRetriever.setDataForColumns",
		"hugeMemTableRetriever.setDataForColumnsWithOneTable",
		"memtableRetriever.dataForCollationCharacterSetApplicability",
		"memtableRetriever.keyColumnUsageInTable",
		"memtableRetriever.recordMemoryConsume",
		"memtableRetriever.retrieve",
		"memtableRetriever.setDataForPseudoProfiling",
		"memtableRetriever.setDataForStatistics",
		"memtableRetriever.setDataForStatisticsInTable",
		"memtableRetriever.setDataForVariablesInfo",
		"memtableRetriever.setDataFromCharacterSets",
		"memtableRetriever.setDataFromCheckConstraints",
		"memtableRetriever.setDataFromCollations",
		"memtableRetriever.setDataFromEngines",
		"memtableRetriever.setDataFromIndex",
		"memtableRetriever.setDataFromIndexes",
		"memtableRetriever.setDataFromKeyColumnUsage",
		"memtableRetriever.setDataFromOneTable",
		"memtableRetriever.setDataFromPartitions",
		"memtableRetriever.setDataFromPlacementPolicies",
		"memtableRetriever.setDataFromReferConst",
		"memtableRetriever.setDataFromSchemata",
		"memtableRetriever.setDataFromSequences",
		"memtableRetriever.setDataFromTableConstraints",
		"memtableRetriever.setDataFromTables",
		"memtableRetriever.setDataFromTiDBCheckConstraints",
		"memtableRetriever.setDataFromViews",
		"memtableRetriever.updateStatsCacheIfNeed",
		"onlySchemaOrTableColPredicates",
		"onlySchemaOrTableColumns",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = otherDomains
	}
	m["pkg/executor/infoschema_reader.go:memtableRetriever.setDataForUserAttributes"] =
		"L2 direct KV snapshot scan of mysql.user verified by domain unit tests + Strict E2E; filter verified by user_attr_filter op"
	const laterSlices = "covered by infoschema_runtime_local or D12.13 spec cluster-storage-diag unit and live E2E tests"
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
		"memtableRetriever.setDataFromClusterIndexUsage",
		"memtableRetriever.setDataFromIndexUsage",
		"memtableRetriever.setDataFromKeywords",
		"memtableRetriever.setDataFromResourceGroups",
		"memtableRetriever.setDataFromRunawayWatches",
		"memtableRetriever.setNewTiKVRegionStatusCol",
		"tableOrPartitionNotExist",
		"tableStorageStatsRetriever.initialize",
		"tableStorageStatsRetriever.retrieve",
		"tableStorageStatsRetriever.setDataForTableStorageStats",
		"tidbTrxTableRetriever.retrieve",
	} {
		m["pkg/executor/infoschema_reader.go:"+fn] = laterSlices
	}
	return m
}()

// --- Minimal SQLExecutor fixture for privileges.MySQLPrivilege.LoadAll ---

type sm4RecordSet struct {
	fields []*resolve.ResultField
	chk    *chunk.Chunk
	sent   bool
}

func (r *sm4RecordSet) Fields() []*resolve.ResultField { return r.fields }
func (r *sm4RecordSet) NewChunk(_ chunk.Allocator) *chunk.Chunk {
	tps := make([]*types.FieldType, len(r.fields))
	for i, f := range r.fields {
		tps[i] = &f.Column.FieldType
	}
	return chunk.NewChunkWithCapacity(tps, 32)
}
func (r *sm4RecordSet) Next(_ context.Context, req *chunk.Chunk) error {
	req.Reset()
	if r.sent || r.chk == nil || r.chk.NumRows() == 0 {
		return nil
	}
	r.sent = true
	req.Append(r.chk, 0, r.chk.NumRows())
	return nil
}
func (r *sm4RecordSet) Close() error { return nil }

type sm4PrivSQLExec struct {
	sqlexec.SQLExecutor
}

func sm4MakeField(name string, tp byte) *resolve.ResultField {
	ft := types.NewFieldType(tp)
	return &resolve.ResultField{
		Column:       &model.ColumnInfo{Name: pmodel.NewCIStr(name), FieldType: *ft},
		ColumnAsName: pmodel.NewCIStr(name),
	}
}

func sm4MakeEnum(val string) types.Enum {
	if val == "Y" {
		return types.Enum{Name: "Y", Value: 2}
	}
	return types.Enum{Name: "N", Value: 1}
}

func sm4MakeSet(val string) types.Set {
	return types.Set{Name: val, Value: 1}
}

func (e *sm4PrivSQLExec) ExecuteInternal(_ context.Context, sql string, _ ...any) (sqlexec.RecordSet, error) {
	switch {
	case strings.Contains(sql, "FROM mysql.user"):
		fs := []*resolve.ResultField{
			sm4MakeField("Host", mysql.TypeString),
			sm4MakeField("User", mysql.TypeString),
			sm4MakeField("authentication_string", mysql.TypeString),
			sm4MakeField("plugin", mysql.TypeString),
			sm4MakeField("Select_priv", mysql.TypeEnum),
			sm4MakeField("Insert_priv", mysql.TypeEnum),
			sm4MakeField("Super_priv", mysql.TypeEnum),
			sm4MakeField("Create_user_priv", mysql.TypeEnum),
			sm4MakeField("Grant_priv", mysql.TypeEnum),
		}
		rs := &sm4RecordSet{fields: fs}
		chk := rs.NewChunk(nil)
		add := func(host, user, sel, ins, sup, cu, gr string) {
			chk.AppendString(0, host)
			chk.AppendString(1, user)
			chk.AppendString(2, "")
			chk.AppendString(3, mysql.AuthNativePassword)
			chk.AppendEnum(4, sm4MakeEnum(sel))
			chk.AppendEnum(5, sm4MakeEnum(ins))
			chk.AppendEnum(6, sm4MakeEnum(sup))
			chk.AppendEnum(7, sm4MakeEnum(cu))
			chk.AppendEnum(8, sm4MakeEnum(gr))
		}
		// Users spanning all privilege combinations (global, usage-only, dynamic, create_user, mysql.*).
		add("%", "root", "Y", "Y", "Y", "Y", "Y")
		add("%", "u_usage", "N", "N", "N", "N", "N")
		add("%", "u_db_grant", "N", "N", "N", "N", "N")
		add("%", "u_col_only", "N", "N", "N", "N", "N")
		add("%", "u_grant_only", "N", "N", "N", "N", "N")
		add("%", "u_dyn", "N", "N", "N", "N", "N")
		add("%", "u_cu_only", "N", "N", "N", "Y", "N")
		add("%", "u_cu_sys", "N", "N", "N", "Y", "N")
		add("%", "u_mysql_user_upd", "N", "N", "N", "N", "N")
		add("%", "u_mysql_db", "N", "N", "N", "N", "N")
		add("%", "u_mysql_tbl", "N", "N", "N", "N", "N")
		add("%", "u_mysql_col_tbl", "N", "N", "N", "N", "N")
		add("%", "u_role_holder", "N", "N", "N", "N", "N")
		add("%", "r_cu", "N", "N", "N", "Y", "N")
		rs.chk = chk
		return rs, nil

	case strings.Contains(sql, "FROM mysql.global_grants"):
		fs := []*resolve.ResultField{
			sm4MakeField("Host", mysql.TypeString),
			sm4MakeField("User", mysql.TypeString),
			sm4MakeField("Priv", mysql.TypeString),
			sm4MakeField("With_Grant_Option", mysql.TypeEnum),
		}
		rs := &sm4RecordSet{fields: fs}
		chk := rs.NewChunk(nil)
		add := func(host, user, priv, go_ string) {
			chk.AppendString(0, host)
			chk.AppendString(1, user)
			chk.AppendString(2, priv)
			chk.AppendEnum(3, sm4MakeEnum(go_))
		}
		add("%", "u_dyn", "SYSTEM_USER", "Y")
		add("%", "u_dyn", "BACKUP_ADMIN", "N")
		add("%", "u_cu_sys", "SYSTEM_USER", "N")
		rs.chk = chk
		return rs, nil

	case strings.Contains(sql, "FROM mysql.db"):
		fs := []*resolve.ResultField{
			sm4MakeField("Host", mysql.TypeString),
			sm4MakeField("DB", mysql.TypeString),
			sm4MakeField("User", mysql.TypeString),
			sm4MakeField("Select_priv", mysql.TypeEnum),
			sm4MakeField("Insert_priv", mysql.TypeEnum),
			sm4MakeField("Grant_priv", mysql.TypeEnum),
		}
		rs := &sm4RecordSet{fields: fs}
		chk := rs.NewChunk(nil)
		add := func(host, db, user, sel, ins, gr string) {
			chk.AppendString(0, host)
			chk.AppendString(1, db)
			chk.AppendString(2, user)
			chk.AppendEnum(3, sm4MakeEnum(sel))
			chk.AppendEnum(4, sm4MakeEnum(ins))
			chk.AppendEnum(5, sm4MakeEnum(gr))
		}
		add("%", "db1", "u_db_grant", "Y", "Y", "Y")
		add("%", "db2", "u_usage", "Y", "N", "N")
		add("%", "db_grant_only", "u_grant_only", "N", "N", "Y")
		rs.chk = chk
		return rs, nil

	case strings.Contains(sql, "FROM mysql.tables_priv"):
		fs := []*resolve.ResultField{
			sm4MakeField("Host", mysql.TypeString),
			sm4MakeField("DB", mysql.TypeString),
			sm4MakeField("User", mysql.TypeString),
			sm4MakeField("Table_name", mysql.TypeString),
			sm4MakeField("Table_priv", mysql.TypeSet),
			sm4MakeField("Column_priv", mysql.TypeSet),
		}
		rs := &sm4RecordSet{fields: fs}
		chk := rs.NewChunk(nil)
		add := func(host, db, user, tbl, tpriv, cpriv string) {
			chk.AppendString(0, host)
			chk.AppendString(1, db)
			chk.AppendString(2, user)
			chk.AppendString(3, tbl)
			chk.AppendSet(4, sm4MakeSet(tpriv))
			chk.AppendSet(5, sm4MakeSet(cpriv))
		}
		add("%", "db1", "u_db_grant", "t1", "Select,Insert,Grant", "Select")
		add("%", "db1", "u_col_only", "t1", "", "Select")
		add("%", "db1", "u_grant_only", "t1", "Grant", "")
		add("%", "mysql", "u_mysql_user_upd", "user", "Update", "")
		add("%", "mysql", "u_mysql_db", "db", "Select", "")
		add("%", "mysql", "u_mysql_tbl", "tables_priv", "Select", "")
		add("%", "mysql", "u_mysql_col_tbl", "tables_priv", "Select", "")
		add("%", "mysql", "u_mysql_col_tbl", "columns_priv", "Select", "")
		rs.chk = chk
		return rs, nil

	case strings.Contains(sql, "FROM mysql.columns_priv"):
		fs := []*resolve.ResultField{
			sm4MakeField("Host", mysql.TypeString),
			sm4MakeField("DB", mysql.TypeString),
			sm4MakeField("User", mysql.TypeString),
			sm4MakeField("Table_name", mysql.TypeString),
			sm4MakeField("Column_name", mysql.TypeString),
			sm4MakeField("Column_priv", mysql.TypeSet),
		}
		rs := &sm4RecordSet{fields: fs}
		chk := rs.NewChunk(nil)
		add := func(host, db, user, tbl, col, cpriv string) {
			chk.AppendString(0, host)
			chk.AppendString(1, db)
			chk.AppendString(2, user)
			chk.AppendString(3, tbl)
			chk.AppendString(4, col)
			chk.AppendSet(5, sm4MakeSet(cpriv))
		}
		add("%", "db1", "u_db_grant", "t1", "c1", "Select,Update")
		add("%", "db1", "u_col_only", "t1", "c2", "Select")
		rs.chk = chk
		return rs, nil

	case strings.Contains(sql, "FROM mysql.role_edges"):
		fs := []*resolve.ResultField{
			sm4MakeField("FROM_USER", mysql.TypeString),
			sm4MakeField("FROM_HOST", mysql.TypeString),
			sm4MakeField("TO_USER", mysql.TypeString),
			sm4MakeField("TO_HOST", mysql.TypeString),
		}
		rs := &sm4RecordSet{fields: fs}
		chk := rs.NewChunk(nil)
		chk.AppendString(0, "r_cu")
		chk.AppendString(1, "%")
		chk.AppendString(2, "u_role_holder")
		chk.AppendString(3, "%")
		rs.chk = chk
		return rs, nil

	default:
		// mysql.global_priv, mysql.default_roles -> empty
		return &sm4RecordSet{}, nil
	}
}

func sm4BuildPrivHandle() *privileges.Handle {
	h := privileges.NewHandle(nil)
	if err := h.Get().LoadAll(&sm4PrivSQLExec{}); err != nil {
		panic(fmt.Sprintf("sm4BuildPrivHandle LoadAll: %v", err))
	}
	return h
}

func sm4BuildFixtureIS() infoschema.InfoSchema {
	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), false)
	if err := b.InitWithDBInfos(nil, nil, nil, 1); err != nil {
		panic(fmt.Sprintf("sm4BuildFixtureIS InitWithDBInfos: %v", err))
	}
	return b.Build(math.MaxUint64)
}

type sm4QueryCase struct {
	SQL      string `json:"sql"`
	User     string `json:"user,omitempty"`
	Host     string `json:"host,omitempty"`
	NilUser  bool   `json:"nil_user,omitempty"`
	NoPM     bool   `json:"no_pm,omitempty"`
}

type sm4FilterCase struct {
	ViewerUser  string   `json:"viewer_user"`
	ViewerHost  string   `json:"viewer_host"`
	ActiveRoles []string `json:"active_roles,omitempty"`
	NoPM        bool     `json:"no_pm,omitempty"`
	Targets     []string `json:"targets"`
}

func infoschemaPrivsGenerate(g *vec.Gen, _ *rand.Rand) {
	// 1. 4 privilege INFORMATION_SCHEMA tables across viewer identities.
	for _, c := range []sm4QueryCase{
		// USER_PRIVILEGES
		{SQL: "SELECT * FROM information_schema.user_privileges", User: "root", Host: "%"},
		{SQL: "SELECT * FROM information_schema.user_privileges", User: "u_usage", Host: "%"},
		{SQL: "SELECT * FROM information_schema.user_privileges", User: "u_dyn", Host: "%"},
		{SQL: "SELECT * FROM information_schema.user_privileges", User: "u_cu_only", Host: "%"},
		{SQL: "SELECT grantee, privilege_type, is_grantable FROM information_schema.user_privileges WHERE is_grantable = 'YES'", User: "root", Host: "%"},
		// SCHEMA_PRIVILEGES
		{SQL: "SELECT * FROM information_schema.schema_privileges", User: "root", Host: "%"},
		{SQL: "SELECT * FROM information_schema.schema_privileges", User: "u_usage", Host: "%"},
		{SQL: "SELECT * FROM information_schema.schema_privileges", User: "u_db_grant", Host: "%"},
		{SQL: "SELECT * FROM information_schema.schema_privileges", User: "u_grant_only", Host: "%"},
		{SQL: "SELECT * FROM information_schema.schema_privileges", User: "u_mysql_db", Host: "%"},
		{SQL: "SELECT * FROM information_schema.schema_privileges", NilUser: true},
		{SQL: "SELECT * FROM information_schema.schema_privileges", User: "root", Host: "%", NoPM: true},
		// TABLE_PRIVILEGES
		{SQL: "SELECT * FROM information_schema.table_privileges", User: "root", Host: "%"},
		{SQL: "SELECT * FROM information_schema.table_privileges", User: "u_db_grant", Host: "%"},
		{SQL: "SELECT * FROM information_schema.table_privileges", User: "u_col_only", Host: "%"},
		{SQL: "SELECT * FROM information_schema.table_privileges", User: "u_grant_only", Host: "%"},
		{SQL: "SELECT * FROM information_schema.table_privileges", User: "u_mysql_tbl", Host: "%"},
		{SQL: "SELECT * FROM information_schema.table_privileges", NilUser: true},
		// COLUMN_PRIVILEGES
		{SQL: "SELECT * FROM information_schema.column_privileges", User: "root", Host: "%"},
		{SQL: "SELECT * FROM information_schema.column_privileges", User: "u_db_grant", Host: "%"},
		{SQL: "SELECT * FROM information_schema.column_privileges", User: "u_col_only", Host: "%"},
		{SQL: "SELECT * FROM information_schema.column_privileges", User: "u_mysql_tbl", Host: "%"},
		{SQL: "SELECT * FROM information_schema.column_privileges", User: "u_mysql_col_tbl", Host: "%"},
		{SQL: "SELECT * FROM information_schema.column_privileges", NilUser: true},
	} {
		g.Add("sm4/query", "query", c)
	}

	// 2. UserAttrFilter across all visibility modes (SELECT/UPDATE on mysql.user, CREATE USER + SYSTEM_USER,
	// CREATE USER only, self-only, active role, empty viewer, nil pm).
	targets := []string{
		"root@%",
		"u_usage@%",
		"u_dyn@%",
		"u_cu_only@%",
		"u_cu_sys@%",
		"u_mysql_user_upd@%",
		"u_role_holder@%",
	}
	for _, fc := range []sm4FilterCase{
		{ViewerUser: "root", ViewerHost: "%", Targets: targets},
		{ViewerUser: "u_mysql_user_upd", ViewerHost: "%", Targets: targets},
		{ViewerUser: "u_cu_sys", ViewerHost: "%", Targets: targets},
		{ViewerUser: "u_cu_only", ViewerHost: "%", Targets: targets},
		{ViewerUser: "u_usage", ViewerHost: "%", Targets: targets},
		{ViewerUser: "u_dyn", ViewerHost: "%", Targets: targets},
		{ViewerUser: "u_role_holder", ViewerHost: "%", Targets: targets},
		{ViewerUser: "u_role_holder", ViewerHost: "%", ActiveRoles: []string{"r_cu@%"}, Targets: targets},
		{ViewerUser: "", ViewerHost: "", Targets: targets},
		{ViewerUser: "u_usage", ViewerHost: "%", NoPM: true, Targets: targets},
	} {
		g.Add("sm4/user_attr_filter", "user_attr_filter", fc)
	}
}

func infoschemaPrivsExec(op string, args []json.RawMessage) (any, error) {
	infoschemaPrivsMu.Lock()
	defer infoschemaPrivsMu.Unlock()

	h := sm4BuildPrivHandle()

	switch op {
	case "query":
		var c sm4QueryCase
		mustUnmarshal(args[0], &c)

		sctx := showNewCtx("", 0, math.MaxUint64)
		sctx.GetSessionVars().TimeZone = time.UTC
		sctx.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)

		is := sm4BuildFixtureIS()
		sctx.SetInfoSchema(is)
		sctx.GetSessionVars().SnapshotInfoschema = is

		if !c.NilUser {
			sctx.GetSessionVars().User = &auth.UserIdentity{
				Username:     c.User,
				Hostname:     c.Host,
				AuthUsername: c.User,
				AuthHostname: c.Host,
			}
		}
		if !c.NoPM {
			up := &privileges.UserPrivileges{Handle: h}
			if !c.NilUser {
				up.AuthSuccess(c.User, c.Host)
			}
			privilege.BindPrivilegeManager(sctx, up)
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
			return nil, fmt.Errorf("infoschema_privs: nil executor without error for %s", c.SQL)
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

	case "user_attr_filter":
		var fc sm4FilterCase
		mustUnmarshal(args[0], &fc)
		var roles []*auth.RoleIdentity
		for _, rs := range fc.ActiveRoles {
			u, host, _ := strings.Cut(rs, "@")
			roles = append(roles, &auth.RoleIdentity{Username: u, Hostname: host})
		}
		var pm privilege.Manager
		if !fc.NoPM {
			pm = &privileges.UserPrivileges{Handle: h}
		}
		f := privileges.NewUserAttrFilter(roles, fc.ViewerUser, fc.ViewerHost, pm)
		vis := make([]bool, len(fc.Targets))
		for i, t := range fc.Targets {
			u, host, _ := strings.Cut(t, "@")
			vis[i] = f.Visible(u, host)
		}
		return map[string]any{"visible": vis}, nil

	default:
		return nil, fmt.Errorf("unknown infoschema_privs op: %s", op)
	}
}

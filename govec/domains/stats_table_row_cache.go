package domains

// Domain "stats_table_row_cache": D12.13 IS3 (StatsTableRowCache + INFORMATION_SCHEMA.TABLES
// and INFORMATION_SCHEMA.PARTITIONS read paths).
//
// Ops:
//   - "estimate": exercises StatsTableRowCache.UpdateByID (both filtered IN-list and full scan),
//     GetTableRows, GetColLength (including negative tot_col_size clamped to 0),
//     EstimateDataLength, and GetDataAndIndexLength on base, partitioned (global + local + prefix
//     index, non-public column/index), sequence, and empty tables.
//   - "query": full SQL execution against INFORMATION_SCHEMA.TABLES (fast IterateAllTableItems
//     path + normal path + timezone conversion + SYSTEM VIEW/VIEW/SEQUENCE/cached=on/partitioned/
//     AUTO_INCREMENT=0/sharding/policy/mode/affinity) and INFORMATION_SCHEMA.PARTITIONS
//     (non-partitioned + RANGE/RANGE COLUMNS/LIST/LIST COLUMNS/HASH/KEY/SYSTEM_TIME +
//     HasPartitionPred + SelectPriv vs InsertPriv-only vs role filtering).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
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
	statscache "github.com/pingcap/tidb/pkg/statistics/handle/cache"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/mock"
	"github.com/pingcap/tidb/pkg/util/sqlexec"
)

const statsRowCacheSeed = 20261219

var statsRowCacheMu sync.Mutex

func init() {
	vec.Register(&vec.Domain{
		Name:     "stats_table_row_cache",
		Seed:     statsRowCacheSeed,
		Coverage: statsRowCacheCoverage,
		Files:    []string{"pkg/statistics/handle/cache/stats_table_row_cache.go"},
		Gzip:     true,
		Generate: statsRowCacheGenerate,
		Exec:     statsRowCacheExec,
	})
}

var statsRowCacheCoverage = map[string]vec.Coverage{
	"estimate": {Min: 12, GoFuncs: []string{
		"pkg/statistics/handle/cache/stats_table_row_cache.go:StatsTableRowCache.UpdateByID",
		"pkg/statistics/handle/cache/stats_table_row_cache.go:getRowCountTables",
		"pkg/statistics/handle/cache/stats_table_row_cache.go:buildInTableIDsString",
		"pkg/statistics/handle/cache/stats_table_row_cache.go:getColLengthTables",
		"pkg/statistics/handle/cache/stats_table_row_cache.go:StatsTableRowCache.GetTableRows",
		"pkg/statistics/handle/cache/stats_table_row_cache.go:StatsTableRowCache.GetColLength",
		"pkg/statistics/handle/cache/stats_table_row_cache.go:StatsTableRowCache.EstimateDataLength",
		"pkg/statistics/handle/cache/stats_table_row_cache.go:StatsTableRowCache.GetDataAndIndexLength",
	}},
	"query": {Min: 30},
}

// is3FixedUpdateTS corresponds to 2023-11-14 22:13:20 UTC (1700000000000 ms << 18).
const is3FixedUpdateTS uint64 = uint64(1700000000000) << 18

type statsRowCacheEstCase struct {
	Table       string  `json:"table"`
	UpdateIDs   []int64 `json:"update_ids,omitempty"`
	FullScan    bool    `json:"full_scan,omitempty"`
	PhysicalID  int64   `json:"physical_id,omitempty"`
	RowCountArg *uint64 `json:"row_count_arg,omitempty"`
}

type is3QueryCase struct {
	SQL      string `json:"sql"`
	PrivMode string `json:"priv_mode,omitempty"`
	TZ       string `json:"tz,omitempty"`
}

// is3StatsExec serves mysql.stats_meta and mysql.stats_histograms queries for UpdateByID.
type is3StatsExec struct {
	sqlexec.RestrictedSQLExecutor
	rowCounts map[int64]uint64
	colSizes  map[[2]int64]int64
}

func is3ParseInIDs(sql string) map[int64]bool {
	idx := strings.Index(sql, "table_id in (")
	if idx < 0 {
		return nil
	}
	rest := sql[idx+len("table_id in ("):]
	end := strings.IndexByte(rest, ')')
	if end < 0 {
		return nil
	}
	res := make(map[int64]bool)
	for _, part := range strings.Split(rest[:end], ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if id, err := strconv.ParseInt(part, 10, 64); err == nil {
			res[id] = true
		}
	}
	return res
}

func (e *is3StatsExec) ExecRestrictedSQL(
	_ context.Context,
	_ []sqlexec.OptionFuncAlias,
	sql string,
	_ ...any,
) ([]chunk.Row, []*resolve.ResultField, error) {
	filter := is3ParseInIDs(sql)
	if strings.Contains(sql, "mysql.stats_meta") {
		ftInt := types.NewFieldType(mysql.TypeLonglong)
		ftUint := types.NewFieldType(mysql.TypeLonglong)
		ftUint.AddFlag(mysql.UnsignedFlag)
		chk := chunk.NewChunkWithCapacity([]*types.FieldType{ftInt, ftUint}, len(e.rowCounts))
		for tid, cnt := range e.rowCounts {
			if filter != nil && !filter[tid] {
				continue
			}
			chk.AppendInt64(0, tid)
			chk.AppendUint64(1, cnt)
		}
		rows := make([]chunk.Row, chk.NumRows())
		for i := 0; i < chk.NumRows(); i++ {
			rows[i] = chk.GetRow(i)
		}
		return rows, nil, nil
	}
	if strings.Contains(sql, "mysql.stats_histograms") {
		ftInt := types.NewFieldType(mysql.TypeLonglong)
		chk := chunk.NewChunkWithCapacity([]*types.FieldType{ftInt, ftInt, ftInt}, len(e.colSizes))
		for key, sz := range e.colSizes {
			if filter != nil && !filter[key[0]] {
				continue
			}
			chk.AppendInt64(0, key[0])
			chk.AppendInt64(1, key[1])
			chk.AppendInt64(2, sz)
		}
		rows := make([]chunk.Row, chk.NumRows())
		for i := 0; i < chk.NumRows(); i++ {
			rows[i] = chk.GetRow(i)
		}
		return rows, nil, nil
	}
	return nil, nil, fmt.Errorf("unexpected stats query: %s", sql)
}

type is3MockSCtx struct {
	*mock.Context
	exec sqlexec.RestrictedSQLExecutor
}

func (c *is3MockSCtx) GetRestrictedSQLExecutor() sqlexec.RestrictedSQLExecutor {
	return c.exec
}

// is3PrivMgr distinguishes SelectPriv vs InsertPriv vs AllPrivMask and active roles.
type is3PrivMgr struct {
	privilege.Manager
	// privs maps "db" or "db.table" to granted privilege mask.
	privs map[string]mysql.PrivilegeType
	// rolePrivs maps roleName -> ("db" or "db.table") -> privilege mask.
	rolePrivs map[string]map[string]mysql.PrivilegeType
}

func is3CheckMask(granted, required mysql.PrivilegeType) bool {
	if granted == 0 {
		return false
	}
	if required == mysql.AllPrivMask {
		return true
	}
	return (granted & required) == required
}

func (m *is3PrivMgr) RequestVerification(
	activeRoles []*auth.RoleIdentity,
	db, table, _ string,
	priv mysql.PrivilegeType,
) bool {
	dbL := strings.ToLower(db)
	tblL := strings.ToLower(table)
	if dbL == "information_schema" {
		return true
	}
	checkMap := func(pm map[string]mysql.PrivilegeType) bool {
		if pm == nil {
			return false
		}
		if is3CheckMask(pm[dbL], priv) {
			return true
		}
		if tblL != "" && is3CheckMask(pm[dbL+"."+tblL], priv) {
			return true
		}
		return false
	}
	if checkMap(m.privs) {
		return true
	}
	for _, r := range activeRoles {
		if checkMap(m.rolePrivs[r.Username]) {
			return true
		}
	}
	return false
}

func is3StatsData() (map[int64]uint64, map[[2]int64]int64) {
	rowCounts := map[int64]uint64{
		301:  100, // t_base
		302:  999, // t_part_range (table-level row count used for global index only!)
		3021: 40,  // t_part_range p0
		3022: 60,  // t_part_range p1
		303:  10,  // t_cached
		305:  0,   // t_seq (sequence always reports rowCount=1)
		306:  0,   // t_empty
		307:  5,   // t_varlen_neg
		3081: 12,  // t_part_rcols p0
		3082: 8,   // t_part_rcols p1
		3091: 7,   // t_part_list p_a
		3092: 3,   // t_part_list p_b
		3101: 4,   // t_part_lcols p_x
		3111: 9,   // t_part_hash p0
		3112: 11,  // t_part_hash p1
		3121: 6,   // t_part_key p0
	}
	colSizes := map[[2]int64]int64{
		{301, 2}:  2500, // t_base.name (varchar)
		{301, 4}:  500,  // t_base.note (blob, StateWriteOnly — ignored!)
		{302, 2}:  9990, // t_part_range table-level varlen col (global index uses this!)
		{3021, 2}: 400,  // t_part_range p0 varlen col
		{3022, 2}: 900,  // t_part_range p1 varlen col
		{303, 2}:  120,  // t_cached.val
		{307, 2}:  -42,  // negative tot_col_size clamped to 0!
		{307, 3}:  75,   // positive varlen col
	}
	return rowCounts, colSizes
}

type is3FixtureCatalog struct {
	is     infoschema.InfoSchema
	tables map[string]*model.TableInfo
}

// is3MockIS wraps an InfoSchemaV2 so SchemaTableInfos works without a KV store (returning
// non-special tables in descending Name.L order matching Rust mock InfoSchemaV2) while
// preserving IterateAllTableItems for the TABLES fast path.
type is3MockIS struct {
	infoschema.InfoSchema
	nonSpecial map[string][]*model.TableInfo
}

func (m *is3MockIS) SchemaTableInfos(ctx context.Context, schema pmodel.CIStr) ([]*model.TableInfo, error) {
	if tbls, ok := m.nonSpecial[schema.L]; ok {
		cp := make([]*model.TableInfo, len(tbls))
		copy(cp, tbls)
		slices.SortFunc(cp, func(a, b *model.TableInfo) int {
			return strings.Compare(b.Name.L, a.Name.L)
		})
		return cp, nil
	}
	return m.InfoSchema.SchemaTableInfos(ctx, schema)
}

func (m *is3MockIS) IterateAllTableItems(visit func(infoschema.TableItem) bool) {
	if v2, ok := m.InfoSchema.(interface {
		IterateAllTableItems(visit func(infoschema.TableItem) bool)
	}); ok {
		v2.IterateAllTableItems(visit)
	}
}

func is3BuildFixture() is3FixtureCatalog {
	mkCol := func(id int64, offset int, name string, tp byte, flen int, flag uint, state model.SchemaState) *model.ColumnInfo {
		ft := types.NewFieldType(tp)
		ft.SetFlen(flen)
		ft.SetFlag(flag)
		if tp == mysql.TypeVarchar || tp == mysql.TypeBlob {
			ft.SetCharset(mysql.DefaultCharset)
			ft.SetCollate(mysql.DefaultCollationName)
		}
		return &model.ColumnInfo{
			ID:        id,
			Name:      pmodel.NewCIStr(name),
			Offset:    offset,
			FieldType: *ft,
			State:     state,
		}
	}

	// 301: t_base (PKIsHandle, AUTO_INCREMENT, fixed+varlen cols, normal+prefix+write-only idx,
	//      comment, policy, mode, affinity, sharding bits)
	tBase := &model.TableInfo{
		ID:                 301,
		DBID:               101,
		Name:               pmodel.NewCIStr("t_base"),
		Charset:            mysql.DefaultCharset,
		Collate:            mysql.DefaultCollationName,
		State:              model.StatePublic,
		UpdateTS:           is3FixedUpdateTS,
		PKIsHandle:         true,
		Comment:            "base table comment",
		ShardRowIDBits:     4,
		PlacementPolicyRef: &model.PolicyRefInfo{ID: 601, Name: pmodel.NewCIStr("pol_base")},
		Mode:               model.TableModeNormal,
		Affinity:           &model.TableAffinityInfo{Level: "table"},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag|mysql.PriKeyFlag|mysql.AutoIncrementFlag, model.StatePublic),
			mkCol(2, 1, "name", mysql.TypeVarchar, 64, 0, model.StatePublic),
			mkCol(3, 2, "score", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
			mkCol(4, 3, "note", mysql.TypeBlob, 65535, 0, model.StateWriteOnly),
		},
		Indices: []*model.IndexInfo{
			{
				ID:      1,
				Name:    pmodel.NewCIStr("idx_name_prefix"),
				Table:   pmodel.NewCIStr("t_base"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("name"), Offset: 1, Length: 10}},
				State:   model.StatePublic,
			},
			{
				ID:      2,
				Name:    pmodel.NewCIStr("idx_score"),
				Table:   pmodel.NewCIStr("t_base"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("score"), Offset: 2, Length: types.UnspecifiedLength}},
				State:   model.StatePublic,
			},
			{
				ID:      3,
				Name:    pmodel.NewCIStr("idx_wo"),
				Table:   pmodel.NewCIStr("t_base"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("score"), Offset: 2, Length: types.UnspecifiedLength}},
				State:   model.StateWriteOnly,
			},
		},
	}

	// 302: t_part_range (RANGE partitioned, global index + local index + prefix index)
	tPartRange := &model.TableInfo{
		ID:             302,
		DBID:           101,
		Name:           pmodel.NewCIStr("t_part_range"),
		Charset:        mysql.DefaultCharset,
		Collate:        mysql.DefaultCollationName,
		State:          model.StatePublic,
		UpdateTS:       is3FixedUpdateTS,
		IsCommonHandle: true,
		Affinity:       &model.TableAffinityInfo{Level: "partition"},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag|mysql.PriKeyFlag, model.StatePublic),
			mkCol(2, 1, "tag", mysql.TypeVarchar, 32, 0, model.StatePublic),
			mkCol(3, 2, "k", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
		},
		Indices: []*model.IndexInfo{
			{
				ID:      1,
				Name:    pmodel.NewCIStr("uk_global_tag"),
				Table:   pmodel.NewCIStr("t_part_range"),
				Unique:  true,
				Global:  true,
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("tag"), Offset: 1, Length: types.UnspecifiedLength}},
				State:   model.StatePublic,
			},
			{
				ID:      2,
				Name:    pmodel.NewCIStr("idx_local_k"),
				Table:   pmodel.NewCIStr("t_part_range"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("k"), Offset: 2, Length: types.UnspecifiedLength}},
				State:   model.StatePublic,
			},
			{
				ID:      3,
				Name:    pmodel.NewCIStr("idx_local_tag_pfx"),
				Table:   pmodel.NewCIStr("t_part_range"),
				Columns: []*model.IndexColumn{{Name: pmodel.NewCIStr("tag"), Offset: 1, Length: 8}},
				State:   model.StatePublic,
			},
		},
		Partition: &model.PartitionInfo{
			Type:   pmodel.PartitionTypeRange,
			Expr:   "`k`",
			Enable: true,
			Definitions: []model.PartitionDefinition{
				{
					ID:                 3021,
					Name:               pmodel.NewCIStr("p0"),
					LessThan:           []string{"100"},
					PlacementPolicyRef: &model.PolicyRefInfo{ID: 602, Name: pmodel.NewCIStr("pol_p0")},
					Comment:            "low range",
				},
				{
					ID:       3022,
					Name:     pmodel.NewCIStr("p1"),
					LessThan: []string{"MAXVALUE"},
				},
			},
		},
	}

	// 303: t_cached (cached=on, non-clustered, custom collation; TableCacheStatusType set after
	// InitWithDBInfos so mock tableFromMeta skips cached-table factory initialization).
	tCached := &model.TableInfo{
		ID:       303,
		DBID:     101,
		Name:     pmodel.NewCIStr("t_cached"),
		Charset:  "latin1",
		Collate:  "latin1_bin",
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
			mkCol(2, 1, "val", mysql.TypeVarchar, 16, 0, model.StatePublic),
		},
	}

	// 304: v_is3 (VIEW)
	vIs3 := &model.TableInfo{
		ID:       304,
		DBID:     101,
		Name:     pmodel.NewCIStr("v_is3"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		View: &model.ViewInfo{
			Algorithm:  pmodel.AlgorithmUndefined,
			SelectStmt: "SELECT 1",
		},
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag, model.StatePublic),
		},
	}

	// 305: seq_is3 (SEQUENCE — row_count forced to 1)
	seqIs3 := &model.TableInfo{
		ID:       305,
		DBID:     101,
		Name:     pmodel.NewCIStr("seq_is3"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Sequence: &model.SequenceInfo{Start: 1, Increment: 1, Cache: true, CacheValue: 1000},
	}

	// 306: t_empty (0 rows -> avg_row_length = 0)
	tEmpty := &model.TableInfo{
		ID:       306,
		DBID:     101,
		Name:     pmodel.NewCIStr("t_empty"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag, model.StatePublic),
		},
	}

	// 307: t_varlen_neg (negative tot_col_size clamped to 0 + positive varlen)
	tVarlenNeg := &model.TableInfo{
		ID:       307,
		DBID:     101,
		Name:     pmodel.NewCIStr("t_varlen_neg"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag, model.StatePublic),
			mkCol(2, 1, "neg_v", mysql.TypeVarchar, 64, 0, model.StatePublic),
			mkCol(3, 2, "pos_v", mysql.TypeVarchar, 64, 0, model.StatePublic),
		},
	}

	// 308: t_part_rcols (RANGE COLUMNS(a, b))
	tPartRCols := &model.TableInfo{
		ID:       308,
		DBID:     102,
		Name:     pmodel.NewCIStr("t_part_rcols"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "a", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
			mkCol(2, 1, "b", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
		},
		Partition: &model.PartitionInfo{
			Type:    pmodel.PartitionTypeRange,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
			Enable:  true,
			Definitions: []model.PartitionDefinition{
				{ID: 3081, Name: pmodel.NewCIStr("p0"), LessThan: []string{"10", "20"}},
				{ID: 3082, Name: pmodel.NewCIStr("p1"), LessThan: []string{"MAXVALUE", "MAXVALUE"}},
			},
		},
	}

	// 309: t_part_list (LIST single-element)
	tPartList := &model.TableInfo{
		ID:       309,
		DBID:     102,
		Name:     pmodel.NewCIStr("t_part_list"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "c", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
		},
		Partition: &model.PartitionInfo{
			Type:   pmodel.PartitionTypeList,
			Expr:   "`c`",
			Enable: true,
			Definitions: []model.PartitionDefinition{
				{ID: 3091, Name: pmodel.NewCIStr("p_a"), InValues: [][]string{{"1"}, {"2"}}},
				{ID: 3092, Name: pmodel.NewCIStr("p_b"), InValues: [][]string{{"3"}}},
			},
		},
	}

	// 310: t_part_lcols (LIST COLUMNS(a, b) multi-element tuples)
	tPartLCols := &model.TableInfo{
		ID:       310,
		DBID:     102,
		Name:     pmodel.NewCIStr("t_part_lcols"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "a", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
			mkCol(2, 1, "b", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
		},
		Partition: &model.PartitionInfo{
			Type:    pmodel.PartitionTypeList,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("a"), pmodel.NewCIStr("b")},
			Enable:  true,
			Definitions: []model.PartitionDefinition{
				{ID: 3101, Name: pmodel.NewCIStr("p_x"), InValues: [][]string{{"1", "2"}, {"3", "4"}}},
			},
		},
	}

	// 311: t_part_hash (HASH)
	tPartHash := &model.TableInfo{
		ID:       311,
		DBID:     102,
		Name:     pmodel.NewCIStr("t_part_hash"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "id", mysql.TypeLonglong, 20, mysql.NotNullFlag, model.StatePublic),
		},
		Partition: &model.PartitionInfo{
			Type:   pmodel.PartitionTypeHash,
			Expr:   "`id`",
			Enable: true,
			Num:    2,
			Definitions: []model.PartitionDefinition{
				{ID: 3111, Name: pmodel.NewCIStr("p0")},
				{ID: 3112, Name: pmodel.NewCIStr("p1")},
			},
		},
	}

	// 312: t_part_key (KEY with Columns)
	tPartKey := &model.TableInfo{
		ID:       312,
		DBID:     102,
		Name:     pmodel.NewCIStr("t_part_key"),
		State:    model.StatePublic,
		UpdateTS: is3FixedUpdateTS,
		Columns: []*model.ColumnInfo{
			mkCol(1, 0, "k1", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
			mkCol(2, 1, "k2", mysql.TypeLong, 11, mysql.NotNullFlag, model.StatePublic),
		},
		Partition: &model.PartitionInfo{
			Type:    pmodel.PartitionTypeKey,
			Columns: []pmodel.CIStr{pmodel.NewCIStr("k1"), pmodel.NewCIStr("k2")},
			Enable:  true,
			Num:     1,
			Definitions: []model.PartitionDefinition{
				{ID: 3121, Name: pmodel.NewCIStr("p0")},
			},
		},
	}

	dbMain := &model.DBInfo{
		ID:      101,
		Name:    pmodel.NewCIStr("db_is3"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
	}
	dbMain.Deprecated.Tables = []*model.TableInfo{tBase, tPartRange, tCached, vIs3, seqIs3, tEmpty, tVarlenNeg}

	dbPart := &model.DBInfo{
		ID:      102,
		Name:    pmodel.NewCIStr("db_parts"),
		Charset: mysql.DefaultCharset,
		Collate: mysql.DefaultCollationName,
		State:   model.StatePublic,
	}
	dbPart.Deprecated.Tables = []*model.TableInfo{tPartRCols, tPartList, tPartLCols, tPartHash, tPartKey}

	b := infoschema.NewBuilder(isReq{}, nil, infoschema.NewData(), true)
	if err := b.InitWithDBInfos([]*model.DBInfo{dbMain, dbPart}, nil, nil, 1); err != nil {
		panic(fmt.Sprintf("is3BuildFixture InitWithDBInfos: %v", err))
	}
	tCached.TableCacheStatusType = model.TableCacheStatusEnable

	tbls := map[string]*model.TableInfo{
		"t_base":       tBase,
		"t_part_range": tPartRange,
		"t_cached":     tCached,
		"v_is3":        vIs3,
		"seq_is3":      seqIs3,
		"t_empty":      tEmpty,
		"t_varlen_neg": tVarlenNeg,
		"t_part_rcols": tPartRCols,
		"t_part_list":  tPartList,
		"t_part_lcols": tPartLCols,
		"t_part_hash":  tPartHash,
		"t_part_key":   tPartKey,
	}
	is := &is3MockIS{
		InfoSchema: b.Build(math.MaxUint64),
		nonSpecial: map[string][]*model.TableInfo{
			"db_is3":   {tBase, tPartRange, tCached, vIs3, seqIs3, tEmpty, tVarlenNeg},
			"db_parts": {tPartRCols, tPartList, tPartLCols, tPartHash, tPartKey},
		},
	}
	return is3FixtureCatalog{is: is, tables: tbls}
}

func statsRowCacheGenerate(g *vec.Gen, _ *rand.Rand) {
	u40 := uint64(40)
	u60 := uint64(60)
	u999 := uint64(999)
	u100 := uint64(100)
	u0 := uint64(0)

	// --- Direct StatsTableRowCache tests ("estimate") ---
	for _, c := range []statsRowCacheEstCase{
		{Table: "t_base", UpdateIDs: []int64{301}},
		{Table: "t_part_range", UpdateIDs: []int64{302, 3021, 3022}},
		{Table: "t_cached", UpdateIDs: []int64{303}},
		{Table: "seq_is3", UpdateIDs: []int64{305}},
		{Table: "t_empty", UpdateIDs: []int64{306}},
		{Table: "t_varlen_neg", UpdateIDs: []int64{307}},
		{Table: "t_base", FullScan: true},
		{Table: "t_part_range", FullScan: true},
		{Table: "t_part_range", FullScan: true, PhysicalID: 302, RowCountArg: &u999},
		{Table: "t_part_range", FullScan: true, PhysicalID: 3021, RowCountArg: &u40},
		{Table: "t_part_range", FullScan: true, PhysicalID: 3022, RowCountArg: &u60},
		{Table: "t_base", FullScan: true, PhysicalID: 301, RowCountArg: &u100},
		{Table: "t_empty", FullScan: true, PhysicalID: 306, RowCountArg: &u0},
	} {
		g.Add("is3/estimate", "estimate", c)
	}

	// --- Full SQL queries on TABLES & PARTITIONS ("query") ---
	for _, c := range []is3QueryCase{
		// TABLES fast path (IterateAllTableItems)
		{SQL: "SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema LIKE 'db_%'"},
		{SQL: "SELECT table_catalog, table_schema, table_name FROM information_schema.tables WHERE table_schema = 'db_is3'"},
		{SQL: "SELECT COUNT(*) AS cnt FROM information_schema.tables WHERE table_schema LIKE 'db_%'"},
		{SQL: "SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema = 'db_is3' AND table_name = 't_base'"},
		// TABLES normal path
		{SQL: "SELECT * FROM information_schema.tables WHERE table_schema = 'db_is3'"},
		{SQL: "SELECT * FROM information_schema.tables WHERE table_schema = 'db_is3' AND table_name = 't_base'", TZ: "+08:00"},
		{SQL: "SELECT table_schema, table_name, table_type, engine, table_rows, avg_row_length, data_length, index_length, auto_increment, create_options, tidb_table_id, tidb_row_id_sharding_info, tidb_pk_type, tidb_placement_policy_name, tidb_table_mode, tidb_affinity FROM information_schema.tables WHERE table_schema = 'db_is3'"},
		{SQL: "SELECT table_name, table_type, create_options, table_comment FROM information_schema.tables WHERE table_schema = 'db_is3'"},
		{SQL: "SELECT table_schema, table_name, table_type, table_rows, data_length, index_length FROM information_schema.tables WHERE tidb_table_id = 302"},
		{SQL: "SELECT table_schema, table_name, table_type FROM information_schema.tables WHERE table_schema = 'information_schema' AND table_name = 'TABLES'"},
		{SQL: "SELECT * FROM information_schema.tables WHERE table_schema = 'db_is3' AND table_schema = 'db_parts'"},
		// TABLES privilege modes (AllPrivMask: insert_only MUST see db_is3!)
		{SQL: "SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema LIKE 'db_%'", PrivMode: "insert_only"},
		{SQL: "SELECT table_schema, table_name, table_type FROM information_schema.tables WHERE table_schema LIKE 'db_%'", PrivMode: "insert_only"},
		{SQL: "SELECT table_schema, table_name, table_type FROM information_schema.tables WHERE table_schema LIKE 'db_%'", PrivMode: "select_parts"},
		{SQL: "SELECT table_schema, table_name, table_type FROM information_schema.tables WHERE table_schema LIKE 'db_%'", PrivMode: "role_inactive"},
		{SQL: "SELECT table_schema, table_name, table_type FROM information_schema.tables WHERE table_schema LIKE 'db_%'", PrivMode: "role_active"},
		// PARTITIONS: non-partitioned + all 6 partition types
		{SQL: "SELECT * FROM information_schema.partitions WHERE table_schema = 'db_is3'"},
		{SQL: "SELECT * FROM information_schema.partitions WHERE table_schema = 'db_parts'"},
		{SQL: "SELECT table_name, partition_name, partition_ordinal_position, partition_method, partition_expression, partition_description, table_rows, avg_row_length, data_length, index_length, tidb_partition_id, tidb_placement_policy_name, partition_comment, tidb_affinity FROM information_schema.partitions WHERE table_schema = 'db_is3' AND table_name = 't_part_range'"},
		{SQL: "SELECT table_name, partition_name, partition_method, partition_expression, partition_description, table_rows FROM information_schema.partitions WHERE table_schema = 'db_is3' AND partition_name = 'p0'"},
		{SQL: "SELECT table_name, partition_name, table_rows FROM information_schema.partitions WHERE table_schema = 'db_is3' AND table_name = 't_base' AND partition_name = 'p0'"},
		{SQL: "SELECT table_name, partition_name, tidb_partition_id, table_rows, data_length, index_length FROM information_schema.partitions WHERE tidb_partition_id = 3022"},
		{SQL: "SELECT table_name, partition_name, partition_method, partition_expression, partition_description FROM information_schema.partitions WHERE table_schema = 'db_parts' AND table_name = 't_part_rcols'"},
		{SQL: "SELECT table_name, partition_name, partition_method, partition_expression, partition_description FROM information_schema.partitions WHERE table_schema = 'db_parts' AND table_name = 't_part_list'"},
		{SQL: "SELECT table_name, partition_name, partition_method, partition_expression, partition_description FROM information_schema.partitions WHERE table_schema = 'db_parts' AND table_name = 't_part_lcols'"},
		{SQL: "SELECT table_name, partition_name, partition_method, partition_expression, partition_description FROM information_schema.partitions WHERE table_schema = 'db_parts' AND table_name = 't_part_hash'"},
		{SQL: "SELECT table_name, partition_name, partition_method, partition_expression, partition_description FROM information_schema.partitions WHERE table_schema = 'db_parts' AND table_name = 't_part_key'"},
		{SQL: "SELECT * FROM information_schema.partitions WHERE table_schema = 'a' AND table_schema = 'b'"},
		// PARTITIONS privilege modes (SelectPriv: insert_only MUST NOT see db_is3!)
		{SQL: "SELECT table_schema, table_name, partition_name FROM information_schema.partitions WHERE table_schema LIKE 'db_%'", PrivMode: "insert_only"},
		{SQL: "SELECT table_schema, table_name, partition_name FROM information_schema.partitions WHERE table_schema LIKE 'db_%'", PrivMode: "select_parts"},
		{SQL: "SELECT table_schema, table_name, partition_name FROM information_schema.partitions WHERE table_schema LIKE 'db_%'", PrivMode: "role_inactive"},
		{SQL: "SELECT table_schema, table_name, partition_name FROM information_schema.partitions WHERE table_schema LIKE 'db_%'", PrivMode: "role_active"},
	} {
		g.Add("is3/query", "query", c)
	}
}

func is3NewSCtx(tzName string) *is3MockSCtx {
	baseCtx := showNewCtx("", 0, math.MaxUint64)
	loc := time.UTC
	if tzName == "+08:00" {
		loc = time.FixedZone("+08:00", 8*3600)
	}
	baseCtx.GetSessionVars().TimeZone = loc
	baseCtx.GetSessionVars().StmtCtx.SetTimeZone(loc)
	rc, cs := is3StatsData()
	return &is3MockSCtx{
		Context: baseCtx,
		exec: &is3StatsExec{
			RestrictedSQLExecutor: baseCtx,
			rowCounts:             rc,
			colSizes:              cs,
		},
	}
}

func statsRowCacheExec(op string, args []json.RawMessage) (any, error) {
	statsRowCacheMu.Lock()
	defer statsRowCacheMu.Unlock()

	fix := is3BuildFixture()

	switch op {
	case "estimate":
		var c statsRowCacheEstCase
		mustUnmarshal(args[0], &c)
		tbl, ok := fix.tables[c.Table]
		if !ok {
			return nil, fmt.Errorf("unknown table %q", c.Table)
		}
		sctx := is3NewSCtx("")
		// Use a fresh cache per estimate vector by resetting TableRowStatsCache via full/filtered UpdateByID.
		// Note: cache.TableRowStatsCache is the package global; create a clean instance for isolation.
		var err error
		if c.FullScan {
			err = statscache.TableRowStatsCache.UpdateByID(sctx)
		} else {
			err = statscache.TableRowStatsCache.UpdateByID(sctx, c.UpdateIDs...)
		}
		if err != nil {
			return showErrOut(err), nil
		}
		if c.PhysicalID != 0 && c.RowCountArg != nil {
			dl, il := statscache.TableRowStatsCache.GetDataAndIndexLength(tbl, c.PhysicalID, *c.RowCountArg)
			return map[string]any{
				"table_rows":   statscache.TableRowStatsCache.GetTableRows(c.PhysicalID),
				"data_length":  dl,
				"index_length": il,
			}, nil
		}
		rc, avg, dl, il := statscache.TableRowStatsCache.EstimateDataLength(tbl)
		return map[string]any{
			"row_count":      rc,
			"avg_row_length": avg,
			"data_length":    dl,
			"index_length":   il,
		}, nil

	case "query":
		var c is3QueryCase
		mustUnmarshal(args[0], &c)
		sctx := is3NewSCtx(c.TZ)
		sctx.GetSessionVars().SnapshotInfoschema = fix.is

		switch c.PrivMode {
		case "", "none":
		case "insert_only":
			privilege.BindPrivilegeManager(sctx, &is3PrivMgr{
				privs: map[string]mysql.PrivilegeType{"db_is3": mysql.InsertPriv},
			})
		case "select_parts":
			privilege.BindPrivilegeManager(sctx, &is3PrivMgr{
				privs: map[string]mysql.PrivilegeType{"db_parts": mysql.SelectPriv},
			})
		case "role_inactive":
			privilege.BindPrivilegeManager(sctx, &is3PrivMgr{
				rolePrivs: map[string]map[string]mysql.PrivilegeType{
					"r_reader": {"db_parts": mysql.SelectPriv},
				},
			})
		case "role_active":
			sctx.GetSessionVars().ActiveRoles = []*auth.RoleIdentity{{Username: "r_reader", Hostname: "%"}}
			privilege.BindPrivilegeManager(sctx, &is3PrivMgr{
				rolePrivs: map[string]map[string]mysql.PrivilegeType{
					"r_reader": {"db_parts": mysql.SelectPriv},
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
		if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(&core.PreprocessorReturn{InfoSchema: fix.is})); err != nil {
			return showErrOut(err), nil
		}
		hp := utilhint.NewQBHintHandler(sctx.GetSessionVars().StmtCtx)
		nodeW.Node.Accept(hp)
		builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), fix.is, hp)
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

		eb := executor.NewMockExecutorBuilderForTest(sctx, fix.is, nil)
		e := eb.Build(phys)
		if e == nil {
			if bErr := beBuilderErr(eb); bErr != nil {
				return showErrOut(bErr), nil
			}
			return nil, fmt.Errorf("stats_table_row_cache: nil executor without error for %s", c.SQL)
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

	default:
		return nil, fmt.Errorf("unknown stats_table_row_cache op: %s", op)
	}
}

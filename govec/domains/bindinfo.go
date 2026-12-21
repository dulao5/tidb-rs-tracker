package domains

// Domain "bindinfo": block D13.2 (SQL Plan Management / SQL Binding, tidb-rs specs/D13.2-sql-binding/spec.md).
//
// Ops:
//   - "norm": NormalizeStmtForBinding (exact & fuzzy), CollectTableNames, isFuzzyBinding.
//     Args: [sql, default_db, fuzz] -> {normalized, digest, tables: [{db, tbl}], fuzzy} or {parse_err}.
//   - "binding_pred": Binding.{IsBindingEnabled,IsBindingAvailable}, Bindings.Copy, HasAvailableBinding.
//     Args: [statuses] -> {enabled: [...], available: [...], has_available, copy_len}.
//   - "generate_sql": bindinfo.GenerateBindingSQL(stmt, planHint, skipCheckIfHasParam, defaultDB).
//     Args: [sql, plan_hint, skip_check_if_has_param, default_db] -> {bind_sql} or {parse_err}.
//   - "capture_filter": bindinfo.ParseCaptureTableFilter(filter) + MatchTable(db, tbl) on test pairs.
//     Args: [filter, pairs] -> {valid, matches}.
//   - "session_handle": stateful script over bindinfo.NewSessionBindingHandle() covering
//     CreateSessionBinding, MatchSessionBinding, DropSessionBinding, GetAllSessionBindings,
//     EncodeSessionStates, DecodeSessionStates (both current and pre-v8.0.0 old-style JSON), Close.
//   - "match_sql": bindinfo.MatchSQLBinding & MatchSQLBindingForPlanCache with session + global handles
//     (session-over-global precedence, UsePlanBaselines switch, EnableFuzzyBinding switch, IGNORE_PLAN_CACHE).
//   - "bind_tableinfo": mysql.bind_info TableInfo JSON in both fresh (700, 68) and upgraded (1024, 1024)
//     sql_index prefix shapes.
//   - "kv_write": real Go TiDB v8.5.8 sysSessionPool (RowCodec v1, UTC TIMESTAMP(3)) INSERT / UPDATE / DELETE
//     KV mutations on mysql.bind_info (700, 68) and bind_info_1024 (1024, 1024), pinning record,
//     sql_index (including v0 '0'/0x30 non-unique index value & prefix truncation), and time_index byte-for-byte.
//   - "global_cache": real Go GlobalBindingHandle LoadFromStorageToCache (full & incremental),
//     merge / Binding.isSame / removeDeletedBindings, Binding.size / Bindings.size / calcBindCacheKVMem
//     (via GetMemUsage), SetBindingCacheCapacity / LRU eviction, MatchGlobalBinding, Stats / GetScope.

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/bindinfo"
	"github.com/pingcap/tidb/pkg/bindinfo/norm"
	"github.com/pingcap/tidb/pkg/config"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/meta/autoid"
	"github.com/pingcap/tidb/pkg/parser"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/session"
	sessiontypes "github.com/pingcap/tidb/pkg/session/types"
	"github.com/pingcap/tidb/pkg/sessionctx"
	"github.com/pingcap/tidb/pkg/sessionctx/sessionstates"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/store/mockstore"
	"github.com/pingcap/tidb/pkg/tablecodec"
	"github.com/pingcap/tidb/pkg/util/mock"
)

const bindinfoSeed = 20261221

// BindinfoMinedTests lists Go test functions whose case tables are mined into bindinfo records.
func BindinfoMinedTests() []string {
	return []string{
		"TestExtractTableName",
		"TestCaptureTableFilterValid",
		"TestIssue25505",
		"TestFuzzyBindingPriority",
		"TestBindCache",
	}
}

func init() {
	vec.Register(&vec.Domain{
		Name:              "bindinfo",
		Seed:              bindinfoSeed,
		BootstrapsSession: true,
		Blocks:            []string{"D13.2"},
		Coverage:          bindinfoCoverage,
		Exempt:            bindinfoExempt,
		Gzip:              true,
		Generate:          bindinfoGenerate,
		Exec:              bindinfoExec,
	})
}

var bindinfoCoverage = map[string]vec.Coverage{
	"norm": {Min: 40, GoFuncs: []string{
		"NormalizeStmtForBinding",
		"WithFuzz",
		"WithSpecifiedDB",
		"eraseLastSemicolon",
		"normalizeStmt",
		"CollectTableNames",
		"newCollectTableName",
		"tableNameCollector.Enter",
		"tableNameCollector.Leave",
		"isFuzzyBinding",
	}},
	"binding_pred": {Min: 10, GoFuncs: []string{
		"Binding.IsBindingAvailable",
		"Binding.IsBindingEnabled",
		"Bindings.Copy",
		"HasAvailableBinding",
	}},
	"generate_sql": {Min: 25, GoFuncs: []string{
		"GenerateBindingSQL",
		"paramMarkerChecker.Enter",
		"paramMarkerChecker.Leave",
	}},
	"capture_filter": {Min: 25, GoFuncs: []string{
		"ParseCaptureTableFilter",
	}},
	"session_handle": {Min: 12, GoFuncs: []string{
		"NewSessionBindingHandle",
		"sessionBindInfoKeyType.String",
		"sessionBindingHandle.CreateSessionBinding",
		"sessionBindingHandle.DropSessionBinding",
		"sessionBindingHandle.MatchSessionBinding",
		"sessionBindingHandle.GetAllSessionBindings",
		"sessionBindingHandle.EncodeSessionStates",
		"sessionBindingHandle.DecodeSessionStates",
		"sessionBindingHandle.decodeOldStyleSessionStates",
		"sessionBindingHandle.appendSessionBinding",
		"sessionBindingHandle.Close",
		"prepareHints",
		"fuzzyMatchBindingTableName",
		"newBindCache",
		"newFuzzyBindingCache",
		"fuzzyBindingCache.SetBinding",
		"fuzzyBindingCache.RemoveBinding",
		"fuzzyBindingCache.FuzzyMatchingBinding",
		"fuzzyBindingCache.getFromMemory",
		"fuzzyBindingCache.shouldMetric",
		"bindingCache.SetBinding",
		"bindingCache.GetBinding",
		"bindingCache.GetAllBindings",
		"bindingCache.RemoveBinding",
		"bindingCache.Size",
		"bindingCache.get",
		"bindingCache.set",
		"bindingCache.delete",
		"bindingCacheKey.Hash",
		"calcBindCacheKVMem",
		"Binding.size",
		"Bindings.size",
	}},
	"match_sql": {Min: 12, GoFuncs: []string{
		"MatchSQLBinding",
		"MatchSQLBindingForPlanCache",
		"matchSQLBinding",
	}},
	"bind_tableinfo": {Min: 2},
	"kv_write":       {Min: 16},
	"global_cache": {Min: 10, GoFuncs: []string{
		"NewGlobalBindingHandle",
		"globalBindingHandle.Reset",
		"globalBindingHandle.Clear",
		"globalBindingHandle.getCache",
		"globalBindingHandle.setCache",
		"globalBindingHandle.getLastUpdateTime",
		"globalBindingHandle.setLastUpdateTime",
		"globalBindingHandle.LoadFromStorageToCache",
		"globalBindingHandle.MatchGlobalBinding",
		"globalBindingHandle.GetAllGlobalBindings",
		"globalBindingHandle.Size",
		"globalBindingHandle.SetBindingCacheCapacity",
		"globalBindingHandle.GetMemUsage",
		"globalBindingHandle.GetMemCapacity",
		"globalBindingHandle.GetScope",
		"globalBindingHandle.Stats",
		"newBinding",
		"merge",
		"Binding.isSame",
		"removeDeletedBindings",
		"fuzzyBindingCache.Copy",
		"bindingCache.CopyBindingCache",
		"bindingCache.SetMemCapacity",
		"bindingCache.GetMemUsage",
		"bindingCache.GetMemCapacity",
	}},
}

// bindinfoEnv holds a bootstrapped mockstore for bind_tableinfo, kv_write, and global_cache.
type bindinfoEnvT struct {
	store kv.Storage
	dom   *domain.Domain
	se    sessiontypes.Session
}

var (
	bindinfoOnce sync.Once
	bindinfoE    bindinfoEnvT
)

const bindinfoRowIDBase = 1 << 20

const createBindInfo1024DDL = `CREATE TABLE IF NOT EXISTS test.bind_info_1024 (
	original_sql TEXT NOT NULL,
	bind_sql TEXT NOT NULL,
	default_db TEXT NOT NULL,
	status TEXT NOT NULL,
	create_time TIMESTAMP(3) NOT NULL,
	update_time TIMESTAMP(3) NOT NULL,
	charset TEXT NOT NULL,
	collation TEXT NOT NULL,
	source VARCHAR(10) NOT NULL DEFAULT 'unknown',
	sql_digest varchar(64),
	plan_digest varchar(64),
	INDEX sql_index(original_sql(1024),default_db(1024)),
	INDEX time_index(update_time)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;`

func bindinfoEnv() *bindinfoEnvT {
	bindinfoOnce.Do(func() {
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
		ctx := kv.WithInternalSourceType(context.Background(), kv.InternalTxnBindInfo)
		origMaxIdxLen := config.GetGlobalConfig().MaxIndexLength
		config.UpdateGlobal(func(conf *config.Config) { conf.MaxIndexLength = 12288 })
		rs, err := se.ExecuteInternal(ctx, createBindInfo1024DDL)
		config.UpdateGlobal(func(conf *config.Config) { conf.MaxIndexLength = origMaxIdxLen })
		if err != nil {
			panic(fmt.Sprintf("create test.bind_info_1024: %v", err))
		}
		if rs != nil {
			_ = rs.Close()
		}
		bindinfoE = bindinfoEnvT{store: store, dom: dom, se: se}
	})
	return &bindinfoE
}

func bindinfoReset() {
	if bindinfoE.dom != nil {
		bindinfoE.se.Close()
		bindinfoE.dom.Close()
		_ = bindinfoE.store.Close()
	}
	bindinfoE = bindinfoEnvT{}
	bindinfoOnce = sync.Once{}
}

func (e *bindinfoEnvT) execUTC(sql string, args ...any) {
	ctx := kv.WithInternalSourceType(context.Background(), kv.InternalTxnBindInfo)
	if rs, err := e.se.ExecuteInternal(ctx, "SET @@session.time_zone = '+00:00'"); err != nil {
		panic(err)
	} else if rs != nil {
		_ = rs.Close()
	}
	rs, err := e.se.ExecuteInternal(ctx, sql, args...)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", sql, err))
	}
	if rs != nil {
		_ = rs.Close()
	}
}

func (e *bindinfoEnvT) rebase(schema, table string, base int64) {
	t, err := e.dom.InfoSchema().TableByName(context.Background(), pmodel.NewCIStr(schema), pmodel.NewCIStr(table))
	if err != nil {
		panic(err)
	}
	if err := t.Allocators(nil).Get(autoid.RowIDAllocType).ForceRebase(base); err != nil {
		panic(err)
	}
}

func bindinfoTableInfo(shape string) (schema, table string, dbID int64, info []byte, tblID int64) {
	if shape == "upgraded" {
		schema, table = "test", "bind_info_1024"
	} else {
		schema, table = "mysql", "bind_info"
	}
	e := bindinfoEnv()
	is := e.dom.InfoSchema()
	db, ok := is.SchemaByName(pmodel.NewCIStr(schema))
	if !ok {
		panic("missing schema " + schema)
	}
	t, err := is.TableByName(context.Background(), pmodel.NewCIStr(schema), pmodel.NewCIStr(table))
	if err != nil {
		panic(err)
	}
	m := t.Meta().Clone()
	m.UpdateTS = 0
	b, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return schema, table, db.ID, b, t.Meta().ID
}

// --- Structured output types (deterministic JSON key order) ---

type biTableRef struct {
	DB  string `json:"db"`
	Tbl string `json:"tbl"`
}

type biNormOut struct {
	ParseErr   string       `json:"parse_err,omitempty"`
	Normalized string       `json:"normalized,omitempty"`
	Digest     string       `json:"digest,omitempty"`
	Tables     []biTableRef `json:"tables,omitempty"`
	Fuzzy      bool         `json:"fuzzy,omitempty"`
}

type biPredOut struct {
	Enabled      []bool `json:"enabled"`
	Available    []bool `json:"available"`
	HasAvailable bool   `json:"has_available"`
	CopyLen      int    `json:"copy_len"`
}

type biGenSQLOut struct {
	ParseErr string `json:"parse_err,omitempty"`
	BindSQL  string `json:"bind_sql"`
}

type biCaptureFilterOut struct {
	Valid   bool   `json:"valid"`
	Matches []bool `json:"matches,omitempty"`
}

type biBindRow struct {
	OriginalSQL string `json:"original_sql"`
	BindSQL     string `json:"bind_sql"`
	DefaultDB   string `json:"default_db"`
	Status      string `json:"status"`
	CreateTime  string `json:"create_time,omitempty"`
	UpdateTime  string `json:"update_time,omitempty"`
	Charset     string `json:"charset"`
	Collation   string `json:"collation"`
	Source      string `json:"source"`
	SQLDigest   string `json:"sql_digest"`
	PlanDigest  string `json:"plan_digest"`
}

type biSessionStep struct {
	Op      string      `json:"op"`
	Binding *biBindRow  `json:"binding,omitempty"`
	Digests []string    `json:"digests,omitempty"`
	SQL     string      `json:"sql,omitempty"`
	DB      string      `json:"db,omitempty"`
	Fuzzy   bool        `json:"fuzzy,omitempty"`
	JSON    string      `json:"json,omitempty"`
}

type biSessionStepOut struct {
	Err     string      `json:"err,omitempty"`
	Matched bool        `json:"matched,omitempty"`
	BindSQL string      `json:"bind_sql,omitempty"`
	All     []biBindRow `json:"all,omitempty"`
	Encoded []biBindRow `json:"encoded,omitempty"`
	KeyStr  string      `json:"key_str,omitempty"`
}

type biMatchSQLSpec struct {
	UsePlanBaselines bool        `json:"use_plan_baselines"`
	EnableFuzzy      bool        `json:"enable_fuzzy"`
	CurrentDB        string      `json:"current_db"`
	SessionBindings  []biBindRow `json:"session_bindings,omitempty"`
	GlobalBindings   []biBindRow `json:"global_bindings,omitempty"`
	SQL              string      `json:"sql"`
}

type biMatchSQLOut struct {
	Matched         bool   `json:"matched"`
	BindSQL         string `json:"bind_sql"`
	Scope           string `json:"scope"`
	PCBindSQL       string `json:"pc_bind_sql"`
	PCIgnoreBinding bool   `json:"pc_ignore_binding"`
}

type biKVWriteSpec struct {
	Shape  string      `json:"shape"`  // "fresh" (700, 68) or "upgraded" (1024, 1024)
	Action string      `json:"action"` // "insert", "update", "delete"
	Init   []biBindRow `json:"init,omitempty"`
	Row    biBindRow   `json:"row"`
	// For update: target original_sql / sql_digest and new status + update_time
	NewStatus     string `json:"new_status,omitempty"`
	NewUpdateTime string `json:"new_update_time,omitempty"`
}

type biKVWriteOut struct {
	Before  map[string]string `json:"before"`
	Handles []int64           `json:"handles,omitempty"`
	Muts    []systableMut     `json:"muts"`
}

type biGlobalCacheStep struct {
	Op       string      `json:"op"` // "seed", "load", "set_cap", "match", "clear", "reset", "stats"
	Rows     []biBindRow `json:"rows,omitempty"`
	FullLoad bool        `json:"full_load,omitempty"`
	Cap      int64       `json:"cap,omitempty"`
	SQL      string      `json:"sql,omitempty"`
	DB       string      `json:"db,omitempty"`
	Fuzzy    bool        `json:"fuzzy,omitempty"`
}

type biGlobalCacheStepOut struct {
	Err        string      `json:"err,omitempty"`
	Size       int         `json:"size,omitempty"`
	MemUsage   int64       `json:"mem_usage,omitempty"`
	MemCap     int64       `json:"mem_cap,omitempty"`
	All        []biBindRow `json:"all,omitempty"`
	Matched    bool        `json:"matched,omitempty"`
	BindSQL    string      `json:"bind_sql,omitempty"`
	LastUpdate string      `json:"last_update,omitempty"`
	Scope      uint32      `json:"scope,omitempty"`
}

func toBindRows(bs bindinfo.Bindings, includeTimes bool) []biBindRow {
	out := make([]biBindRow, 0, len(bs))
	for _, b := range bs {
		r := biBindRow{
			OriginalSQL: b.OriginalSQL,
			BindSQL:     b.BindSQL,
			DefaultDB:   b.Db,
			Status:      b.Status,
			Charset:     b.Charset,
			Collation:   b.Collation,
			Source:      b.Source,
			SQLDigest:   b.SQLDigest,
			PlanDigest:  b.PlanDigest,
		}
		if includeTimes {
			r.CreateTime = b.CreateTime.String()
			r.UpdateTime = b.UpdateTime.String()
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SQLDigest != out[j].SQLDigest {
			return out[i].SQLDigest < out[j].SQLDigest
		}
		if out[i].OriginalSQL != out[j].OriginalSQL {
			return out[i].OriginalSQL < out[j].OriginalSQL
		}
		if out[i].BindSQL != out[j].BindSQL {
			return out[i].BindSQL < out[j].BindSQL
		}
		return out[i].DefaultDB < out[j].DefaultDB
	})
	return out
}

func makeMockSCtx(db string, fuzzy, useBaselines bool) sessionctx.Context {
	sctx := mock.NewContext()
	vars := sctx.GetSessionVars()
	vars.CurrentDB = db
	vars.EnableFuzzyBinding = fuzzy
	vars.UsePlanBaselines = useBaselines
	vars.StmtCtx.SetTimeZone(time.UTC)
	return sctx
}

func bindinfoExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "norm":
		sqlStr := arg[string](args, 0)
		defDB := arg[string](args, 1)
		fuzz := arg[bool](args, 2)
		stmt, err := parser.New().ParseOneStmt(sqlStr, "", "")
		if err != nil {
			return biNormOut{ParseErr: err.Error()}, nil
		}
		var opts []func(*struct{}) // unused; use exported helpers
		_ = opts
		var normalized, digest string
		if fuzz {
			normalized, digest = norm.NormalizeStmtForBinding(stmt, norm.WithFuzz(true))
		} else {
			normalized, digest = norm.NormalizeStmtForBinding(stmt, norm.WithSpecifiedDB(defDB), norm.WithFuzz(false))
		}
		tns := bindinfo.CollectTableNames(stmt)
		tables := make([]biTableRef, 0, len(tns))
		fuzzy := false
		for _, tn := range tns {
			if tn.Schema.L == "*" {
				fuzzy = true
			}
			tables = append(tables, biTableRef{DB: tn.Schema.L, Tbl: tn.Name.L})
		}
		return biNormOut{
			Normalized: normalized,
			Digest:     digest,
			Tables:     tables,
			Fuzzy:      fuzzy,
		}, nil

	case "binding_pred":
		statuses := arg[[]string](args, 0)
		bs := make(bindinfo.Bindings, len(statuses))
		enabled := make([]bool, len(statuses))
		available := make([]bool, len(statuses))
		for i, st := range statuses {
			bs[i] = bindinfo.Binding{Status: st, OriginalSQL: "select 1", BindSQL: "SELECT 1"}
			enabled[i] = bs[i].IsBindingEnabled()
			available[i] = bs[i].IsBindingAvailable()
		}
		var cp bindinfo.Bindings
		var hasAvail bool
		if len(statuses) == 0 {
			hasAvail = bindinfo.HasAvailableBinding(nil)
			cp = bs.Copy()
		} else {
			hasAvail = bindinfo.HasAvailableBinding(bs)
			cp = bs.Copy()
		}
		return biPredOut{
			Enabled:      enabled,
			Available:    available,
			HasAvailable: hasAvail,
			CopyLen:      len(cp),
		}, nil

	case "generate_sql":
		sqlStr := arg[string](args, 0)
		planHint := arg[string](args, 1)
		skipCheck := arg[bool](args, 2)
		defDB := arg[string](args, 3)
		stmt, err := parser.New().ParseOneStmt(sqlStr, "", "")
		if err != nil {
			return biGenSQLOut{ParseErr: err.Error()}, nil
		}
		got := bindinfo.GenerateBindingSQL(stmt, planHint, skipCheck, defDB)
		return biGenSQLOut{BindSQL: got}, nil

	case "capture_filter":
		filterStr := arg[string](args, 0)
		pairs := arg[[][2]string](args, 1)
		f, valid := bindinfo.ParseCaptureTableFilter(filterStr)
		if !valid {
			return biCaptureFilterOut{Valid: false}, nil
		}
		matches := make([]bool, len(pairs))
		for i, p := range pairs {
			matches[i] = f.MatchTable(p[0], p[1])
		}
		return biCaptureFilterOut{Valid: true, Matches: matches}, nil

	case "session_handle":
		steps := arg[[]biSessionStep](args, 0)
		h := bindinfo.NewSessionBindingHandle()
		defer h.Close()
		out := make([]biSessionStepOut, 0, len(steps))
		for _, st := range steps {
			switch st.Op {
			case "key_str":
				out = append(out, biSessionStepOut{KeyStr: bindinfo.SessionBindInfoKeyType.String()})
			case "create":
				sctx := makeMockSCtx(st.DB, st.Fuzzy, true)
				b := &bindinfo.Binding{
					OriginalSQL: st.Binding.OriginalSQL,
					BindSQL:     st.Binding.BindSQL,
					Db:          st.Binding.DefaultDB,
					Status:      st.Binding.Status,
					Charset:     st.Binding.Charset,
					Collation:   st.Binding.Collation,
					Source:      st.Binding.Source,
					SQLDigest:   st.Binding.SQLDigest,
					PlanDigest:  st.Binding.PlanDigest,
				}
				// Pass nil sctx to CreateSessionBinding? No: CreateSessionBinding accesses sctx.GetSessionVars().StmtCtx.TimeZone().
				// Use a statement with param marker or fuzzy schema, OR for non-fuzzy non-param statements
				// Go calls getHintsForSQL(sctx, ...) which needs a full session; use mockstore session!
				e := bindinfoEnv()
				_ = sctx
				e.se.GetSessionVars().CurrentDB = st.DB
				e.se.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)
				err := h.CreateSessionBinding(e.se, []*bindinfo.Binding{b})
				var errS string
				if err != nil {
					errS = err.Error()
				}
				out = append(out, biSessionStepOut{Err: errS})
			case "match":
				sctx := makeMockSCtx(st.DB, st.Fuzzy, true)
				stmt, err := parser.New().ParseOneStmt(st.SQL, "", "")
				if err != nil {
					out = append(out, biSessionStepOut{Err: err.Error()})
					continue
				}
				_, fuzzyDigest := norm.NormalizeStmtForBinding(stmt, norm.WithFuzz(true))
				b, matched := h.MatchSessionBinding(sctx, fuzzyDigest, bindinfo.CollectTableNames(stmt))
				out = append(out, biSessionStepOut{Matched: matched, BindSQL: b.BindSQL})
			case "drop":
				err := h.DropSessionBinding(st.Digests)
				var errS string
				if err != nil {
					errS = err.Error()
				}
				out = append(out, biSessionStepOut{Err: errS})
			case "get_all":
				out = append(out, biSessionStepOut{All: toBindRows(h.GetAllSessionBindings(), false)})
			case "encode":
				var ss sessionstates.SessionStates
				err := h.EncodeSessionStates(context.Background(), nil, &ss)
				if err != nil {
					out = append(out, biSessionStepOut{Err: err.Error()})
					continue
				}
				var decoded []bindinfo.Binding
				if ss.Bindings != "" {
					must(json.Unmarshal([]byte(ss.Bindings), &decoded))
				}
				out = append(out, biSessionStepOut{Encoded: toBindRows(decoded, false)})
			case "decode":
				e := bindinfoEnv()
				e.se.GetSessionVars().CurrentDB = st.DB
				e.se.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)
				ss := &sessionstates.SessionStates{Bindings: st.JSON}
				err := h.DecodeSessionStates(context.Background(), e.se, ss)
				var errS string
				if err != nil {
					errS = err.Error()
				}
				out = append(out, biSessionStepOut{Err: errS})
			default:
				panic("unknown session_handle step " + st.Op)
			}
		}
		return out, nil

	case "match_sql":
		spec := arg[biMatchSQLSpec](args, 0)
		e := bindinfoEnv()
		// Prepare a clean session handle and global handle.
		sh := bindinfo.NewSessionBindingHandle()
		defer sh.Close()
		for _, r := range spec.SessionBindings {
			b := &bindinfo.Binding{
				OriginalSQL: r.OriginalSQL,
				BindSQL:     r.BindSQL,
				Db:          r.DefaultDB,
				Status:      r.Status,
				Charset:     r.Charset,
				Collation:   r.Collation,
				Source:      r.Source,
				SQLDigest:   r.SQLDigest,
				PlanDigest:  r.PlanDigest,
			}
			e.se.GetSessionVars().CurrentDB = spec.CurrentDB
			e.se.GetSessionVars().StmtCtx.SetTimeZone(time.UTC)
			if err := sh.CreateSessionBinding(e.se, []*bindinfo.Binding{b}); err != nil {
				panic(err)
			}
		}
		// Seed global bindings in mysql.bind_info and reload into a fresh GlobalBindingHandle.
		e.execUTC("DELETE FROM mysql.bind_info WHERE original_sql != %?", bindinfo.BuiltinPseudoSQL4BindLock)
		for _, r := range spec.GlobalBindings {
			ct := r.CreateTime
			if ct == "" {
				ct = "2025-06-15 12:00:00.000"
			}
			ut := r.UpdateTime
			if ut == "" {
				ut = ct
			}
			e.execUTC(
				"INSERT INTO mysql.bind_info VALUES (%?, %?, %?, %?, %?, %?, %?, %?, %?, %?, %?)",
				r.OriginalSQL, r.BindSQL, r.DefaultDB, r.Status, ct, ut, r.Charset, r.Collation, r.Source, r.SQLDigest, r.PlanDigest,
			)
		}
		gh := bindinfo.NewGlobalBindingHandle(e.dom.SysSessionPool())
		if err := gh.LoadFromStorageToCache(true); err != nil {
			panic(err)
		}
		defer func() {
			e.execUTC("DELETE FROM mysql.bind_info WHERE original_sql != %?", bindinfo.BuiltinPseudoSQL4BindLock)
		}()

		oldGetter := bindinfo.GetGlobalBindingHandle
		bindinfo.GetGlobalBindingHandle = func(sessionctx.Context) bindinfo.GlobalBindingHandle { return gh }
		defer func() { bindinfo.GetGlobalBindingHandle = oldGetter }()

		sctx := makeMockSCtx(spec.CurrentDB, spec.EnableFuzzy, spec.UsePlanBaselines)
		sctx.SetValue(bindinfo.SessionBindInfoKeyType, sh)
		stmt, err := parser.New().ParseOneStmt(spec.SQL, "", "")
		if err != nil {
			panic(err)
		}
		b, matched, scope := bindinfo.MatchSQLBinding(sctx, stmt)
		info := &bindinfo.BindingMatchInfo{}
		pcBindSQL, pcIgnore := bindinfo.MatchSQLBindingForPlanCache(sctx, stmt, info)
		return biMatchSQLOut{
			Matched:         matched,
			BindSQL:         b.BindSQL,
			Scope:           scope,
			PCBindSQL:       pcBindSQL,
			PCIgnoreBinding: pcIgnore,
		}, nil

	case "bind_tableinfo":
		shape := arg[string](args, 0)
		_, _, dbID, info, tblID := bindinfoTableInfo(shape)
		return map[string]any{"db_id": dbID, "table_id": tblID, "info": json.RawMessage(info)}, nil

	case "kv_write":
		spec := arg[biKVWriteSpec](args, 0)
		return bindinfoKVWriteExec(spec)

	case "global_cache":
		steps := arg[[]biGlobalCacheStep](args, 0)
		return bindinfoGlobalCacheExec(steps)
	}
	panic(fmt.Sprintf("bindinfo: unknown op %q", op))
}

func bindinfoDumpTable(store kv.Storage, tblID int64) map[string]string {
	out := map[string]string{}
	err := kv.RunInNewTxn(kv.WithInternalSourceType(context.Background(), kv.InternalTxnBindInfo), store, false, func(_ context.Context, txn kv.Transaction) error {
		prefix := tablecodec.EncodeTablePrefix(tblID)
		it, err := txn.Iter(prefix, prefix.PrefixNext())
		if err != nil {
			return err
		}
		defer it.Close()
		for it.Valid() && it.Key().HasPrefix(prefix) {
			out[hexs(it.Key())] = hexs(it.Value())
			if err := it.Next(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	return out
}

func bindinfoKVWriteExec(spec biKVWriteSpec) (biKVWriteOut, error) {
	e := bindinfoEnv()
	schema, table, _, _, tblID := bindinfoTableInfo(spec.Shape)
	fullTbl := schema + "." + table

	// Clean non-builtin rows and rebase row-ID allocator deterministically.
	if schema == "mysql" {
		e.execUTC("DELETE FROM mysql.bind_info WHERE original_sql != %?", bindinfo.BuiltinPseudoSQL4BindLock)
	} else {
		e.execUTC("DELETE FROM " + fullTbl)
	}
	e.rebase(schema, table, bindinfoRowIDBase)

	for _, r := range spec.Init {
		e.execUTC(
			"INSERT INTO "+fullTbl+" VALUES (%?, %?, %?, %?, %?, %?, %?, %?, %?, %?, %?)",
			r.OriginalSQL, r.BindSQL, r.DefaultDB, r.Status, r.CreateTime, r.UpdateTime, r.Charset, r.Collation, r.Source, r.SQLDigest, r.PlanDigest,
		)
	}
	before := bindinfoDumpTable(e.store, tblID)

	// Run the target statement inside a sysSessionPool session (RowCodec v1, UTC) inside BEGIN PESSIMISTIC,
	// inspect txn.GetMemBuffer(), then ROLLBACK.
	res, perr := e.dom.SysSessionPool().Get()
	if perr != nil {
		panic(perr)
	}
	defer e.dom.SysSessionPool().Put(res)
	sctx := res.(sessionctx.Context)
	exec := sctx.GetSQLExecutor()
	ctx := kv.WithInternalSourceType(context.Background(), kv.InternalTxnBindInfo)
	run := func(q string, a ...any) error {
		rs, err := exec.ExecuteInternal(ctx, q, a...)
		if rs != nil {
			_ = rs.Close()
		}
		return err
	}
	if err := run("SET @@session.time_zone = '+00:00'"); err != nil {
		panic(err)
	}
	if err := run("BEGIN PESSIMISTIC"); err != nil {
		panic(err)
	}
	var stmtErr error
	switch spec.Action {
	case "insert":
		r := spec.Row
		stmtErr = run(
			"INSERT INTO "+fullTbl+" VALUES (%?, %?, %?, %?, %?, %?, %?, %?, %?, %?, %?)",
			r.OriginalSQL, r.BindSQL, r.DefaultDB, r.Status, r.CreateTime, r.UpdateTime, r.Charset, r.Collation, r.Source, r.SQLDigest, r.PlanDigest,
		)
	case "update":
		stmtErr = run(
			"UPDATE "+fullTbl+" SET status = %?, update_time = %? WHERE original_sql = %? AND update_time < %?",
			spec.NewStatus, spec.NewUpdateTime, spec.Row.OriginalSQL, spec.NewUpdateTime,
		)
	case "delete":
		stmtErr = run(
			"DELETE FROM "+fullTbl+" WHERE status = 'deleted' AND update_time < %?",
			spec.NewUpdateTime,
		)
	default:
		panic("unknown kv_write action " + spec.Action)
	}
	if stmtErr != nil {
		_ = run("ROLLBACK")
		return biKVWriteOut{Before: before}, stmtErr
	}
	txn, terr := sctx.Txn(false)
	if terr != nil {
		panic(terr)
	}
	mb := txn.GetMemBuffer()
	prefix := tablecodec.EncodeTablePrefix(tblID)
	it, ierr := mb.Iter(prefix, prefix.PrefixNext())
	if ierr != nil {
		panic(ierr)
	}
	var muts []systableMut
	var handles []int64
	for it.Valid() {
		k := it.Key().Clone()
		f, _ := mb.GetFlags(k)
		muts = append(muts, systableMut{K: hexs(k), V: hexs(it.Value()), Flags: flagsStr(f)})
		if tablecodec.IsRecordKey(k) && len(it.Value()) > 0 {
			h, derr := tablecodec.DecodeRowKey(k)
			if derr != nil {
				panic(derr)
			}
			handles = append(handles, h.IntValue())
		}
		if nerr := it.Next(); nerr != nil {
			panic(nerr)
		}
	}
	it.Close()
	if err := run("ROLLBACK"); err != nil {
		panic(err)
	}
	if schema == "mysql" {
		e.execUTC("DELETE FROM mysql.bind_info WHERE original_sql != %?", bindinfo.BuiltinPseudoSQL4BindLock)
	} else {
		e.execUTC("DELETE FROM " + fullTbl)
	}
	return biKVWriteOut{Before: before, Handles: handles, Muts: muts}, nil
}

func bindinfoGlobalCacheExec(steps []biGlobalCacheStep) ([]biGlobalCacheStepOut, error) {
	e := bindinfoEnv()
	origQuota := variable.MemQuotaBindingCache.Load()
	defer func() {
		variable.MemQuotaBindingCache.Store(origQuota)
		e.execUTC("DELETE FROM mysql.bind_info WHERE original_sql != %?", bindinfo.BuiltinPseudoSQL4BindLock)
	}()

	// Ensure clean mysql.bind_info and UTC on sysSessionPool sessions.
	e.execUTC("DELETE FROM mysql.bind_info WHERE original_sql != %?", bindinfo.BuiltinPseudoSQL4BindLock)
	// Seed a test table so getHintsForSQL (not called by LoadFromStorageToCache, which passes nil? Actually
	// LoadFromStorageToCache passes sctx to newBinding -> prepareHints; having test.t1/t2 exist avoids errors!).
	e.execUTC("CREATE TABLE IF NOT EXISTS test.t1 (a INT, b INT, KEY idx_a(a), KEY idx_b(b))")
	e.execUTC("CREATE TABLE IF NOT EXISTS test.t2 (a INT, b INT, KEY idx_a(a))")
	e.execUTC("CREATE DATABASE IF NOT EXISTS db1")
	e.execUTC("CREATE TABLE IF NOT EXISTS db1.t1 (a INT, b INT, KEY idx_a(a))")

	// Set UTC on sysSessionPool session before creating handle.
	res, perr := e.dom.SysSessionPool().Get()
	if perr != nil {
		panic(perr)
	}
	sctx := res.(sessionctx.Context)
	if rs, err := sctx.GetSQLExecutor().ExecuteInternal(kv.WithInternalSourceType(context.Background(), kv.InternalTxnBindInfo), "SET @@session.time_zone = '+00:00'"); err != nil {
		panic(err)
	} else if rs != nil {
		_ = rs.Close()
	}
	e.dom.SysSessionPool().Put(res)

	gh := bindinfo.NewGlobalBindingHandle(e.dom.SysSessionPool())
	out := make([]biGlobalCacheStepOut, 0, len(steps))
	for _, st := range steps {
		switch st.Op {
		case "seed":
			for _, r := range st.Rows {
				e.execUTC(
					"INSERT INTO mysql.bind_info VALUES (%?, %?, %?, %?, %?, %?, %?, %?, %?, %?, %?)",
					r.OriginalSQL, r.BindSQL, r.DefaultDB, r.Status, r.CreateTime, r.UpdateTime, r.Charset, r.Collation, r.Source, r.SQLDigest, r.PlanDigest,
				)
			}
			out = append(out, biGlobalCacheStepOut{})
		case "load":
			err := gh.LoadFromStorageToCache(st.FullLoad)
			var errS string
			if err != nil {
				errS = err.Error()
			}
			out = append(out, biGlobalCacheStepOut{
				Err:      errS,
				Size:     gh.Size(),
				MemUsage: gh.GetMemUsage(),
				MemCap:   gh.GetMemCapacity(),
				All:      toBindRows(gh.GetAllGlobalBindings(), true),
			})
		case "set_cap":
			variable.MemQuotaBindingCache.Store(st.Cap)
			gh.SetBindingCacheCapacity(st.Cap)
			out = append(out, biGlobalCacheStepOut{
				MemCap:   gh.GetMemCapacity(),
				MemUsage: gh.GetMemUsage(),
			})
		case "match":
			msctx := makeMockSCtx(st.DB, st.Fuzzy, true)
			stmt, err := parser.New().ParseOneStmt(st.SQL, "", "")
			if err != nil {
				out = append(out, biGlobalCacheStepOut{Err: err.Error()})
				continue
			}
			_, fuzzyDigest := norm.NormalizeStmtForBinding(stmt, norm.WithFuzz(true))
			b, matched := gh.MatchGlobalBinding(msctx, fuzzyDigest, bindinfo.CollectTableNames(stmt))
			out = append(out, biGlobalCacheStepOut{Matched: matched, BindSQL: b.BindSQL})
		case "clear":
			gh.Clear()
			out = append(out, biGlobalCacheStepOut{Size: gh.Size(), MemUsage: gh.GetMemUsage()})
		case "reset":
			gh.Reset()
			out = append(out, biGlobalCacheStepOut{Size: gh.Size(), MemUsage: gh.GetMemUsage()})
		case "stats":
			m, err := gh.Stats(nil)
			var errS, lastUpd string
			if err != nil {
				errS = err.Error()
			} else if v, ok := m["last_plan_binding_update_time"].(string); ok {
				lastUpd = v
			}
			out = append(out, biGlobalCacheStepOut{
				Err:        errS,
				LastUpdate: lastUpd,
				Scope:      uint32(gh.GetScope("last_plan_binding_update_time")),
			})
		default:
			panic("unknown global_cache step " + st.Op)
		}
	}
	return out, nil
}

func bindinfoGenerate(g *vec.Gen, _ *rand.Rand) {
	bindinfoReset()

	// Ensure test tables exist for session_handle & match_sql (CreateSessionBinding calls getHintsForSQL
	// on non-fuzzy non-param bindings).
	e := bindinfoEnv()
	e.execUTC("CREATE TABLE IF NOT EXISTS test.t1 (a INT, b INT, KEY idx_a(a), KEY idx_b(b))")
	e.execUTC("CREATE TABLE IF NOT EXISTS test.t2 (a INT, b INT, KEY idx_a(a))")
	e.execUTC("CREATE TABLE IF NOT EXISTS test.t3 (a INT, b INT, KEY idx_a(a))")
	e.execUTC("CREATE DATABASE IF NOT EXISTS db1")
	e.execUTC("CREATE TABLE IF NOT EXISTS db1.t1 (a INT, b INT, KEY idx_a(a))")
	e.execUTC("CREATE DATABASE IF NOT EXISTS db2")
	e.execUTC("CREATE TABLE IF NOT EXISTS db2.t1 (a INT, b INT, KEY idx_a(a))")

	// 1. norm + CollectTableNames + isFuzzyBinding (mined from binding_match_test.go TestExtractTableName + systematic).
	for _, sql := range []string{
		// from: pkg/bindinfo/binding_match_test.go TestExtractTableName
		"select /*+ HASH_JOIN(t1, t2) */ * from t1 t1 join t1 t2 on t1.a=t2.a where t1.b is not null;",
		"select * from t",
		"select * from t1, t2, t3;",
		"select * from t1 where t1.a > (select max(a) from t2);",
		"select * from t1 where t1.a > (select max(a) from t2 where t2.a > (select max(a) from t3));",
		"select a,b,c,d,* from t1 where t1.a > (select max(a) from t2 where t2.a > (select max(a) from t3));",
	} {
		g.Add("TestExtractTableName", "norm", sql, "test", false)
		g.Add("TestExtractTableName", "norm", sql, "test", true)
	}
	for _, c := range []struct {
		sql string
		db  string
	}{
		{"SELECT * FROM t1 WHERE a IN (1, 2, 3);", "test"},
		{"SELECT * FROM test.t1 WHERE a = 1 AND b = 'x'", "other"},
		{"SELECT * FROM *.t1 WHERE a IN (1, 2, 3)", "test"},
		{"SELECT * FROM *.t1 JOIN db1.t2 ON t1.a = t2.a", "test"},
		{"SELECT /*+ USE_INDEX(t1, idx_a) */ a, b FROM t1 ORDER BY a LIMIT 5, 10", "SPM"},
		{"EXPLAIN SELECT * FROM t1 WHERE a = 1", "test"},
		{"EXPLAIN FORMAT='verbose' SELECT * FROM t1 WHERE a = 1;", "test"},
		{"SELECT a FROM t1 UNION SELECT a FROM t2", "test"},
		{"SELECT a FROM t1 UNION ALL SELECT a FROM db1.t2 ORDER BY a LIMIT 5", "test"},
		{"EXPLAIN SELECT a FROM t1 UNION SELECT a FROM t2", "test"},
		{"EXPLAIN (SELECT a FROM t1) UNION (SELECT a FROM t2)", "test"},
		{"WITH cte AS (SELECT * FROM t1 WHERE a = 1) SELECT * FROM cte JOIN t2 ON cte.a = t2.a", "test"},
		{"WITH RECURSIVE cte(a) AS (SELECT 1 UNION SELECT a + 1 FROM t1 WHERE a < 5) SELECT * FROM cte", "test"},
		{"SELECT * FROM t1 WHERE a = ? AND b IN (?, ?)", "test"},
		{"SELECT 1", "test"},
		{"SELECT 1", ""},
		{"SHOW TABLES", "test"},
		{"DELETE FROM t1 WHERE a = 1", "test"},
		{"UPDATE t1 SET a = 2 WHERE b = 3", "test"},
		{"INSERT INTO t1 SELECT * FROM t2 WHERE a = 1", "test"},
	} {
		g.Add("sys/norm", "norm", c.sql, c.db, false)
		g.Add("sys/norm", "norm", c.sql, c.db, true)
	}

	// 2. binding_pred (IsBindingEnabled, IsBindingAvailable, Bindings.Copy, HasAvailableBinding).
	for _, statuses := range [][]string{
		{},
		{"enabled"},
		{"using"},
		{"disabled"},
		{"deleted"},
		{"invalid"},
		{"builtin"},
		{"deleted", "invalid"},
		{"deleted", "disabled"},
		{"deleted", "using"},
		{"disabled", "enabled"},
		{"deleted", "invalid", "enabled"},
	} {
		g.Add("sys/binding_pred", "binding_pred", statuses)
	}

	// 3. generate_sql (GenerateBindingSQL, mined from capture_test.go TestIssue25505 + systematic).
	for _, c := range []struct {
		src, sql, hint, db string
		skipParam          bool
	}{
		// from: pkg/bindinfo/capture_test.go TestIssue25505
		{"TestIssue25505", "with cte as (with cte1 as (select /*+use_index(t2 idx_a)*/ * from t2 where a = 1 and b = 1) select * from cte1) select /*+use_index(t1 idx_a)*/ * from cte join t1 on t1.a=cte.a;", "use_index(@`sel_3` `test`.`t2` `idx_a`), use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", true},
		{"TestIssue25505", "WITH RECURSIVE cte(a) AS (SELECT 2 UNION SELECT a+1 FROM t1 use index(idx_ab) WHERE a < 5) SELECT * FROM cte;", "hash_agg(@`sel_1`), use_index(@`sel_3` `test`.`t1` `idx_ab`)", "test", true},
		{"TestIssue25505", "with cte as (select * from t where b=6) select * from t", "use_index(@`sel_1` `test`.`t` )", "test", true},
		{"TestIssue25505", "with cte1 as (select * from t), cte2 as (select 4) select * from t", "use_index(@`sel_1` `test`.`t` )", "test", true},
		{"TestIssue25505", "with recursive cte1(a,b) as (select * from t where b = 1 union select a+1,b+1 from cte1 where a < 2) select * from t", "use_index(@`sel_1` `test`.`t` )", "test", true},
		// Systematic SELECT / hints / params / empty hint / defaultDB / DML
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a = 1", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a = 1", "", "test", true},
		{"sys/generate_sql", "SELECT /*+ hash_join(t1, t2) */ * FROM t1 JOIN t2 ON t1.a = t2.a", "merge_join(@`sel_1` `test`.`t1`, `test`.`t2`)", "test", true},
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a = ?", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a = ?", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", false},
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a = 1 AND b IN (1, ?)", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", false},
		{"sys/generate_sql", "SELECT * FROM db1.t1 WHERE a > 10", "use_index(@`sel_1` `db1`.`t1` `idx_a`)", "", true},
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a IN (SELECT b FROM t2 WHERE a = ?)", "hash_join(@`sel_1` `test`.`t1`)", "test", false},
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a IN (SELECT b FROM t2 WHERE a = ?)", "hash_join(@`sel_1` `test`.`t1`)", "test", true},
		{"sys/generate_sql", "SELECT DISTINCT a FROM t1 ORDER BY a LIMIT 10", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "SELECT a FROM t1 UNION SELECT a FROM t2", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "WITH c AS (SELECT * FROM t1 WHERE a = 1) SELECT /*+ hash_agg() */ COUNT(*) FROM c", "stream_agg(@`sel_1`)", "test", true},
		{"sys/generate_sql", "WITH c AS (SELECT * FROM t1 WHERE a = ?) SELECT * FROM c", "use_index(@`sel_2` `test`.`t1` `idx_a`)", "test", false},
		{"sys/generate_sql", "WITH c AS (SELECT * FROM t1 WHERE a = ?) SELECT * FROM c", "use_index(@`sel_2` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "SELECT /*+ use_index(t1, idx_b) */ * FROM t1 USE INDEX (idx_b) WHERE a = 1", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "EXPLAIN SELECT * FROM t1 WHERE a = 1", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "SELECT * FROM t1 WHERE a = 1", "use_index(@`sel_1` `test`.`t1` `idx_a`)", "SPM", true},
		{"sys/generate_sql", "SELECT a, (SELECT /*+ hash_agg() */ MAX(b) FROM t2) FROM t1", "use_index(@`sel_1` `test`.`t1` )", "test", true},
		{"sys/generate_sql", "SELECT * FROM t1 FOR UPDATE", "use_index(@`sel_1` `test`.`t1` )", "test", true},
		{"sys/generate_sql", "SELECT /*+ set_var(tidb_mem_quota_query=1048576) */ * FROM t1", "use_index(@`sel_1` `test`.`t1` )", "test", true},
		{"sys/generate_sql", "DELETE FROM t1 WHERE a = 1", "use_index(@`del_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "UPDATE t1 SET b = 2 WHERE a = 1", "use_index(@`upd_1` `test`.`t1` `idx_a`)", "test", true},
		{"sys/generate_sql", "INSERT INTO t1 SELECT * FROM t2 WHERE a = 1", "use_index(@`sel_1` `test`.`t2` `idx_a`)", "test", true},
		{"sys/generate_sql", "REPLACE INTO t1 SELECT * FROM t2 WHERE a = 1", "use_index(@`sel_1` `test`.`t2` `idx_a`)", "test", true},
	} {
		g.Add(c.src, "generate_sql", c.sql, c.hint, c.skipParam, c.db)
	}

	// 4. capture_filter (ParseCaptureTableFilter, mined from capture_test.go TestCaptureTableFilterValid + systematic).
	stdPairs := [][2]string{
		{"db", "t"}, {"db", "t1"}, {"db", "t2"}, {"db", "t4"},
		{"d", "t"}, {"d", "tb"}, {"db11", "t11"}, {"db11", "t2"},
		{"db2", "t11"}, {"test", "t"}, {"mysql", "bind_info"},
		{"a.b", "c"}, {"db_1", "t_a"}, {"db_1", "t_z"},
	}
	for _, f := range []string{
		// from: pkg/bindinfo/capture_test.go TestCaptureTableFilterValid
		"*.*",
		"***.***",
		"d*.*",
		"*.t",
		"?.t*",
		"db.t[1-3]",
		"!db.table",
		"@db.table",
		"table",
		"",
		"\t  ",
	} {
		g.Add("TestCaptureTableFilterValid", "capture_filter", f, stdPairs)
	}
	for _, f := range []string{
		"  db.t  ",
		"\t!db.t",
		"\t@db.t",
		"#comment",
		"db.t[!1-3]",
		"db11.t1*",
		"db1*.t1*",
		"*.t1*",
		"/^db[0-9]+$/.t*",
		"db./^t[12]$/",
		"`a.b`.c",
		`"a.b".c`,
		"db_1.t_[a-c]",
		"db.t.extra",
		"db.",
		".t",
		"db.[unclosed",
		"db./[unclosed/",
		"db.\\t",
		"db.t\\*1",
	} {
		g.Add("sys/capture_filter", "capture_filter", f, stdPairs)
	}

	// 5. session_handle scripts (CreateSessionBinding, MatchSessionBinding, DropSessionBinding,
	//    GetAllSessionBindings, Encode/DecodeSessionStates incl. old v8.0.0 format).
	digestOf := func(sql, db string) string {
		stmt, err := parser.New().ParseOneStmt(sql, "", "")
		must(err)
		_, d := norm.NormalizeStmtForBinding(stmt, norm.WithSpecifiedDB(db))
		return d
	}
	origOf := func(sql, db string) string {
		stmt, err := parser.New().ParseOneStmt(sql, "", "")
		must(err)
		o, _ := norm.NormalizeStmtForBinding(stmt, norm.WithSpecifiedDB(db))
		return o
	}
	mkRow := func(origSQL, bindSQL, db, status, source string) *biBindRow {
		o := origOf(origSQL, db)
		d := digestOf(origSQL, db)
		return &biBindRow{
			OriginalSQL: o, BindSQL: bindSQL, DefaultDB: db, Status: status,
			Charset: "utf8mb4", Collation: "utf8mb4_bin", Source: source, SQLDigest: d,
		}
	}

	// Script 1: basic create, match, get_all, encode, drop, match-miss, empty-digest error.
	r1 := mkRow("select * from t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `test`.`t1` WHERE `a` = ?", "test", "enabled", "manual")
	g.Add("sys/session_handle", "session_handle", []biSessionStep{
		{Op: "key_str"},
		{Op: "create", DB: "test", Binding: r1},
		{Op: "get_all"},
		{Op: "match", DB: "test", SQL: "select * from t1 where a = 42"},
		{Op: "match", DB: "other", SQL: "select * from test.t1 where a = 42"},
		{Op: "match", DB: "other", SQL: "select * from t1 where a = 42"},
		{Op: "encode"},
		{Op: "drop", Digests: []string{""}},
		{Op: "drop", Digests: []string{r1.SQLDigest}},
		{Op: "match", DB: "test", SQL: "select * from t1 where a = 42"},
		{Op: "get_all"},
	})

	// Script 2: fuzzy binding priority (mined from fuzzy_binding_test.go TestFuzzyBindingPriority).
	rf2 := mkRow("select * from *.t1, *.t2", "SELECT /*+ hash_join(`t1`, `t2`)*/ * FROM (`*`.`t1`) JOIN `*`.`t2`", "", "enabled", "manual")
	rf1 := mkRow("select * from *.t1, test.t2", "SELECT /*+ merge_join(`t1`, `t2`)*/ * FROM (`*`.`t1`) JOIN `test`.`t2`", "", "enabled", "manual")
	rf0 := mkRow("select * from test.t1, test.t2", "SELECT /*+ inl_join(`t1`, `t2`)*/ * FROM (`test`.`t1`) JOIN `test`.`t2`", "", "enabled", "manual")
	g.Add("TestFuzzyBindingPriority", "session_handle", []biSessionStep{
		{Op: "create", DB: "test", Binding: rf2},
		{Op: "match", DB: "test", Fuzzy: false, SQL: "select * from t1, t2"},
		{Op: "match", DB: "test", Fuzzy: true, SQL: "select * from t1, t2"},
		{Op: "create", DB: "test", Binding: rf1},
		{Op: "match", DB: "test", Fuzzy: true, SQL: "select * from t1, t2"},
		{Op: "match", DB: "db1", Fuzzy: true, SQL: "select * from db1.t1, db1.t2"},
		{Op: "create", DB: "test", Binding: rf0},
		{Op: "match", DB: "test", Fuzzy: true, SQL: "select * from t1, t2"},
		{Op: "match", DB: "test", Fuzzy: false, SQL: "select * from t1, t2"},
	})

	// Script 3: invalid hint escalation & empty hints allowed.
	rNoHint := mkRow("select * from t1", "SELECT * FROM `test`.`t1`", "test", "enabled", "manual")
	rBadHint := mkRow("select * from t1", "SELECT /*+ non_exist_hint() */ * FROM `test`.`t1`", "test", "enabled", "manual")
	g.Add("sys/session_handle", "session_handle", []biSessionStep{
		{Op: "create", DB: "test", Binding: rNoHint},
		{Op: "create", DB: "test", Binding: rBadHint},
		{Op: "get_all"},
	})

	// Script 4: DecodeSessionStates new-style JSON & old pre-v8.0.0 JSON (using Go's uint64 CoreTime encoding)
	// plus negative test with invalid string CreateTime.
	validNewJSON := fmt.Sprintf(`[{"OriginalSQL":%q,"Db":"test","BindSQL":%q,"Status":"enabled","CreateTime":0,"UpdateTime":0,"Source":"manual","Charset":"utf8mb4","Collation":"utf8mb4_bin","SQLDigest":%q,"PlanDigest":""}]`,
		r1.OriginalSQL, r1.BindSQL, r1.SQLDigest)
	validOldJSON := fmt.Sprintf(`[{"OriginalSQL":%q,"Db":"test","Bindings":[{"BindSQL":%q,"Status":"using","CreateTime":0,"UpdateTime":0,"Source":"manual","Charset":"utf8mb4","Collation":"utf8mb4_bin","SQLDigest":%q}]}]`,
		r1.OriginalSQL, r1.BindSQL, r1.SQLDigest)
	badTimeJSON := fmt.Sprintf(`[{"OriginalSQL":%q,"Db":"test","BindSQL":%q,"Status":"enabled","CreateTime":"2025-06-15 12:00:00.000","UpdateTime":"2025-06-15 12:00:00.000","Source":"manual","Charset":"utf8mb4","Collation":"utf8mb4_bin","SQLDigest":%q,"PlanDigest":""}]`,
		r1.OriginalSQL, r1.BindSQL, r1.SQLDigest)
	g.Add("sys/session_handle", "session_handle", []biSessionStep{
		{Op: "decode", DB: "test", JSON: ""},
		{Op: "decode", DB: "test", JSON: "[]"},
		{Op: "decode", DB: "test", JSON: badTimeJSON},
		{Op: "decode", DB: "test", JSON: validNewJSON},
		{Op: "match", DB: "test", SQL: "select * from t1 where a = 7"},
		{Op: "encode"},
	})
	g.Add("sys/session_handle", "session_handle", []biSessionStep{
		{Op: "decode", DB: "test", JSON: validOldJSON},
		{Op: "get_all"},
		{Op: "match", DB: "test", SQL: "select * from t1 where a = 9"},
	})
	// Additional session_handle scripts to comfortably exceed Min: 12.
	for _, tc := range []struct {
		db    string
		fuzzy bool
		orig  string
		bind  string
		query string
	}{
		{"TEST", false, "select * from t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_b`)*/ * FROM `test`.`t1` WHERE `a` = ?", "select * from t1 where a = 2"},
		{"test", true, "select * from *.t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `*`.`t1` WHERE `a` = ?", "select * from db1.t1 where a = 9"},
		{"test", false, "select * from t1 where a in (1, 2)", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `test`.`t1` WHERE `a` IN (?, ?)", "select * from t1 where a in (5, 6, 7)"},
		{"test", false, "select * from t1 join t2 on t1.a = t2.a", "SELECT /*+ hash_join(`t1`, `t2`)*/ * FROM `test`.`t1` JOIN `test`.`t2` ON `t1`.`a` = `t2`.`a`", "select * from t1 join t2 on t1.a = t2.a"},
		{"test", false, "select * from t1 where a = 1", "SELECT /*+ ignore_plan_cache() */ * FROM `test`.`t1` WHERE `a` = ?", "select * from t1 where a = 100"},
		{"db1", false, "select * from t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `db1`.`t1` WHERE `a` = ?", "select * from db1.t1 where a = 2"},
		{"test", true, "select * from *.t1 where a in (1,2,3)", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `*`.`t1` WHERE `a` IN (1, 2, 3)", "select * from db2.t1 where a in (9)"},
	} {
		row := mkRow(tc.orig, tc.bind, tc.db, "enabled", "manual")
		g.Add("sys/session_handle", "session_handle", []biSessionStep{
			{Op: "create", DB: tc.db, Binding: row},
			{Op: "match", DB: tc.db, Fuzzy: tc.fuzzy, SQL: tc.query},
			{Op: "get_all"},
			{Op: "drop", Digests: []string{row.SQLDigest}},
			{Op: "match", DB: tc.db, Fuzzy: tc.fuzzy, SQL: tc.query},
		})
	}

	// 6. match_sql (MatchSQLBinding & MatchSQLBindingForPlanCache).
	sessExact := *mkRow("select * from t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_b`)*/ * FROM `test`.`t1` WHERE `a` = ?", "test", "enabled", "manual")
	sessFuzzy := *mkRow("select * from *.t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_b`)*/ * FROM `*`.`t1` WHERE `a` = ?", "", "enabled", "manual")
	globExact := *mkRow("select * from t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `test`.`t1` WHERE `a` = ?", "test", "enabled", "manual")
	globIgnorePC := *mkRow("select * from t1 where a = 1", "SELECT /*+ ignore_plan_cache() use_index(`t1` `idx_a`)*/ * FROM `test`.`t1` WHERE `a` = ?", "test", "enabled", "manual")
	globDisabled := *mkRow("select * from t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `test`.`t1` WHERE `a` = ?", "test", "disabled", "manual")
	globFuzzy := *mkRow("select * from *.t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `*`.`t1` WHERE `a` = ?", "", "enabled", "manual")
	for _, spec := range []biMatchSQLSpec{
		// UsePlanBaselines = false -> no match
		{UsePlanBaselines: false, CurrentDB: "test", GlobalBindings: []biBindRow{globExact}, SQL: "select * from t1 where a = 5"},
		// Global only
		{UsePlanBaselines: true, CurrentDB: "test", GlobalBindings: []biBindRow{globExact}, SQL: "select * from t1 where a = 5"},
		// Session overrides global (exact vs exact)
		{UsePlanBaselines: true, CurrentDB: "test", SessionBindings: []biBindRow{sessExact}, GlobalBindings: []biBindRow{globExact}, SQL: "select * from t1 where a = 5"},
		// Session fuzzy overrides global exact when fuzzy enabled!
		{UsePlanBaselines: true, EnableFuzzy: true, CurrentDB: "test", SessionBindings: []biBindRow{sessFuzzy}, GlobalBindings: []biBindRow{globExact}, SQL: "select * from t1 where a = 5"},
		// Session fuzzy skipped when fuzzy disabled -> falls back to global exact!
		{UsePlanBaselines: true, EnableFuzzy: false, CurrentDB: "test", SessionBindings: []biBindRow{sessFuzzy}, GlobalBindings: []biBindRow{globExact}, SQL: "select * from t1 where a = 5"},
		// IGNORE_PLAN_CACHE flag
		{UsePlanBaselines: true, CurrentDB: "test", GlobalBindings: []biBindRow{globIgnorePC}, SQL: "select * from t1 where a = 5"},
		// Disabled global binding skipped
		{UsePlanBaselines: true, CurrentDB: "test", GlobalBindings: []biBindRow{globDisabled}, SQL: "select * from t1 where a = 5"},
		// Global fuzzy enabled vs disabled
		{UsePlanBaselines: true, EnableFuzzy: true, CurrentDB: "db1", GlobalBindings: []biBindRow{globFuzzy}, SQL: "select * from db1.t1 where a = 5"},
		{UsePlanBaselines: true, EnableFuzzy: false, CurrentDB: "db1", GlobalBindings: []biBindRow{globFuzzy}, SQL: "select * from db1.t1 where a = 5"},
		// Different DB no match
		{UsePlanBaselines: true, CurrentDB: "db1", GlobalBindings: []biBindRow{globExact}, SQL: "select * from t1 where a = 5"},
		// EXPLAIN SELECT matches underlying binding
		{UsePlanBaselines: true, CurrentDB: "test", GlobalBindings: []biBindRow{globExact}, SQL: "explain select * from t1 where a = 5"},
		// Non-bindable statement
		{UsePlanBaselines: true, CurrentDB: "test", GlobalBindings: []biBindRow{globExact}, SQL: "show tables"},
	} {
		g.Add("sys/match_sql", "match_sql", spec)
	}

	// 7. bind_tableinfo (fresh (700, 68) and upgraded (1024, 1024)).
	g.Add("sys/bind_tableinfo", "bind_tableinfo", "fresh")
	g.Add("sys/bind_tableinfo", "bind_tableinfo", "upgraded")

	// 8. kv_write (byte-for-byte record + sql_index + time_index for both (700, 68) and (1024, 1024)).
	shortRow := biBindRow{
		OriginalSQL: "select * from `test` . `t1` where `a` = ?",
		BindSQL:     "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `test`.`t1` WHERE `a` = 1",
		DefaultDB:   "test",
		Status:      "enabled",
		CreateTime:  "2025-06-15 12:00:00.123",
		UpdateTime:  "2025-06-15 12:00:00.123",
		Charset:     "utf8mb4",
		Collation:   "utf8mb4_bin",
		Source:      "manual",
		SQLDigest:   digestOf("select * from t1 where a = 1", "test"),
		PlanDigest:  "",
	}
	// Long ASCII original_sql (> 700 bytes, < 1024 bytes) & > 1024 bytes, plus > 68-byte default_db,
	// plus multi-byte UTF-8 CJK/emoji straddling 700 and 1024 char boundaries!
	long750 := "select * from `test` . `t1` where `a` = ? and /* " + strings.Repeat("a", 720) + " */ 1 = ?"
	long1100 := "select * from `test` . `t1` where `a` = ? and /* " + strings.Repeat("b", 1080) + " */ 1 = ?"
	longUTF8 := "select * from `test` . `t1` where `a` = ? /* " + strings.Repeat("あ", 710) + " */"
	longDB := strings.Repeat("d", 80)
	trailingSpaceRow := shortRow
	trailingSpaceRow.OriginalSQL = "select * from `test` . `t1`   "
	trailingSpaceRow.DefaultDB = "test  "
	trailingSpaceRow.CreateTime = "2025-01-01 00:00:00.000"
	trailingSpaceRow.UpdateTime = "2025-01-01 00:00:00.999"

	longRow750 := shortRow
	longRow750.OriginalSQL = long750
	longRow750.DefaultDB = longDB
	longRow750.UpdateTime = "2025-06-15 12:00:01.005"

	longRow1100 := shortRow
	longRow1100.OriginalSQL = long1100
	longRow1100.DefaultDB = longDB
	longRow1100.UpdateTime = "2025-06-15 12:00:02.500"

	utf8Row := shortRow
	utf8Row.OriginalSQL = longUTF8
	utf8Row.DefaultDB = strings.Repeat("漢", 70)
	utf8Row.UpdateTime = "2025-06-15 12:00:03.001"

	deletedRow := shortRow
	deletedRow.Status = "deleted"
	deletedRow.CreateTime = "2025-06-15 11:00:00.000"
	deletedRow.UpdateTime = "2025-06-15 11:00:00.000"

	for _, shape := range []string{"fresh", "upgraded"} {
		// INSERT cases
		for _, r := range []biBindRow{shortRow, longRow750, longRow1100, utf8Row, trailingSpaceRow} {
			g.Add("sys/kv_write", "kv_write", biKVWriteSpec{
				Shape: shape, Action: "insert", Row: r,
			})
		}
		// UPDATE (soft-delete changing status & update_time -> drops old time_index, writes new time_index + record)
		g.Add("sys/kv_write", "kv_write", biKVWriteSpec{
			Shape: shape, Action: "update", Init: []biBindRow{shortRow}, Row: shortRow,
			NewStatus: "deleted", NewUpdateTime: "2025-06-15 12:05:00.456",
		})
		// UPDATE (set status disabled)
		g.Add("sys/kv_write", "kv_write", biKVWriteSpec{
			Shape: shape, Action: "update", Init: []biBindRow{shortRow}, Row: shortRow,
			NewStatus: "disabled", NewUpdateTime: "2025-06-15 12:06:00.789",
		})
		// DELETE (GC physical delete removing record + sql_index + time_index)
		g.Add("sys/kv_write", "kv_write", biKVWriteSpec{
			Shape: shape, Action: "delete", Init: []biBindRow{deletedRow, shortRow}, Row: deletedRow,
			NewUpdateTime: "2025-06-15 11:30:00.000",
		})
	}

	// 9. global_cache (LoadFromStorageToCache full & incremental, merge, Binding.isSame,
	//    removeDeletedBindings, Binding.size / Bindings.size / calcBindCacheKVMem, LRU eviction, Stats).
	gRowA1 := shortRow
	gRowA1.CreateTime = "2025-06-15 12:00:00.000"
	gRowA1.UpdateTime = "2025-06-15 12:00:00.000"
	gRowA1.Status = "using" // normalized to "enabled" by newBinding
	gRowA2 := gRowA1
	gRowA2.Status = "disabled"
	gRowA2.UpdateTime = "2025-06-15 12:01:00.000"
	gRowADel := gRowA1
	gRowADel.Status = "deleted"
	gRowADel.UpdateTime = "2025-06-15 12:02:00.000"

	gRowB := *mkRow("select * from t2 where a = 1", "SELECT /*+ use_index(`t2` `idx_a`)*/ * FROM `test`.`t2` WHERE `a` = ?", "test", "enabled", "manual")
	gRowB.CreateTime = "2025-06-15 12:00:10.000"
	gRowB.UpdateTime = "2025-06-15 12:00:10.000"

	gRowC := *mkRow("select * from db1.t1 where a = 1", "SELECT /*+ use_index(`t1` `idx_a`)*/ * FROM `db1`.`t1` WHERE `a` = ?", "db1", "enabled", "manual")
	gRowC.CreateTime = "2025-06-15 12:00:20.000"
	gRowC.UpdateTime = "2025-06-15 12:00:20.000"

	// Case 1: full load + using->enabled + incremental merge + incremental delete + stats + clear + reset
	g.Add("sys/global_cache", "global_cache", []biGlobalCacheStep{
		{Op: "stats"},
		{Op: "seed", Rows: []biBindRow{gRowA1, gRowB}},
		{Op: "load", FullLoad: true},
		{Op: "stats"},
		{Op: "match", DB: "test", SQL: "select * from t1 where a = 9"},
		{Op: "seed", Rows: []biBindRow{gRowA2}},
		{Op: "load", FullLoad: false},
		{Op: "match", DB: "test", SQL: "select * from t1 where a = 9"},
		{Op: "seed", Rows: []biBindRow{gRowADel}},
		{Op: "load", FullLoad: false},
		{Op: "stats"},
		{Op: "clear"},
		{Op: "reset"},
	})
	// Case 2: LRU capacity eviction & oversized entry (mined from binding_cache_test.go TestBindCache).
	g.Add("TestBindCache", "global_cache", []biGlobalCacheStep{
		{Op: "set_cap", Cap: 400},
		{Op: "seed", Rows: []biBindRow{gRowA1, gRowB, gRowC}},
		{Op: "load", FullLoad: true},
		{Op: "set_cap", Cap: 50},
		{Op: "load", FullLoad: true},
	})
	// Additional global_cache scripts to exceed Min: 10.
	gRowOlderSame := gRowA1
	gRowOlderSame.Status = "enabled"
	gRowOlderSame.UpdateTime = "2025-06-15 11:59:00.000"
	gRowNewerSame := gRowA1
	gRowNewerSame.Status = "enabled"
	gRowNewerSame.UpdateTime = "2025-06-15 12:05:00.000"

	for _, steps := range [][]biGlobalCacheStep{
		// Same ID, older vs newer update_time -> newer wins via merge + isSame
		{{Op: "seed", Rows: []biBindRow{gRowNewerSame, gRowOlderSame}}, {Op: "load", FullLoad: true}},
		// Deleted row only -> cache remains empty
		{{Op: "seed", Rows: []biBindRow{gRowADel}}, {Op: "load", FullLoad: true}},
		// Fuzzy global binding match
		{{Op: "seed", Rows: []biBindRow{func() biBindRow { r := globFuzzy; r.CreateTime = "2025-06-15 12:00:00.000"; r.UpdateTime = r.CreateTime; return r }()}}, {Op: "load", FullLoad: true}, {Op: "match", DB: "db1", Fuzzy: true, SQL: "select * from t1 where a = 1"}, {Op: "match", DB: "db1", Fuzzy: false, SQL: "select * from t1 where a = 1"}},
		// Uppercase default_db lowercased by newBinding
		{{Op: "seed", Rows: []biBindRow{func() biBindRow { r := gRowC; r.DefaultDB = "DB1"; return r }()}}, {Op: "load", FullLoad: true}, {Op: "match", DB: "db1", SQL: "select * from t1 where a = 7"}},
		// Incremental copy cache preserves existing entry when new row added
		{{Op: "seed", Rows: []biBindRow{gRowB}}, {Op: "load", FullLoad: true}, {Op: "seed", Rows: []biBindRow{gRowC}}, {Op: "load", FullLoad: false}, {Op: "stats"}},
		// Multiple distinct bindings, exact memory sum
		{{Op: "seed", Rows: []biBindRow{gRowA1, gRowB, gRowC}}, {Op: "load", FullLoad: true}, {Op: "stats"}},
		// Capacity raise does not evict existing entries
		{{Op: "seed", Rows: []biBindRow{gRowB}}, {Op: "load", FullLoad: true}, {Op: "set_cap", Cap: 100000}},
		// Empty table full load -> size 0, mem_usage 0
		{{Op: "load", FullLoad: true}, {Op: "stats"}},
	} {
		g.Add("sys/global_cache", "global_cache", steps)
	}
}

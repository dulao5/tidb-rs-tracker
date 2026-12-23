package domains

// Domain "basicexec": the basic executors of pkg/executor/select.go (block D12.2, tidb-rs
// VS1-35): the limit executor, the selection executor and the table dual executor, built
// by the executor builder from physical plans and run Open-Next-Close as Go's
// executor_required_rows_test.go runs them.
//
// The child of the limit and the selection is a data source that returns, on each Next,
// min(required rows of the chunk, rows left) rows (Go's requiredRowsDataSource). It is the
// table dual executor the builder built for the plan's child, with Open, Next and Close
// replaced (the executor interface is internal to pkg/executor, so the data source embeds
// an executor of the package; only the replaced methods run).
//
// Ops:
//   - limit: args [cfg], cfg = {max, total, offset, count, cols, required}. The source has
//     two BIGINT columns, a = i and b = -i for row i; the limit's schema is the source
//     columns `cols` (a subset: the limit's inline projection when it is not all of them).
//     Each Next of the limit runs on a chunk whose required rows are required[k]
//     (chunk.SetRequiredRows(required[k], max)).
//   - selection: args [cfg], cfg = {max, total, vals, filters, required}. The source has
//     two BIGINT columns, a = i and b = vals[i % len(vals)] (null for a JSON null); the
//     filters compare b with a constant ({fn, val}, fn one of eq ne lt le gt ge nulleq
//     isnull) and are ANDed (the plan's Conditions).
//   - adjust_required_rows: args [begin, end, cursor, required, max]: a limit with
//     Offset = begin and Count = end - begin (so end = Offset + Count, wrapping), its
//     cursor set to `cursor`, adjusts a chunk whose required rows are `required`; out is
//     the chunk's required rows after LimitExec.adjustRequiredRows.
//   - table_dual: args [row_count, ncols, max, nexts]: the table dual executor of a plan
//     with that row count and ncols BIGINT columns, opened and run `nexts` times; a row
//     count other than 0 and 1 is the builder's error.
//   - max_one_row: args [cfg], cfg = {batches, ncols, max, nexts, reopens}: MaxOneRowExec
//     over a child returning `batches` (each batch a slice of rows of `ncols` nullable BIGINTs),
//     run for `reopens` Open -> `nexts` Next -> Close cycles. Out is per-cycle per-Next rows
//     (or ErrSubqueryMoreThan1Row).
//
// `max` is the session's MaxChunkSize (InitChunkSize stays at its default, 32): the
// executors read it when they are built. Out of limit / selection: `next` is, for each
// Next, the values of the first output column (null for NULL), and `ds` the number of
// rows the source returned on each of its Next calls (Go's expectedRowsDS).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"sort"
	"strings"
	"unsafe"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/errors"
	"github.com/pingcap/tidb/pkg/domain"
	"github.com/pingcap/tidb/pkg/executor"
	"github.com/pingcap/tidb/pkg/expression"
	"github.com/pingcap/tidb/pkg/infoschema"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/format"
	"github.com/pingcap/tidb/pkg/parser/mysql"
	plannercore "github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/property"
	"github.com/pingcap/tidb/pkg/sessionctx"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/types"
	"github.com/pingcap/tidb/pkg/util/chunk"
	"github.com/pingcap/tidb/pkg/util/dbterror/plannererrors"
	"github.com/pingcap/tidb/pkg/util/disk"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
	"github.com/pingcap/tidb/pkg/util/memory"
	"github.com/pingcap/tidb/pkg/util/mock"

	_ "unsafe" // go:linkname
)

const basicexecSeed = 20261124

func init() {
	vec.Register(&vec.Domain{
		Name:     "basicexec",
		Seed:     basicexecSeed,
		Coverage: basicexecCoverage,
		Blocks:   []string{"D12.2"},
		Files:    []string{"pkg/executor/set.go"},
		Exempt:   basicexecExempt(),
		Gzip:     true,
		Generate: basicexecGenerate,
		Exec:     basicexecExec,
	})
}

var basicexecCoverage = map[string]vec.Coverage{
	"limit": {Min: 300, GoFuncs: []string{"executorBuilder.buildLimit", "LimitExec.Open", "LimitExec.Next",
		"LimitExec.Close"}},
	"selection": {Min: 300, GoFuncs: []string{"executorBuilder.buildSelection", "newSelectionExecutorContext",
		"SelectionExec.Open", "SelectionExec.open", "SelectionExec.Next", "SelectionExec.Close"}},
	"adjust_required_rows": {Min: 300, GoFuncs: []string{"LimitExec.adjustRequiredRows"}},
	"table_dual":           {Min: 10, GoFuncs: []string{"executorBuilder.buildTableDual", "TableDualExec.Open", "TableDualExec.Next"}},
	"max_one_row":          {Min: 20, GoFuncs: []string{"MaxOneRowExec.Open", "MaxOneRowExec.Next"}},
	"set_user_var":         {Min: 15, GoFuncs: []string{"pkg/executor/set.go:SetExecutor.Next"}},
	// D12.12 SET1: session system-variable SET and SET NAMES / CHARSET.
	"set_sys_var": {Min: 30, GoFuncs: []string{"pkg/executor/set.go:SetExecutor.Next",
		"pkg/executor/set.go:SetExecutor.setSysVariable", "pkg/executor/set.go:SetExecutor.setCharset",
		"pkg/executor/set.go:SetExecutor.getVarValue"}},
	// Covers PREPARE2 (D02.1 PrepareStmt/DeallocateStmt.Restore, D09.16 PlanBuilder.{buildPrepare,buildExecute},
	// D10.1 isGetVarBinaryLiteral, D12.12 executorBuilder.{buildPrepare,buildDeallocate}/DeallocateExec.Next,
	// D13.1 SetParameterValuesIntoSCtx/parseParamTypes/GeneratePlanCacheStmtWithAST).
	"prepare_exec": {Min: 15},
}

// basicexecExempt: the functions of tidb-rs VS1-35 no op covers.
func basicexecExempt() map[string]string {
	proj := "concurrency and panic recovery, no input/output table: Go's projection tests are ported as " +
		"tidb-rs unit tests (basic-exec spec §6)"
	out := map[string]string{}
	for _, f := range []string{
		"executorBuilder.buildProjection", "ProjectionExec.Close", "ProjectionExec.Next", "ProjectionExec.Open",
		"ProjectionExec.drainInputCh", "ProjectionExec.drainOutputCh", "ProjectionExec.isUnparallelExec",
		"ProjectionExec.open", "ProjectionExec.parallelExecute", "ProjectionExec.prepare",
		"ProjectionExec.unParallelExecute", "newProjectionExecutorContext", "projectionInputFetcher.run",
		"projectionWorker.run", "readProjection", "recoveryProjection",
	} {
		out[f] = proj
	}
	out["SelectionExec.unBatchedNext"] = "runs only for filters that are not vectorizable (e.g. a user variable " +
		"assignment): a tidb-rs unit test (basic-exec spec §6)"
	out["checkMaxExecutionTimeExceeded"] = "depends on the wall clock: a tidb-rs unit test (basic-exec spec §6)"
	out["globalPanicOnExceed.Action"] = "the server memory limit action (installed by select.go:init): " +
		"a tidb-rs unit test (basic-exec spec §6)"
	out["globalPanicOnExceed.GetPriority"] = "a constant: a tidb-rs unit test (basic-exec spec §6)"
	out["setOptionForTopSQL"] = "ported (tidb-rs crates/executor/src/select.rs:1146, crates/store/src/driver/txn/snapshot.rs:300, crates/store/src/copr/coprocessor.rs:1205; tidb-rs#1349, #1408, #1410, client-rust#144): sets Top SQL ResourceGroupTagger and KvExecCounter RPCInterceptor on kv snapshot/coprocessor, nothing an executor returns"
	const snapshotWhy = "ported (SR6, crates/executor/src/set.rs): requires Domain snapshot InfoSchema and GC safepoint query; covered by tidb-executor unit tests (set.rs::d054_tests), tidb-session tests, and live Go v8.5.8 E2E"
	for _, f := range []string{
		"pkg/executor/set.go:SetExecutor.loadSnapshotInfoSchemaIfNeeded",
		"pkg/executor/set.go:loadSnapshotInfoSchemaIfNeeded",
	} {
		out[f] = snapshotWhy
	}
	return out
}

// beAdjust is LimitExec.adjustRequiredRows (unexported).
//
//go:linkname beAdjust github.com/pingcap/tidb/pkg/executor.(*LimitExec).adjustRequiredRows
func beAdjust(e *executor.LimitExec, chk *chunk.Chunk) *chunk.Chunk

//go:linkname beParseParamTypes github.com/pingcap/tidb/pkg/planner/core.parseParamTypes
func beParseParamTypes(sctx sessionctx.Context, params []expression.Expression) []*types.FieldType

// beCtx is Go's defaultCtx of executor_required_rows_test.go with MaxChunkSize = max.
func beCtx(max int) *mock.Context {
	ctx := mock.NewContext()
	vars := ctx.GetSessionVars()
	vars.InitChunkSize = variable.DefInitChunkSize
	vars.MaxChunkSize = max
	vars.StmtCtx.MemTracker = memory.NewTracker(-1, vars.MemQuotaQuery)
	vars.StmtCtx.DiskTracker = disk.NewTracker(-1, -1)
	vars.SnapshotTS = uint64(1)
	ctx.BindDomain(domain.NewMockDomain())
	return ctx
}

// beSchema: n BIGINT columns (UniqueID i+1, Index i).
func beSchema(n int) *expression.Schema {
	cols := make([]*expression.Column, n)
	for i := range cols {
		cols[i] = &expression.Column{UniqueID: int64(i + 1), Index: i, RetType: types.NewFieldType(mysql.TypeLonglong)}
	}
	return expression.NewSchema(cols...)
}

var beStats = &property.StatsInfo{RowCount: 1}

func beDual(ctx *mock.Context, schema *expression.Schema, rowCount int) *plannercore.PhysicalTableDual {
	d := plannercore.PhysicalTableDual{RowCount: rowCount}.Init(ctx.GetPlanCtx(), beStats, 0)
	d.SetSchema(schema)
	return d
}

// beBuilderErr reads executorBuilder.err (unexported).
func beBuilderErr(b *executor.MockExecutorBuilder) error {
	f := reflect.ValueOf(b).Elem().Field(0).Elem().FieldByName("err")
	v := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
	if v.IsNil() {
		return nil
	}
	return v.Interface().(error)
}

// beSource is Go's requiredRowsDataSource: a table dual executor whose Open, Next and
// Close are replaced.
type beSource struct {
	*executor.TableDualExec
	total, count int
	val          func(i, col int) *int64
	returned     []int
}

func (s *beSource) Open(context.Context) error { return nil }
func (s *beSource) Close() error               { return nil }

func (s *beSource) Next(_ context.Context, req *chunk.Chunk) error {
	req.Reset()
	n := 0
	if s.count <= s.total {
		n = min(req.RequiredRows(), s.total-s.count)
		for i := 0; i < n; i++ {
			for c := 0; c < req.NumCols(); c++ {
				if v := s.val(s.count+i, c); v != nil {
					req.AppendInt64(c, *v)
				} else {
					req.AppendNull(c)
				}
			}
		}
		s.count += n
	}
	s.returned = append(s.returned, n)
	return nil
}

// beRun replaces the child of e by a source and runs e: Open, a Next for each required
// rows, Close.
func beRun(e interface {
	Open(context.Context) error
	Next(context.Context, *chunk.Chunk) error
	Close() error
	NewChunk() *chunk.Chunk
}, src *beSource, required []int, max int) (any, error) {
	ctx := context.Background()
	if err := e.Open(ctx); err != nil {
		return nil, err
	}
	chk := e.NewChunk()
	next := [][]*int64{}
	for _, r := range required {
		chk.SetRequiredRows(r, max)
		if err := e.Next(ctx, chk); err != nil {
			return nil, err
		}
		vals := make([]*int64, chk.NumRows())
		for i := range vals {
			row := chk.GetRow(i)
			if !row.IsNull(0) {
				v := row.GetInt64(0)
				vals[i] = &v
			}
		}
		next = append(next, vals)
	}
	if err := e.Close(); err != nil {
		return nil, err
	}
	return struct {
		Next [][]*int64 `json:"next"`
		DS   []int      `json:"ds"`
	}{next, src.returned}, nil
}

type beLimitCfg struct {
	Max      int    `json:"max"`
	Total    int    `json:"total"`
	Offset   uint64 `json:"offset"`
	Count    uint64 `json:"count"`
	Cols     []int  `json:"cols"`
	Required []int  `json:"required"`
}

type beFilter struct {
	Fn  string `json:"fn"`
	Val int64  `json:"val"`
}

type beSelCfg struct {
	Max      int        `json:"max"`
	Total    int        `json:"total"`
	Vals     []*int64   `json:"vals"`
	Filters  []beFilter `json:"filters"`
	Required []int      `json:"required"`
}

type beMaxOneRowCfg struct {
	Batches [][][]*int64 `json:"batches"`
	NCols   int          `json:"ncols"`
	Max     int          `json:"max"`
	Nexts   int          `json:"nexts"`
	Reopens int          `json:"reopens"`
}

type beSetUserVarCfg struct {
	SQLs  []string `json:"sqls"`
	Probe []string `json:"probe"`
}

// beSetSysVarCfg: the SET statements run in order on one session, then the session values of
// the probed system variables (GetSessionOrGlobalSystemVar).
type beSetSysVarCfg struct {
	SQLs  []string `json:"sqls"`
	Probe []string `json:"probe"`
}

// beRunSet plans and runs one SET statement as set_user_var does (Open, Next twice, Close);
// "" when it succeeds, else the error text.
func beRunSet(ctx *mock.Context, is infoschema.InfoSchema, p *parser.Parser, sql string) string {
	vars := ctx.GetSessionVars()
	bg := context.Background()
	stmt, err := p.ParseOneStmt(sql, "", "")
	if err != nil {
		return err.Error()
	}
	nodeW := resolve.NewNodeW(stmt)
	hp := utilhint.NewQBHintHandler(vars.StmtCtx)
	nodeW.Node.Accept(hp)
	pb, _ := plannercore.NewPlanBuilder().Init(ctx.GetPlanCtx(), is, hp)
	plan, err := pb.Build(bg, nodeW)
	if err != nil {
		return err.Error()
	}
	b := executor.NewMockExecutorBuilderForTest(ctx, is, nil)
	e := b.Build(plan)
	if e == nil {
		return beBuilderErr(b).Error()
	}
	if err := e.Open(bg); err != nil {
		return err.Error()
	}
	chk := e.NewChunk()
	for i := 0; i < 2; i++ {
		if err := e.Next(bg, chk); err != nil {
			_ = e.Close()
			return err.Error()
		}
	}
	if err := e.Close(); err != nil {
		return err.Error()
	}
	return ""
}

// beBatchSource emits a fixed sequence of batches of nullable BIGINT rows and resets on Open.
type beBatchSource struct {
	*executor.TableDualExec
	batches [][][]*int64
	idx     int
}

func (s *beBatchSource) Open(context.Context) error {
	s.idx = 0
	return nil
}

func (s *beBatchSource) Close() error { return nil }

func (s *beBatchSource) Next(_ context.Context, req *chunk.Chunk) error {
	req.Reset()
	if s.idx >= len(s.batches) {
		return nil
	}
	batch := s.batches[s.idx]
	s.idx++
	for _, row := range batch {
		for c := 0; c < req.NumCols(); c++ {
			if c < len(row) && row[c] != nil {
				req.AppendInt64(c, *row[c])
			} else {
				req.AppendNull(c)
			}
		}
	}
	return nil
}

var beFuncs = map[string]string{"eq": ast.EQ, "ne": ast.NE, "lt": ast.LT, "le": ast.LE, "gt": ast.GT,
	"ge": ast.GE, "nulleq": ast.NullEQ, "isnull": ast.IsNull}

func basicexecExec(op string, args []json.RawMessage) (any, error) {
	switch op {
	case "limit":
		var cfg beLimitCfg
		mustUnmarshal(args[0], &cfg)
		ctx := beCtx(cfg.Max)
		child := beSchema(2)
		cols := make([]*expression.Column, len(cfg.Cols))
		for i, c := range cfg.Cols {
			cols[i] = child.Columns[c]
		}
		p := plannercore.PhysicalLimit{Offset: cfg.Offset, Count: cfg.Count}.Init(ctx.GetPlanCtx(), beStats, 0)
		p.SetChildren(beDual(ctx, child, 0))
		p.SetSchema(expression.NewSchema(cols...))
		b := executor.NewMockExecutorBuilderForTest(ctx, nil, nil)
		e := b.Build(p)
		if e == nil {
			return nil, beBuilderErr(b)
		}
		kids := e.AllChildren()
		src := &beSource{returned: []int{}, TableDualExec: kids[0].(*executor.TableDualExec), total: cfg.Total,
			val: func(i, c int) *int64 {
				v := int64(i)
				if c == 1 {
					v = -v
				}
				return &v
			}}
		kids[0] = src
		e.SetAllChildren(kids)
		return beRun(e, src, cfg.Required, cfg.Max)
	case "selection":
		var cfg beSelCfg
		mustUnmarshal(args[0], &cfg)
		ctx := beCtx(cfg.Max)
		child := beSchema(2)
		var conds []expression.Expression
		for _, f := range cfg.Filters {
			fn, ok := beFuncs[f.Fn]
			if !ok {
				return nil, errors.Errorf("unknown filter %s", f.Fn)
			}
			var cond expression.Expression
			var err error
			if fn == ast.IsNull {
				cond, err = expression.NewFunction(ctx.GetExprCtx(), fn, types.NewFieldType(mysql.TypeLonglong),
					child.Columns[1])
			} else {
				cond, err = expression.NewFunction(ctx.GetExprCtx(), fn, types.NewFieldType(mysql.TypeLonglong),
					child.Columns[1], &expression.Constant{Value: types.NewIntDatum(f.Val),
						RetType: types.NewFieldType(mysql.TypeLonglong)})
			}
			if err != nil {
				return nil, err
			}
			conds = append(conds, cond)
		}
		p := plannercore.PhysicalSelection{Conditions: conds}.Init(ctx.GetPlanCtx(), beStats, 0)
		p.SetChildren(beDual(ctx, child, 0))
		b := executor.NewMockExecutorBuilderForTest(ctx, nil, nil)
		e := b.Build(p)
		if e == nil {
			return nil, beBuilderErr(b)
		}
		kids := e.AllChildren()
		src := &beSource{returned: []int{}, TableDualExec: kids[0].(*executor.TableDualExec), total: cfg.Total,
			val: func(i, c int) *int64 {
				if c == 0 {
					v := int64(i)
					return &v
				}
				return cfg.Vals[i%len(cfg.Vals)]
			}}
		kids[0] = src
		e.SetAllChildren(kids)
		// The selection's schema is its child's (Go's PhysicalSelection.Schema).
		return beRun(e, src, cfg.Required, cfg.Max)
	case "adjust_required_rows":
		var begin, end, cursor uint64
		var required, max int
		mustUnmarshal(args[0], &begin)
		mustUnmarshal(args[1], &end)
		mustUnmarshal(args[2], &cursor)
		mustUnmarshal(args[3], &required)
		mustUnmarshal(args[4], &max)
		ctx := beCtx(max)
		child := beSchema(1)
		p := plannercore.PhysicalLimit{Offset: begin, Count: end - begin}.Init(ctx.GetPlanCtx(), beStats, 0)
		p.SetChildren(beDual(ctx, child, 0))
		p.SetSchema(child)
		b := executor.NewMockExecutorBuilderForTest(ctx, nil, nil)
		e := b.Build(p)
		if e == nil {
			return nil, beBuilderErr(b)
		}
		l := e.(*executor.LimitExec)
		f := reflect.ValueOf(l).Elem().FieldByName("cursor")
		reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().SetUint(cursor)
		chk := l.NewChunk()
		chk.SetRequiredRows(required, max)
		return beAdjust(l, chk).RequiredRows(), nil
	case "table_dual":
		var rowCount, ncols, max, nexts int
		mustUnmarshal(args[0], &rowCount)
		mustUnmarshal(args[1], &ncols)
		mustUnmarshal(args[2], &max)
		mustUnmarshal(args[3], &nexts)
		ctx := beCtx(max)
		b := executor.NewMockExecutorBuilderForTest(ctx, nil, nil)
		e := b.Build(beDual(ctx, beSchema(ncols), rowCount))
		if e == nil {
			return nil, beBuilderErr(b)
		}
		bg := context.Background()
		if err := e.Open(bg); err != nil {
			return nil, err
		}
		chk := e.NewChunk()
		type res struct {
			Rows  int  `json:"rows"`
			Cols  int  `json:"cols"`
			Nulls bool `json:"nulls"`
		}
		out := []res{}
		for k := 0; k < nexts; k++ {
			if err := e.Next(bg, chk); err != nil {
				return nil, err
			}
			nulls := true
			for i := 0; i < chk.NumRows(); i++ {
				for c := 0; c < chk.NumCols(); c++ {
					nulls = nulls && chk.GetRow(i).IsNull(c)
				}
			}
			out = append(out, res{chk.NumRows(), chk.NumCols(), nulls})
		}
		if err := e.Close(); err != nil {
			return nil, err
		}
		return out, nil
	case "max_one_row":
		var cfg beMaxOneRowCfg
		mustUnmarshal(args[0], &cfg)
		ctx := beCtx(cfg.Max)
		sch := beSchema(cfg.NCols)
		p := plannercore.PhysicalMaxOneRow{}.Init(ctx.GetPlanCtx(), beStats, 0)
		p.SetChildren(beDual(ctx, sch, 0))
		b := executor.NewMockExecutorBuilderForTest(ctx, nil, nil)
		e := b.Build(p)
		if e == nil {
			return nil, beBuilderErr(b)
		}
		kids := e.AllChildren()
		src := &beBatchSource{TableDualExec: kids[0].(*executor.TableDualExec), batches: cfg.Batches}
		kids[0] = src
		e.SetAllChildren(kids)
		bg := context.Background()
		reopens := cfg.Reopens
		if reopens <= 0 {
			reopens = 1
		}
		cycles := make([][][][]*int64, 0, reopens)
		for run := 0; run < reopens; run++ {
			if err := e.Open(bg); err != nil {
				return nil, err
			}
			chk := e.NewChunk()
			nexts := make([][][]*int64, 0, cfg.Nexts)
			for k := 0; k < cfg.Nexts; k++ {
				if err := e.Next(bg, chk); err != nil {
					_ = e.Close()
					return nil, err
				}
				rows := make([][]*int64, chk.NumRows())
				for i := 0; i < chk.NumRows(); i++ {
					r := chk.GetRow(i)
					vals := make([]*int64, chk.NumCols())
					for c := 0; c < chk.NumCols(); c++ {
						if !r.IsNull(c) {
							v := r.GetInt64(c)
							vals[c] = &v
						}
					}
					rows[i] = vals
				}
				nexts = append(nexts, rows)
			}
			if err := e.Close(); err != nil {
				return nil, err
			}
			cycles = append(cycles, nexts)
		}
		return cycles, nil
	case "set_user_var":
		var cfg beSetUserVarCfg
		mustUnmarshal(args[0], &cfg)
		ctx := beCtx(variable.DefMaxChunkSize)
		vars := ctx.GetSessionVars()
		_ = vars.SetSystemVar(variable.CharacterSetConnection, "utf8mb4")
		_ = vars.SetSystemVar(variable.CollationConnection, "utf8mb4_bin")
		vars.SQLMode = 0
		is := infoschema.MockInfoSchema(nil)
		p := parser.New()
		bg := context.Background()
		errs := make([]string, 0, len(cfg.SQLs))
		for _, sql := range cfg.SQLs {
			stmt, err := p.ParseOneStmt(sql, "", "")
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			nodeW := resolve.NewNodeW(stmt)
			hp := utilhint.NewQBHintHandler(vars.StmtCtx)
			nodeW.Node.Accept(hp)
			pb, _ := plannercore.NewPlanBuilder().Init(ctx.GetPlanCtx(), is, hp)
			plan, err := pb.Build(bg, nodeW)
			if err != nil {
				errs = append(errs, err.Error())
				continue
			}
			b := executor.NewMockExecutorBuilderForTest(ctx, is, nil)
			e := b.Build(plan)
			if e == nil {
				errs = append(errs, beBuilderErr(b).Error())
				continue
			}
			if err := e.Open(bg); err != nil {
				errs = append(errs, err.Error())
				continue
			}
			chk := e.NewChunk()
			if err := e.Next(bg, chk); err != nil {
				_ = e.Close()
				errs = append(errs, err.Error())
				continue
			}
			// Second Next must be a no-op (SetExecutor.done == true).
			if err := e.Next(bg, chk); err != nil {
				_ = e.Close()
				errs = append(errs, err.Error())
				continue
			}
			if err := e.Close(); err != nil {
				errs = append(errs, err.Error())
				continue
			}
			errs = append(errs, "")
		}
		probe := append([]string(nil), cfg.Probe...)
		sort.Strings(probe)
		vals := make([]any, 0, len(probe))
		for _, k := range probe {
			lk := strings.ToLower(k)
			d, ok := vars.UserVars.GetUserVarVal(lk)
			if !ok {
				vals = append(vals, []any{k, nil, nil})
				continue
			}
			ft, hasFt := vars.UserVars.GetUserVarType(lk)
			var ftOut any
			if hasFt && ft != nil {
				ftOut = sfFtIn(ft)
			}
			vals = append(vals, []any{k, d2DatumInOf(d), ftOut})
		}
		return map[string]any{"errs": errs, "vars": vals}, nil
	case "set_sys_var":
		var cfg beSetSysVarCfg
		mustUnmarshal(args[0], &cfg)
		ctx := beCtx(variable.DefMaxChunkSize)
		vars := ctx.GetSessionVars()
		is := infoschema.MockInfoSchema(nil)
		p := parser.New()
		errs := make([]string, 0, len(cfg.SQLs))
		for _, sql := range cfg.SQLs {
			errs = append(errs, beRunSet(ctx, is, p, sql))
		}
		warns := make([]any, 0)
		for _, w := range vars.StmtCtx.GetWarnings() {
			warns = append(warns, []any{w.Level, w.Err.Error()})
		}
		vals := make([]any, 0, len(cfg.Probe))
		for _, name := range cfg.Probe {
			v, err := vars.GetSessionOrGlobalSystemVar(context.Background(), name)
			if err != nil {
				vals = append(vals, []any{name, nil, err.Error()})
				continue
			}
			vals = append(vals, []any{name, v, nil})
		}
		return map[string]any{"errs": errs, "warns": warns, "vars": vals}, nil
	case "prepare_exec":
		type bePrepareCfg struct {
			SQLs         []string `json:"sqls"`
			MaxStmts     int64    `json:"max_stmts,omitempty"`
			CheckRestore bool     `json:"check_restore,omitempty"`
			ProbeVars    []string `json:"probe_vars,omitempty"`
		}
		var cfg bePrepareCfg
		mustUnmarshal(args[0], &cfg)
		ctx := beCtx(variable.DefMaxChunkSize)
		vars := ctx.GetSessionVars()
		_ = vars.SetSystemVar(variable.CharacterSetConnection, "utf8mb4")
		_ = vars.SetSystemVar(variable.CollationConnection, "utf8mb4_bin")
		vars.SQLMode = 0
		is := infoschema.MockInfoSchema(nil)
		p := parser.New()
		bg := context.Background()

		if cfg.MaxStmts > 0 {
			oldMax := variable.MaxPreparedStmtCountValue.Load()
			variable.MaxPreparedStmtCountValue.Store(cfg.MaxStmts)
			defer variable.MaxPreparedStmtCountValue.Store(oldMax)
		}
		defer func() {
			ids := make([]uint32, 0, len(vars.PreparedStmts))
			for id := range vars.PreparedStmts {
				ids = append(ids, id)
			}
			for _, id := range ids {
				vars.RemovePreparedStmt(id)
			}
		}()

		errs := make([]string, 0, len(cfg.SQLs))
		restored := make([]string, 0)
		execParams := make([]any, 0, len(cfg.SQLs))
		for _, sql := range cfg.SQLs {
			stmt, err := p.ParseOneStmt(sql, "", "")
			if err != nil {
				errs = append(errs, err.Error())
				execParams = append(execParams, nil)
				continue
			}
			if cfg.CheckRestore {
				var buf bytes.Buffer
				rctx := format.NewRestoreCtx(format.DefaultRestoreFlags, &buf)
				if rerr := stmt.Restore(rctx); rerr != nil {
					restored = append(restored, "ERR:"+rerr.Error())
				} else {
					restored = append(restored, buf.String())
				}
			}
			nodeW := resolve.NewNodeW(stmt)
			hp := utilhint.NewQBHintHandler(vars.StmtCtx)
			nodeW.Node.Accept(hp)
			pb, _ := plannercore.NewPlanBuilder().Init(ctx.GetPlanCtx(), is, hp)
			plan, err := pb.Build(bg, nodeW)
			if err != nil {
				errs = append(errs, err.Error())
				execParams = append(execParams, nil)
				continue
			}
			if exePlan, ok := plan.(*plannercore.Execute); ok {
				if len(exePlan.Params) != len(exePlan.PrepStmt.Params) {
					errs = append(errs, plannererrors.ErrWrongParamCount.Error())
					execParams = append(execParams, nil)
					continue
				}
				if err := plannercore.SetParameterValuesIntoSCtx(ctx.GetPlanCtx(), false, nil, exePlan.Params); err != nil {
					errs = append(errs, err.Error())
					execParams = append(execParams, nil)
					continue
				}
				pTypes := beParseParamTypes(ctx, exePlan.Params)
				pVals := vars.PlanCacheParams.AllParamValues()
				outVals := make([]any, len(pVals))
				for i, d := range pVals {
					outVals[i] = d2DatumInOf(d)
				}
				outTypes := make([]any, len(pTypes))
				for i, ft := range pTypes {
					if ft != nil {
						outTypes[i] = sfFtIn(ft)
					}
				}
				execParams = append(execParams, map[string]any{"vals": outVals, "types": outTypes})
				errs = append(errs, "")
				continue
			}
			b := executor.NewMockExecutorBuilderForTest(ctx, is, nil)
			e := b.Build(plan)
			if e == nil {
				errs = append(errs, beBuilderErr(b).Error())
				execParams = append(execParams, nil)
				continue
			}
			if err := e.Open(bg); err != nil {
				errs = append(errs, err.Error())
				execParams = append(execParams, nil)
				continue
			}
			chk := e.NewChunk()
			if err := e.Next(bg, chk); err != nil {
				_ = e.Close()
				errs = append(errs, err.Error())
				execParams = append(execParams, nil)
				continue
			}
			if err := e.Close(); err != nil {
				errs = append(errs, err.Error())
				execParams = append(execParams, nil)
				continue
			}
			errs = append(errs, "")
			execParams = append(execParams, nil)
		}

		names := make([]string, 0, len(vars.PreparedStmtNameToID))
		for k := range vars.PreparedStmtNameToID {
			names = append(names, k)
		}
		sort.Strings(names)

		probe := append([]string(nil), cfg.ProbeVars...)
		sort.Strings(probe)
		vals := make([]any, 0, len(probe))
		for _, k := range probe {
			lk := strings.ToLower(k)
			d, ok := vars.UserVars.GetUserVarVal(lk)
			if !ok {
				vals = append(vals, []any{k, nil, nil})
				continue
			}
			ft, hasFt := vars.UserVars.GetUserVarType(lk)
			var ftOut any
			if hasFt && ft != nil {
				ftOut = sfFtIn(ft)
			}
			vals = append(vals, []any{k, d2DatumInOf(d), ftOut})
		}
		out := map[string]any{
			"errs":        errs,
			"exec_params": execParams,
			"stmt_count":  len(vars.PreparedStmts),
			"names":       names,
			"vars":        vals,
		}
		if cfg.CheckRestore {
			out["restored"] = restored
		}
		return out, nil
	}
	return nil, errors.Errorf("unknown op %s", op)
}

func beInt(v int64) *int64 { return &v }

func basicexecGenerate(g *vec.Gen, rng *rand.Rand) {
	const dm = variable.DefMaxChunkSize
	// from: pkg/executor/executor_required_rows_test.go TestLimitRequiredRows
	for _, c := range []struct {
		total, offset, count int
		required             []int
	}{
		{20, 0, 10, []int{3, 5, 1, 500, 500}},
		{20, 0, 25, []int{9, 500}},
		{100, 50, 30, []int{10, 5, 10, 20}},
		{100, 101, 10, []int{10}},
		{dm + 20, dm + 1, 10, []int{3, 3, 3, 100}},
	} {
		g.Add("TestLimitRequiredRows", "limit", beLimitCfg{Max: dm, Total: c.total, Offset: uint64(c.offset),
			Count: uint64(c.count), Cols: []int{0, 1}, Required: c.required})
	}
	// from: pkg/executor/executor_required_rows_test.go TestSelectionRequiredRows (the
	// generator gen01: 0, 1, 0, 1, ... in the filtered column; no filters for the first).
	zeroOne := []*int64{beInt(0), beInt(1)}
	for _, c := range []struct {
		total    int
		filters  []beFilter
		required []int
	}{
		{20, nil, []int{1, 2, 3, 4, 5, 20}},
		{20, []beFilter{{"eq", 0}}, []int{1, 3, 5, 7, 9}},
		{dm + 20, []beFilter{{"eq", 1}}, []int{1, 3, 5, dm}},
	} {
		g.Add("TestSelectionRequiredRows", "selection", beSelCfg{Max: dm, Total: c.total, Vals: zeroOne,
			Filters: c.filters, Required: c.required})
	}

	// Edge cases of the limit: an empty source, LIMIT 0, the largest count (offset + count
	// wraps to a negative int in adjustRequiredRows), the inline projection.
	for _, c := range []beLimitCfg{
		{Max: dm, Total: 0, Offset: 0, Count: 10, Cols: []int{0, 1}, Required: []int{5, 5}},
		{Max: dm, Total: 10, Offset: 0, Count: 0, Cols: []int{0, 1}, Required: []int{5}},
		{Max: dm, Total: 10, Offset: 3, Count: 0, Cols: []int{0, 1}, Required: []int{5}},
		{Max: dm, Total: 30, Offset: 0, Count: math.MaxUint64, Cols: []int{0, 1}, Required: []int{5, 100, 100}},
		{Max: dm, Total: 30, Offset: 7, Count: math.MaxUint64 - 7, Cols: []int{0, 1}, Required: []int{5, 100, 100}},
		{Max: dm, Total: 30, Offset: 4, Count: 10, Cols: []int{1}, Required: []int{3, 100, 100}},
		{Max: dm, Total: 30, Offset: 4, Count: 10, Cols: []int{1, 0}, Required: []int{3, 100, 100}},
		{Max: 1, Total: 5, Offset: 1, Count: 3, Cols: []int{0, 1}, Required: []int{1, 1, 1, 1}},
		{Max: 7, Total: 40, Offset: 10, Count: 20, Cols: []int{1}, Required: []int{0, 3, 7, 7, 7, 7}},
	} {
		g.Add("sys/limit", "limit", c)
	}
	// Edge cases of the selection: every filter function, NULLs, an empty source, no row
	// passes, every row passes, required rows above the chunk size.
	withNull := []*int64{beInt(3), nil, beInt(-1), beInt(3), beInt(0), nil, beInt(7)}
	for _, fn := range []string{"eq", "ne", "lt", "le", "gt", "ge", "nulleq", "isnull"} {
		g.Add("sys/selection/fn", "selection", beSelCfg{Max: dm, Total: 30, Vals: withNull,
			Filters: []beFilter{{fn, 3}}, Required: []int{4, 4, 100, 100}})
	}
	for _, c := range []beSelCfg{
		{Max: dm, Total: 0, Vals: zeroOne, Filters: []beFilter{{"eq", 0}}, Required: []int{5, 5}},
		{Max: dm, Total: 50, Vals: zeroOne, Filters: []beFilter{{"eq", 5}}, Required: []int{5, 5}},
		{Max: dm, Total: 50, Vals: zeroOne, Filters: []beFilter{{"ge", 0}}, Required: []int{5, 100, 100}},
		{Max: dm, Total: 50, Vals: withNull, Filters: []beFilter{{"ge", 0}, {"lt", 7}}, Required: []int{5, 100}},
		{Max: 4, Total: 50, Vals: withNull, Filters: []beFilter{{"ne", 0}}, Required: []int{2, 4, 10, 4, 4, 4, 4, 4}},
		{Max: 1, Total: 9, Vals: withNull, Filters: []beFilter{{"isnull", 0}}, Required: []int{1, 1, 1, 1}},
		{Max: dm, Total: 3 * dm, Vals: zeroOne, Filters: []beFilter{{"eq", 1}}, Required: []int{dm, dm, dm, dm}},
	} {
		g.Add("sys/selection", "selection", c)
	}
	// The table dual: 0 and 1 rows, with and without columns, and the builder's error.
	for _, rc := range []int{0, 1, 2, -1} {
		for _, n := range []int{0, 1, 3} {
			g.Add("sys/table_dual", "table_dual", rc, n, dm, 2)
		}
	}
	// adjustRequiredRows on the boundaries: cursor before, at and after begin; end at and
	// beyond the cursor; counts near the largest uint64; required rows out of range.
	big := []uint64{0, 1, 2, 5, 10, 100, 1023, 1024, 1025, math.MaxInt64, math.MaxInt64 + 1, math.MaxUint64 - 1,
		math.MaxUint64}
	for _, begin := range big {
		for _, end := range big {
			for _, cursor := range []uint64{0, 1, 5, 1024, math.MaxInt64, math.MaxUint64} {
				if cursor > end {
					continue
				}
				for _, req := range []int{-1, 0, 1, 3, 1024, 2000} {
					g.Add("sys/adjust", "adjust_required_rows", begin, end, cursor, req, dm)
				}
			}
		}
	}

	// Random runs.
	for i := 0; i < 300; i++ {
		max := []int{1, 2, 5, 32, dm}[rng.IntN(5)]
		total := rng.IntN(3*max + 10)
		offset := uint64(rng.IntN(total + 5))
		count := uint64(rng.IntN(total + 5))
		if rng.IntN(10) == 0 {
			count = math.MaxUint64 - offset
		}
		cols := [][]int{{0, 1}, {0}, {1}, {1, 0}}[rng.IntN(4)]
		required := make([]int, 1+rng.IntN(6))
		for k := range required {
			required[k] = rng.IntN(max+3) - 1
		}
		g.Add(fmt.Sprintf("rand/limit/%d", i), "limit", beLimitCfg{Max: max, Total: total, Offset: offset,
			Count: count, Cols: cols, Required: required})
	}
	fns := []string{"eq", "ne", "lt", "le", "gt", "ge", "nulleq", "isnull"}
	for i := 0; i < 300; i++ {
		max := []int{1, 2, 5, 32, dm}[rng.IntN(5)]
		total := rng.IntN(3*max + 10)
		vals := make([]*int64, 1+rng.IntN(8))
		for k := range vals {
			if rng.IntN(5) > 0 {
				vals[k] = beInt(int64(rng.IntN(7) - 3))
			}
		}
		filters := make([]beFilter, rng.IntN(3))
		for k := range filters {
			filters[k] = beFilter{fns[rng.IntN(len(fns))], int64(rng.IntN(7) - 3)}
		}
		required := make([]int, 1+rng.IntN(6))
		for k := range required {
			required[k] = rng.IntN(max+3) - 1
		}
		g.Add(fmt.Sprintf("rand/selection/%d", i), "selection", beSelCfg{Max: max, Total: total, Vals: vals,
			Filters: filters, Required: required})
	}
	for i := 0; i < 300; i++ {
		begin := uint64(rng.IntN(3000))
		end := begin + uint64(rng.IntN(3000))
		cursor := uint64(rng.IntN(int(end) + 1))
		max := []int{1, 32, dm}[rng.IntN(3)]
		g.Add(fmt.Sprintf("rand/adjust/%d", i), "adjust_required_rows", begin, end, cursor, rng.IntN(max+5)-2, max)
	}

	// MaxOneRowExec (D12.2, D12.10-apply): 0 rows (pad 1 NULL row), 1 row (single & multi-batch),
	// >1 rows in same batch, 1+1 across batches, 0+1+0+1 across batches, NULLs, 0/1/3 cols, reopen.
	for _, c := range []beMaxOneRowCfg{
		// 0 rows -> 1 all-NULL row on first Next, 0 rows on second Next
		{Batches: [][][]*int64{}, NCols: 1, Max: dm, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{}, NCols: 3, Max: dm, Nexts: 3, Reopens: 2},
		{Batches: [][][]*int64{}, NCols: 0, Max: dm, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{{}}, NCols: 2, Max: dm, Nexts: 2, Reopens: 1},
		// Exactly 1 row in first batch
		{Batches: [][][]*int64{{{beInt(42)}}}, NCols: 1, Max: dm, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{{{beInt(7), nil, beInt(-9)}}}, NCols: 3, Max: dm, Nexts: 3, Reopens: 2},
		{Batches: [][][]*int64{{{nil, nil}}}, NCols: 2, Max: dm, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{{{}}}, NCols: 0, Max: dm, Nexts: 2, Reopens: 1},
		// 1 row in first batch followed by empty batch
		{Batches: [][][]*int64{{{beInt(10), beInt(20)}}, {}}, NCols: 2, Max: dm, Nexts: 2, Reopens: 2},
		// Empty batch then 1 row -> child stops at empty batch (standard Executor EOF semantics!)
		{Batches: [][][]*int64{{}, {{beInt(99)}}}, NCols: 1, Max: dm, Nexts: 2, Reopens: 1},
		// 2 rows in same batch -> ErrSubqueryMoreThan1Row (1242)
		{Batches: [][][]*int64{{{beInt(1)}, {beInt(2)}}}, NCols: 1, Max: dm, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{{{beInt(1), beInt(2)}, {beInt(3), beInt(4)}, {beInt(5), beInt(6)}}}, NCols: 2, Max: dm, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{{{nil}, {nil}}}, NCols: 1, Max: dm, Nexts: 2, Reopens: 1},
		// 1+1 rows across 2 batches -> ErrSubqueryMoreThan1Row (1242)
		{Batches: [][][]*int64{{{beInt(1)}}, {{beInt(2)}}}, NCols: 1, Max: dm, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{{{beInt(1), nil}}, {{nil, beInt(2)}}}, NCols: 2, Max: 1, Nexts: 2, Reopens: 1},
		// Small max_chunk_size (1, 2, 32)
		{Batches: [][][]*int64{{{beInt(123)}}}, NCols: 1, Max: 1, Nexts: 3, Reopens: 2},
		{Batches: [][][]*int64{}, NCols: 2, Max: 1, Nexts: 2, Reopens: 2},
		{Batches: [][][]*int64{{{beInt(-1), beInt(0)}}}, NCols: 2, Max: 2, Nexts: 2, Reopens: 2},
		{Batches: [][][]*int64{{{beInt(1)}}, {{beInt(2)}, {beInt(3)}}}, NCols: 1, Max: 2, Nexts: 2, Reopens: 1},
		{Batches: [][][]*int64{{{beInt(math.MinInt64), beInt(math.MaxInt64)}}}, NCols: 2, Max: 32, Nexts: 2, Reopens: 2},
	} {
		g.Add("sys/max_one_row", "max_one_row", c)
	}
	for i := 0; i < 20; i++ {
		ncols := 1 + rng.IntN(3)
		nbatches := rng.IntN(4)
		batches := make([][][]*int64, nbatches)
		for b := 0; b < nbatches; b++ {
			nrows := rng.IntN(3)
			batch := make([][]*int64, nrows)
			for r := 0; r < nrows; r++ {
				row := make([]*int64, ncols)
				for c := 0; c < ncols; c++ {
					if rng.IntN(4) > 0 {
						row[c] = beInt(int64(rng.IntN(21) - 10))
					}
				}
				batch[r] = row
			}
			batches[b] = batch
		}
		max := []int{1, 2, 32, dm}[rng.IntN(4)]
		g.Add(fmt.Sprintf("rand/max_one_row/%d", i), "max_one_row", beMaxOneRowCfg{
			Batches: batches,
			NCols:   ncols,
			Max:     max,
			Nexts:   1 + rng.IntN(3),
			Reopens: 1 + rng.IntN(2),
		})
	}

	// SetExecutor + PlanBuilder.buildSet + executorBuilder.buildSet (PREPARE1, D09.16/D12.12).
	for _, c := range []beSetUserVarCfg{
		{[]string{"SET @a = 1"}, []string{"a"}},
		{[]string{"SET @a = 1, @b = @a + 5, @c = @b * 2"}, []string{"a", "b", "c"}},
		{[]string{"SET @a = 42", "SET @a = NULL"}, []string{"a"}},
		{[]string{"SET @MixedCase = 10", "SET @mixedcase = @MIXEDCASE + 5"}, []string{"mixedcase"}},
		{[]string{"SET @id = bare_ident"}, []string{"id"}},
		{[]string{"SET @id = café"}, []string{"id"}},
		{[]string{"SET @bi = 0x6162", "SET @bi_num = @bi + 0"}, []string{"bi", "bi_num"}},
		{[]string{"SET @i = -42, @u = 18446744073709551615, @f = 3.5e0, @d = 12.345, @s = 'hello'"}, []string{"i", "u", "f", "d", "s"}},
		{[]string{"SET @t = CAST('2026-12-08 10:20:30' AS DATETIME), @dt = CAST('2026-12-08' AS DATE)"}, []string{"t", "dt"}},
		{[]string{"SET @sm = @@sql_mode"}, []string{"sm"}},
		{[]string{"SET @x = 1", "SET @x = @unset_var + 1"}, []string{"x", "unset_var"}},
		{[]string{"SET @a = 1, @a = @a + 1, @a = @a + 1"}, []string{"a"}},
		{[]string{"SET @s = 'abc' COLLATE utf8mb4_general_ci"}, []string{"s"}},
		{[]string{"SET @a = 10", "SET @a = 'now_str'"}, []string{"a"}},
		{[]string{"SET @a = 'str'", "SET @a = 123.45"}, []string{"a"}},
		// Error on 2nd assignment keeps 1st assignment (Go SetExecutor.Next returns immediately).
		{[]string{"SET @a = 1, @b = 9223372036854775807 + 1"}, []string{"a", "b"}},
		{[]string{"SET @a = 1", "SET @a = 2, @b = 9223372036854775807 + 1, @c = 3"}, []string{"a", "b", "c"}},
		{[]string{"SET @e = '', @z = 0, @nd = -0.001"}, []string{"e", "z", "nd"}},
		{[]string{"SET @a = COALESCE(@unset, 'fallback')"}, []string{"a"}},
		{[]string{"SET @a = CASE WHEN @unset IS NULL THEN 'was_null' ELSE 'not_null' END"}, []string{"a"}},
		{[]string{"SET @a = 1", "SET @b = @a", "SET @a = NULL", "SET @c = @b + 10"}, []string{"a", "b", "c"}},
	} {
		g.Add("sys/set_user_var", "set_user_var", c)
	}

	// System-variable SET and SET NAMES / CHARSET (D12.12 SET1). GLOBAL, instance-scope and
	// stale-read variables are refused by tidb-rs's planner (D12.12 spec §3.1), so none here.
	cs := []string{"character_set_client", "character_set_connection", "character_set_results",
		"collation_connection"}
	for _, c := range []beSetSysVarCfg{
		{[]string{"SET sql_mode = 'ANSI_QUOTES'"}, []string{"sql_mode"}},
		{[]string{"SET SESSION sql_mode = 'ansi'", "SET @@session.sql_mode = DEFAULT"}, []string{"sql_mode"}},
		{[]string{"SET sql_mode = ansi_quotes"}, []string{"sql_mode"}},
		{[]string{"SET sql_mode = 'nosuchmode'"}, []string{"sql_mode"}},
		{[]string{"SET LOCAL time_zone = '+08:00'"}, []string{"time_zone"}},
		{[]string{"SET @@time_zone = 'not a zone'"}, []string{"time_zone"}},
		{[]string{"SET @@local.time_zone = 'UTC', time_zone = DEFAULT"}, []string{"time_zone"}},
		{[]string{"SET NAMES latin1"}, cs},
		{[]string{"SET NAMES utf8mb4 COLLATE utf8mb4_general_ci"}, cs},
		{[]string{"SET NAMES latin1", "SET NAMES DEFAULT"}, cs},
		{[]string{"SET NAMES 'utf8' COLLATE 'utf8_unicode_ci'"}, cs},
		{[]string{"SET NAMES latin1 COLLATE utf8mb4_bin"}, cs},
		{[]string{"SET NAMES nosuch"}, cs},
		{[]string{"SET CHARACTER SET gbk"}, cs},
		{[]string{"SET CHARSET latin1", "SET CHARSET DEFAULT"}, cs},
		{[]string{"SET collation_connection = 'latin1_bin'"}, cs},
		{[]string{"SET character_set_results = NULL"}, cs},
		{[]string{"SET character_set_client = 'nosuch'"}, cs},
		{[]string{"SET autocommit = 0", "SET autocommit = ON"}, []string{"autocommit"}},
		{[]string{"SET autocommit = 2"}, []string{"autocommit"}},
		{[]string{"SET sql_select_limit = 10", "SET sql_select_limit = DEFAULT"}, []string{"sql_select_limit"}},
		{[]string{"SET max_execution_time = 2.0e3"}, []string{"max_execution_time"}},
		{[]string{"SET max_execution_time = 'bad'"}, []string{"max_execution_time"}},
		{[]string{"SET div_precision_increment = 40"}, []string{"div_precision_increment"}},
		{[]string{"SET group_concat_max_len = 1"}, []string{"group_concat_max_len"}},
		{[]string{"SET foreign_key_checks = TRUE, unique_checks = off"}, []string{"foreign_key_checks", "unique_checks"}},
		{[]string{"SET tx_isolation = 'READ-COMMITTED'"}, []string{"tx_isolation", "transaction_isolation"}},
		{[]string{"SET transaction_isolation = 'SERIALIZABLE'"}, []string{"transaction_isolation"}},
		{[]string{"SET tidb_skip_isolation_level_check = 1", "SET transaction_isolation = 'SERIALIZABLE'"},
			[]string{"transaction_isolation"}},
		{[]string{"SET tx_read_only = 1"}, []string{"tx_read_only", "transaction_read_only"}},
		{[]string{"SET no_such_variable = 1"}, []string{"sql_mode"}},
		{[]string{"SET sql_mode = '', no_such_variable = 1, time_zone = '+01:00'"}, []string{"sql_mode", "time_zone"}},
		{[]string{"SET NAMES ascii, time_zone = 'not a zone', sql_mode = ''"}, append([]string{"time_zone", "sql_mode"}, cs...)},
		{[]string{"SET tidb_enable_alter_placement = 1"}, []string{"sql_mode"}},
		{[]string{"SET tidb_enable_noop_variables = OFF", "SET query_cache_type = OFF"},
			[]string{"tidb_enable_noop_variables", "query_cache_type"}},
		{[]string{"SET query_cache_type = OFF"}, []string{"query_cache_type"}},
		{[]string{"SET tidb_mem_quota_query = 1024, tidb_window_concurrency = 2"},
			[]string{"tidb_mem_quota_query", "tidb_window_concurrency"}},
		{[]string{"SET @a = 'PIPES_AS_CONCAT'", "SET sql_mode = @a"}, []string{"sql_mode"}},
		{[]string{"SET sql_mode = CONCAT('ANSI', '_QUOTES')"}, []string{"sql_mode"}},
		{[]string{"SET wait_timeout = 0"}, []string{"wait_timeout"}},
		{[]string{"SET tidb_multi_statement_mode = warn", "SET tidb_multi_statement_mode = 3"},
			[]string{"tidb_multi_statement_mode"}},
	} {
		g.Add("sys/set_sys_var", "set_sys_var", c)
	}

	// Text-protocol PREPARE / EXECUTE ... USING / DEALLOCATE (PREPARE2, D02.1/D09.16/D10.1/D12.12/D13.1).
	type bePrepareCfg struct {
		SQLs         []string `json:"sqls"`
		MaxStmts     int64    `json:"max_stmts,omitempty"`
		CheckRestore bool     `json:"check_restore,omitempty"`
		ProbeVars    []string `json:"probe_vars,omitempty"`
	}
	longVar := strings.Repeat("v", 70)
	for _, c := range []bePrepareCfg{
		// 1. Restore round-trips (PrepareStmt.Restore, DeallocateStmt.Restore, DROP PREPARE, empty SQLText error)
		{
			SQLs: []string{
				"PREPARE s1 FROM 'SELECT ? + ?'",
				"PREPARE `MyStmt` FROM 'SELECT ''a'''",
				"PREPARE s2 FROM @sql_var",
				"EXECUTE s1 USING @a, @b",
				"DEALLOCATE PREPARE s1",
				"DROP PREPARE `MyStmt`",
				"PREPARE s_empty FROM ''",
			},
			CheckRestore: true,
		},
		// 2. Basic PREPARE + SET + EXECUTE ... USING + DEALLOCATE
		{
			SQLs: []string{
				"SET @a = 10, @b = 20",
				"PREPARE s1 FROM 'SELECT ? + ?'",
				"EXECUTE s1 USING @a, @b",
				"DEALLOCATE PREPARE s1",
			},
		},
		// 3. Case-sensitive statement names (8111)
		{
			SQLs: []string{
				"PREPARE s1 FROM 'SELECT 1'",
				"EXECUTE S1",
				"DEALLOCATE PREPARE S1",
				"EXECUTE s1",
				"DEALLOCATE PREPARE s1",
			},
		},
		// 4. Parameter count mismatch (8112)
		{
			SQLs: []string{
				"SET @a = 1, @b = 2, @c = 3",
				"PREPARE s1 FROM 'SELECT ? + ?'",
				"EXECUTE s1",
				"EXECUTE s1 USING @a",
				"EXECUTE s1 USING @a, @b, @c",
				"EXECUTE s1 USING @a, @b",
			},
		},
		// 5. PREPARE FROM @var: valid string
		{
			SQLs: []string{
				"SET @sql = 'SELECT ? * 2', @x = 21",
				"PREPARE s_v FROM @sql",
				"EXECUTE s_v USING @x",
				"DEALLOCATE PREPARE s_v",
			},
		},
		// 6. PREPARE FROM @var: unset, explicit NULL, numeric
		{
			SQLs: []string{
				"PREPARE s_u FROM @unset_sql",
				"SET @null_sql = NULL",
				"PREPARE s_n FROM @null_sql",
				"SET @num_sql = 123",
				"PREPARE s_i FROM @num_sql",
			},
		},
		// 7. Multi-statement rejected (8115)
		{
			SQLs: []string{
				"PREPARE s_m FROM 'SELECT 1; SELECT 2'",
				"PREPARE s_e FROM ''",
			},
		},
		// 8. Nested PREPARE / EXECUTE / DEALLOCATE rejected (1295)
		{
			SQLs: []string{
				"PREPARE s1 FROM 'SELECT 1'",
				"PREPARE s_n1 FROM 'PREPARE s2 FROM \"SELECT 1\"'",
				"PREPARE s_n2 FROM 'EXECUTE s1'",
				"PREPARE s_n3 FROM 'DEALLOCATE PREPARE s1'",
			},
		},
		// 9. Binary literal preserved across USING (isGetVarBinaryLiteral)
		{
			SQLs: []string{
				"SET @h = 0x6162, @s = 'ab'",
				"PREPARE s_bin FROM 'SELECT ?, ?'",
				"EXECUTE s_bin USING @h, @s",
			},
		},
		// 10. Undefined USING variable -> NULL datum + TypeNull
		{
			SQLs: []string{
				"PREPARE s_undef FROM 'SELECT ?, ?'",
				"SET @a = 1",
				"EXECUTE s_undef USING @a, @no_such_var",
			},
		},
		// 11. Go-bug-kept #934: repeated same-name PREPARE leaks IDs until max_prepared_stmt_count (1461),
		//     then DEALLOCATE returns 1105 invalid PlanCacheStmt type.
		{
			SQLs: []string{
				"PREPARE leak_s FROM 'SELECT 1'",
				"PREPARE leak_s FROM 'SELECT 2'",
				"PREPARE leak_s FROM 'SELECT 3'",
				"PREPARE leak_s FROM 'SELECT 4'",
				"DEALLOCATE PREPARE leak_s",
			},
			MaxStmts: 3,
		},
		// 12. Repeated same-name PREPARE without limit: verify leaked stmt_count == 3, then single DEALLOCATE leaves 2.
		{
			SQLs: []string{
				"PREPARE rep FROM 'SELECT 1'",
				"PREPARE rep FROM 'SELECT 2'",
				"PREPARE rep FROM 'SELECT 3'",
				"DEALLOCATE PREPARE rep",
				"DEALLOCATE PREPARE rep",
			},
		},
		// 13. Duplicate DEALLOCATE & DROP PREPARE immediate removal (8111)
		{
			SQLs: []string{
				"PREPARE d1 FROM 'SELECT 1'",
				"DROP PREPARE d1",
				"EXECUTE d1",
				"DROP PREPARE d1",
			},
		},
		// 14. PREPARE wrapping EXPLAIN, SHOW, SET @a = ?
		{
			SQLs: []string{
				"SET @v = 7",
				"PREPARE s_exp FROM 'EXPLAIN SELECT ?'",
				"EXECUTE s_exp USING @v",
				"PREPARE s_show FROM 'SHOW DATABASES'",
				"EXECUTE s_show",
				"PREPARE s_set FROM 'SET @out = ? + 1'",
				"EXECUTE s_set USING @v",
			},
		},
		// 15. parseParamTypes >64-byte variable name truncation (falls back to TypeNull)
		{
			SQLs: []string{
				fmt.Sprintf("SET @%s = 99", longVar),
				"PREPARE s_long FROM 'SELECT ?'",
				fmt.Sprintf("EXECUTE s_long USING @%s", longVar),
			},
		},
		// 16. parseParamTypes type change across repeated EXECUTE (INT -> VARCHAR -> DECIMAL -> DOUBLE -> NULL)
		{
			SQLs: []string{
				"PREPARE s_tc FROM 'SELECT ?'",
				"SET @tc = 100",
				"EXECUTE s_tc USING @tc",
				"SET @tc = 'hello'",
				"EXECUTE s_tc USING @tc",
				"SET @tc = 12.345",
				"EXECUTE s_tc USING @tc",
				"SET @tc = 3.5e0",
				"EXECUTE s_tc USING @tc",
				"SET @tc = NULL",
				"EXECUTE s_tc USING @tc",
			},
		},
		// 17. Mixed-case user var in PREPARE FROM @MySql and EXECUTE USING @MyArg
		{
			SQLs: []string{
				"SET @MySql = 'SELECT ? + 1', @MyArg = 41",
				"PREPARE s_mc FROM @MYSQL",
				"EXECUTE s_mc USING @myarg",
			},
		},
		// 18. Multiple named statements coexisting and selectively deallocated
		{
			SQLs: []string{
				"PREPARE a FROM 'SELECT 1'",
				"PREPARE b FROM 'SELECT ?'",
				"PREPARE c FROM 'SELECT ?, ?'",
				"SET @x = 5, @y = 6",
				"EXECUTE a",
				"EXECUTE b USING @x",
				"EXECUTE c USING @x, @y",
				"DEALLOCATE PREPARE b",
				"EXECUTE b USING @x",
				"EXECUTE c USING @x, @y",
			},
		},
	} {
		g.Add("sys/prepare_exec", "prepare_exec", c)
	}
}

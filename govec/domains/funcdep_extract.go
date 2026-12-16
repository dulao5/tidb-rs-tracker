package domains

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
	"github.com/pingcap/tidb/pkg/parser"
	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/planner/core"
	"github.com/pingcap/tidb/pkg/planner/core/base"
	"github.com/pingcap/tidb/pkg/planner/core/resolve"
	"github.com/pingcap/tidb/pkg/planner/util/optimizetrace"
	"github.com/pingcap/tidb/pkg/util/collate"
	utilhint "github.com/pingcap/tidb/pkg/util/hint"
)

const (
	fdMiscGo       = "pkg/planner/util/funcdep_misc.go"
	fdStringerGo   = "pkg/planner/core/stringer.go"
	fdBasePlanGo   = "pkg/planner/core/operator/logicalop/base_logical_plan.go"
	fdDataSourceGo = "pkg/planner/core/operator/logicalop/logical_datasource.go"
	fdSelectionGo  = "pkg/planner/core/operator/logicalop/logical_selection.go"
	fdProjectionGo = "pkg/planner/core/operator/logicalop/logical_projection.go"
	fdAggGo        = "pkg/planner/core/operator/logicalop/logical_aggregation.go"
	fdJoinGo       = "pkg/planner/core/operator/logicalop/logical_join.go"
	fdApplyGo      = "pkg/planner/core/operator/logicalop/logical_apply.go"
)

var fdExtractDDLs = []string{
	"create table t1 (a int key, b int, c int, unique(b, c))",
	"create table t2 (m int key, n int, p int, unique(m, n))",
	"create table x1 (a int not null primary key, b int not null, c int default null, d int not null, unique key I_b_c (b, c), unique key I_b_d (b, d))",
	"create table x2 (a int not null primary key, b int not null, c int default null, d int not null, unique key I_b_c (b, c), unique key I_b_d (b, d))",
	"create table x (a int primary key, b int, c int, d int, e int, unique key uni (b, c))",
	"create table y (m int, n int, p int, q int, primary key (m, n) nonclustered)",
	"create table u1 (a int not null, b int, c int)",
	"create table u2 (e int not null, f int, g int)",
	"create table gc (a int not null, b int as (a + 1), c int as (b + 1), d int)",
	"create table ch (k1 varchar(16) not null, k2 int not null, v1 int, v2 int, primary key (k1, k2) clustered, unique key u_v1 (v1))",
	"create table np (a int, b int not null, c varchar(20) not null, unique key u_prefix (c(5)))",
}

type fdExtractOpts struct {
	Rules    []string `json:"rules,omitempty"`
	SkipTree bool     `json:"skip_tree,omitempty"`
}

func fdExecTables(args []json.RawMessage) (any, error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)
	ddls := arg[[]string](args, 0)
	is, err := rbIS(ddls)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(ddls))
	for _, t := range sbTableNames(ddls) {
		tbl, err := is.TableByName(context.Background(), pmodel.NewCIStr("test"), pmodel.NewCIStr(t))
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(tbl.Meta())
		if err != nil {
			return nil, err
		}
		out = append(out, string(b))
	}
	return out, nil
}

func fdExecExtract(args []json.RawMessage) (any, error) {
	sbMu.Lock()
	defer sbMu.Unlock()
	rbMu.Lock()
	defer rbMu.Unlock()
	collate.SetNewCollationEnabledForTest(true)
	ddls := arg[[]string](args, 0)
	sql := arg[string](args, 1)
	opts := arg[fdExtractOpts](args, 2)
	is, err := rbIS(ddls)
	if err != nil {
		return nil, err
	}
	sctx := rbSession(rbDefaultOpts)
	vars := sctx.GetSessionVars()
	vars.SQLMode = 0
	vars.OptimizerEnableNewOnlyFullGroupByCheck = false
	stmt, err := parser.New().ParseOneStmt(sql, "", "")
	if err != nil {
		return nil, fmt.Errorf("extract_fd parse %q: %w", sql, err)
	}
	nodeW := resolve.NewNodeW(stmt)
	ret := &core.PreprocessorReturn{InfoSchema: is}
	if err := core.Preprocess(context.Background(), sctx, nodeW, core.WithPreprocessorReturn(ret)); err != nil {
		return nil, fmt.Errorf("extract_fd preprocess %q: %w", sql, err)
	}
	builder, _ := core.NewPlanBuilder().Init(sctx.GetPlanCtx(), is, utilhint.NewQBHintHandler(nil))
	plan, err := builder.Build(context.Background(), nodeW)
	if err != nil {
		return nil, fmt.Errorf("extract_fd build %q: %w", sql, err)
	}
	lp, ok := plan.(base.LogicalPlan)
	if !ok {
		return nil, fmt.Errorf("extract_fd %q: not a LogicalPlan (%T)", sql, plan)
	}
	opt := optimizetrace.DefaultLogicalOptimizeOption()
	for _, r := range opts.Rules {
		var rule base.LogicalOptRule
		switch r {
		case "ppd":
			rule = &core.PPDSolver{}
		case "column_prune":
			rule = &core.ColumnPruner{}
		case "decorrelate":
			rule = &core.DecorrelateSolver{}
		default:
			return nil, fmt.Errorf("extract_fd unknown rule %q", r)
		}
		lp, _, err = rule.Optimize(context.Background(), lp, opt)
		if err != nil {
			return nil, fmt.Errorf("extract_fd rule %s on %q: %w", r, sql, err)
		}
	}
	fds := lp.ExtractFD()
	tree := ""
	if !opts.SkipTree {
		tree = core.FDToString(lp)
	}
	return map[string]any{
		"fd":   snapshotFD(fds, nil),
		"tree": tree,
	}, nil
}

func funcdepGenerateExtract(g *vec.Gen) {
	g.Add("sys/extract_tables", "tables", fdExtractDDLs)

	cases := []struct {
		src      string
		sql      string
		rules    []string
		skipTree bool
	}{
		// 1. DataSource + Projection (PKIsHandle, nonclustered PK, clustered common handle, prefix unique, generated cols).
		{"extract_fd_test/proj_pk_only", "select a from t1", nil, false},
		{"extract_fd_test/proj_pk_col", "select a, b from t1", nil, false},
		{"extract_fd_test/proj_scalar_1", "select a, c, b+1 from t1", nil, false},
		{"extract_fd_test/proj_scalar_2", "select a, b+1, c+b from t1", nil, false},
		{"extract_fd_test/proj_const", "select a, a+b, 1 from t1", nil, false},
		{"sys/proj_dup_const_scalar", "select a, 1, 1, b+1, b+1, a as a2 from t1", nil, false},
		{"sys/proj_nondet", "select a, rand(), rand(), uuid(), rand()+b from t1", nil, false},
		{"sys/proj_nonclustered_pk", "select m, n, p, q from y", nil, false},
		{"sys/proj_common_handle", "select k1, k2, v1, v2 from ch", nil, false},
		{"sys/proj_prefix_unique", "select a, b, c from np", nil, false},
		{"sys/proj_generated_cols", "select a, b, c, d from gc", nil, false},
		{"sys/proj_no_keys", "select a, b, c from u1", nil, false},
		{"sys/proj_exprs", "select case b when 1 then c when 2 then d else d end, c is null, c is true, b in (c, d), b like '%a' from x1", nil, false},

		// 2. DataSource.AllConds (via PPD) + LogicalSelection (without PPD).
		{"sys/sel_const_eq_notnull", "select a, b, c, d from x1 where c is not null and b = 1 and c = d", nil, false},
		{"sys/ds_allconds_const_eq_notnull", "select a, b, c, d from x1 where c is not null and b = 1 and c = d", []string{"ppd"}, false},
		{"sys/sel_scalar_const_equiv", "select a, b, c, d from x1 where b + 1 = 5 and c + 2 = d + 3 and b + 1 = c + 2 and d = c + 2", nil, false},
		{"sys/ds_allconds_scalar_const_equiv", "select a, b, c, d from x1 where b + 1 = 5 and c + 2 = d + 3 and b + 1 = c + 2 and d = c + 2", []string{"ppd"}, false},
		{"sys/sel_scalar_const_reuse", "select a, b, c, d from x1 where b + 1 = 5 and b + 1 = 5 and b + 1 = d and c = d + 3 and d + 3 = b + 1", nil, false},
		{"sys/sel_lax_upgrade", "select a, b, c, d from x1 where c = d", nil, false},
		{"sys/ds_allconds_lax_upgrade", "select a, b, c, d from x1 where c = d", []string{"ppd"}, false},
		{"sys/sel_is_null_and_or", "select a, b, c from t1 where b is null and (c = 1 or a = 2)", nil, false},
		{"sys/ds_allconds_is_null", "select a, b, c from t1 where b is null and c = 1", []string{"ppd"}, false},
		{"sys/sel_join_full_schema", "select x1.a, x2.b from x1 join x2 using (a) where x1.a = 1", nil, false},
		{"sys/sel_join_full_schema_left", "select x1.a, x2.b, x2.c from x1 left join x2 using (a, b) where x1.b = 10", nil, false},
		{"sys/ds_generated_with_ppd", "select a, b, c, d from gc where a = 1 and d is not null", []string{"ppd"}, false},

		// 3. LogicalAggregation (with/without GROUP BY, scalar GROUP BY, pre-registered scalar hash, firstRow vs real agg).
		{"extract_fd_test/agg_sum_group_b", "select b+1, sum(a) from t1 group by b", nil, false},
		{"extract_fd_test/agg_sum_group_b_with_b", "select b+1, b, sum(a) from t1 group by b", nil, false},
		{"extract_fd_test/agg_x1_group_abc", "select a from x1 group by a, b, c", nil, false},
		{"extract_fd_test/agg_x1_group_b", "select b from x1 group by b", nil, false},
		{"extract_fd_test/agg_x1_group_b_alias", "select b as e from x1 group by b", nil, false},
		{"extract_fd_test/agg_x1_group_scalar", "select b+c from x1 group by b+c", nil, false},
		{"extract_fd_test/agg_x1_group_two_scalars", "select b+c, min(a) from x1 group by b+c, b-c", nil, false},
		{"extract_fd_test/agg_x1_group_bc_min", "select b+c, min(a) from x1 group by b, c", nil, false},
		{"extract_fd_test/agg_x1_where_equiv", "select * from x1 where c = d group by b, c", nil, false},
		{"sys/agg_no_groupby", "select count(*), sum(a), max(b) from t1", nil, false},
		{"sys/agg_no_groupby_with_where", "select count(*), sum(a) from t1 where b = 10", nil, false},
		{"sys/agg_preregistered_scalar_hash", "select b+c, sum(a) from x1 where b+c = 10 group by b+c", nil, false},
		{"sys/agg_preregistered_scalar_ppd", "select b+c, sum(a) from x1 where b+c = 10 group by b+c", []string{"ppd"}, false},
		{"sys/agg_pruned", "select b+1, sum(a) from t1 group by b", []string{"column_prune"}, false},

		// 4. LogicalJoin: InnerJoin, LeftOuterJoin, RightOuterJoin, SemiJoin, AntiSemiJoin (default).
		{"sys/join_inner_eq", "select t1.a, t1.b, t2.m, t2.n from t1 join t2 on t1.a = t2.m", nil, false},
		{"sys/join_inner_other_cond", "select t1.a, t1.b, t2.m, t2.n from t1 join t2 on t1.b + 1 = t2.n and t1.c = 5", nil, false},
		{"sys/join_inner_other_ppd", "select t1.a, t1.b, t2.m, t2.n from t1 join t2 on t1.b + 1 = t2.n and t1.c = 5", []string{"ppd"}, false},
		{"sys/join_inner_dup_const_subq", "select s1.a, s2.m from (select a, 1 as k from t1) s1 join (select m, 1 as k from t2) s2 on s1.a = s2.m", nil, false},
		{"sys/join_inner_derived_agg", "select s1.b, s2.n from (select b, sum(a) as sa from t1 group by b) s1 join (select n, sum(m) as sm from t2 group by n) s2 on s1.b = s2.n", nil, false},
		{"extract_fd_test/join_left_true", "select * from x left outer join (select *, p+q from y) y1 on true", nil, false},
		{"sys/join_left_eq", "select x.a, x.b, y.m, y.n, y.p from x left outer join y on x.a = y.m", nil, false},
		{"sys/join_left_false", "select x.a, y.m, y.p from x left outer join y on false", nil, false},
		{"sys/join_left_false_ppd", "select x.a, y.m, y.p from x left outer join y on false", []string{"ppd"}, false},
		{"sys/join_left_skip331_outer_filter", "select x.a, x.b, x.c, y.m, y.p from x left outer join y on x.b = y.m and x.c > 0", nil, false},
		{"sys/join_left_skip331_ppd", "select x.a, x.b, x.c, y.m, y.p from x left outer join y on x.b = y.m and x.c > 0", []string{"ppd"}, false},
		{"sys/join_left_inner_filter", "select x.a, y.m, y.p from x left outer join y on x.b = y.m and y.p = 1", []string{"ppd"}, false},
		{"sys/join_left_only_inner_equiv", "select x.a, y.p, y.q from x left outer join y on y.p = y.q", []string{"ppd"}, false},
		{"sys/join_right_eq", "select x.a, x.b, y.m, y.n from x right outer join y on x.a = y.m", nil, false},
		{"sys/join_right_false", "select x.a, y.m, y.n from x right outer join y on false", []string{"ppd"}, false},
		{"sys/join_right_filter", "select x.a, x.b, y.m, y.p from x right outer join y on x.b = y.m and y.p > 0", []string{"ppd"}, false},
		{"extract_fd_test/semi_join_exists", "select * from x where exists (select * from y where m = a and p = 1)", []string{"decorrelate", "ppd"}, false},
		{"extract_fd_test/semi_join_left_cond", "select * from x where exists (select * from y where m = a and b = 1)", []string{"decorrelate", "ppd"}, false},
		{"extract_fd_test/semi_join_equiv", "select * from x where exists (select * from y where m = a and p = q)", []string{"decorrelate", "ppd"}, false},
		{"sys/semi_join_in", "select a, b from x where a in (select m from y where p = 1)", []string{"decorrelate", "ppd"}, false},
		// AntiSemiJoin leaves Join.FDs() == nil (default arm returns empty FDSet without SetFDs), so skip FDToString.
		{"sys/anti_semi_join_default", "select a, b from x where not exists (select * from y where m = a)", []string{"decorrelate", "ppd"}, true},

		// 5. LogicalApply (raw without decorrelate: SemiJoin, LeftOuterJoin with CorrelatedColUniqueID, AntiSemiJoin default).
		{"sys/apply_semi_exists_limit", "select * from x where exists (select * from y where m = a limit 1)", nil, false},
		{"sys/apply_semi_in", "select a, b from x where a in (select m from y where p = b)", nil, false},
		{"sys/apply_outer_cor_col_eq", "select a, (select x.b from y where y.m = x.a limit 1) from x", nil, false},
		{"sys/apply_outer_cor_scalar", "select a, (select y.p + x.b from y where y.m = x.a limit 1) from x", nil, false},
		{"sys/apply_anti_default", "select * from x where not exists (select * from y where m = a limit 1)", nil, true},

		// 6. LogicalUnionAll (not-null intersection, common equivalence classes, 3-way union).
		{"extract_fd_test/union_basic", "select * from u1 union all select * from u2", nil, false},
		{"extract_fd_test/union_common_equiv", "select * from u1 where a = b union all select * from u2 where e = f", nil, false},
		{"sys/union_three_way", "select a, b, c from u1 where a = b and b = c union all select e, f, g from u2 where e = f union all select a, b, c from t1 where a = b", nil, false},
		{"sys/union_ppd", "select * from u1 where a = b union all select * from u2 where e = f", []string{"ppd"}, false},

		// 7. BaseLogicalPlan.ExtractFD (inherited by Limit, Sort, TableDual, MaxOneRow).
		{"sys/base_limit_sort", "select a, b from t1 order by b limit 5", nil, false},
		{"sys/base_table_dual", "select a, b from t1 where false", []string{"ppd"}, false},
		{"sys/base_max_one_row", "select a, (select m from t2 where n = t1.b limit 1) from t1", nil, false},

		// 8. Targeted mutation-killing cases (review of tracker#289 / tidb-rs#1164).
		{"sys/join_left_other_only_inner_false", "select x.a, y.m, y.p from x left join y on x.b > y.m and false", nil, false},
		{"sys/join_left_eq_and_other_331", "select x.a, x.b, x.c, y.m, y.n, y.p from x left join y on x.a = y.m and x.b > y.n", nil, false},
		{"sys/semi_join_other_cond_no_ppd", "select * from x where exists (select * from y where m = a and b = 1)", []string{"decorrelate"}, false},
		{"sys/apply_inner_any", "select a from x where x.b > any (select m from y where y.n = x.a)", nil, false},
		{"sys/agg_group_notnull_determinant", "select count(*) from x1 group by case when b is null then 1 end", nil, false},
	}

	for _, tc := range cases {
		g.Add(tc.src, "extract_fd", fdExtractDDLs, tc.sql, fdExtractOpts{Rules: tc.rules, SkipTree: tc.skipTree})
	}
}

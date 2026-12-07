package domains

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	pmodel "github.com/pingcap/tidb/pkg/parser/model"
	"github.com/pingcap/tidb/pkg/parser/mysql"
)

// The TiFlash replica option of the plan domains (tiflash_opts.go).

func TestTiFlashReplicaOnNamedTablesOnly(t *testing.T) {
	rbMu.Lock()
	defer rbMu.Unlock()
	ddls := []string{"CREATE TABLE tfa (a INT)", "CREATE TABLE tfb (a INT)"}
	plain, err := rbIS(ddls)
	if err != nil {
		t.Fatal(err)
	}
	with, err := rbISWith(ddls, []string{"tfa"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		with bool
		tbl  string
		want bool
	}{{false, "tfa", false}, {false, "tfb", false}, {true, "tfa", true}, {true, "tfb", false}} {
		is := plain
		if c.with {
			is = with
		}
		tbl, err := is.TableByName(context.Background(), pmodel.NewCIStr("test"), pmodel.NewCIStr(c.tbl))
		if err != nil {
			t.Fatal(err)
		}
		r := tbl.Meta().TiFlashReplica
		got := r != nil && r.Count == 1 && r.Available
		if got != c.want || (!c.want && r != nil) {
			t.Errorf("with=%v %s: replica %+v", c.with, c.tbl, r)
		}
	}
	// The plain infoschema stays cached without the replica.
	if again, _ := rbIS(ddls); again != plain {
		t.Error("rbIS no longer returns its cached infoschema")
	}
	if _, err := rbISWith(ddls, []string{"nope"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("a replica of an unknown table: %v", err)
	}
}

func TestTiFlashSessionOptionsAreSetAndRestored(t *testing.T) {
	rbMu.Lock()
	sctx, restore := fbSession()
	rbMu.Unlock()
	defer restore()
	vars := sctx.GetSessionVars()
	before, count := strings.Join(tfEngines(sctx), ","), vars.TiFlashFineGrainedShuffleStreamCount
	if _, err := tfApply(sctx, tfOpts{TiFlash: []string{"t"}}); err == nil {
		t.Fatal("a TiFlash record without a pinned stream count must fail")
	}
	undo, err := tfApply(sctx, tfOpts{TiFlash: []string{"t"}, Engines: "TiFlash", StreamCount: 8})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tfEngines(sctx), ","); got != "tiflash" || vars.TiFlashFineGrainedShuffleStreamCount != 8 {
		t.Fatalf("engines %s, stream count %d", got, vars.TiFlashFineGrainedShuffleStreamCount)
	}
	undo()
	if got := strings.Join(tfEngines(sctx), ","); got != before || vars.TiFlashFineGrainedShuffleStreamCount != count {
		t.Fatalf("not restored: engines %s (was %s), stream count %d (was %d)", got, before,
			vars.TiFlashFineGrainedShuffleStreamCount, count)
	}
	if _, err := tfApply(sctx, tfOpts{Engines: "tiflash,nope"}); err == nil {
		t.Fatal("an invalid engine list must fail as SET does")
	}
	if got := strings.Join(tfEngines(sctx), ","); got != before {
		t.Fatalf("a failed option leaves engines %s (was %s)", got, before)
	}
}

// fbStores: the store types of the TableReaders of a dumped plan.
func fbStores(n map[string]any, out *[]string) {
	if s, ok := n["store"].(string); ok {
		*out = append(*out, s)
	}
	for _, c := range n["children"].([]any) {
		fbStores(c.(map[string]any), out)
	}
}

func TestTiFlashPlansFollowTheEngines(t *testing.T) {
	tf := []string{"sbtest1", "tj1", "tj2"}
	for _, c := range []struct {
		engines string
		want    string
	}{{"tiflash", "tiflash"}, {"tikv", "tikv"}} {
		o := odOpts{Mode: mysql.ModeOnlyFullGroupBy, tfOpts: tfOpts{TiFlash: tf, Engines: c.engines, StreamCount: 8}}
		raw := []json.RawMessage{}
		for _, a := range []any{fbJoinDDLs, "SELECT * FROM tj1 JOIN tj2 ON tj1.a = tj2.a", o} {
			b, _ := json.Marshal(a)
			raw = append(raw, b)
		}
		out, err := findbestExec("plan", raw)
		if err != nil {
			t.Fatal(err)
		}
		plan, ok := out.(map[string]any)["plan"].(map[string]any)
		if !ok {
			t.Fatalf("%s: %v", c.engines, out)
		}
		var stores []string
		fbStores(plan, &stores)
		if len(stores) == 0 {
			t.Errorf("engines %s: no TableReader in %v", c.engines, plan)
		}
		for _, s := range stores {
			if s != c.want {
				t.Errorf("engines %s: TableReaders on %v", c.engines, stores)
				break
			}
		}
	}
}

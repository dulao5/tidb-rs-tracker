package domains

// The TiFlash replica option of the plan domains (findbest "plan", explain "plan" and
// "analyze"; tidb-rs specs/DEF.MPP-mpp-planner/spec.md §6.2, part MP0 of the TiFlash / MPP
// planner): a record names the tables that have a TiFlash replica, the session's
// tidb_isolation_read_engines and a pinned tiflash_fine_grained_shuffle_stream_count.
//
//   - The tables: the "tables" record takes the same list as its second argument, so the
//     table definitions it records carry the replica (`tiflash_replica` in the TableInfo JSON,
//     {"Count": 1, "Available": true}), and a replay that builds its mock infoschema from them
//     gets the same TiFlash access paths. The "plan" / "analyze" records of those tables carry
//     the list in their options (the generator's infoschema is keyed by DDLs and list).
//   - Engines: "" keeps the session default (tikv,tiflash,tidb); otherwise the value is set
//     with SetSystemVar (validated and normalized as SET SESSION does).
//   - StreamCount: required (non-zero) in every record with TiFlash tables. With Go's default
//     0 the planner's setupFineGrainedShuffle asks the cluster for the TiFlash nodes' logical
//     CPU count (optimizer.go:586-604, through PD and the diagnostics service), which the mock
//     environment does not have; a positive value is used as it is, -1 turns the fine-grained
//     shuffle off. The path that reads the cluster is compared on a real cluster (the weekly
//     `tiflash` part).
//
// Records with TiFlash tables are generated after all others of their domain (the existing
// records and the random numbers they consume stay byte-identical), between a "tables" record
// with the list and a "tables" record without it.

import (
	"fmt"
	"maps"

	"github.com/pingcap/tidb/pkg/kv"
	"github.com/pingcap/tidb/pkg/sessionctx/variable"
	"github.com/pingcap/tidb/pkg/util/mock"
)

type tfOpts struct {
	TiFlash     []string `json:"tiflash,omitempty"`
	Engines     string   `json:"engines,omitempty"`
	StreamCount int64    `json:"stream_count,omitempty"`
}

// tfApply sets the record's engines and stream count on the shared context; the returned
// function restores them.
func tfApply(sctx *mock.Context, o tfOpts) (func(), error) {
	if len(o.TiFlash) > 0 && o.StreamCount == 0 {
		return nil, fmt.Errorf("a record with TiFlash tables %v must pin stream_count "+
			"(tiflash_fine_grained_shuffle_stream_count)", o.TiFlash)
	}
	vars := sctx.GetSessionVars()
	prevEngines := maps.Clone(vars.IsolationReadEngines)
	prevEnginesVar, hadEnginesVar := vars.GetSystemVar(variable.TiDBIsolationReadEngines)
	prevCount := vars.TiFlashFineGrainedShuffleStreamCount
	restore := func() {
		if hadEnginesVar {
			_ = vars.SetSystemVar(variable.TiDBIsolationReadEngines, prevEnginesVar)
		}
		vars.IsolationReadEngines = prevEngines
		vars.TiFlashFineGrainedShuffleStreamCount = prevCount
	}
	if o.Engines != "" {
		if err := vars.SetSystemVar(variable.TiDBIsolationReadEngines, o.Engines); err != nil {
			restore()
			return nil, err
		}
	}
	if o.StreamCount != 0 {
		vars.TiFlashFineGrainedShuffleStreamCount = o.StreamCount
	}
	return restore, nil
}

// tfEngines: the isolation read engines of the context, for the generator's checks.
func tfEngines(sctx *mock.Context) []string {
	out := []string{}
	for _, st := range []kv.StoreType{kv.TiKV, kv.TiFlash, kv.TiDB} {
		if _, ok := sctx.GetSessionVars().IsolationReadEngines[st]; ok {
			out = append(out, st.Name())
		}
	}
	return out
}

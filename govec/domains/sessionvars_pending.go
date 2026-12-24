// Block D05.2 functions no sessionvars op covers, with the reason (generated from
// data/func_blocks.tsv, then edited). The block is done (data/blocks_done.tsv): each entry is
// ported without a record of its own (Rust unit tests), or owned by another block and listed
// in that block's tasks.md in tidb-rs.

package domains

func sessionvarsExempt() map[string]string {
	const (
		toSession = "ported (crates/sessionctx/src/cursor.rs, tidb-rs#1332 / TRY-DETACH): the cursor tracker of the session (pkg/session/cursor, server-side cursors " +
			"of COM_STMT_FETCH); unit-tested in tidb-sessionctx and tidb-session"
		hook  = "ported (crates/sessionctx/src/variable, unit test): a helper of the SET hooks; no sessionvars op lists it"
		state = "ported (crates/sessionctx/src/variable, unit test): session state no sessionvars op returns"
	)
	return map[string]string{
		"NewTracker":                             toSession,
		"cursorHandle.Close":                     toSession,
		"cursorHandle.GetState":                  toSession,
		"cursorHandle.ID":                        toSession,
		"cursorTracker.GetCursor":                toSession,
		"cursorTracker.NewCursor":                toSession,
		"cursorTracker.RangeCursor":              toSession,
		"cursorTracker.remove":                   toSession,
		"NewTxnReadTS":                           state,
		"TxnReadTS.PeakTxnReadTS":                state,
		"SessionVars.ChooseMppVersion":           state,
		"SessionVars.IsAutocommit":               state,
		"SessionVars.SetReplicaRead":             state,
		"SessionVars.Status":                     state,
		// Read the clock (time.Since); the Rust port takes `now` (unit test).
		"SessionVars.GetExecuteDuration":   "ported (lazy_text.rs, unit test): reads the clock (time.Since); the Rust port takes `now`",
		"SessionVars.GetTotalCostDuration": "ported (lazy_text.rs, unit test): reads the clock (time.Since); the Rust port takes `now`",
		"PartitionPruneMode.Update":        hook,
		"PartitionPruneMode.Valid":         hook,
		"RuntimeFilterModeStringToMode":    hook,
		"RuntimeFilterTypeStringToType":    hook,
		"ToRuntimeFilterType":              hook,
		"ValidTiFlashPreAggMode":           hook,
		"validateReadConsistencyLevel":     hook,
		"setTiFlashComputeDispatchPolicy":  hook,
		"parseTSFromNumberOrTime":          hook,
		"setReadStaleness":                 hook,
		"setSnapshotTS":                    hook,
		"setTxnReadTS":                     hook,
	}
}

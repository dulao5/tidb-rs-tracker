package domains

func distsqlExempt() map[string]string {
	ex := map[string]string{
		"WithSQLKvExecCounterInterceptor": "ported as L2 no-op (D07.3 spec §7 item 6): Top SQL is not recorded and client-rust has no RPC interceptor; covered by tidb-rs crates/store/src/distsql/tests.rs",
		"pkg/distsql/distsql.go:init":     "ported L2 (tidb-rs crates/store/src/distsql/mod.rs get_system_endian, D07.3 spec §3.3): the endian probe is the compile-time cfg(target_endian), no unsafe runtime init; nothing a record could compare on one target",
	}

	// The 20 functions of D07.3 spec §3.3 other than init left the block (DEF.MPP, X, D12.14) in
	// data/func_blocks.tsv.

	// D00.3 leaf utility pkg/util/ppcpuusage/cpuusages.go (7 functions, ported whole with D07.3 part 1)
	for _, f := range []string{
		"pkg/util/ppcpuusage/cpuusages.go:CPUUsages.Reset",
		"pkg/util/ppcpuusage/cpuusages.go:SQLCPUUsages.SetCPUUsages",
		"pkg/util/ppcpuusage/cpuusages.go:SQLCPUUsages.MergeTidbCPUTime",
		"pkg/util/ppcpuusage/cpuusages.go:SQLCPUUsages.MergeTikvCPUTime",
		"pkg/util/ppcpuusage/cpuusages.go:SQLCPUUsages.GetCPUUsages",
		"pkg/util/ppcpuusage/cpuusages.go:SQLCPUUsages.AllocNewSQLID",
		"pkg/util/ppcpuusage/cpuusages.go:SQLCPUUsages.ResetCPUTimes",
	} {
		ex[f] = "ported (tidb-rs crates/execdetails/src/ppcpuusage.rs, D07.3 spec §2.2): mutex-guarded CPU usage accumulator; covered by unit tests (cpu_usages_lifecycle)"
	}

	// D00.3 leaf utility pkg/util/resourcegrouptag/resource_group_tag.go (3 remaining functions; GetResourceGroupLabelByKey is in request_builder)
	for _, f := range []string{
		"pkg/util/resourcegrouptag/resource_group_tag.go:EncodeResourceGroupTag",
		"pkg/util/resourcegrouptag/resource_group_tag.go:DecodeResourceGroupTag",
		"pkg/util/resourcegrouptag/resource_group_tag.go:GetFirstKeyFromRequest",
	} {
		ex[f] = "ported (tidb-rs crates/store/src/util/resourcegrouptag.rs, D07.3 spec §2.2, #416): proto tag encode/decode and first-key extractor; covered by unit tests"
	}

	return ex
}

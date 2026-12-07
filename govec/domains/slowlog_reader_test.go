package domains

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pingcap/tidb/pkg/session"
)

// blockedFieldsRecord is a slow log record as the tidb-rs slow log writer writes it
// (SessionVars.SlowLogFormat of Go's TestSlowLogFormat inputs) when six of its fields were
// not collected: they are left out and listed in the "# Blocked_fields:" line before
// "# Succ:" (tidb-rs spec D14.2 §5.4, the slow log writer). The tidb-rs test
// slow_query_reader_ignores_blocked_fields_line checks that the Rust writer produces
// exactly this text; keep the two copies equal.
const blockedFieldsRecord = `# Txn_start_ts: 406649736972468225
# Keyspace_name: keyspace_a
# Keyspace_ID: 1
# User@Host: root[root] @ 192.168.0.1 [192.168.0.1]
# Conn_ID: 1
# Session_alias: aliasabc
# Exec_retry_time: 5.1 Exec_retry_count: 3
# Query_time: 1
# Compile_time: 0.00000001
# Rewrite_time: 0.000000003 Preproc_subqueries: 2 Preproc_subqueries_time: 0.000000002
# Optimize_time: 0.00000001
# Wait_TS: 0.000000003
# Process_time: 2 Wait_time: 60 Backoff_time: 0.001 Request_count: 2 Process_keys: 20001 Total_keys: 10000
# DB: test
# Index_names: [t1:a,t2:b]
# Is_internal: true
# Digest: e5796985ccafe2f71126ed6c0ac939ffa015a8c0744a24b7aee6d587103fd2f7
# Stats: t1:123[1000;0][ID 1:allLoaded,ID 2:allLoaded][ID 2:allEvicted,ID 3:onlyCmsEvicted],t2:pseudo[10000;0]
# Num_cop_tasks: 10
# Cop_proc_avg: 1 Cop_proc_p90: 2 Cop_proc_max: 3 Cop_proc_addr: 10.6.131.78
# Cop_wait_avg: 0.01 Cop_wait_p90: 0.02 Cop_wait_max: 0.03 Cop_wait_addr: 10.6.131.79
# Cop_backoff_regionMiss_total_times: 200 Cop_backoff_regionMiss_total_time: 0.2 Cop_backoff_regionMiss_max_time: 0.2 Cop_backoff_regionMiss_max_addr: 127.0.0.1 Cop_backoff_regionMiss_avg_time: 0.2 Cop_backoff_regionMiss_p90_time: 0.2
# Cop_backoff_rpcPD_total_times: 200 Cop_backoff_rpcPD_total_time: 0.2 Cop_backoff_rpcPD_max_time: 0.2 Cop_backoff_rpcPD_max_addr: 127.0.0.1 Cop_backoff_rpcPD_avg_time: 0.2 Cop_backoff_rpcPD_p90_time: 0.2
# Cop_backoff_rpcTiKV_total_times: 200 Cop_backoff_rpcTiKV_total_time: 0.2 Cop_backoff_rpcTiKV_max_time: 0.2 Cop_backoff_rpcTiKV_max_addr: 127.0.0.1 Cop_backoff_rpcTiKV_avg_time: 0.2 Cop_backoff_rpcTiKV_p90_time: 0.2
# Prepared: true
# Plan_from_cache: true
# Plan_from_binding: true
# Has_more_results: true
# Write_sql_response_total: 1
# Result_rows: 12345
# Blocked_fields: Parse_time,Mem_max,Disk_max,KV_total,PD_total,Backoff_total
# Succ: true
# IsExplicitTxn: true
# IsSyncStatsFailed: false
# IsWriteCacheTable: true
# Resource_group: rg1
# Request_unit_read: 50
# Request_unit_write: 100.56
# Time_queued_by_rc: 0.134
# Storage_from_kv: true
# Storage_from_mpp: false
select * from t;`

// TestSlowQueryReaderIgnoresBlockedFieldsLine reads a slow log file holding
// blockedFieldsRecord with Go v8.5.8's information_schema.slow_query reader, in a session of
// a bootstrapped mockstore (testkit needs the intest build tag, which govec does not use):
// the "# Blocked_fields:" line is a field the reader does not know (splitByColon gives one
// field, setColumnValue skips it), so the record is read without an error or a warning, and
// the fields it leaves out read as their defaults.
func TestSlowQueryReaderIgnoresBlockedFieldsLine(t *testing.T) {
	se, err := session.CreateSession4Test(systableEnv().store)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	ctx := context.Background()
	query := func(sql string) [][]string {
		rss, err := se.Execute(ctx, sql)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		if len(rss) == 0 {
			return nil
		}
		rows, err := session.ResultSetToStringSlice(ctx, se, rss[0])
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return rows
	}
	path := filepath.Join(t.TempDir(), "tidb-slow.log")
	content := "# Time: 2019-04-28T15:24:04.309074+08:00\n" + blockedFieldsRecord + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	query("set @@tidb_slow_query_file='" + path + "'")
	query("set @@time_zone='+08:00'")
	rows := query("select Time, Query_time, Parse_time, Mem_max, Disk_max, KV_total, PD_total, " +
		"Backoff_total, Write_sql_response_total, Result_rows, Succ, Request_unit_read, " +
		"Storage_from_kv, Digest, Query from information_schema.slow_query")
	if warns := se.GetSessionVars().StmtCtx.GetWarnings(); len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	var got []string
	for _, r := range rows {
		got = append(got, strings.Join(r, " "))
	}
	want := []string{"2019-04-28 15:24:04.309074 1 0 0 0 0 0 0 1 12345 1 50 1 " +
		"e5796985ccafe2f71126ed6c0ac939ffa015a8c0744a24b7aee6d587103fd2f7 select * from t;"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanModuleAndMerge(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "internal", "sample")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package sample

type Box[T any] struct{}

func Top() {}
func (b *Box[T]) Get() int { return 0 }
func (Box[T]) Val() {}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "sample.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "sample_test.go"), []byte("package sample\nfunc TestIgnore() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rows, err := scanModule("client-go", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3: %+v", len(rows), rows)
	}
	want := []struct {
		sym, kind string
		start     int
	}{
		{"Top", "func", 5},
		{"Box.Get", "method", 6},
		{"Box.Val", "method", 7},
	}
	for i, w := range want {
		if rows[i].symbol != w.sym || rows[i].kind != w.kind || rows[i].startLine != w.start {
			t.Errorf("row[%d] = (%s, %s, %d), want (%s, %s, %d)",
				i, rows[i].symbol, rows[i].kind, rows[i].startLine, w.sym, w.kind, w.start)
		}
		if rows[i].pkg != "internal/sample" || rows[i].file != "internal/sample/sample.go" {
			t.Errorf("row[%d] pkg/file = %s / %s", i, rows[i].pkg, rows[i].file)
		}
	}

	// Verify writeTSV and readExisting round-trip manual audit columns.
	rows[0].calledFromTiDB = true
	rows[0].status = "mapped"
	rows[0].rustLoc = "src/sample.rs:10"
	rows[0].fidelity = "L1"
	rows[0].note = "exact\tport\nline"
	rows[1].status = "gap"
	rows[1].impact = "correctness"
	rows[1].priority = "P1"
	rows[1].note = "missing"
	rows[2].status = "X"
	rows[2].note = "unused helper"

	tsvPath := filepath.Join(dir, "out.tsv")
	f, err := os.Create(tsvPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTSV(f, rows); err != nil {
		t.Fatal(err)
	}
	f.Close()

	prev, err := readExisting(tsvPath)
	if err != nil {
		t.Fatal(err)
	}
	k0 := rowKey{"client-go", "internal/sample/sample.go", "Top", 5}
	got0, ok := prev[k0]
	if !ok {
		t.Fatalf("missing key %+v", k0)
	}
	if got0.status != "mapped" || got0.rustLoc != "src/sample.rs:10" || got0.fidelity != "L1" {
		t.Errorf("round-trip mismatch: %+v", got0)
	}
	if strings.ContainsAny(got0.note, "\t\n\r") {
		t.Errorf("note was not sanitized: %q", got0.note)
	}
}

func TestFindTiDBImporterPatternsCoversPkgAndCmd(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"pkg/store/s.go": `package store
import _ "github.com/tikv/client-go/v2/tikv"
`,
		"cmd/tidb-server/main.go": `package main
import _ "github.com/tikv/pd/client"
`,
		"cmd/tidb-server/main_test.go": `package main
import _ "github.com/tikv/client-go/v2/rawkv"
`,
		"pkg/unrelated/u.go": `package unrelated
import "fmt"
var _ = fmt.Sprint
`,
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := findTiDBImporterPatterns(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"./cmd/tidb-server", "./pkg/store"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("findTiDBImporterPatterns = %v, want %v", got, want)
	}
	if !isTiDBPkgPath("github.com/pingcap/tidb/pkg/store") || !isTiDBPkgPath("github.com/pingcap/tidb/cmd/tidb-server") {
		t.Errorf("isTiDBPkgPath should accept both pkg/ and cmd/")
	}
	if isTiDBPkgPath("github.com/tikv/client-go/v2/tikv") {
		t.Errorf("isTiDBPkgPath should reject client-go")
	}
}

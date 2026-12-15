package main

// Tables that only exist at run time in Go: the error registry filled by every
// package's init (terror.ErrClassToMySQLCodes) and the error prototypes of
// util/dbterror. This file links the tidb-server package set so the registry
// is the one tidb-server freezes with terror.RegisterFinish.

import (
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/pingcap/errors"

	"github.com/dulao5/tidb-rs-tracker/govec/internal/protos"
)

func genRegistry() {
	e := &emitter{}
	e.header("pkg/parser/terror/terror.go")
	e.p("use crate::errors::ErrCode;\nuse crate::gomap::GoMap;\nuse crate::terror::ErrClass;\n\n")
	e.p("/// ErrClassToMySQLCodes is the map of ErrClass to code-set.\n///\n")
	e.p("/// Generated from the registry of a process linking the package set of Go\n")
	e.p("/// `cmd/tidb-server` v8.5.8 after init (what `terror.RegisterFinish` freezes).\n")
	e.p("pub static ErrClassToMySQLCodes: GoMap<ErrClass, &[ErrCode]> = GoMap::new(&[\n")
	n := 0
	for _, cc := range protos.RegistrySnapshot() {
		codes := cc[1].([]int)
		var parts []string
		for _, c := range codes {
			parts = append(parts, fmt.Sprint(c))
		}
		n += len(codes)
		e.p("    (ErrClass(%d), &[%s]),\n", cc[0].(int), strings.Join(parts, ", "))
	}
	e.p("]);\n")
	e.write("terror_registry.rs")
	fmt.Fprintf(os.Stderr, "  %d codes\n", n)
}

// redactPos reads the unexported redactArgsPos of a prototype.
func redactPos(e *errors.Error) []int {
	f := reflect.ValueOf(e).Elem().FieldByName("redactArgsPos")
	var out []int
	for i := 0; i < f.Len(); i++ {
		out = append(out, int(f.Index(i).Int()))
	}
	return out
}

// rustPkgPath maps the Go import names used in util/dbterror to Rust paths.
var rustPkgPath = map[string]string{"mysql": "errno", "errno": "errno", "parser_mysql": "mysql"}

func genProtos(tidbDir string) {
	type pf struct{ dir, file, rs, goPath string }
	for _, f := range []pf{
		{"pkg/util/dbterror", "ddl_terror.go", "dbterror/ddl_terror.rs", "pkg/util/dbterror/ddl_terror.go"},
		{"pkg/util/dbterror/exeerrors", "errors.go", "dbterror/exeerrors.rs", "pkg/util/dbterror/exeerrors/errors.go"},
		{"pkg/util/dbterror/plannererrors", "planner_terror.go", "dbterror/plannererrors.rs", "pkg/util/dbterror/plannererrors/planner_terror.go"},
	} {
		p := load(filepath.Join(tidbDir, f.dir))
		e := &emitter{}
		e.header(f.goPath)
		e.p("use std::sync::LazyLock;\n\n#[allow(unused_imports)]\nuse crate::dbterror::*;\nuse crate::errors::Error;\nuse crate::mysql::ErrMessage;\n#[allow(unused_imports)]\nuse crate::{errno, mysql};\n")
		n := 0
		var names []string
		for _, d := range p.files[f.file].Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				for i, id := range vs.Names {
					if !isProto(vs.Values[i]) {
						fmt.Fprintf(os.Stderr, "  skipped %s (not an error prototype)\n", id.Name)
						continue
					}
					call := vs.Values[i].(*ast.CallExpr)
					sel := call.Fun.(*ast.SelectorExpr)
					class := ""
					switch x := sel.X.(type) {
					case *ast.Ident:
						class = x.Name
					case *ast.SelectorExpr:
						class = x.Sel.Name
					}
					key := f.goPath + ":" + id.Name
					proto, ok := protos.Vars[key]
					if !ok {
						panic("rsgen: prototype " + key + " missing from internal/protos/protos_list.go; run rsgen -protos")
					}
					code := codeExpr(call.Args[0], int(proto.Code()))
					e.p("\n")
					rustDoc(e, "", vs.Doc)
					switch sel.Sel.Name {
					case "NewStd":
						e.p("pub static %s: LazyLock<Error> = LazyLock::new(|| %s.new_std(%s));\n", id.Name, class, code)
					case "NewStdErr":
						pos := redactPos(proto)
						var ps []string
						for _, x := range pos {
							ps = append(ps, fmt.Sprint(x))
						}
						e.p("pub static %s: LazyLock<Error> = LazyLock::new(|| {\n    %s.new_std_err(%s, &ErrMessage::new(%s, &[%s]))\n});\n",
							id.Name, class, code, rustStr(proto.MessageTemplate()), strings.Join(ps, ", "))
					default:
						panic("rsgen: prototype " + key + ": unsupported constructor " + sel.Sel.Name)
					}
					n++
					names = append(names, id.Name)
				}
			}
		}
		e.p("\n/// Every prototype of this file by Go name, in source order (for tests and tools).\n")
		e.p("pub static ALL: &[(&str, &LazyLock<Error>)] = &[\n")
		for _, nm := range names {
			e.p("    (%q, &%s),\n", nm, nm)
		}
		e.p("];\n")
		e.write(f.rs)
		fmt.Fprintf(os.Stderr, "  %d prototypes\n", n)
	}
}

// codeExpr renders the code argument: the constant's name when it is a
// selector on a known package, else the literal value.
func codeExpr(x ast.Expr, v int) string {
	if sel, ok := x.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok {
			if rp, ok := rustPkgPath[id.Name]; ok {
				return rp + "::" + sel.Sel.Name
			}
		}
	}
	return fmt.Sprint(v)
}

// genUnicode emits the Go unicode range tables that parser/mysql uses
// (RangeGraph, unicode.IsDigit) as Rust data for gostd::unicode.
func genUnicode() {
	e := &emitter{}
	e.header("$GOROOT/src/unicode/tables.go")
	e.p("use super::{Range16, Range32, RangeTable};\n")
	names := []string{"Nd", "No", "Mn", "Me", "Mc", "Pc", "Pd", "Ps", "Pe", "Pi", "Pf", "Po", "Sm", "Sc", "Sk", "So", "Lu", "Lt", "Nl", "Ll", "Lm", "Lo"}
	n := 0
	for _, name := range names {
		t := unicode.Categories[name]
		e.p("\n/// `unicode.%s` (Go %s).\npub static %s: RangeTable = RangeTable {\n    r16: &[\n", name, runtime.Version(), name)
		for _, r := range t.R16 {
			e.p("        Range16 { lo: 0x%04x, hi: 0x%04x, stride: %d },\n", r.Lo, r.Hi, r.Stride)
			n++
		}
		e.p("    ],\n    r32: &[\n")
		for _, r := range t.R32 {
			e.p("        Range32 { lo: 0x%x, hi: 0x%x, stride: %d },\n", r.Lo, r.Hi, r.Stride)
			n++
		}
		e.p("    ],\n    latin_offset: %d,\n};\n", t.LatinOffset)
	}
	// strconv.IsPrint as ranges of printable runes (strconv's own tables are
	// unexported; the ranges are computed by calling IsPrint on every rune).
	e.p("\n/// Runes for which Go's `strconv.IsPrint` is true, as inclusive ranges (Go %s).\n", runtime.Version())
	e.p("pub static IS_PRINT: &[(u32, u32)] = &[\n")
	start := -1
	for r := 0; r <= unicode.MaxRune+1; r++ {
		p := r <= unicode.MaxRune && strconv.IsPrint(rune(r))
		if p && start < 0 {
			start = r
		} else if !p && start >= 0 {
			e.p("    (0x%x, 0x%x),\n", start, r-1)
			n++
			start = -1
		}
	}
	e.p("];\n")
	// unicode.CaseRanges (exported) for ToUpper / ToLower / ToTitle.
	e.p("\n/// `unicode.CaseRanges` (Go %s): `(lo, hi, [upper, lower, title] deltas)`; a delta of\n/// `UPPER_LOWER` (`unicode.UpperLower`) alternates upper and lower case.\n", runtime.Version())
	e.p("pub static CASE_RANGES: &[(u32, u32, [i32; 3])] = &[\n")
	for _, c := range unicode.CaseRanges {
		e.p("    (0x%04x, 0x%04x, [%d, %d, %d]),\n", c.Lo, c.Hi, c.Delta[0], c.Delta[1], c.Delta[2])
		n++
	}
	e.p("];\n")
	// unicode.SimpleFold uses asciiFold and caseOrbit (unexported) before falling
	// back to ToLower / ToUpper. The table lists every rune whose SimpleFold is not
	// that fallback (computed by calling SimpleFold on every rune), so the Rust
	// SimpleFold equals Go's by construction.
	e.p("\n/// Runes whose `unicode.SimpleFold` is not `ToLower(r)` (or `ToUpper(r)` when `ToLower(r) == r`):\n/// Go's `asciiFold` and `caseOrbit` (Go %s), as `(rune, SimpleFold(rune))`.\n", runtime.Version())
	e.p("pub static FOLD_ORBIT: &[(u32, u32)] = &[\n")
	for r := rune(0); r <= unicode.MaxRune; r++ {
		fallback := unicode.ToLower(r)
		if fallback == r {
			fallback = unicode.ToUpper(r)
		}
		if f := unicode.SimpleFold(r); f != fallback {
			e.p("    (0x%04x, 0x%04x),\n", r, f)
			n++
		}
	}
	e.p("];\n")
	e.write("gostd/unicode_tables.rs")
	fmt.Fprintf(os.Stderr, "  %d ranges\n", n)
}

// genUnicodeRegexp emits Go's full unicode.Categories, unicode.Scripts,
// unicode.FoldCategory, unicode.FoldScript, and canonicalized unicode.CategoryAliases
// for gostd::regexp::syntax (Go go1.25.12).
func genUnicodeRegexp() {
	e := &emitter{}
	e.header("$GOROOT/src/unicode/tables.go")
	e.p("#[rustfmt::skip]\nuse super::{Range16, Range32, RangeTable};\n")

	// Collect unique *unicode.RangeTable instances in deterministic order.
	type tabEntry struct {
		id string
		t  *unicode.RangeTable
	}
	seen := map[*unicode.RangeTable]string{}
	var tabs []tabEntry
	register := func(prefix string, m map[string]*unicode.RangeTable) []string {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			t := m[k]
			if t == nil {
				continue
			}
			if _, ok := seen[t]; !ok {
				id := fmt.Sprintf("T_%s_%s", prefix, strings.ReplaceAll(k, "-", "_"))
				seen[t] = id
				tabs = append(tabs, tabEntry{id: id, t: t})
			}
		}
		return keys
	}
	catKeys := register("CAT", unicode.Categories)
	scrKeys := register("SCR", unicode.Scripts)
	fcatKeys := register("FCAT", unicode.FoldCategory)
	fscrKeys := register("FSCR", unicode.FoldScript)

	emitRange16 := func(r unicode.Range16) string {
		return fmt.Sprintf("Range16{lo:0x%x,hi:0x%x,stride:%d}", r.Lo, r.Hi, r.Stride)
	}
	emitRange32 := func(r unicode.Range32) string {
		return fmt.Sprintf("Range32{lo:0x%x,hi:0x%x,stride:%d}", r.Lo, r.Hi, r.Stride)
	}
	n := 0
	for _, te := range tabs {
		e.p("\n#[rustfmt::skip]\nstatic %s: RangeTable = RangeTable {\n    r16: &[", te.id)
		for i, r := range te.t.R16 {
			if i > 0 {
				e.p(", ")
			}
			e.p("%s", emitRange16(r))
			n++
		}
		e.p("],\n    r32: &[")
		for i, r := range te.t.R32 {
			if i > 0 {
				e.p(", ")
			}
			e.p("%s", emitRange32(r))
			n++
		}
		e.p("],\n    latin_offset: %d,\n};\n", te.t.LatinOffset)
	}

	emitMap := func(rustName string, keys []string, m map[string]*unicode.RangeTable) {
		e.p("\n#[rustfmt::skip]\npub static %s: &[(&str, &RangeTable)] = &[\n", rustName)
		for _, k := range keys {
			if t := m[k]; t != nil {
				e.p("    (%q, &%s),\n", k, seen[t])
			}
		}
		e.p("];\n")
	}
	emitMap("CATEGORIES", catKeys, unicode.Categories)
	emitMap("SCRIPTS", scrKeys, unicode.Scripts)
	emitMap("FOLD_CATEGORY", fcatKeys, unicode.FoldCategory)
	emitMap("FOLD_SCRIPT", fscrKeys, unicode.FoldScript)

	// Canonicalized unicode.CategoryAliases (matching regexp/syntax/parse.go canonicalName:
	// leading uppercase, rest lowercase, stripping '_', '-', ' ').
	canonical := func(name string) string {
		var b strings.Builder
		first := true
		for i := 0; i < len(name); i++ {
			c := name[i]
			switch {
			case c == '_' || c == '-' || c == ' ':
				continue
			case first:
				if 'a' <= c && c <= 'z' {
					c -= 'a' - 'A'
				}
				first = false
			default:
				if 'A' <= c && c <= 'Z' {
					c += 'a' - 'A'
				}
			}
			b.WriteByte(c)
		}
		return b.String()
	}
	aliasMap := map[string]string{}
	for k, v := range unicode.CategoryAliases {
		aliasMap[canonical(k)] = v
	}
	aliasKeys := make([]string, 0, len(aliasMap))
	for k := range aliasMap {
		aliasKeys = append(aliasKeys, k)
	}
	sort.Strings(aliasKeys)
	e.p("\n#[rustfmt::skip]\npub static CATEGORY_ALIASES: &[(&str, &str)] = &[\n")
	for _, k := range aliasKeys {
		e.p("    (%q, %q),\n", k, aliasMap[k])
	}
	e.p("];\n")

	e.write("gostd/unicode_regexp_tables.rs")
	fmt.Fprintf(os.Stderr, "  %d regexp unicode ranges (%d unique tables)\n", n, len(tabs))
}

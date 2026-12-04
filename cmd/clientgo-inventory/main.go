// Command clientgo-inventory builds the closed-set function inventory of the
// pinned client-go (github.com/tikv/client-go/v2) and TiDB-called PD client
// (github.com/tikv/pd/client) modules for data/clientgo_funcs.tsv (#598).
//
// It walks every non-test .go file in -clientgo and -pdclient with go/parser
// (matching cmd/inventory's Func / Recv.Method naming), then uses
// golang.org/x/tools/go/packages over -tidb to compute exact called_from_tidb
// (yes/no) reachability from TiDB's non-test pkg/ packages (including calls
// through package-level interfaces and type aliases).
//
// Output TSV columns:
//
//	module pkg file symbol kind start_line end_line lines called_from_tidb status rust_loc fidelity impact priority note
//
// With -merge <existing.tsv>, manual audit columns (status..note) are preserved
// for matching (module, file, symbol, start_line) rows; newly discovered rows
// start as status=todo.
package main

import (
	"bufio"
	"encoding/csv"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	clientGoMod = "github.com/tikv/client-go/v2"
	pdClientMod = "github.com/tikv/pd/client"
)

var header = []string{
	"module", "pkg", "file", "symbol", "kind",
	"start_line", "end_line", "lines",
	"called_from_tidb", "status", "rust_loc", "fidelity", "impact", "priority", "note",
}

type funcRow struct {
	module, pkg, file, symbol, kind string
	startLine, endLine, lines       int
	calledFromTiDB                  bool
	status, rustLoc, fidelity       string
	impact, priority, note          string
}

type rowKey struct {
	module, file, symbol string
	startLine            int
}

type symKey struct {
	pkgPath string
	symbol  string
}

func main() {
	clientGoDir := flag.String("clientgo", "", "pinned client-go module directory")
	pdClientDir := flag.String("pdclient", "", "pinned pd/client module directory")
	tidbDir := flag.String("tidb", "", "pinned TiDB repository root (for called_from_tidb)")
	modfile := flag.String("modfile", "", "optional -modfile override for TiDB loading")
	mergeIn := flag.String("merge", "", "existing clientgo_funcs.tsv to preserve manual audit columns")
	outPath := flag.String("out", "", "output TSV path (default stdout)")
	flag.Parse()

	if *clientGoDir == "" || *pdClientDir == "" {
		log.Fatal("-clientgo and -pdclient are required")
	}

	cgRows, err := scanModule("client-go", *clientGoDir)
	if err != nil {
		log.Fatalf("scan client-go: %v", err)
	}
	pdRows, err := scanModule("pd-client", *pdClientDir)
	if err != nil {
		log.Fatalf("scan pd-client: %v", err)
	}

	var calledCG, calledPD map[symKey]bool
	if *tidbDir != "" {
		calledCG, calledPD, err = computeTiDBReachability(*tidbDir, *modfile)
		if err != nil {
			log.Fatalf("reachability: %v", err)
		}
	}

	var all []funcRow
	for _, r := range cgRows {
		pkgPath := joinImportPath(clientGoMod, r.pkg)
		r.calledFromTiDB = calledCG[symKey{pkgPath, r.symbol}]
		r.status = "todo"
		all = append(all, r)
	}
	// Closed set (#598): every non-test client-go function, plus the PD-client
	// functions TiDB v8.5.8 calls.
	for _, r := range pdRows {
		pkgPath := joinImportPath(pdClientMod, r.pkg)
		if *tidbDir == "" || calledPD[symKey{pkgPath, r.symbol}] {
			r.calledFromTiDB = calledPD[symKey{pkgPath, r.symbol}]
			r.status = "todo"
			all = append(all, r)
		}
	}

	if *mergeIn != "" {
		prev, err := readExisting(*mergeIn)
		if err != nil {
			log.Fatalf("merge %s: %v", *mergeIn, err)
		}
		for i := range all {
			k := rowKey{all[i].module, all[i].file, all[i].symbol, all[i].startLine}
			if old, ok := prev[k]; ok {
				all[i].status = old.status
				all[i].rustLoc = old.rustLoc
				all[i].fidelity = old.fidelity
				all[i].impact = old.impact
				all[i].priority = old.priority
				all[i].note = old.note
			}
		}
	}

	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.module != b.module {
			return a.module < b.module
		}
		if a.pkg != b.pkg {
			return a.pkg < b.pkg
		}
		if a.file != b.file {
			return a.file < b.file
		}
		if a.startLine != b.startLine {
			return a.startLine < b.startLine
		}
		return a.symbol < b.symbol
	})

	var out io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		out = f
	}
	if err := writeTSV(out, all); err != nil {
		log.Fatal(err)
	}
	cgCalled := 0
	pdCount := 0
	for _, r := range all {
		if r.module == "client-go" && r.calledFromTiDB {
			cgCalled++
		}
		if r.module == "pd-client" {
			pdCount++
		}
	}
	log.Printf("wrote %d rows: client-go=%d (called_from_tidb=%d), pd-client=%d",
		len(all), len(cgRows), cgCalled, pdCount)
}

func joinImportPath(mod, pkg string) string {
	if pkg == "." || pkg == "" {
		return mod
	}
	return mod + "/" + pkg
}

// scanModule extracts every function/method declaration from all non-test .go
// files under dir.
func scanModule(modName, dir string) ([]funcRow, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	var rows []funcRow
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(abs, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		pkg := filepath.ToSlash(filepath.Dir(rel))
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			sym, kind := fn.Name.Name, "func"
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				sym, kind = recvName(fn.Recv.List[0].Type)+"."+sym, "method"
			}
			start, end := fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line
			rows = append(rows, funcRow{
				module:    modName,
				pkg:       pkg,
				file:      rel,
				symbol:    sym,
				kind:      kind,
				startLine: start,
				endLine:   end,
				lines:     end - start + 1,
			})
		}
		return nil
	})
	return rows, err
}

func recvName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvName(t.X)
	case *ast.IndexExpr:
		return recvName(t.X)
	case *ast.IndexListExpr:
		return recvName(t.X)
	case *ast.ParenExpr:
		return recvName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return "?"
}

// computeTiDBReachability loads TiDB packages under pkg/ and cmd/ that import
// client-go or pd/client plus all client-go and pd/client packages, collects
// direct calls from TiDB (including interface method calls expanded to
// implementing concrete methods), and propagates reachability through
// client-go's internal call graph (including init() and package-level var
// initializers/aliases in *ast.GenDecl).
func computeTiDBReachability(tidbRoot, modfile string) (map[symKey]bool, map[symKey]bool, error) {
	absRoot, err := filepath.Abs(tidbRoot)
	if err != nil {
		return nil, nil, err
	}
	tidbPkgs, err := findTiDBImporterPatterns(absRoot)
	if err != nil {
		return nil, nil, err
	}
	patterns := append([]string{}, tidbPkgs...)
	patterns = append(patterns, clientGoMod+"/...", pdClientMod+"/...")

	var flags []string
	if modfile != "" {
		absMod, err := filepath.Abs(modfile)
		if err != nil {
			return nil, nil, err
		}
		flags = append(flags, "-modfile="+absMod)
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedImports | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:        absRoot,
		BuildFlags: flags,
		Tests:      false,
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, nil, err
	}

	// Collect all loaded packages (including transitive deps) for interface impl resolution.
	allPkgs := map[string]*packages.Package{}
	packages.Visit(pkgs, func(p *packages.Package) bool {
		if p.PkgPath != "" {
			allPkgs[p.PkgPath] = p
		}
		return true
	}, nil)

	// Index every concrete type implementing methods in client-go and pd-client.
	type concreteType struct {
		pkgPath string
		typ     types.Type // pointer to named type (also covers value receiver methods)
		name    string
	}
	var cgTypes, pdTypes []concreteType
	for pkgPath, p := range allPkgs {
		if p.Types == nil {
			continue
		}
		isCG := pkgPath == clientGoMod || strings.HasPrefix(pkgPath, clientGoMod+"/")
		isPD := pkgPath == pdClientMod || strings.HasPrefix(pkgPath, pdClientMod+"/")
		if !isCG && !isPD {
			continue
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}
			if _, isIface := named.Underlying().(*types.Interface); isIface {
				continue
			}
			ct := concreteType{pkgPath: pkgPath, typ: types.NewPointer(named), name: named.Obj().Name()}
			if isCG {
				cgTypes = append(cgTypes, ct)
			} else {
				pdTypes = append(pdTypes, ct)
			}
		}
	}

	allTypes := make([]concreteType, 0, len(cgTypes)+len(pdTypes))
	allTypes = append(allTypes, cgTypes...)
	allTypes = append(allTypes, pdTypes...)

	resolveInterfaceMethod := func(fn *types.Func) []symKey {
		sig, ok := fn.Type().(*types.Signature)
		if !ok || sig.Recv() == nil {
			return nil
		}
		iface, ok := sig.Recv().Type().Underlying().(*types.Interface)
		if !ok {
			return nil
		}
		var out []symKey
		for _, ct := range allTypes {
			if !types.Implements(ct.typ, iface) {
				continue
			}
			sel := types.NewMethodSet(ct.typ).Lookup(fn.Pkg(), fn.Name())
			if sel == nil {
				continue
			}
			m, ok := sel.Obj().(*types.Func)
			if !ok || m.Pkg() == nil {
				continue
			}
			if k, ok := concreteFuncKey(m); ok {
				out = append(out, k)
			}
		}
		return out
	}

	// Build internal call graph for client-go and direct TiDB seeds.
	cgSeeds := map[symKey]bool{}
	pdDirect := map[symKey]bool{}
	cgAdj := map[symKey][]symKey{}
	cgToPD := map[symKey][]symKey{}

	recordRef := func(obj types.Object, addCG func(symKey), addPD func(symKey)) {
		fn, ok := obj.(*types.Func)
		if !ok || fn.Pkg() == nil {
			return
		}
		fn = fn.Origin()
		pkgPath := fn.Pkg().Path()
		isCG := pkgPath == clientGoMod || strings.HasPrefix(pkgPath, clientGoMod+"/")
		isPD := pkgPath == pdClientMod || strings.HasPrefix(pkgPath, pdClientMod+"/")
		if !isCG && !isPD {
			return
		}
		if k, ok := concreteFuncKey(fn); ok {
			if isCG {
				addCG(k)
			} else {
				addPD(k)
			}
			return
		}
		// Interface method: expand to implementing concrete methods across both
		// client-go (e.g. CodecPDClient implementing pd.Client) and pd-client.
		for _, k := range resolveInterfaceMethod(fn) {
			if k.pkgPath == clientGoMod || strings.HasPrefix(k.pkgPath, clientGoMod+"/") {
				addCG(k)
			} else if k.pkgPath == pdClientMod || strings.HasPrefix(k.pkgPath, pdClientMod+"/") {
				addPD(k)
			}
		}
	}

	// Collect client-go packages transitively imported by TiDB so package-level
	// init() and var initializers (*ast.GenDecl) in those packages are seeded.
	tidbImportedCGPkgs := map[string]bool{}
	for _, p := range pkgs {
		if !isTiDBPkgPath(p.PkgPath) {
			continue
		}
		packages.Visit([]*packages.Package{p}, func(dep *packages.Package) bool {
			if dep.PkgPath == clientGoMod || strings.HasPrefix(dep.PkgPath, clientGoMod+"/") {
				tidbImportedCGPkgs[dep.PkgPath] = true
			}
			return true
		}, nil)
	}

	const pkgInitSym = "<pkg-init>"

	for _, p := range pkgs {
		if p.TypesInfo == nil || p.PkgPath == "" {
			continue
		}
		isTiDB := isTiDBPkgPath(p.PkgPath)
		isCG := p.PkgPath == clientGoMod || strings.HasPrefix(p.PkgPath, clientGoMod+"/")
		if !isTiDB && !isCG {
			continue
		}
		if isTiDB {
			for _, obj := range p.TypesInfo.Uses {
				recordRef(obj, func(k symKey) { cgSeeds[k] = true }, func(k symKey) { pdDirect[k] = true })
			}
			continue
		}
		pkgInitKey := symKey{p.PkgPath, pkgInitSym}
		if tidbImportedCGPkgs[p.PkgPath] {
			cgSeeds[pkgInitKey] = true
		}
		// Inside client-go: map each declared func/method and package-level
		// var initializer/alias (*ast.GenDecl) to its callees.
		for _, f := range p.Syntax {
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					fromSym := d.Name.Name
					if d.Recv != nil && len(d.Recv.List) == 1 {
						fromSym = recvName(d.Recv.List[0].Type) + "." + fromSym
					}
					from := symKey{p.PkgPath, fromSym}
					// Package init functions run when the package is initialized.
					if fromSym == "init" {
						cgAdj[pkgInitKey] = append(cgAdj[pkgInitKey], from)
					}
					inspectRefs(d, p.TypesInfo, recordRef,
						func(k symKey) { cgAdj[from] = append(cgAdj[from], k) },
						func(k symKey) { cgToPD[from] = append(cgToPD[from], k) },
					)
				case *ast.GenDecl:
					if d.Tok != token.VAR {
						continue
					}
					inspectRefs(d, p.TypesInfo, recordRef,
						func(k symKey) { cgAdj[pkgInitKey] = append(cgAdj[pkgInitKey], k) },
						func(k symKey) { cgToPD[pkgInitKey] = append(cgToPD[pkgInitKey], k) },
					)
				}
			}
		}
	}

	// BFS across client-go from TiDB seeds; reaching any function in a package
	// also activates that package's init() and var initializers (<pkg-init>).
	calledCG := map[symKey]bool{}
	var queue []symKey
	enqueue := func(k symKey) {
		if !calledCG[k] {
			calledCG[k] = true
			queue = append(queue, k)
		}
	}
	for k := range cgSeeds {
		enqueue(k)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.symbol != pkgInitSym {
			enqueue(symKey{cur.pkgPath, pkgInitSym})
		}
		for _, next := range cgAdj[cur] {
			enqueue(next)
		}
	}

	// PD client functions called by TiDB directly OR via TiDB-reachable client-go paths.
	calledPD := map[symKey]bool{}
	for k := range pdDirect {
		calledPD[k] = true
	}
	for cgFn := range calledCG {
		for _, pdFn := range cgToPD[cgFn] {
			calledPD[pdFn] = true
		}
	}
	return calledCG, calledPD, nil
}

func concreteFuncKey(fn *types.Func) (symKey, bool) {
	if fn.Pkg() == nil {
		return symKey{}, false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return symKey{}, false
	}
	if sig.Recv() == nil {
		return symKey{fn.Pkg().Path(), fn.Name()}, true
	}
	t := sig.Recv().Type()
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return symKey{}, false
	}
	if _, isIface := named.Underlying().(*types.Interface); isIface {
		return symKey{}, false
	}
	return symKey{fn.Pkg().Path(), named.Obj().Name() + "." + fn.Name()}, true
}

func isTiDBPkgPath(pkgPath string) bool {
	return strings.HasPrefix(pkgPath, "github.com/pingcap/tidb/pkg/") ||
		strings.HasPrefix(pkgPath, "github.com/pingcap/tidb/cmd/")
}

func inspectRefs(
	node ast.Node,
	info *types.Info,
	recordRef func(types.Object, func(symKey), func(symKey)),
	addCG func(symKey),
	addPD func(symKey),
) {
	ast.Inspect(node, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if obj := info.Uses[id]; obj != nil {
			recordRef(obj, addCG, addPD)
		}
		return true
	})
}

// findTiDBImporterPatterns returns ./pkg/... and ./cmd/... directory patterns
// for TiDB packages whose non-test .go files import client-go or pd/client.
func findTiDBImporterPatterns(tidbRoot string) ([]string, error) {
	seen := map[string]bool{}
	for _, sub := range []string{"pkg", "cmd"} {
		subRoot := filepath.Join(tidbRoot, sub)
		if _, err := os.Stat(subRoot); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(subRoot, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				n := d.Name()
				if n == "testdata" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
			if err != nil {
				return nil
			}
			for _, imp := range f.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if path == clientGoMod || strings.HasPrefix(path, clientGoMod+"/") ||
					path == pdClientMod || strings.HasPrefix(path, pdClientMod+"/") {
					relDir, err := filepath.Rel(tidbRoot, filepath.Dir(p))
					if err == nil {
						seen["./"+filepath.ToSlash(relDir)] = true
					}
					break
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

func readExisting(path string) (map[rowKey]funcRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	idx := map[string]int{}
	for i, col := range rows[0] {
		idx[col] = i
	}
	get := func(rec []string, name string) string {
		if i, ok := idx[name]; ok && i < len(rec) {
			return rec[i]
		}
		return ""
	}
	out := map[rowKey]funcRow{}
	for _, rec := range rows[1:] {
		sl, _ := strconv.Atoi(get(rec, "start_line"))
		k := rowKey{get(rec, "module"), get(rec, "file"), get(rec, "symbol"), sl}
		out[k] = funcRow{
			status:   get(rec, "status"),
			rustLoc:  get(rec, "rust_loc"),
			fidelity: get(rec, "fidelity"),
			impact:   get(rec, "impact"),
			priority: get(rec, "priority"),
			note:     get(rec, "note"),
		}
	}
	return out, nil
}

func writeTSV(w io.Writer, rows []funcRow) error {
	bw := bufio.NewWriter(w)
	defer bw.Flush()
	fmt.Fprintln(bw, strings.Join(header, "\t"))
	for _, r := range rows {
		called := "no"
		if r.calledFromTiDB {
			called = "yes"
		}
		fields := []string{
			r.module, r.pkg, r.file, r.symbol, r.kind,
			strconv.Itoa(r.startLine), strconv.Itoa(r.endLine), strconv.Itoa(r.lines),
			called, r.status, r.rustLoc, r.fidelity, r.impact, r.priority, cleanField(r.note),
		}
		fmt.Fprintln(bw, strings.Join(fields, "\t"))
	}
	return bw.Flush()
}

func cleanField(s string) string {
	s = strings.ReplaceAll(s, "\t", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "\r", " ")
}

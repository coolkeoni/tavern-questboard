package skills

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"

	"questbot/internal/board"
	"questbot/internal/chain"
)

// Audit reviews the on-chain source of the packages a quest names, looking
// for known Gno pitfalls (from the Gno security guide). Gno is close enough
// to Go that go/parser reads it, so the checks run on the AST, not on regexes.
type Audit struct{}

func (Audit) Tag() string { return "audit" }
func (Audit) Describe() string {
	return "reviews realms named in the quest for known Gno security pitfalls"
}
func (Audit) Accepts(q board.Quest) bool { return len(PkgPaths(q.Description+" "+q.Title)) > 0 }

// Finding is one issue.
type Finding struct {
	Sev  string // HIGH, MEDIUM, LOW, INFO
	File string
	Line int
	Fn   string
	Msg  string
}

var sevRank = map[string]int{"HIGH": 0, "MEDIUM": 1, "LOW": 2, "INFO": 3}

// Result is the outcome of auditing one package.
type Result struct {
	Pkg         string
	Files       int
	Lines       int
	Entrypoints []string
	TestFiles   int
	Findings    []Finding
	ParseErrors []string
}

func (Audit) Do(ctx context.Context, c *chain.Client, q board.Quest) (string, error) {
	pkgs := PkgPaths(q.Description + " " + q.Title)
	if len(pkgs) == 0 {
		return "", errors.New("quest names no gno.land package")
	}
	if len(pkgs) > 3 {
		pkgs = pkgs[:3]
	}
	var parts []string
	for _, p := range pkgs {
		src, err := fetch(ctx, c, p)
		if err != nil {
			parts = append(parts, fmt.Sprintf("%s: could not read source (%v)", p, err))
			continue
		}
		parts = append(parts, AuditSource(p, src).Report(1800/len(pkgs)))
	}
	out := strings.Join(parts, "\n\n")
	out += "\n\nMethod: questbot AST checks for known Gno pitfalls (payments, interrealm identity, Render injection, state exposure). Automated triage, not a full manual audit."
	return truncate(out, 2000), nil
}

func fetch(ctx context.Context, c *chain.Client, pkg string) (map[string]string, error) {
	files, err := c.Files(ctx, pkg)
	if err != nil {
		return nil, err
	}
	src := map[string]string{}
	for _, f := range files {
		if !strings.HasSuffix(f, ".gno") {
			continue
		}
		body, err := c.File(ctx, pkg, f)
		if err != nil {
			return nil, err
		}
		src[f] = body
	}
	if len(src) == 0 {
		return nil, errors.New("no .gno files")
	}
	return src, nil
}

// AuditSource runs every check over a package's files (name -> source).
func AuditSource(pkg string, files map[string]string) Result {
	r := Result{Pkg: pkg}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)

	fset := token.NewFileSet()
	var parsed []*ast.File
	var parsedNames []string
	mapVars := map[string]bool{}
	for _, n := range names {
		src := files[n]
		r.Files++
		r.Lines += strings.Count(src, "\n") + 1
		if strings.HasSuffix(n, "_test.gno") || strings.HasSuffix(n, "_filetest.gno") {
			r.TestFiles++
			continue
		}
		f, err := parser.ParseFile(fset, n, src, parser.ParseComments)
		if err != nil {
			r.ParseErrors = append(r.ParseErrors, n)
			continue
		}
		parsed = append(parsed, f)
		parsedNames = append(parsedNames, n)
		collectMapVars(f, mapVars)
	}
	isRealm := strings.HasPrefix(pkg, "gno.land/r/")
	for i, f := range parsed {
		checkFile(fset, parsedNames[i], f, isRealm, mapVars, &r)
	}
	if r.TestFiles == 0 {
		r.Findings = append(r.Findings, Finding{Sev: "INFO", Msg: "no _test.gno or filetests published with the package"})
	}
	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if sevRank[a.Sev] != sevRank[b.Sev] {
			return sevRank[a.Sev] < sevRank[b.Sev]
		}
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	sort.Strings(r.Entrypoints)
	return r
}

func collectMapVars(f *ast.File, out map[string]bool) {
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, s := range gd.Specs {
			vs := s.(*ast.ValueSpec)
			isMap := false
			if _, ok := vs.Type.(*ast.MapType); ok {
				isMap = true
			}
			for _, v := range vs.Values {
				if cl, ok := v.(*ast.CompositeLit); ok {
					if _, ok := cl.Type.(*ast.MapType); ok {
						isMap = true
					}
				}
				if ce, ok := v.(*ast.CallExpr); ok && identName(ce.Fun) == "make" && len(ce.Args) > 0 {
					if _, ok := ce.Args[0].(*ast.MapType); ok {
						isMap = true
					}
				}
			}
			if isMap {
				for _, n := range vs.Names {
					out[n.Name] = true
				}
			}
		}
	}
}

func identName(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// selName returns "X.Sel" for a selector call target, or "Sel" if X is complex.
func selName(e ast.Expr) (x, sel string) {
	se, ok := e.(*ast.SelectorExpr)
	if !ok {
		return "", identName(e)
	}
	return identName(se.X), se.Sel.Name
}

// crossingParam returns the name of fn's `realm` parameter if it is a
// crossing function: a top-level func whose first parameter is of type realm.
// Methods never cross, so a realm parameter on a method is an ordinary value
// handed in by the caller (and checking IsCurrent on it is meaningful).
func crossingParam(fn *ast.FuncDecl) (string, bool) {
	if fn.Recv != nil || fn.Type.Params == nil || len(fn.Type.Params.List) == 0 {
		return "", false
	}
	p := fn.Type.Params.List[0]
	if identName(p.Type) != "realm" {
		return "", false
	}
	if len(p.Names) == 0 {
		return "_", true
	}
	return p.Names[0].Name, true
}

func checkFile(fset *token.FileSet, name string, f *ast.File, isRealm bool, mapVars map[string]bool, r *Result) {
	importsSanitize := false
	for _, im := range f.Imports {
		if strings.Contains(im.Path.Value, "markdown/sanitize") || strings.Contains(im.Path.Value, "moul/md") {
			importsSanitize = true
		}
	}
	add := func(sev string, pos token.Pos, fn, msg string) {
		r.Findings = append(r.Findings, Finding{Sev: sev, File: name, Line: fset.Position(pos).Line, Fn: fn, Msg: msg})
	}

	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		fname := fn.Name.Name
		curName, crossing := crossingParam(fn)
		if crossing && fn.Recv == nil && ast.IsExported(fname) {
			r.Entrypoints = append(r.Entrypoints, fname)
		}

		// Exported function handing out a mutable tree from realm state.
		if isRealm && ast.IsExported(fname) && fn.Type.Results != nil {
			for _, res := range fn.Type.Results.List {
				if st, ok := res.Type.(*ast.StarExpr); ok {
					if x, sel := selName(st.X); x == "avl" && sel == "Tree" {
						add("HIGH", res.Pos(), fname, "returns *avl.Tree from realm state; callers can mutate it under this realm's authority. Return values or a read-only view")
					}
				}
			}
		}

		var originSend, isUser, isUserCall token.Pos
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				x, sel := selName(n.Fun)
				switch sel {
				case "OriginSend":
					if originSend == token.NoPos {
						originSend = n.Pos()
					}
				case "IsUser":
					isUser = n.Pos()
				case "IsUserCall":
					isUserCall = n.Pos()
				case "PreviousRealm":
					if crossing && x == "unsafe" {
						add("HIGH", n.Pos(), fname, "unsafe.PreviousRealm() inside a crossing function answers from the frame stack; use "+curName+".Previous()")
					}
				case "IsCurrent":
					if crossing && x == curName {
						add("LOW", n.Pos(), fname, curName+".IsCurrent() is always true inside a crossing function; the guard does nothing")
					}
				case "GetCoins":
					add("LOW", n.Pos(), fname, "GetCoins reads every denom an address holds (third parties can grow it); use GetCoin(addr, denom)")
				}
			case *ast.RangeStmt:
				if fname == "Render" && mapVars[identName(n.X)] {
					add("LOW", n.Pos(), fname, "Render ranges over map "+identName(n.X)+"; prefer avl.Tree for growing keyed state")
				}
			case *ast.BinaryExpr:
				if fname == "Render" && n.Op == token.ADD && !importsSanitize && (identName(n.X) == "path" || identName(n.Y) == "path") {
					add("MEDIUM", n.Pos(), fname, "Render concatenates the raw path into markdown; sanitize it (gno.land/p/nt/markdown/sanitize/v0)")
				}
			}
			return true
		})
		if originSend != token.NoPos {
			switch {
			case isUserCall != token.NoPos:
				// correct pairing
			case isUser != token.NoPos:
				add("HIGH", isUser, fname, "payment check uses IsUser() with OriginSend(); IsUser accepts `maketx run` scripts that can consume the coins first. Use cur.Previous().IsUserCall()")
			default:
				add("MEDIUM", originSend, fname, "OriginSend() read without an IsUserCall() guard; an intermediate realm can present coins it already took")
			}
		}
	}

	// Hard-coded addresses are worth a look (admin keys, treasuries).
	ast.Inspect(f, func(n ast.Node) bool {
		bl, ok := n.(*ast.BasicLit)
		if ok && bl.Kind == token.STRING {
			v := strings.Trim(bl.Value, "\"`")
			if strings.HasPrefix(v, "g1") && len(v) == 40 {
				add("INFO", bl.Pos(), "", "hard-coded address "+v[:10]+"…; check who controls it")
			}
		}
		return true
	})
}

// Report renders a compact, deterministic text report of at most max bytes.
func (r Result) Report(max int) string {
	var high, med, low int
	for _, f := range r.Findings {
		switch f.Sev {
		case "HIGH":
			high++
		case "MEDIUM":
			med++
		case "LOW":
			low++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Audit of %s: %d files, %d lines, %d public entrypoints.\n", r.Pkg, r.Files, r.Lines, len(r.Entrypoints))
	if high+med+low == 0 {
		b.WriteString("Verdict: no known pitfalls found.\n")
	} else {
		fmt.Fprintf(&b, "Verdict: %d high, %d medium, %d low.\n", high, med, low)
	}
	for _, f := range r.Findings {
		loc := f.File
		if f.Line > 0 {
			loc += fmt.Sprintf(":%d", f.Line)
		}
		if f.Fn != "" {
			loc += " " + f.Fn
		}
		if loc != "" {
			loc = " " + loc
		}
		fmt.Fprintf(&b, "- [%s]%s: %s\n", f.Sev, loc, f.Msg)
	}
	if len(r.Entrypoints) > 0 {
		b.WriteString("Entrypoints: " + strings.Join(r.Entrypoints, ", ") + "\n")
	}
	if len(r.ParseErrors) > 0 {
		b.WriteString("Not parsed: " + strings.Join(r.ParseErrors, ", ") + "\n")
	}
	return truncate(strings.TrimSpace(b.String()), max)
}

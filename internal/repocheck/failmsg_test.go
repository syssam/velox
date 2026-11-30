package repocheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestFailuresPrintWant requires a test failure whose condition compares
// with a wanted value to print that value, as the Google Go style guide
// asks: a reader of the failure sees got and want without opening the test.
// It checks the form `if got != want { t.Errorf(...) }` and
// `if !f(got, want) { t.Errorf(...) }`, where the wanted side is named
// want…, in every module. A golden-file diff, whose message names -update,
// is exempt.
func TestFailuresPrintWant(t *testing.T) {
	root := repoRoot()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")):
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(p, "_test.go"):
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, pos := range failuresWithoutWant(f) {
			rel, _ := filepath.Rel(root, fset.Position(pos).Filename)
			t.Errorf("%s:%d: the failure does not print the wanted value its condition compares with",
				rel, fset.Position(pos).Line)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestFailuresWithoutWant checks the detector TestFailuresPrintWant uses.
func TestFailuresWithoutWant(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{`if got != want { t.Errorf("got %v", got) }`, 1},
		{`if got != want { t.Errorf("got %v, want %v", got, want) }`, 0},
		{`if got != tc.want { t.Fatalf("f() = %v", got) }`, 1},
		{`if got != tc.want { t.Fatalf("f() = %v (%v)", got, tc.want) }`, 0},
		{`if !reflect.DeepEqual(got, wantArgs) { t.Errorf("%v", got) }`, 1},
		{`if !strings.Contains(got, want) { t.Errorf("%s\nlacks %s", got, want) }`, 0},
		{`if got != want { t.Errorf("differs from %s; run go test -update", path) }`, 0},
		{`if got != 3 { t.Errorf("got %d", got) }`, 0},
		{`if got != other { t.Errorf("got %d", got) }`, 0},
	} {
		src := "package p\nfunc f() {\n" + tc.body + "\n}\n"
		f, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(failuresWithoutWant(f)); got != tc.want {
			t.Errorf("failuresWithoutWant(%s) = %d failures, want %d", tc.body, got, tc.want)
		}
	}
}

// failuresWithoutWant returns the position of each t.Errorf or t.Fatalf
// that opens an if's body, whose condition compares with a want… value,
// and whose message neither names want nor prints that value.
func failuresWithoutWant(f *ast.File) []token.Pos {
	var out []token.Pos
	ast.Inspect(f, func(n ast.Node) bool {
		is, ok := n.(*ast.IfStmt)
		if !ok || len(is.Body.List) == 0 {
			return true
		}
		want := comparedWant(is.Cond)
		if want == "" {
			return true
		}
		call := failureCall(is.Body.List[0])
		if call == nil {
			return true
		}
		format, ok := call.Args[0].(*ast.BasicLit)
		if !ok || strings.Contains(format.Value, "want") || strings.Contains(format.Value, "-update") {
			return true
		}
		for _, a := range call.Args[1:] {
			if mentions(a, want) {
				return true
			}
		}
		out = append(out, call.Pos())
		return true
	})
	return out
}

// failureCall returns s as a call of a method Errorf or Fatalf with a
// format, or nil.
func failureCall(s ast.Stmt) *ast.CallExpr {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return nil
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Errorf" && sel.Sel.Name != "Fatalf") {
		return nil
	}
	return call
}

// comparedWant returns the wanted side's name of `a != want…` or
// `!f(a, want…)`, or "".
func comparedWant(cond ast.Expr) string {
	if u, ok := cond.(*ast.UnaryExpr); ok && u.Op == token.NOT {
		if c, ok := u.X.(*ast.CallExpr); ok && len(c.Args) == 2 {
			return wantName(c.Args[1])
		}
		return ""
	}
	if be, ok := cond.(*ast.BinaryExpr); ok && be.Op == token.NEQ {
		return wantName(be.Y)
	}
	return ""
}

// wantName returns e's name when it is an identifier or a field named
// want…, or "".
func wantName(e ast.Expr) string {
	var name string
	switch e := e.(type) {
	case *ast.Ident:
		name = e.Name
	case *ast.SelectorExpr:
		name = e.Sel.Name
	}
	if strings.HasPrefix(strings.ToLower(name), "want") {
		return name
	}
	return ""
}

// mentions reports whether e uses an identifier called name.
func mentions(e ast.Expr, name string) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}

package repocheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// egmCitation is a citation in an EGM.md file: a Go file, relative to the
// EGM.md's directory or else to the repository's root, and what in it the
// claim rests on, as
// [dberr.go:walk] or [paginate.go:(*Connection).Page, cursor.go:check].
var egmCitation = regexp.MustCompile(`\[([A-Za-z0-9_./-]+\.go):([^\]]+)\]`)

// TestEGMCitations: every Go file and declaration an EGM.md cites exists,
// so a contract cannot go on citing code that was renamed, moved or
// deleted. A citation names a declaration (Name), a method by its name
// alone or with its type (M, T.M or (*T).M), a struct field (T.F), or the
// file's package clause ("package doc", "package name", "var block"). The
// declaration is in the cited file, or in another file of its package that
// the cited file uses it from.
func TestEGMCitations(t *testing.T) {
	root := repoRoot()
	decls := map[string]map[string]bool{} // a Go file's names, by path
	n := 0
	for _, egm := range egmFiles(t, root) {
		data, err := os.ReadFile(egm)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, egm)
		dir := filepath.Dir(egm)
		for _, m := range egmCitation.FindAllStringSubmatch(string(data), -1) {
			file := m[1]
			for sym := range strings.SplitSeq(m[2], ", ") {
				// "cache.go:runContext" after a comma names another file.
				if f, s, ok := strings.Cut(sym, ":"); ok && strings.HasSuffix(f, ".go") {
					file, sym = f, s
				}
				n++
				path := filepath.Join(dir, file)
				if _, err := os.Stat(path); err != nil {
					path = filepath.Join(root, file) // a path from the repository's root
				}
				names, err := goNames(decls, path)
				if err != nil {
					t.Errorf("%s cites %s, which does not exist", rel, file)
					continue
				}
				sym = strings.TrimSpace(sym)
				if !citesDecl(names, sym) && !citesDecl(packageNames(t, decls, filepath.Dir(path)), sym) {
					t.Errorf("%s cites %s:%s, which neither %s nor its package declares", rel, file, sym, file)
				}
			}
		}
	}
	if n < 1000 {
		t.Errorf("read %d citations; the EGM.md files hold about 2000", n)
	}
}

// egmFiles returns the repository's EGM.md files, outside dot directories
// (agents' worktrees), testdata and docs/history.
func egmFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" || p == filepath.Join(root, "docs", "history")) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "EGM.md" {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// goNames returns the names the Go file at path declares: its package
// clause as "package doc" and "package <name>", each top-level
// declaration, and each method and struct field or interface method as
// "T.M". It caches what it parsed in decls.
func goNames(decls map[string]map[string]bool, path string) (map[string]bool, error) {
	if names, ok := decls[path]; ok {
		return names, nil
	}
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{"package doc": true, "package " + f.Name.Name: true}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				names[d.Name.Name] = true
				continue
			}
			names[receiverType(d.Recv.List[0].Type)+"."+d.Name.Name] = true
			names[d.Name.Name] = true
		case *ast.GenDecl:
			if d.Tok == token.VAR || d.Tok == token.CONST {
				names[strings.ToLower(d.Tok.String())+" block"] = true
			}
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					names[s.Name.Name] = true
					for _, m := range members(s.Type) {
						names[s.Name.Name+"."+m] = true
					}
				case *ast.ValueSpec:
					for _, id := range s.Names {
						names[id.Name] = true
					}
				}
			}
		}
	}
	decls[path] = names
	return names, nil
}

// packageNames returns the names the non-test Go files in dir declare, as
// goNames gives them, cached in decls under dir.
func packageNames(t *testing.T, decls map[string]map[string]bool, dir string) map[string]bool {
	t.Helper()
	if names, ok := decls[dir]; ok {
		return names
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		fn, err := goNames(decls, f)
		if err != nil {
			t.Fatal(err)
		}
		for n := range fn {
			names[n] = true
		}
	}
	decls[dir] = names
	return names
}

// receiverType is the name of a method's receiver type, without a pointer or
// type parameters.
func receiverType(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}

// members are the field names of a struct type and the method names of an
// interface type.
func members(e ast.Expr) []string {
	var list *ast.FieldList
	switch x := e.(type) {
	case *ast.StructType:
		list = x.Fields
	case *ast.InterfaceType:
		list = x.Methods
	default:
		return nil
	}
	var out []string
	for _, f := range list.List {
		for _, id := range f.Names {
			out = append(out, id.Name)
		}
	}
	return out
}

// citesDecl reports whether sym, a citation's symbol, is one of names:
// "(*T).M" is read as "T.M".
func citesDecl(names map[string]bool, sym string) bool {
	if rest, ok := strings.CutPrefix(sym, "(*"); ok {
		if t, m, ok := strings.Cut(rest, ")."); ok {
			sym = t + "." + m
		}
	}
	return names[sym]
}

// egmVersion is a mention of a generated-code version in an EGM.md, with
// its package when qualified: veloxgql.GeneratedCodeIsVersion35.
var egmVersion = regexp.MustCompile(`(\w+\.)?GeneratedCodeIsVersion(\d+)`)

// egmVersionConst is the declaration of a generated-code version.
var egmVersionConst = regexp.MustCompile(`(?m)^const GeneratedCodeIsVersion(\d+) = true$`)

// TestEGMVersions: every generated-code version an EGM.md names is the one
// declared now: veloxgql's when it is qualified so or the EGM.md is under
// contrib/graphql, velox's otherwise. A contract that names an old version
// tells an agent the wrong constant to look for.
func TestEGMVersions(t *testing.T) {
	root := repoRoot()
	declared := func(file string) string {
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		m := egmVersionConst.FindSubmatch(data)
		if m == nil {
			t.Fatalf("%s declares no GeneratedCodeIsVersionN", file)
		}
		return string(m[1])
	}
	velox, gql := declared("doc.go"), declared("contrib/graphql/veloxgql/doc.go")
	for _, egm := range egmFiles(t, root) {
		data, err := os.ReadFile(egm)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, egm)
		underGQL := strings.HasPrefix(filepath.ToSlash(rel), "contrib/graphql/")
		for _, m := range egmVersion.FindAllStringSubmatch(string(data), -1) {
			want := velox
			if m[1] == "veloxgql." || m[1] == "" && underGQL {
				want = gql
			}
			if m[2] != want {
				t.Errorf("%s names %s; the version is %s", rel, m[0], want)
			}
		}
	}
}

// egmLink is a Markdown link to another EGM.md, as a parent's
// [`./desc/EGM.md`](./desc/EGM.md).
var egmLink = regexp.MustCompile(`\]\(([^)\s]*EGM\.md)\)`)

// TestEGMLinks: every EGM.md an EGM.md links to exists, so the tree of
// contracts, each directory's linking its subdirectories', has no dead
// branch.
func TestEGMLinks(t *testing.T) {
	root := repoRoot()
	for _, egm := range egmFiles(t, root) {
		data, err := os.ReadFile(egm)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, egm)
		for _, m := range egmLink.FindAllStringSubmatch(string(data), -1) {
			if _, err := os.Stat(filepath.Join(filepath.Dir(egm), m[1])); err != nil {
				t.Errorf("%s links to %s, which does not exist", rel, m[1])
			}
		}
	}
}

// egmConstValue is a constant's value an EGM.md writes beside a citation of
// it, as "`Version = 11` [loadjson.go:Version]" or "`[plugin.go:ModelVersion]`
// = 3": the name, then the value.
var egmConstValue = regexp.MustCompile("`(\\w+) = (\\d+)`|`\\[[A-Za-z0-9_./-]+\\.go:(\\w+)\\]` = (\\d+)")

// TestEGMConstValues: a number an EGM.md gives as a cited constant's value,
// on the same line as the citation, is the constant's value in the cited
// file, as velox-gen's GeneratedCodeVersion and loadjson's Version.
func TestEGMConstValues(t *testing.T) {
	root := repoRoot()
	n := 0
	for _, egm := range egmFiles(t, root) {
		data, err := os.ReadFile(egm)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, egm)
		for line := range strings.SplitSeq(string(data), "\n") {
			for _, v := range egmConstValue.FindAllStringSubmatch(line, -1) {
				name, val := v[1]+v[3], v[2]+v[4]
				file := citedFile(line, name)
				if file == "" {
					continue // not a cited constant
				}
				path := filepath.Join(filepath.Dir(egm), file)
				if _, err := os.Stat(path); err != nil {
					path = filepath.Join(root, file)
				}
				got, ok := intConst(t, path, name)
				if !ok {
					t.Errorf("%s gives %s = %s, but %s declares no integer constant %s", rel, name, val, file, name)
					continue
				}
				n++
				if got != val {
					t.Errorf("%s gives %s = %s; %s declares %s", rel, name, val, file, got)
				}
			}
		}
	}
	if n < 4 {
		t.Errorf("checked %d constant values; the EGM.md files give at least 4", n)
	}
}

// citedFile is the Go file a citation on line names for name, or "".
func citedFile(line, name string) string {
	for _, m := range egmCitation.FindAllStringSubmatch(line, -1) {
		for sym := range strings.SplitSeq(m[2], ", ") {
			if strings.TrimSpace(sym) == name {
				return m[1]
			}
		}
	}
	return ""
}

// intConst is the value of the integer constant name the Go file at path
// declares, as written.
func intConst(t *testing.T, path, name string) (string, bool) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			for i, id := range vs.Names {
				if id.Name != name || i >= len(vs.Values) {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.INT {
					return lit.Value, true
				}
			}
		}
	}
	return "", false
}

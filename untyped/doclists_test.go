package untyped_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/syssam/velox/untyped"
)

// TestMethodListsMatch: the method list in the doc comment of each of the
// package's type aliases names exactly the type's exported methods, so the
// lists cannot drift from the code.
func TestMethodListsMatch(t *testing.T) {
	types := map[string]reflect.Type{
		"Table":       reflect.TypeFor[untyped.Table](),
		"Rows":        reflect.TypeFor[untyped.Rows](),
		"TableQuery":  reflect.TypeFor[untyped.TableQuery](),
		"TableInsert": reflect.TypeFor[untyped.TableInsert](),
		"TableUpdate": reflect.TypeFor[untyped.TableUpdate](),
		"TableDelete": reflect.TypeFor[untyped.TableDelete](),
	}
	f, err := parser.ParseFile(token.NewFileSet(), "untyped.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	listed := regexp.MustCompile(`(?m)^\t([A-Z][A-Za-z0-9]*)\(`)
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.TYPE || g.Doc == nil {
			continue
		}
		name := g.Specs[0].(*ast.TypeSpec).Name.Name
		typ, ok := types[name]
		if !ok {
			continue
		}
		delete(types, name)
		var doc []string
		for _, m := range listed.FindAllStringSubmatch(g.Doc.Text(), -1) {
			doc = append(doc, m[1])
		}
		var have []string
		for m := range typ.Methods() {
			have = append(have, m.Name)
		}
		slices.Sort(doc)
		if !slices.Equal(doc, have) {
			var missing, extra []string
			for _, m := range have {
				if !slices.Contains(doc, m) {
					missing = append(missing, m)
				}
			}
			for _, m := range doc {
				if !slices.Contains(have, m) {
					extra = append(extra, m)
				}
			}
			t.Errorf("%s's doc lists no %s; lists %s, which it lacks", name, strings.Join(missing, ", "), strings.Join(extra, ", "))
		}
	}
	for name := range types {
		t.Errorf("%s: no doc comment found in untyped.go", name)
	}
}

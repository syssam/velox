package handlegen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// methodsOf returns the methods Generate writes on the handle type recv,
// sorted, with the source's struct fields of recv.
func methodsOf(t *testing.T, recv string) (methods map[string]*ast.FuncDecl, fields []string) {
	t.Helper()
	src, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "handles.go", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	methods = map[string]*ast.FuncDecl{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				continue
			}
			rt := d.Recv.List[0].Type
			if ix, ok := rt.(*ast.IndexListExpr); ok {
				rt = ix.X
			}
			if id, ok := rt.(*ast.Ident); ok && id.Name == recv {
				methods[d.Name.Name] = d
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				ts, ok := s.(*ast.TypeSpec)
				if !ok || ts.Name.Name != recv {
					continue
				}
				for _, fl := range ts.Type.(*ast.StructType).Fields.List {
					for _, n := range fl.Names {
						fields = append(fields, n.Name)
					}
				}
			}
		}
	}
	return methods, fields
}

// TestStringColMethods: Generate gives StringCol exactly the methods of a
// text column, so that a table edit that grants or drops one fails here, not
// only against a regenerated handles.go.
func TestStringColMethods(t *testing.T) {
	const want = "Asc Assign Between Contains ContainsFold Count CountDistinct Desc EQ EqualFold Fill GT GTE Get HasPrefix HasSuffix In InSelect LT LTE Like Max Min NEQ New NotIn NotInSelect Old Put Select Set SetPtr Value column"
	methods, fields := methodsOf(t, "StringCol")
	var got []string
	for name := range methods {
		got = append(got, name)
	}
	slices.Sort(got)
	if g := strings.Join(got, " "); g != want {
		t.Errorf("StringCol methods:\n got %s\nwant %s", g, want)
	}
	// Query.Values infers the value type from the blank field.
	if g := strings.Join(fields, " "); g != "_ I" {
		t.Errorf("StringCol fields %q, want the blank _ and I", g)
	}
	for name, d := range methods {
		if name != "column" && d.Doc == nil {
			t.Errorf("StringCol.%s has no doc comment", name)
		}
	}
}

// TestJSONColHasNoComparisons: an encoded column neither compares nor
// orders, and has no blank value field.
func TestJSONColHasNoComparisons(t *testing.T) {
	methods, fields := methodsOf(t, "JSONCol")
	for _, name := range []string{"EQ", "NEQ", "GT", "In", "Asc", "Desc", "Like"} {
		if _, ok := methods[name]; ok {
			t.Errorf("JSONCol.%s exists: a JSON document does not compare or order", name)
		}
	}
	for _, name := range []string{"Set", "Append", "Text", "HasKey", "Contains", "Len"} {
		if _, ok := methods[name]; !ok {
			t.Errorf("JSONCol.%s is missing", name)
		}
	}
	if g := strings.Join(fields, " "); g != "I" {
		t.Errorf("JSONCol fields %q, want I alone", g)
	}
}

package veloxotel_test

import (
	"database/sql/driver"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/syssam/velox/contrib/veloxotel"
	"github.com/syssam/velox/internal/testmodel"
)

// TestPublicAPI: the package's exported names are exactly these. A task that
// adds one adds it here.
func TestPublicAPI(t *testing.T) {
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	d, err := doc.NewFromFiles(fset, files, "github.com/syssam/velox/contrib/veloxotel")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	add := func(vs []*doc.Value) {
		for _, v := range vs {
			got = append(got, v.Names...)
		}
	}
	add(d.Consts)
	add(d.Vars)
	for _, ty := range d.Types {
		got = append(got, ty.Name)
		add(ty.Consts)
		add(ty.Vars)
		for _, f := range ty.Funcs {
			got = append(got, f.Name)
		}
		for _, m := range ty.Methods {
			got = append(got, ty.Name+"."+m.Name)
		}
	}
	for _, f := range d.Funcs {
		got = append(got, f.Name)
	}
	slices.Sort(got)
	want := []string{"Config", "Option", "Target"}
	if !slices.Equal(got, want) {
		t.Errorf("exported names %v, want %v", got, want)
	}
}

// TestConfigBooleans: each boolean is a verb and what it acts on: Omit turns
// off what is on by default, Record turns on what is off.
func TestConfigBooleans(t *testing.T) {
	ty := reflect.TypeFor[veloxotel.Config]()
	for f := range ty.Fields() {
		if f.Type.Kind() != reflect.Bool {
			continue
		}
		if !strings.HasPrefix(f.Name, "Omit") && !strings.HasPrefix(f.Name, "Record") {
			t.Errorf("Config.%s is a bool that starts with neither Omit nor Record", f.Name)
		}
	}
}

// TestOptionEffects: Option installs the around hooks, velox.WithCallers
// unless OmitCallers, and velox.WithSQLComment when App is set. Each of the
// four combinations shows in a span: the call site attributes when callers
// are on, the comment in the query text when App is set.
func TestOptionEffects(t *testing.T) {
	for _, c := range []struct {
		cfg     veloxotel.Config
		callers bool
		comment bool
	}{
		{veloxotel.Config{}, true, false},
		{veloxotel.Config{App: "a"}, true, true},
		{veloxotel.Config{OmitCallers: true}, false, false},
		{veloxotel.Config{App: "a", OmitCallers: true}, false, true},
	} {
		f := &fakeDB{rows: [][]driver.Value{invoiceRow(1)}}
		db, exp, _ := traced(t, f, c.cfg)
		if _, err := db.Query[testmodel.Invoice]().Where(I.Number.EQ("x")).Limit(1).All(ctx); err != nil {
			t.Fatal(err)
		}
		at := attrs(only(t, exp))
		if _, ok := at["code.file.path"]; ok != c.callers {
			t.Errorf("%+v: span has code.file.path = %v, want %v", c.cfg, ok, c.callers)
		}
		if got := strings.Contains(at["db.query.text"].AsString(), "/*app='a'"); got != c.comment {
			t.Errorf("%+v: db.query.text %q has the comment = %v, want %v", c.cfg, at["db.query.text"].AsString(), got, c.comment)
		}
	}
}

// TestOmitCallers: with App set, OmitCallers leaves the call site out of the
// spans and out of the SQL comment, so one shape is one text.
func TestOmitCallers(t *testing.T) {
	run := func(cfg veloxotel.Config) map[attribute.Key]attribute.Value {
		f := &fakeDB{rows: [][]driver.Value{invoiceRow(1)}}
		db, exp, _ := traced(t, f, cfg)
		if _, err := db.Query[testmodel.Invoice]().Where(I.Number.EQ("x")).Limit(1).All(ctx); err != nil {
			t.Fatal(err)
		}
		return attrs(only(t, exp))
	}
	off := run(veloxotel.Config{App: "billing", OmitCallers: true})
	for _, k := range []attribute.Key{"code.file.path", "code.line.number", "code.function.name"} {
		if _, ok := off[k]; ok {
			t.Errorf("OmitCallers: span has %s", k)
		}
	}
	text := off["db.query.text"].AsString()
	if !strings.HasSuffix(text, "/*app='billing'*/") || strings.Contains(text, "caller=") {
		t.Errorf("OmitCallers: db.query.text %q", text)
	}
	if text := run(veloxotel.Config{App: "billing"})["db.query.text"].AsString(); !strings.Contains(text, "caller='") {
		t.Errorf("default: db.query.text %q has no caller", text)
	}
}

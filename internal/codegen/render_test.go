package codegen

import (
	"bytes"
	"context"
	"flag"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the golden want/ files")

// goldenCases are the cases of testdata/golden, with the Config each is
// generated with.
var goldenCases = []struct {
	name string
	cfg  Config
}{
	{"minimal", Config{Package: "gen"}},
	{"blog", Config{Package: "gen", GenPath: "example.com/blog/gen", Bound: map[string]Bound{
		"Post": {Policy: true, Interceptors: true}, "Category": {Interceptors: true},
	}}},
	{"scoped", Config{Package: "gen", GenPath: "example.com/scoped/gen", Bound: map[string]Bound{
		"Task": {Policy: true, Hooks: true}, "Memo": {Policy: true}, "Tag": {Hooks: true},
	}}},
	// Mixins with behaviour, of the schema package and with the schema's own
	// (mixinbehaviour), and of a package of their own alone (mixinplain).
	// Config.Mixins is MixinBehaviour's.
	{"mixinbehaviour", Config{Package: "gen", GenPath: "example.com/mixinbehaviour/gen", Bound: map[string]Bound{
		"Project": {Policy: true},
	}}},
	{"mixinplain", Config{Package: "gen"}},
	// Edge schemas: Membership, which Add fills, and Follow, a relation to
	// its own schema whose note Add cannot fill.
	{"edgeschema", Config{Package: "gen"}},
}

// TestGolden loads each case's schema package, generates it and compares every
// file with want/. Run it with -update to write want/; it then records their
// shape (checkShape).
func TestGolden(t *testing.T) {
	if *update {
		defer checkShape(t)
	}
	for _, c := range goldenCases {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join("testdata", "golden", c.name)
			got, err := goldenGenerate(t, c.name, c.cfg)
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(dir, "want")
			if *update {
				if err := os.RemoveAll(want); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(want, 0o755); err != nil {
					t.Fatal(err)
				}
				for _, f := range got {
					p := filepath.Join(want, f.Name)
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, f.Data, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			var names, wanted []string
			for _, f := range got {
				names = append(names, f.Name)
			}
			err = filepath.WalkDir(want, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, err := filepath.Rel(want, p)
				wanted = append(wanted, filepath.ToSlash(rel))
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(names)
			slices.Sort(wanted)
			if !slices.Equal(names, wanted) {
				t.Fatalf("files %v, want %v", names, wanted)
			}
			for _, f := range got {
				w, err := os.ReadFile(filepath.Join(want, f.Name))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(f.Data, w) {
					t.Errorf("%s differs from want/%s at line %d", f.Name, f.Name, firstDiff(string(f.Data), string(w)))
				}
			}
		})
	}
}

// goldenGraph loads and builds the schema package of the golden case name.
func goldenGraph(t *testing.T, name string) *Graph {
	t.Helper()
	g, _ := goldenModule(t, name)
	return g
}

// goldenGenerate generates the golden case name with cfg, and the packages of
// the functions its schemas name, as velox-gen finds them.
func goldenGenerate(t *testing.T, name string, cfg Config) ([]File, error) {
	t.Helper()
	g, dir := goldenModule(t, name)
	funcs, err := NewCache().FuncPackages(t.Context(), dir, g, cfg, offline())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Funcs = funcs
	if cfg.Mixins, err = NewCache().MixinBehaviour(t.Context(), dir, "./schema", g, offline()); err != nil {
		t.Fatal(err)
	}
	// As velox-gen does: the entity tables are what the behaviour names.
	if cfg.Tables, _, err = NewCache().CheckBehaviour(t.Context(), dir, "./schema", g, cfg.Bound, cfg.Mixins, offline()); err != nil {
		t.Fatal(err)
	}
	return Generate(g, cfg)
}

// goldenModule loads and builds the schema package of the golden case name,
// in a module of its own, and returns the module's directory.
func goldenModule(t *testing.T, name string) (*Graph, string) {
	t.Helper()
	files := map[string]string{}
	matches, err := filepath.Glob(filepath.Join("testdata", "golden", name, "schema", "*.go"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no schema files: %v", err)
	}
	// A golden case may hold mixins' packages beside the schema, below
	// mixins/.
	others, _ := filepath.Glob(filepath.Join("testdata", "golden", name, "mixins", "*", "*.go"))
	for _, p := range others {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		_, src, _ := bytes.Cut(b, []byte("\n"))
		files["mixins/"+filepath.Base(filepath.Dir(p))+"/"+filepath.Base(p)] = string(src)
	}
	for _, p := range matches {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		// The first line is the //go:build ignore that keeps go vet ./...
		// from type-checking the fixture as a package of velox.
		_, src, _ := bytes.Cut(b, []byte("\n"))
		files["schema/"+filepath.Base(p)] = string(src)
	}
	dir := module(t, files)
	m, err := Load(context.Background(), dir, "./schema", offline())
	if err != nil {
		t.Fatal(err)
	}
	g, err := Build(m)
	if err != nil {
		t.Fatal(err)
	}
	return g, dir
}

// The blog golden's bidirectional friends edge marks its join entity Bidi,
// and the users' groups do not mark theirs.
func TestGoldenBidi(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("testdata", "golden", "blog", "want", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !regexp.MustCompile(`\n\t\tBidi: +true,\n`).MatchString(read("user_friend.go")) {
		t.Error("user_friend.go's Descriptor has no Bidi: true")
	}
	if strings.Contains(read("user_group.go"), "Bidi:") {
		t.Error("user_group.go's Descriptor says Bidi")
	}
	// The users' spouse edge is a bidirectional one-to-one relation.
	if u := read("user.go"); !strings.Contains(u, `velox.EdgeBidi[User]("spouse", `) || strings.Contains(u, `EdgeTo[User]("spouse"`) {
		t.Error(`user.go's Descriptor does not relate Spouse with velox.EdgeBidi[User]`)
	}
}

// The blog golden's post.go gives each enum Values, String and IsValid, all
// with the receiver e.
func TestGoldenEnumMethods(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "golden", "blog", "want", "post.go"))
	if err != nil {
		t.Fatal(err)
	}
	want := `// Values returns the values of PostStatus in declaration order.
func (e PostStatus) Values() []string { return []string{"draft", "published"} }

// String returns the stored value of e.
func (e PostStatus) String() string { return string(e) }

// IsValid reports whether e is one of the values of PostStatus.
func (e PostStatus) IsValid() bool {
	switch e {
	case PostStatusDraft, PostStatusPublished:
		return true
	}
	return false
}
`
	if !strings.Contains(string(b), want) {
		t.Errorf("post.go lacks PostStatus's methods:\n%s\nwant it to contain %s", b, want)
	}
}

// firstDiff is the 1-based number of the first line where a and b differ.
func firstDiff(a, b string) int {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return i + 1
		}
	}
	return min(len(x), len(y)) + 1
}

// Generate gives the same bytes for the same Graph, and for a Graph built
// from the same schemas listed in another order.
func TestRenderDeterministic(t *testing.T) {
	cfg := Config{GenPath: "example.com/blog/gen", Bound: map[string]Bound{"User": {Policy: true, Hooks: true}}}
	var runs [][]File
	for _, g := range []*Graph{
		mustBuild(t, User{}, Post{}, Group{}),
		mustBuild(t, User{}, Post{}, Group{}),
		mustBuild(t, Group{}, Post{}, User{}),
		mustBuild(t, Post{}, Group{}, User{}),
	} {
		files, err := Generate(g, cfg)
		if err != nil {
			t.Fatal(err)
		}
		runs = append(runs, files)
	}
	a := runs[0]
	if len(a) == 0 {
		t.Fatal("no files")
	}
	for r, b := range runs[1:] {
		if len(a) != len(b) {
			t.Fatalf("run %d: %d files, then %d", r+1, len(a), len(b))
		}
		for i := range a {
			if a[i].Name != b[i].Name || !bytes.Equal(a[i].Data, b[i].Data) {
				t.Fatalf("run %d: file %s differs", r+1, a[i].Name)
			}
		}
	}
}

// Every file starts with the header, is gofmt-clean, and the names are the
// labels of the entities, the join entity included, and velox.go.
func TestRenderFiles(t *testing.T) {
	files, err := Generate(mustBuild(t, User{}, Post{}, Group{}), Config{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
		if !bytes.HasPrefix(f.Data, []byte("// Code generated by velox-gen. DO NOT EDIT.\n\n")) {
			t.Errorf("%s has no header", f.Name)
		}
		if out, err := format.Source(f.Data); err != nil || !bytes.Equal(out, f.Data) {
			t.Errorf("%s is not gofmt-clean: %v", f.Name, err)
		}
	}
	want := []string{"group.go", "post.go", "user.go", "user_group.go", "velox.go"}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Fatalf("files %v, want %v", names, want)
	}
}

// Generate reports what Lower does.
func TestGenerateLowerError(t *testing.T) {
	g := mustBuild(t, User{}, Post{}, Group{})
	g.Entities[0].Fields = append(g.Entities[0].Fields, &Field{GoName: "String", Column: "s", Field: g.Entities[0].Fields[0].Field})
	if _, err := Generate(g, Config{}); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("got %v", err)
	}
}

func TestCamel(t *testing.T) {
	for in, want := range map[string]string{"user": "user", "user_group": "userGroup", "http_log": "httpLog", "log_id": "logID"} {
		if got := camel(in); got != want {
			t.Errorf("camel(%q) = %q, want %q", in, got, want)
		}
	}
}

// velox.go has the package comment unless a user's file has one, and each
// enum's type names its field and its const block has a doc.
func TestRenderPackageDoc(t *testing.T) {
	o := &Out{Package: "gen", SchemaPath: "example.com/m/schema",
		Enums: []*OutEnum{{Type: "Status", Consts: []string{"StatusDraft"}, Values: []string{"draft"}, Of: "Post's status field"}}}
	doc := "// Package gen holds the entities of example.com/m/schema, generated by velox-gen.\npackage gen\n"
	consts := "// Status is the type of Post's status field.\ntype Status string\n\n// The values of Status.\nconst (\n"
	if src := renderPackage(o); !strings.Contains(src, doc) || !strings.Contains(src, consts) {
		t.Errorf("velox.go has no package comment or no const doc:\n%s", src)
	}
	if src := renderPackage(&Out{Package: "gen", SchemaPath: "example.com/m/schema", UserDoc: true}); strings.Contains(src, "// Package") {
		t.Errorf("velox.go has a package comment beside the user's:\n%s", src)
	}
	files, err := Generate(mustBuild(t, User{}, Post{}, Group{}), Config{UserDoc: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if bytes.Contains(f.Data, []byte("// Package")) {
			t.Errorf("%s has a package comment beside the user's", f.Name)
		}
	}
	// With behaviour bound, gen's doc says nothing of a runtime package, and
	// no file of one is written.
	files, err = Generate(mustBuild(t, User{}, Post{}, Group{}), Config{Bound: map[string]Bound{"User": {Policy: true}}, GenPath: "m/gen"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasPrefix(f.Name, "runtime") || bytes.Contains(f.Data, []byte("runtime\"")) {
			t.Errorf("%s: a runtime package", f.Name)
		}
	}
}

// TestRenderNamesSchema: an entity's descriptor names its schema value,
// Schema: schema.E{}, once, when the schema or a mixin it lists declares
// behaviour, and lists no methods: velox reads them from the value. No
// scope_velox.go is written. The scoped golden schema has each
// combination.
func TestRenderNamesSchema(t *testing.T) {
	files, err := goldenGenerate(t, "scoped", goldenCases[2].cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name == "scope_velox.go" || strings.HasPrefix(f.Name, "runtime") {
			t.Errorf("velox-gen wrote %s", f.Name)
		}
	}
	for _, c := range []struct {
		file, entity string
		named        bool // the schema or a mixin it lists declares behaviour
	}{
		{"note.go", "Note", true},
		{"task.go", "Task", true},
		{"memo.go", "Memo", true},
		{"tag.go", "Tag", true},
		{"home.go", "Home", true},
		{"owner.go", "Owner", false},
	} {
		got := squeeze(string(fileNamed(t, files, c.file)))
		line := "\t\tSchema: schema." + c.entity + "{},\n"
		if strings.Contains(got, line) != c.named || strings.Count(got, "Schema:") > 1 {
			t.Errorf("%s: the line %q is there: %v, want %v", c.file, line, !c.named, c.named)
		}
		if strings.Contains(got, "\t\tPolicy:") || strings.Contains(got, "\t\tHooks:") {
			t.Errorf("%s lists methods:\n%s", c.file, got)
		}
		if strings.Contains(got, "Scope") || strings.Contains(got, "Bind") || strings.Contains(got, ".Fill(") {
			t.Errorf("%s names a scope or composes the policy or hooks itself:\n%s", c.file, got)
		}
	}
}

func fileNamed(t *testing.T, files []File, name string) []byte {
	t.Helper()
	for _, f := range files {
		if f.Name == name {
			return f.Data
		}
	}
	t.Fatalf("no file %s", name)
	return nil
}

// The schema package is imported once though a field's Go type is of it
// too, and a path of the schema's module is not a standard one though the
// module path has no dot.
func TestEntityImportsSchemaOnce(t *testing.T) {
	o := &Out{Package: "gen", SchemaPath: "app/veloxschema"}
	e := &OutEntity{Imports: []string{"app/veloxschema", "app/internal/uid", "time", "encoding/json"}, NeedsSch: true}
	var w writer
	entityImports(&w, o, e)
	want := "import (\n\"encoding/json\"\n\"fmt\"\n\"time\"\n\n\"app/internal/uid\"\n\"app/veloxschema\"\n\"github.com/syssam/velox\"\n)\n\n"
	if got := w.String(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

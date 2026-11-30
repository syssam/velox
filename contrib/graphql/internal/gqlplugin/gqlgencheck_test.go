package gqlplugin

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/syssam/velox/plugin"
)

// writeFiles writes files below dir, each at its slash path.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestCheckGQLGenConfig: the gqlgen configuration nearest the generated
// package, up to its module's root, must bind something from gqlgenx; a
// name in a comment or of another package does not count. With no
// configuration, or a package outside the module, the check fails: it
// cannot see that a server links gqlgenx.
func TestCheckGQLGenConfig(t *testing.T) {
	const mod = "module example.com/app\n\ngo 1.27\n"
	const binds = "models:\n  ID:\n    model: github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenx.Int64ID\n"
	const autobind = "autobind:\n  - \"github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenx\"\n"
	const none = "# IDs bind to github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenx.Int64ID elsewhere\nmodels:\n  ID:\n    model: github.com/99designs/gqlgen/graphql.ID\n  X:\n    model: github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenxother.X\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		out   string
		fail  bool
	}{
		{"binds a model", map[string]string{"gqlgen.yml": binds}, "example.com/app/veloxgen", false},
		{"autobinds the package", map[string]string{"gqlgen.yaml": autobind}, "example.com/app/veloxgen", false},
		{"binds none", map[string]string{"gqlgen.yml": none}, "example.com/app/veloxgen", true},
		{"nearest wins", map[string]string{"gqlgen.yml": binds, "graphql/.gqlgen.yml": none}, "example.com/app/graphql/veloxgen", true},
		{"nested config", map[string]string{"gqlgen.yml": none, "graphql/gqlgen.yml": binds}, "example.com/app/graphql/veloxgen", false},
		{"no config", map[string]string{}, "example.com/app/veloxgen", true},
		{"another module", map[string]string{"gqlgen.yml": binds}, "example.com/other/veloxgen", true},
		{"below the module only", map[string]string{"../gqlgen.yml": binds}, "example.com/app/veloxgen", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			top := t.TempDir()
			root := filepath.Join(top, "app")
			files := map[string]string{"go.mod": mod}
			maps.Copy(files, c.files)
			writeFiles(t, root, files)
			t.Setenv("GOWORK", "off")
			err := checkGQLGenConfig(filepath.Join(root, "veloxschema"), c.out)
			if c.fail != (err != nil) {
				t.Fatalf("err = %v, want failure %v", err, c.fail)
			}
			if err != nil && !strings.Contains(err.Error(), "gqlgenx=linked") {
				t.Errorf("the error names no fix: %v", err)
			}
		})
	}
}

// TestCheckGQLGenConfigWorkspace: in a go.work layout the generated
// package's module is the workspace's module whose path holds it, though
// velox-graphql runs in another, and its configuration is checked; GOWORK
// names the go.work, and GOWORK=off leaves the package in no module, which
// fails.
func TestCheckGQLGenConfigWorkspace(t *testing.T) {
	const binds = "models:\n  ID:\n    model: github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenx.Int64ID\n"
	const none = "models:\n  ID:\n    model: github.com/99designs/gqlgen/graphql.ID\n"
	work := func(t *testing.T, config string) string {
		t.Helper()
		top := t.TempDir()
		writeFiles(t, top, map[string]string{
			"go.work":                 "go 1.27\n\nuse (\n\t./schema // the schema\n\t\"./server\"\n)\nuse ./other\n",
			"schema/go.mod":           "module example.com/schema\n",
			"server/go.mod":           "module example.com/server\n",
			"server/gqlgen.yml":       config,
			"other/go.mod":            "module example.com/other\n",
			"schema/veloxschema/s.go": "package veloxschema\n",
		})
		return top
	}
	for _, c := range []struct {
		name, config string
		fail         bool
	}{
		{"binds", binds, false},
		{"binds none", none, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			top := work(t, c.config)
			t.Setenv("GOWORK", "")
			err := checkGQLGenConfig(filepath.Join(top, "schema", "veloxschema"), "example.com/server/veloxgen")
			if c.fail != (err != nil) {
				t.Fatalf("err = %v, want failure %v", err, c.fail)
			}
			t.Setenv("GOWORK", filepath.Join(top, "go.work"))
			if err2 := checkGQLGenConfig(t.TempDir(), "example.com/server/veloxgen"); (err2 != nil) != c.fail {
				t.Errorf("GOWORK named: err = %v, want failure %v", err2, c.fail)
			}
			t.Setenv("GOWORK", "off")
			if err := checkGQLGenConfig(filepath.Join(top, "schema", "veloxschema"), "example.com/server/veloxgen"); err == nil || !strings.Contains(err.Error(), "in no module") {
				t.Errorf("GOWORK=off: %v, want no module", err)
			}
		})
	}
}

// TestWorkUses: a go.work's use directives, one alone or in a block, quoted
// or not, without comments.
func TestWorkUses(t *testing.T) {
	src := "go 1.27\n// use ./commented\nuse ./a\nuse (\n\t./b // b\n\t\"./c d\"\n\n)\nreplace x => ./y\n"
	if got, want := workUses([]byte(src)), []string{"./a", "./b", "./c d"}; !slices.Equal(got, want) {
		t.Errorf("workUses = %q, want %q", got, want)
	}
}

// TestGenerateChecksGQLGenConfig: Generate refuses a configuration that
// binds nothing from gqlgenx under gqlgen, and passes it with gqlgenx=linked
// and under engine=graphql-go.
func TestGenerateChecksGQLGenConfig(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"gqlgen.yml": "models:\n  ID:\n    model: github.com/99designs/gqlgen/graphql.ID\n",
	})
	t.Chdir(dir)
	model := &plugin.Model{Version: plugin.ModelVersion, SchemaPath: "example.com/app/veloxschema"}
	for _, c := range []struct {
		opts map[string]string
		fail bool
	}{
		{nil, true},
		{map[string]string{"gqlgenx": "linked"}, false},
		{map[string]string{"engine": "graphql-go"}, false},
	} {
		_, _, err := Generate(&plugin.Request{Protocol: plugin.ProtocolVersion, OutPackage: "veloxgen", OutPath: "example.com/app/veloxgen", Options: c.opts, Model: model})
		if refused := err != nil && strings.Contains(err.Error(), "binds nothing from"); refused != c.fail {
			t.Errorf("options %v: %v, want refused %v", c.opts, err, c.fail)
		}
	}
}

// TestGenerateRefusesGQLGenXBlank: the old value blank is refused, and the
// message names linked.
func TestGenerateRefusesGQLGenXBlank(t *testing.T) {
	model := &plugin.Model{Version: plugin.ModelVersion, SchemaPath: "example.com/app/veloxschema"}
	_, _, err := Generate(&plugin.Request{Protocol: plugin.ProtocolVersion, OutPackage: "veloxgen", OutPath: "example.com/app/veloxgen", Options: map[string]string{"gqlgenx": "blank"}, Model: model})
	if err == nil || !strings.Contains(err.Error(), "gqlgenx=linked") {
		t.Errorf("gqlgenx=blank: %v, want a refusal that names gqlgenx=linked", err)
	}
}

// TestCheckGQLGenConfigEdges: a directory with no go.mod above it, or one
// whose go.mod names no module, holds the package in no module, which
// fails; a configuration that cannot be read fails with its error; and a
// package at the module's own path reads the configuration in its root.
func TestCheckGQLGenConfigEdges(t *testing.T) {
	t.Setenv("GOWORK", "off")
	bare := t.TempDir()
	if err := checkGQLGenConfig(bare, "example.com/app/veloxgen"); err == nil || !strings.Contains(err.Error(), "in no module") {
		t.Errorf("no go.mod: %v, want no module", err)
	}
	writeFiles(t, bare, map[string]string{"go.mod": "go 1.27\n", "gqlgen.yml": "models: {}\n"})
	if err := checkGQLGenConfig(bare, "example.com/app/veloxgen"); err == nil || !strings.Contains(err.Error(), "in no module") {
		t.Errorf("a go.mod with no module: %v, want no module", err)
	}

	root := t.TempDir()
	writeFiles(t, root, map[string]string{"go.mod": "module example.com/app\n"})
	if err := os.Mkdir(filepath.Join(root, "gqlgen.yml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkGQLGenConfig(root, "example.com/app/veloxgen"); err == nil || !strings.Contains(err.Error(), "gqlgen.yml") {
		t.Errorf("an unreadable configuration: %v, want its error", err)
	}

	own := t.TempDir()
	writeFiles(t, own, map[string]string{"go.mod": "module example.com/app\n", "gqlgen.yml": "models: {}\n"})
	if err := checkGQLGenConfig(own, "example.com/app"); err == nil || !strings.Contains(err.Error(), "binds nothing") {
		t.Errorf("a package at the module's path: %v, want a refusal", err)
	}
}

// TestModulePath: the module directive's path, quoted or not, after lines
// that are not it; "" when there is none.
func TestModulePath(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"// c\nmodule example.com/a\n", "example.com/a"},
		{"go 1.27\nmodule \"example.com/q\"\n", "example.com/q"},
		{"module\ngo 1.27\n", ""},
		{"", ""},
	} {
		if got := modulePath([]byte(c.src)); got != c.want {
			t.Errorf("modulePath(%q) = %q, want %q", c.src, got, c.want)
		}
	}
}

// TestWorkspaceEdges: a go.work use naming no module is skipped, a GOWORK
// naming no file gives no modules, and a go.work that does not parse
// names no directories.
func TestWorkspaceEdges(t *testing.T) {
	top := t.TempDir()
	writeFiles(t, top, map[string]string{
		"go.work":           "go 1.27\nuse (\n\t./gone\n\t./server\n)\n",
		"server/go.mod":     "module example.com/server\n",
		"server/gqlgen.yml": "models: {}\n",
	})
	t.Setenv("GOWORK", "")
	if err := checkGQLGenConfig(top, "example.com/server/veloxgen"); err == nil || !strings.Contains(err.Error(), "binds nothing") {
		t.Errorf("a use naming no module: %v, want the server's configuration refused", err)
	}
	t.Setenv("GOWORK", filepath.Join(top, "missing.work"))
	if got := workspaceModules(top); got != nil {
		t.Errorf("GOWORK naming no file: %q, want none", got)
	}
	if got := workUses([]byte("use (\n")); got != nil {
		t.Errorf("workUses of a bad go.work = %q, want none", got)
	}
}

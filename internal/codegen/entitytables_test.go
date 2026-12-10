package codegen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// extraFiles are packages beside the schema of checkSchema, and a file of
// the schema package that uses them: rules imports velox, as a shared rule
// package does, and names does not.
var extraFiles = map[string]string{
	"rules/rules.go": `package rules

import "github.com/syssam/velox"

// Owner is a rule whose names velox-gen does not see.
func Owner() velox.Predicate { return velox.HasEdge("owner") }
`,
	"names/names.go": `package names

// Title returns a column's name.
func Title() string { return "title" }
`,
	"schema/extra.go": `package schema

import (
	"example.com/tmp/names"
	"example.com/tmp/rules"
	"github.com/syssam/velox"
)

func sharedRule() velox.Predicate { return rules.Owner() }

func titleColumn() string { return names.Title() }

// ruler is an interface whose methods velox-gen cannot follow.
type ruler interface{ rule() velox.Predicate }

var someRuler ruler

// ownerRule is a rule type whose method names a relation.
type ownerRule struct{}

func (ownerRule) pred() velox.Predicate { return velox.HasEdge("owner") }

// codeConfig holds code in a field.
var codeConfig struct{ rule func() velox.Predicate }
`,
}

// TestEntityTables: each entity's table holds the entities its behaviour
// names by a constant, a condition inside HasEdgeWith or FieldInSelect
// naming its target's, and code velox-gen cannot see opens every table.
func TestEntityTables(t *testing.T) {
	c := newCheckEnv(t)
	for name, src := range extraFiles {
		p := filepath.Join(c.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, decls string
		need        map[string][]string
		open        string // a part of Open; "" when it is ""
	}{
		{"own columns", read("Doc", `velox.FieldEQ("org_id", int64(1))`), map[string][]string{}, ""},
		{"HasEdge", read("Comment", `velox.HasEdge("doc")`), map[string][]string{"Comment": {"Doc"}}, ""},
		{"nested HasEdgeWith", read("Comment", `velox.HasEdgeWith("doc", velox.HasEdge("owner"))`),
			map[string][]string{"Comment": {"Doc"}, "Doc": {"User"}}, ""},
		{"FieldInSelect by table", read("Comment", `velox.FieldInSelect("doc_id", "docs", "id", velox.HasEdge("owner"))`),
			map[string][]string{"Comment": {"Doc"}, "Doc": {"User"}}, ""},
		{"a rule type's methods", "func (Doc) Policy() velox.Policy {\n\t_ = ownerRule{}\n\treturn velox.Policy{}\n}\n",
			map[string][]string{"Doc": {"User"}}, ""},
		{"a column from a package without velox", read("Doc", `velox.FieldEQ(titleColumn(), "x")`), map[string][]string{}, ""},
		{"a package that imports velox", read("Doc", `sharedRule()`), nil, "reaches example.com/tmp/rules.Owner"},
		{"an interface method", read("Doc", `someRuler.rule()`), nil, "reaches the interface method"},
		{"a field holding code", read("Doc", `codeConfig.rule()`), nil, "reaches the field"},
		{"a name it cannot read", "var rel = \"owner\"\n\n" + read("Doc", `velox.HasEdge(rel)`), nil, "cannot read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := c.run(t, tc.decls)
			if err != nil {
				t.Fatal(err)
			}
			got := c.tables
			if tc.open != "" {
				if !strings.Contains(got.Open, tc.open) {
					t.Errorf("Open = %q, want it to hold %q", got.Open, tc.open)
				}
				return
			}
			if got.Open != "" {
				t.Errorf("Open = %q, want none", got.Open)
			}
			if len(got.Need) != len(tc.need) {
				t.Errorf("Need = %v, want %v", got.Need, tc.need)
			}
			for e, want := range tc.need {
				if !slices.Equal(got.Need[e], want) {
					t.Errorf("Need[%s] = %v, want %v", e, got.Need[e], want)
				}
			}
		})
	}
}

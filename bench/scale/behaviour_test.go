package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/syssam/velox/internal/tempmod"
)

// TestBehaviourServiceLinksOnlyItsEntities is the guard of ADR 0199: in a
// package whose entities all list a mixin with a Policy, a service that uses
// E0 and E3 links them and E2, which E3's Policy names by HasEdge, and no
// other entity: a typed relation names its target only by type. Its control
// names the relation with a value velox-gen cannot read: every descriptor
// then names the table of every entity, and the service links all ten, as
// every service of a package with behaviour did before.
func TestBehaviourServiceLinksOnlyItsEntities(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application; run without -short")
	}
	root, err := repo()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, rel string
		want      []string
	}{
		// E3's Policy names prev, whose target is E2.
		{"constant", `"prev"`, []string{"0", "2", "3"}},
		{"unread", `rel()`, []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := behaviourLinked(t, root, tc.rel)
			if !slices.Equal(got, tc.want) {
				t.Errorf("the service links entities %v, want %v", got, tc.want)
			}
		})
	}
}

// behaviourLinked generates ten entities that list InOrg, a mixin with a
// Policy, where E3's Policy is HasEdge(rel), builds a service that queries E0
// and E3, and returns the numbers of the entities it has symbols of, sorted.
func behaviourLinked(t *testing.T, root, rel string) []string {
	t.Helper()
	schemas, _ := generate(10, 1, false)
	var b strings.Builder
	b.WriteString(`package schema

import (
	"context"

	"github.com/syssam/velox"
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/mixin"
)

// InOrg is a mixin whose Policy names a column of its entity.
type InOrg struct{ mixin.Schema }

func (InOrg) Policy() velox.Policy {
	return velox.Policy{Read: func(context.Context, *velox.DB) (velox.Predicate, error) {
		return velox.FieldNEQ("name", ""), nil
	}}
}

var relName = "prev"

func rel() string { return relName }

func (E3) Policy() velox.Policy {
	return velox.Policy{Read: func(context.Context, *velox.DB) (velox.Predicate, error) {
		return velox.HasEdge(` + rel + `), nil
	}}
}
`)
	for i := range 10 {
		fmt.Fprintf(&b, "\nfunc (E%d) Mixin() []schema.Mixin { return []schema.Mixin{InOrg{}} }\n", i)
	}
	schemas[filepath.Join("schema", "behaviour.go")] = b.String()
	app := t.TempDir()
	if err := tempmod.Write(app, root, schemas); err != nil {
		t.Fatal(err)
	}
	if _, err := tempmod.Go(app, "run", "github.com/syssam/velox/cmd/velox-gen", "-out", "gen", "./schema"); err != nil {
		t.Fatal(err)
	}
	svc := `package main

import (
	"context"
	"fmt"

	"example.com/tmp/gen"
	"github.com/syssam/velox"
)

func sink(s string, _ []any, _ error) { fmt.Println(len(s)) }

func main() {
	ctx := context.Background()
	db := velox.Open(velox.Postgres, nil)
	sink(db.Query[gen.E0]().Where(gen.E0s.ID.EQ(1)).Limit(1).SQL(ctx))
	sink(db.Query[gen.E3]().Where(gen.E3s.ID.EQ(1)).Limit(1).SQL(ctx))
}
`
	if err := writeFiles(app, map[string]string{filepath.Join("svc", "main.go"): svc}); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(app, "svc.bin")
	if _, err := tempmod.Go(app, "build", "-o", bin, "./svc"); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "tool", "nm", bin).Output()
	if err != nil {
		t.Fatal(err)
	}
	// The symbols gen defines for entity k, as linksOnlyItsEntities counts
	// them: E<k>.*, (*E<k>).*, E<k>s, e<k>Meta, e<k>Descriptor, e<k>EntityTable.
	sym := regexp.MustCompile(`(?m)^\s*\S+ [A-Za-z] example\.com/tmp/gen\.\(?\*?[Ee](\d+)(?:s|Meta|Descriptor|EntityTable)?(?:\.|$)`)
	var got []string
	for _, m := range sym.FindAllStringSubmatch(string(out), -1) {
		if !slices.Contains(got, m[1]) {
			got = append(got, m[1])
		}
	}
	slices.Sort(got)
	return got
}

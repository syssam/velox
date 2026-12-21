package engine

import (
	"reflect"
	"strings"
	"testing"
)

// ltOwner and ltTarget are entities of a package whose table of every entity
// ltOwner's VeloxEntities returns.
type (
	ltOwner  struct{}
	ltTarget struct{}
	ltBare   struct{}
)

var ltTable EntityTable

var ltInfo = map[string]*EntityInfo{"Owner": {Name: "Owner", Table: "owners"}, "Target": {Name: "Target", Table: "targets"}}

func (*ltOwner) VeloxEntities() *EntityTable {
	return ltTable.Load(func() []EntityLink {
		link := func(name, table string, typ reflect.Type) EntityLink {
			return EntityLink{Name: name, Table: table, Type: TypeKey(typ), Get: func() (*EntityInfo, error) { return ltInfo[name], nil }}
		}
		return []EntityLink{link("Owner", "owners", reflect.TypeFor[ltOwner]()), link("Target", "targets", reflect.TypeFor[ltTarget]())}
	})
}

// TestLinkTable: an entity without a table of its own finds no target until
// LinkTable registers its package's table of every entity; then it finds
// one by Go type, by name and by table. An entity without VeloxEntities is
// an error.
func TestLinkTable(t *testing.T) {
	owner := ltInfo["Owner"]
	key := TypeKey(reflect.TypeFor[ltTarget]())
	if _, _, err := lookupTarget(owner, key); err == nil || !strings.Contains(err.Error(), "velox.LinkEntities") {
		t.Fatalf("before LinkTable: %v, want an error naming velox.LinkEntities", err)
	}
	if err := LinkTable(&ltOwner{}); err != nil {
		t.Fatal(err)
	}
	if in, ok, err := lookupTarget(owner, key); !ok || err != nil || in.Name != "Target" {
		t.Errorf("target: %v %v %v", in, ok, err)
	}
	for _, name := range []string{"Target", "targets"} {
		if in, err := lookupEntity(owner, name); err != nil || in.Name != "Target" {
			t.Errorf("entity %q: %v %v", name, in, err)
		}
	}
	// A Rewrite hook may set the statement's Entity to a copy of it, which
	// is the same entity: it has the same kit.
	kit := &Kit{}
	owner.kit = kit
	t.Cleanup(func() { owner.kit = nil })
	cp := *owner
	if in, err := lookupEntity(&cp, "Target"); err != nil || in.Name != "Target" {
		t.Errorf("a copy of the entity: %v %v", in, err)
	}
	if _, err := lookupEntity(owner, "nope"); err == nil || !strings.Contains(err.Error(), `no entity or table "nope"`) {
		t.Errorf("nope: %v", err)
	}
	if err := LinkTable(&ltBare{}); err == nil || !strings.Contains(err.Error(), "has no table of every entity") {
		t.Errorf("LinkTable of an entity without VeloxEntities: %v", err)
	}
}

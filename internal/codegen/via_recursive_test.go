package codegen

import (
	"slices"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/edge"
	"github.com/syssam/velox/schema/field"
	"github.com/syssam/velox/schema/index"
)

// The schemas of the recursive Via tests: an rNode has children and a
// parent, by parent_id, and follows other rNodes, many-to-many; it
// belongs to an rTree. rIndexed is an rNode with an index on parent_id.

type rTree struct{ schema.Schema }

func (rTree) Edges() []schema.Edge { return []schema.Edge{edge.To("nodes", rNode.Type)} }

type rNode struct{ schema.Schema }

func (rNode) Fields() []schema.Field {
	return []schema.Field{field.Int64("parent_id").Optional().Nillable(), field.Int64("tree_id")}
}
func (rNode) Edges() []schema.Edge {
	return []schema.Edge{
		edge.To("children", rNode.Type).From("parent").Unique().Field("parent_id"),
		edge.From("tree", rTree.Type).Ref("nodes").Unique().Required().Field("tree_id"),
		edge.To("follows", rNode.Type).From("followers"),
		edge.Via("descendants", "children").Recursive(),
		edge.Via("ancestors", "parent").Recursive(),
		edge.Via("live_descendants", "children").Recursive().Where(velox.FieldNotNull("parent_id")),
	}
}

type rIndexed struct{ schema.Schema }

func (rIndexed) Fields() []schema.Field {
	return []schema.Field{field.Int64("parent_id").Optional().Nillable()}
}
func (rIndexed) Edges() []schema.Edge {
	return []schema.Edge{
		edge.To("children", rIndexed.Type).From("parent").Unique().Field("parent_id"),
		edge.Via("descendants", "children").Recursive(),
	}
}
func (rIndexed) Indexes() []schema.Index { return []schema.Index{index.Fields("parent_id", "id")} }

// rSchemas are the recursive Via tests' schemas.
func rSchemas() []schema.Interface { return []schema.Interface{rTree{}, rNode{}, rIndexed{}} }

// A recursive Via is to many over a to-many and a to-one edge, keyed as
// its edge, needs no Where, and is lowered to RecursiveVia.
func TestRecursiveViaLowers(t *testing.T) {
	g, err := Build(loadModel(t, rSchemas()...))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range g.Entity("rNode").Vias {
		if !v.Recursive || v.Unique || v.Target != "rNode" {
			t.Errorf("Via %s = %+v, want recursive, to many rNodes", v.Name, v)
		}
	}
	o, err := Lower(g, Config{})
	if err != nil {
		t.Fatal(err)
	}
	descs := map[string]string{}
	for _, e := range o.Entities {
		for _, r := range e.Rels {
			if r.Via {
				descs[e.Name+"."+r.Name] = r.Desc
				if !r.Many {
					t.Errorf("%s.%s is to one", e.Name, r.Name)
				}
			}
		}
	}
	want := map[string]string{
		"rNode.descendants":      `velox.RecursiveVia(velox.EdgeTo[rNode]("descendants", rNodeColID, rNodeColParentID), false)`,
		"rNode.ancestors":        `velox.RecursiveVia(velox.EdgeTo[rNode]("ancestors", rNodeColParentID, rNodeColID), false)`,
		"rNode.live_descendants": `velox.RecursiveVia(velox.EdgeTo[rNode]("live_descendants", rNodeColID, rNodeColParentID), true)`,
	}
	for k, w := range want {
		if descs[k] != w {
			t.Errorf("%s:\n got %s\nwant %s", k, descs[k], w)
		}
	}
}

// TestRecursiveViaRules: velox-gen refuses Recursive on a path of two
// edges, on an edge to another schema and on a many-to-many edge.
func TestRecursiveViaRules(t *testing.T) {
	for _, c := range []struct {
		name string
		path []string
		want string
	}{
		{"74 two edges", []string{"children", "tree"}, `edge "x": a Recursive Via follows one edge of rNode to itself, not a path of two; walk children, then read tree`},
		{"75 another schema", []string{"tree"}, `edge "x": a Recursive Via follows an edge of rNode to itself, and tree is to rTree`},
		{"76 many-to-many", []string{"follows"}, `edge "x": a Recursive Via follows rNode.follows, a many-to-many edge; it follows an edge whose foreign key is on rNode's table`},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := loadModel(t, rSchemas()...)
			s := schemaIn(t, m, "rNode")
			le := *s.Edges[len(s.Edges)-1]
			le.Name, le.Via, le.Where = "x", c.path, 0
			s.Edges = append(s.Edges, &le)
			_, err := Build(m)
			want := le.Pos + ": schema rNode: " + c.want
			if err == nil || err.Error() != want {
				t.Fatalf("got\n%v\nwant\n%s", err, want)
			}
		})
	}
}

// A recursive Via whose steps read by a column no index starts with is
// warned of: rNode's descendants, by parent_id. ancestors reads by the
// primary key, and rIndexed's index starts with parent_id.
func TestRecursiveViaWarnings(t *testing.T) {
	g, err := Build(loadModel(t, rSchemas()...))
	if err != nil {
		t.Fatal(err)
	}
	got := RecursiveViaWarnings(g)
	if len(got) != 2 || !slices.ContainsFunc(got, func(w string) bool {
		return strings.HasSuffix(w, `schema rNode: edge "descendants": each step of the Recursive Via reads rNode by its column parent_id, which no index starts with, so each step scans the table; declare index.Fields("parent_id") in rNode's Indexes`)
	}) || !slices.ContainsFunc(got, func(w string) bool { return strings.Contains(w, `edge "live_descendants"`) }) {
		t.Errorf("warnings = %q, want descendants' and live_descendants' of rNode", got)
	}
}

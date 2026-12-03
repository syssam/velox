package apitest

import (
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/apitest/fixture"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/schema"
	"github.com/syssam/velox/schema/edge"
)

// The entities of the Via binding tests. Each vaOwner kind has posts and a
// Via, published, of them; its schema value, a vaSchema, declares the
// Via's Where conditions, which velox reads when it binds the entity.
// vaPost has a Via of its own, siblings, which no Where may name, at any
// depth: kin, a declared edge, leads to it.

type vaPost struct {
	ID       int64
	OwnerID  int64
	Status   string
	Siblings velox.Many[vaPost]
	Kin      velox.Many[vaPost]
}

var vaPostMeta velox.MetaOnce[vaPost]

func (*vaPost) VeloxMeta() *velox.Meta[vaPost] {
	return vaPostMeta.Load(func() velox.Descriptor[vaPost] {
		return velox.Descriptor[vaPost]{
			Table:      "va_posts",
			Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "OwnerID", Name: "owner_id"}, {Field: "Status", Name: "status"}},
			PrimaryKey: []int{0},
			Edges: []velox.EdgeDescriptor{
				velox.Via(velox.EdgeThrough[vaGood, vaPost]("siblings", 1, 0, 0, 1), false),
				velox.EdgeTo[vaPost]("kin", 1, 1),
			},
			Entities: fixture.Entities(velox.LinkEntity[vaPost]("vaPost", "va_posts")),
			FieldPtr: func(x *vaPost, i int) any { return [...]any{&x.ID, &x.OwnerID, &x.Status}[i] },
			EdgeFieldPtr: func(x *vaPost, i int) any {
				return [...]any{&x.Siblings, &x.Kin}[i]
			},
		}
	})
}

// vaSchema is a schema value whose Edges declares vias.
type vaSchema struct{ vias []*edge.ViaBuilder }

// Edges returns the schema's Vias.
func (s vaSchema) Edges() []schema.Edge {
	out := make([]schema.Edge, len(s.vias))
	for i, v := range s.vias {
		out[i] = v
	}
	return out
}

// vaPolicied is a schema value with a Policy and no Via: its entity is
// bound, and finds no Where for its Via.
type vaPolicied struct{ vaSchema }

// Policy allows everything.
func (vaPolicied) Policy() velox.Policy { return velox.Policy{} }

// vaOwner is the shape of every owner kind: its handles are posts, 0, and
// published, 1.
type vaOwner struct {
	ID        int64
	Posts     velox.Many[vaPost]
	Published velox.Many[vaPost]
}

// vaDescriptor is the Descriptor of an owner kind with schema value s,
// whose published Via is filtered or not.
func vaDescriptor[E any](s any, filtered bool, own func(*E) *vaOwner) func() velox.Descriptor[E] {
	return func() velox.Descriptor[E] {
		return velox.Descriptor[E]{
			Schema:     s,
			Table:      "va_owners",
			Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}},
			PrimaryKey: []int{0},
			Edges: []velox.EdgeDescriptor{
				velox.EdgeTo[vaPost]("posts", 0, 1),
				velox.Via(velox.EdgeTo[vaPost]("published", 0, 1), filtered),
			},
			FieldPtr: func(x *E, i int) any { return &own(x).ID },
			EdgeFieldPtr: func(x *E, i int) any {
				return [...]any{&own(x).Posts, &own(x).Published}[i]
			},
		}
	}
}

type vaGood struct{ vaOwner }

var vaGoodMeta velox.MetaOnce[vaGood]

func (*vaGood) VeloxMeta() *velox.Meta[vaGood] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("published", "posts").Where(velox.FieldEQ("status", "published"))}}
	return vaGoodMeta.Load(vaDescriptor(s, true, func(x *vaGood) *vaOwner { return &x.vaOwner }))
}

type vaNoWhere struct{ vaOwner }

var vaNoWhereMeta velox.MetaOnce[vaNoWhere]

func (*vaNoWhere) VeloxMeta() *velox.Meta[vaNoWhere] {
	return vaNoWhereMeta.Load(vaDescriptor(vaPolicied{}, true, func(x *vaNoWhere) *vaOwner { return &x.vaOwner }))
}

type vaUnknown struct{ vaOwner }

var vaUnknownMeta velox.MetaOnce[vaUnknown]

func (*vaUnknown) VeloxMeta() *velox.Meta[vaUnknown] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("drafts", "posts").Where(velox.FieldEQ("status", "draft"))}}
	return vaUnknownMeta.Load(vaDescriptor(s, false, func(x *vaUnknown) *vaOwner { return &x.vaOwner }))
}

type vaUnfiltered struct{ vaOwner }

var vaUnfilteredMeta velox.MetaOnce[vaUnfiltered]

func (*vaUnfiltered) VeloxMeta() *velox.Meta[vaUnfiltered] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("published", "posts").Where(velox.FieldEQ("status", "published"))}}
	return vaUnfilteredMeta.Load(vaDescriptor(s, false, func(x *vaUnfiltered) *vaOwner { return &x.vaOwner }))
}

type vaBadColumn struct{ vaOwner }

var vaBadColumnMeta velox.MetaOnce[vaBadColumn]

func (*vaBadColumn) VeloxMeta() *velox.Meta[vaBadColumn] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("published", "posts").Where(velox.FieldEQ("state", "published"))}}
	return vaBadColumnMeta.Load(vaDescriptor(s, true, func(x *vaBadColumn) *vaOwner { return &x.vaOwner }))
}

type vaNamesVia struct{ vaOwner }

var vaNamesViaMeta velox.MetaOnce[vaNamesVia]

func (*vaNamesVia) VeloxMeta() *velox.Meta[vaNamesVia] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("published", "posts").Where(velox.Not(velox.HasEdge("siblings")))}}
	return vaNamesViaMeta.Load(vaDescriptor(s, true, func(x *vaNamesVia) *vaOwner { return &x.vaOwner }))
}

type vaNestedVia struct{ vaOwner }

var vaNestedViaMeta velox.MetaOnce[vaNestedVia]

func (*vaNestedVia) VeloxMeta() *velox.Meta[vaNestedVia] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("published", "posts").Where(velox.HasEdgeWith("kin", velox.HasEdge("siblings")))}}
	return vaNestedViaMeta.Load(vaDescriptor(s, true, func(x *vaNestedVia) *vaOwner { return &x.vaOwner }))
}

type vaNestedClean struct{ vaOwner }

var vaNestedCleanMeta velox.MetaOnce[vaNestedClean]

func (*vaNestedClean) VeloxMeta() *velox.Meta[vaNestedClean] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("published", "posts").Where(velox.HasEdgeWith("kin", velox.FieldEQ("status", "published")))}}
	return vaNestedCleanMeta.Load(vaDescriptor(s, true, func(x *vaNestedClean) *vaOwner { return &x.vaOwner }))
}

type vaNoSuchEdge struct{ vaOwner }

var vaNoSuchEdgeMeta velox.MetaOnce[vaNoSuchEdge]

func (*vaNoSuchEdge) VeloxMeta() *velox.Meta[vaNoSuchEdge] {
	s := vaSchema{[]*edge.ViaBuilder{edge.Via("published", "posts").Where(velox.HasEdge("cousins"))}}
	return vaNoSuchEdgeMeta.Load(vaDescriptor(s, true, func(x *vaNoSuchEdge) *vaOwner { return &x.vaOwner }))
}

// vaHasSQL is the SQL of a read of the E that have a published post.
func vaHasSQL[E any, PE velox.Entity[E]](t *testing.T) (string, error) {
	t.Helper()
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	text, _, err := db.Query[E, PE]().Where(velox.Rel[E, vaPost]{I: 1}.Has()).Limit(10).SQL(ctx)
	return text, err
}

// velox reads a Via's Where from the schema value, and applies it.
func TestViaBindsWhere(t *testing.T) {
	text, err := vaHasSQL[vaGood](t)
	if err != nil {
		t.Fatal(err)
	}
	if want := `EXISTS (SELECT 1 FROM "va_posts" AS "vx1" WHERE "vx1"."owner_id" = "va_owners"."id" AND "status" = ?)`; !strings.Contains(text, want) {
		t.Errorf("SQL\n %s\nwants\n %s", text, want)
	}
}

// A Via's condition through a declared edge with no Via in it applies.
func TestViaBindsNestedWhere(t *testing.T) {
	text, err := vaHasSQL[vaNestedClean](t)
	if err != nil {
		t.Fatalf("Has() of a Via with HasEdgeWith(kin) = %v, want SQL", err)
	}
	if !strings.Contains(text, `"va_posts"`) || strings.Count(text, "EXISTS") < 2 {
		t.Errorf("Has() of a Via with HasEdgeWith(kin) = %s, want a nested EXISTS on va_posts", text)
	}
}

// A Via whose conditions velox cannot find, or does not expect, or that
// name a column the target lacks or a Via, fails its first use.
func TestViaBindRefusals(t *testing.T) {
	for _, c := range []struct {
		name string
		sql  func(*testing.T) (string, error)
		want string
	}{
		{"filtered with no Where", vaHasSQL[vaNoWhere], `published: its Where conditions were not found on apitest.vaNoWhere's schema value`},
		{"a Where of no Via", vaHasSQL[vaUnknown], `drafts: the schema declares the Via edge, which the generated code does not have`},
		{"a Where velox-gen did not mark", vaHasSQL[vaUnfiltered], `published: the schema's Via has Where conditions the generated code does not know of`},
		{"no such column", vaHasSQL[vaBadColumn], `condition 0 of its Where, on apitest.vaPost`},
		{"a Via named", vaHasSQL[vaNamesVia], `condition 0 of its Where: it names the Via edge apitest.vaPost.siblings; a Via's conditions name declared edges only`},
		{"no such edge", vaHasSQL[vaNoSuchEdge], `condition 0 of its Where, on apitest.vaPost`},
		{"a Via named through a declared edge", vaHasSQL[vaNestedVia], `condition 0 of its Where: it names the Via edge apitest.vaPost.siblings; a Via's conditions name declared edges only`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := c.sql(t)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// edge.Via records an error for a path of no edge, of more than two, or
// with an empty name, and for the zero Predicate in Where.
func TestViaBuilderErrors(t *testing.T) {
	for _, c := range []struct {
		b    *edge.ViaBuilder
		want string
	}{
		{edge.Via("x"), "Via needs the edges it is derived from"},
		{edge.Via("x", "a", "b", "c"), "Via goes through at most two edges, not 3"},
		{edge.Via("x", "a", ""), "edge 1 of Via has no name"},
		{edge.Via("x", "a").Where(velox.FieldEQ("a", 1), velox.Predicate{}), "condition 1 of Where is the zero Predicate"},
	} {
		d := c.b.Descriptor()
		if len(d.Errs) != 1 || !strings.Contains(d.Errs[0].Error(), c.want) {
			t.Errorf("errors %v, want %q", d.Errs, c.want)
		}
	}
}

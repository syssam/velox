package apitest

import (
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
)

// The entities of the recursive Via refusals: each has a relation 0,
// made a RecursiveVia, that velox refuses when it resolves.

type trNode struct {
	ID, ParentID, Next int64
}

// trDescriptor is a trNode kind's Descriptor: table tr_nodes, with
// columns id, parent_id and the one next names; primary key pk; and edge,
// whose field field gives.
func trDescriptor[E any](next string, pk []int, edge velox.EdgeDescriptor, node func(*E) *trNode, field func(*E) any) func() velox.Descriptor[E] {
	return func() velox.Descriptor[E] {
		return velox.Descriptor[E]{
			Table:      "tr_nodes",
			Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "ParentID", Name: "parent_id"}, {Field: "Next", Name: next}},
			PrimaryKey: pk,
			Edges:      []velox.EdgeDescriptor{edge},
			FieldPtr:   func(x *E, i int) any { n := node(x); return [...]any{&n.ID, &n.ParentID, &n.Next}[i] },
			EdgeFieldPtr: func(x *E, _ int) any {
				return field(x)
			},
		}
	}
}

type trOther struct {
	trNode
	Posts velox.Many[vaPost]
}

var trOtherMeta velox.MetaOnce[trOther]

func (*trOther) VeloxMeta() *velox.Meta[trOther] {
	return trOtherMeta.Load(trDescriptor("next", []int{0}, velox.RecursiveVia(velox.EdgeTo[vaPost]("below", 0, 1), false),
		func(x *trOther) *trNode { return &x.trNode }, func(x *trOther) any { return &x.Posts }))
}

type trOne struct {
	trNode
	Up velox.One[trOne]
}

var trOneMeta velox.MetaOnce[trOne]

func (*trOne) VeloxMeta() *velox.Meta[trOne] {
	return trOneMeta.Load(trDescriptor("next", []int{0}, velox.RecursiveVia(velox.EdgeTo[trOne]("up", 1, 0), false),
		func(x *trOne) *trNode { return &x.trNode }, func(x *trOne) any { return &x.Up }))
}

type trPair struct {
	trNode
	Below velox.Many[trPair]
}

var trPairMeta velox.MetaOnce[trPair]

func (*trPair) VeloxMeta() *velox.Meta[trPair] {
	return trPairMeta.Load(trDescriptor("next", []int{0, 2}, velox.RecursiveVia(velox.EdgeTo[trPair]("below", 0, 1), false),
		func(x *trPair) *trNode { return &x.trNode }, func(x *trPair) any { return &x.Below }))
}

type trReserved struct {
	trNode
	Below velox.Many[trReserved]
}

var trReservedMeta velox.MetaOnce[trReserved]

func (*trReserved) VeloxMeta() *velox.Meta[trReserved] {
	return trReservedMeta.Load(trDescriptor("vx_next", []int{0}, velox.RecursiveVia(velox.EdgeTo[trReserved]("below", 0, 1), false),
		func(x *trReserved) *trNode { return &x.trNode }, func(x *trReserved) any { return &x.Below }))
}

// trHas is the error of a read of the E that have a row in relation 0, to T.
func trHas[E, T any, PE velox.Entity[E], PT velox.Entity[T]](t *testing.T) error {
	t.Helper()
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	_, _, err := db.Query[E, PE]().Where(velox.Rel[E, T]{I: 0}.Has()).Limit(10).SQL(ctx)
	return err
}

// velox refuses a recursive Via that is not a Many field of an edge of an
// entity to itself, keyed by one column, with no column named as the
// walk's.
func TestRecursiveViaRefused(t *testing.T) {
	for _, k := range []struct {
		name string
		err  error
		want string
	}{
		{"another entity", trHas[trOther, vaPost](t), "follows an edge of apitest.trOther to itself, not to apitest.vaPost"},
		{"a One field", trHas[trOne, trOne](t), "needs a Many field"},
		{"a key of two columns", trHas[trPair, trPair](t), "primary key of one column, and apitest.trPair's has 2"},
		{"a column named vx_next", trHas[trReserved, trReserved](t), `the column "vx_next" has the name of a column velox gives`},
	} {
		if k.err == nil || !strings.Contains(k.err.Error(), k.want) {
			t.Errorf("%s: %v, want %q", k.name, k.err, k.want)
		}
	}
}

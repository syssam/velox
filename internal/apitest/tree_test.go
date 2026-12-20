package apitest

import (
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	tm "github.com/syssam/velox/internal/testmodel"
)

// treeViewer is the "viewer" user's context, whom Environment's Read
// policy shows no secret environment.
var treeViewer = tm.WithUser(ctx, "viewer")

// envRow is environment id's row, a child of parent.
func envRow(id, parent int64) []any {
	return []any{id, "e", false, false, int64(1), parent}
}

// treeSQL returns the statements of each read path of descendants, a
// recursive Via, on dialect d, under the viewer's policy.
func treeSQL(t *testing.T, d velox.Dialect) map[string]string {
	t.Helper()
	out := map[string]string{}
	e := &fakeconn.Exec{}
	db := openPolicied(d, e)
	var err error
	q := db.Query[tm.Environment]().Limit(10)
	if out["Has"], _, err = q.Where(tm.Environments.Descendants.HasWith(tm.Environments.Live.EQ(true))).SQL(treeViewer); err != nil {
		t.Fatal(err)
	}
	if out["Count"], _, err = q.OrderBy(tm.Environments.Descendants.Count().Desc()).SQL(treeViewer); err != nil {
		t.Fatal(err)
	}
	parent := int64(4)
	owner := &tm.Environment{ID: 6, ParentID: &parent}
	if out["Of"], _, err = q.Where(tm.Environments.Ancestors.Of(owner)).SQL(treeViewer); err != nil {
		t.Fatal(err)
	}
	e.Results = [][][]any{{envRow(1, 0)}, {}}
	if _, err := q.With(tm.Environments.Descendants).All(treeViewer); err != nil {
		t.Fatal(err)
	}
	out["With"] = e.Log[len(e.Log)-1]
	return out
}

// The SQL of each read path of a recursive Via: the walk is a WITH
// RECURSIVE whose first and later steps both carry the target's Read
// conditions, and UNION, not UNION ALL. With batches the owners, with the
// owner key each row was reached from; the others are correlated with the
// outer row, but Of, whose owners' keys start the walk.
func TestRecursiveViaSQL(t *testing.T) {
	walk := `WITH RECURSIVE "vx_t1"("vx_node", "vx_next") AS (SELECT "vx1"."id", "vx1"."id" FROM "environments" AS "vx1" ` +
		`WHERE "vx1"."parent_id" = "environments"."id" AND "secret" = 0 UNION SELECT "vx2"."id", "vx2"."id" FROM "environments" AS "vx2" ` +
		`JOIN "vx_t1" ON "vx2"."parent_id" = "vx_t1"."vx_next" WHERE "secret" = 0) `
	want := map[string]string{
		"Has":   `WHERE EXISTS (` + walk + `SELECT 1 FROM "environments" AS "vx3" WHERE "vx3"."id" IN (SELECT "vx_node" FROM "vx_t1") AND "live" = 1 AND "secret" = 0) AND "secret" = 0 LIMIT 10`,
		"Count": `ORDER BY (` + walk + `SELECT COUNT(*) FROM "environments" AS "vx3" WHERE "vx3"."id" IN (SELECT "vx_node" FROM "vx_t1") AND "secret" = 0) DESC LIMIT 10`,
		"Of": `WHERE "environments"."id" IN (WITH RECURSIVE "vx_t1"("vx_node", "vx_next") AS (SELECT "vx1"."id", "vx1"."parent_id" FROM "environments" AS "vx1" ` +
			`WHERE "id" IN (?) AND "secret" = 0 UNION SELECT "vx2"."id", "vx2"."parent_id" FROM "environments" AS "vx2" ` +
			`JOIN "vx_t1" ON "vx2"."id" = "vx_t1"."vx_next" WHERE "secret" = 0) SELECT "vx_node" FROM "vx_t1") AND "secret" = 0 LIMIT 10`,
		"With": `"vx_j"."vx_root" AS "vx_owner" FROM "environments" JOIN (WITH RECURSIVE "vx_t1"("vx_root", "vx_node", "vx_next") AS ` +
			`(SELECT "vx1"."parent_id", "vx1"."id", "vx1"."id" FROM "environments" AS "vx1" WHERE "vx1"."parent_id" IN (?) AND "secret" = 0 ` +
			`UNION SELECT "vx_t1"."vx_root", "vx2"."id", "vx2"."id" FROM "environments" AS "vx2" JOIN "vx_t1" ON "vx2"."parent_id" = "vx_t1"."vx_next" ` +
			`WHERE "secret" = 0) SELECT "vx_root", "vx_node" FROM "vx_t1") AS "vx_j" ON "vx_j"."vx_node" = "environments"."id" ` +
			`WHERE "environments"."secret" = 0 ORDER BY "environments"."id"`,
	}
	for path, text := range treeSQL(t, velox.SQLite) {
		// SQLite quotes names as MySQL does.
		if !strings.HasSuffix(text, my(want[path])) {
			t.Errorf("%s:\n %s\nwants the end\n %s", path, text, my(want[path]))
		}
	}
	for _, d := range []velox.Dialect{velox.Postgres, velox.MySQL} {
		for path, text := range treeSQL(t, d) {
			if strings.Count(text, "WITH RECURSIVE") != 1 || strings.Count(text, " UNION SELECT ") != 1 || strings.Count(text, "secret") < 3 {
				t.Errorf("%v %s: %s, want a walk under the policy at each step", d, path, text)
			}
		}
	}
}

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

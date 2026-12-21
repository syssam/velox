package gqlgraph_test

import (
	"context"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/contrib/graphql/veloxgql"
	"github.com/syssam/velox/contrib/graphql/veloxgql/gqlgraph"
	"github.com/syssam/velox/untyped"
)

// narrowOwner is Owner as velox-graphql describes it to Narrow: the key is
// always read, and each column has its field.
func narrowOwner() *gqlgraph.Type {
	return &gqlgraph.Type{
		Name:       "Owner",
		Table:      untyped.TableOf[owner],
		Key:        []gqlgraph.Column{{Name: "id", Index: 0}},
		AlwaysRead: []int{0},
		Fields:     []string{"id", "name", "age"},
		Edges:      []string{"children", "tags"},
	}
}

// narrowedRead is the SQL of the read Narrow gives the field owner of the
// operation { owner { name } }, or of no field when outside is set.
func narrowedRead(t *testing.T, outside bool, opts ...velox.Option) string {
	t.Helper()
	db, _, l := edgeDB(t, opts...)
	ctx := context.Background()
	if !outside {
		ctx = field(t, operation(t, `{ owner { name } }`), "owner")
	}
	q := gqlgraph.Narrow(ctx, db.Query[owner]().Where(owners.ID.EQ(1)), narrowOwner())
	x, err := q.One(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if x.Name == "" {
		t.Errorf("the row has no name: %+v", x)
	}
	sql := l.take("owners")
	if len(sql) != 1 {
		t.Fatalf("owners read %d times: %q", len(sql), sql)
	}
	return sql[0]
}

// TestNarrowSelection: an explicit Narrow reads the key and the selected
// fields' columns, also on a DB with veloxgql.WithoutNarrowing, which only
// generated connections and edges heed (decision 0197). Outside a GraphQL
// field it leaves the query as it was.
func TestNarrowSelection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		outside bool
		opts    []velox.Option
		age     bool // the read selects age, which the operation leaves out
	}{
		{name: "in a field"},
		{name: "in a field, WithoutNarrowing", opts: []velox.Option{veloxgql.WithoutNarrowing()}},
		{name: "outside a field", outside: true, age: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sql := narrowedRead(t, tc.outside, tc.opts...)
			if got := strings.Contains(sql, "age"); got != tc.age {
				t.Errorf("reads age: %v, want %v: %s", got, tc.age, sql)
			}
			if !strings.Contains(sql, "name") {
				t.Errorf("does not read name: %s", sql)
			}
		})
	}
}

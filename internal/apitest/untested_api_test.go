package apitest

import (
	"context"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/apitest/fixture"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/untyped"
)

// TestRelAvgMin: Rel.Avg and Rel.Min aggregate each owner's visible
// related rows, as Sum does: owner 1 sees note 1 only, owner 2 note 4.
func TestRelAvgMin(t *testing.T) {
	O, N := fixture.IOwners, fixture.INotes
	db := interceptorDB(t)
	got := relAggRows(t, context.Background(), db, O.Notes.Avg(N.ID), O.Notes.Min(N.ID))
	want := map[int64][]any{1: {float64(1), int64(1)}, 2: {float64(4), int64(4)}}
	for id, w := range want {
		if !equalAny(got[id], w) {
			t.Errorf("owner %d: Notes.Avg(ID), Notes.Min(ID) = %v, want %v", id, got[id], w)
		}
	}
}

// TestTermCount: Term.Count is COUNT of the term, the rows where it is not
// NULL.
func TestTermCount(t *testing.T) {
	J := fixture.JDocs
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	text, _, err := db.Query[fixture.JDoc]().Select(velox.Calc[fixture.JDoc]("? + 1", J.ID).Count().As("n")).Limit(1).SQL(context.Background())
	if want := `SELECT COUNT(("id" + 1)) AS "n" FROM "j_docs" LIMIT 1`; err != nil || text != want {
		t.Errorf("Calc(? + 1).Count() SQL = %s, %v, want %s", text, err, want)
	}
}

// TestJSONBoolTerm: JSONBool's Term selects the boolean at the path, NULL
// where the path holds none.
func TestJSONBoolTerm(t *testing.T) {
	J := fixture.JDocs
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	text, _, err := db.Query[fixture.JDoc]().Select(J.ID, J.Attrs.Bool("ok").Term().As("ok")).Limit(1).SQL(context.Background())
	if err != nil || !strings.Contains(text, `json_type("attrs", ?) IN ('true', 'false')`) || !strings.Contains(text, `AS "ok"`) {
		t.Errorf("Attrs.Bool(%q).Term() SQL = %s, %v, want the boolean at the path", "ok", text, err)
	}
}

// TestTableQueryUnorderedTable: Unordered drops every ordering, and Table is
// the query's table.
func TestTableQueryUnorderedTable(t *testing.T) {
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	tbl := untyped.TableOf[testmodel.Sample]()
	q := untyped.Query(db, tbl).OrderBy(velox.OrderTerm{Column: 0, Desc: true})
	if n := len(q.Order()); n != 1 {
		t.Fatalf("OrderBy(...).Order() has %d terms, want 1", n)
	}
	if n := len(q.Unordered().Order()); n != 0 {
		t.Errorf("Unordered().Order() has %d terms, want 0", n)
	}
	if got, want := q.Table().Info().Name, tbl.Info().Name; got != want {
		t.Errorf("Table().Info().Name = %q, want %q", got, want)
	}
}

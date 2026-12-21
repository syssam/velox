package apitest

import (
	"context"
	"slices"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
	"github.com/syssam/velox/untyped"
)

// TestOrderSigJoined: orderings by two joined columns have different
// signatures, so a cursor of one is refused by the other.
func TestOrderSigJoined(t *testing.T) {
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	tbl := untyped.TableOf[testmodel.Item]()
	sig := func(o velox.Order[testmodel.Item]) string {
		q := db.Query[testmodel.Item]().Join(It.Invoice).OrderBy(o)
		return tbl.OrderSig(untyped.FromQuery(q).Order()[0])
	}
	a := sig(velox.Joined(It.Invoice, I.OrgID).Asc())
	b := sig(velox.Joined(It.Invoice, I.Total).Asc())
	if a == b {
		t.Errorf("orderings by two different joined columns share signature %s", a)
	}
}

// TestRawReasonsInTerms: Statement.RawReasons reports a raw condition in a
// relation aggregate's Where, used as an ordering or in an Expr's slot.
func TestRawReasonsInTerms(t *testing.T) {
	var got [][]string
	around := velox.WithAround(func(c context.Context, st *velox.Statement, next func(context.Context) error) error {
		got = append(got, st.RawReasons())
		return next(c)
	})
	db := openFake(velox.Postgres, &fakeconn.Exec{Rows: [][]any{{int64(0)}}}, around)
	empty := openFake(velox.Postgres, &fakeconn.Exec{}, around)
	raw := velox.ExprRaw[testmodel.Item]("why", "? > 0", It.Qty)
	cnt := I.Items.Where(raw).Count()
	runs := map[string]func() error{
		"order": func() error {
			_, err := empty.Query[testmodel.Invoice]().OrderBy(cnt.Asc()).Limit(1).All(ctx)
			return err
		},
		"where expr": func() error {
			_, err := db.Query[testmodel.Invoice]().Where(velox.Expr[testmodel.Invoice]("? > 1", cnt)).Count(ctx)
			return err
		},
	}
	for name, run := range runs {
		got = nil
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got) != 1 || !slices.Contains(got[0], "why") {
			t.Errorf("%s: RawReasons %q, want to hold \"why\"", name, got)
		}
	}
}

// TestOrderSigJoinedRelations: orderings by the same column of two different
// relations to one entity have different signatures. The signature wrote
// each relation's join under its first alias and hashed nothing else of it,
// so a cursor taken ordered by one relation's name paged the other.
func TestOrderSigJoinedRelations(t *testing.T) {
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	tbl := untyped.TableOf[testmodel.Deployment]()
	D, E := testmodel.Deployments, testmodel.Environments
	sig := func(o velox.Order[testmodel.Deployment]) string {
		q := db.Query[testmodel.Deployment]().Join(D.Environment).Join(D.LiveEnvironment).OrderBy(o)
		return tbl.OrderSig(untyped.FromQuery(q).Order()[0])
	}
	for name, pair := range map[string][2]velox.Order[testmodel.Deployment]{
		"Joined":     {velox.Joined(D.Environment, E.Name).Asc(), velox.Joined(D.LiveEnvironment, E.Name).Asc()},
		"Rel.By":     {D.Environment.By(E.Name.Asc()), D.LiveEnvironment.By(E.Name.Asc())},
		"Rel.By key": {D.Environment.By(E.ID.Asc()), D.LiveEnvironment.By(E.ID.Asc())},
	} {
		if a, b := sig(pair[0]), sig(pair[1]); a == b {
			t.Errorf("%s: orderings by two relations' column share signature %s", name, a)
		}
	}
	// And the same relation and column still sign alike.
	if a, b := sig(D.Environment.By(E.Name.Asc())), sig(D.Environment.By(E.Name.Asc())); a != b {
		t.Errorf("one ordering signs as %s and %s", a, b)
	}
}

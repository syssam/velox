package apitest

import (
	"context"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/testmodel"
)

// TestUpdateOneHookWhereRefuses: a hook's Mutation.Where narrows the rows an
// update changes, and a row it leaves out is not changed, so One has no row
// to return. It returned the row unchanged: by key, read under the caller's
// conditions alone; otherwise, read back because the update assigned
// something, whether or not it matched.
func TestUpdateOneHookWhereRefuses(t *testing.T) {
	pool := useTxDB(t)
	db := velox.Open(velox.SQLite, velox.Pool(pool), velox.WithHooks[testmodel.Invoice](velox.Before(func(_ context.Context, m *velox.Mutation) error {
		m.Where(velox.FieldEQ("paid", false))
		return nil
	}, velox.OpUpdate))).WithoutPolicy("velox tests")
	inv := &testmodel.Invoice{OrgID: 1, Number: "a", Paid: true, Data: []byte{}}
	if err := db.Insert(inv).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	for name, where := range map[string]velox.Pred[testmodel.Invoice]{
		"by key":    I.ID.EQ(inv.ID),
		"by column": I.Number.EQ("a"),
	} {
		got, err := db.Update[testmodel.Invoice]().Where(where).Set(I.Note.Set("changed")).One(ctx)
		if !velox.IsNotFound(err) {
			t.Errorf("%s: One = %+v, %v; want ErrNotFound", name, got, err)
		}
	}
	back, err := db.Query[testmodel.Invoice]().Where(I.ID.EQ(inv.ID)).First(ctx)
	if err != nil || back.Note != "" {
		t.Fatalf("the row: %+v, %v; want it unchanged", back, err)
	}
	// A row the hook's condition holds for is still updated and returned.
	exec(t, velox.Pool(pool), "UPDATE invoices SET paid = false")
	for name, where := range map[string]velox.Pred[testmodel.Invoice]{
		"by key":    I.ID.EQ(inv.ID),
		"by column": I.Number.EQ("a"),
	} {
		got, err := db.Update[testmodel.Invoice]().Where(where).Set(I.Note.Set(name)).One(ctx)
		if err != nil || got.Note != name {
			t.Errorf("%s: One = %+v, %v; want the row with note %q", name, got, err, name)
		}
	}
}

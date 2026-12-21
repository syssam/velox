package apitest

import (
	"context"
	"errors"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
)

// TestRewriteUpsertUpdateIsChecked: a Rewrite hook that adds an Immutable
// column or the Version column to an upsert's Update list is refused, as
// the builder refuses them. checkRewritten checked the update branch's
// assignments (Set), not the columns Update copies.
func TestRewriteUpsertUpdateIsChecked(t *testing.T) {
	inv := velox.WithRewrite(func(_ context.Context, st *velox.Statement) error {
		st.Conflict.Update = append(st.Conflict.Update, int(testmodel.Invoices.OrgID.I))
		return nil
	})
	db := openFake(velox.SQLite, &fakeconn.Exec{}, inv)
	i := testmodel.Invoice{OrgID: 1, Number: "N", Data: []byte("d")}
	if err := db.Insert(&i).OnConflict(I.OrgID, I.Number).Update(I.Total).Exec(ctx); !errors.Is(err, velox.ErrImmutable) {
		t.Errorf("an Immutable column added to Update: %v, want ErrImmutable", err)
	}

	ver := velox.WithRewrite(func(_ context.Context, st *velox.Statement) error {
		st.Conflict.Update = append(st.Conflict.Update, int(testmodel.Papers.Version.I))
		return nil
	})
	db = openFake(velox.SQLite, &fakeconn.Exec{}, ver)
	p := testmodel.Paper{Title: "t"}
	if err := db.Insert(&p).OnConflict(testmodel.Papers.ID).Update(testmodel.Papers.Title).Exec(ctx); !errors.Is(err, velox.ErrVersionSet) {
		t.Errorf("the Version column added to Update: %v, want ErrVersionSet", err)
	}
}

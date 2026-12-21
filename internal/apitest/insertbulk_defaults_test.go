package apitest

import (
	"testing"
	"time"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
)

// TestInsertBulkRefusedLeavesRowsAlone: an InsertBulk that one row's query
// makes fail sends nothing and leaves every row as the caller gave it. The
// first row got its defaults, then the bulk's check refused the second.
func TestInsertBulkRefusedLeavesRowsAlone(t *testing.T) {
	e := &fakeconn.Exec{}
	db := openFake(velox.SQLite, e)
	other := openFake(velox.SQLite, &fakeconn.Exec{})
	a := testmodel.Invoice{OrgID: 1, Number: "A", Data: []byte("d")}
	b := testmodel.Invoice{OrgID: 1, Number: "B", Data: []byte("d")}
	err := db.InsertBulk(db.Insert(&a), other.Insert(&b)).Exec(ctx)
	if err == nil {
		t.Fatal("InsertBulk with another DB's query: nil error")
	}
	if !a.CreatedAt.Equal(time.Time{}) || e.Calls != 0 {
		t.Errorf("a refused InsertBulk: first row's CreatedAt %v, %d statements sent; want it zero and none", a.CreatedAt, e.Calls)
	}
	if _, _, err := db.InsertBulk(db.Insert(&a), other.Insert(&b)).SQL(ctx); err == nil || !a.CreatedAt.Equal(time.Time{}) {
		t.Errorf("a refused InsertBulk's SQL: %v, first row's CreatedAt %v; want an error and it zero", err, a.CreatedAt)
	}
}

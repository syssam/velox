package apitest

import (
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
)

// TestOnConflictWhereByName: OnConflictWhere takes a condition made by name,
// as Where does. Its names were never resolved, so rendering it failed on
// the unresolved node.
func TestOnConflictWhereByName(t *testing.T) {
	db := openFake(velox.SQLite, &fakeconn.Exec{})
	inv := testmodel.Invoice{OrgID: 1, Number: "N", Data: []byte("d")}
	got, _, err := db.Insert(&inv).OnConflict(I.Number).
		OnConflictWhere(velox.Pred[testmodel.Invoice](velox.FieldIsNull("paid_at"))).DoNothing().SQL(ctx)
	if want := "ON CONFLICT (`number`) WHERE `paid_at` IS NULL DO NOTHING"; err != nil || !strings.Contains(got, want) {
		t.Fatalf("got %s, %v; want it to hold %s", got, err, want)
	}
	// A name the entity does not have is refused, as Where refuses it.
	_, _, err = db.Insert(&inv).OnConflict(I.Number).
		OnConflictWhere(velox.Pred[testmodel.Invoice](velox.FieldIsNull("nope"))).DoNothing().SQL(ctx)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("an unknown name: %v", err)
	}
}

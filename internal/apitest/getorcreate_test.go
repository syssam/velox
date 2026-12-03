package apitest

import (
	"errors"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
)

// TestGetOrCreateReadFails: an error of the first read is GetOrCreate's,
// and nothing is inserted.
func TestGetOrCreateReadFails(t *testing.T) {
	boom := errors.New("boom")
	e := &fakeconn.Exec{Err: boom}
	db := openFake(velox.SQLite, e)
	inv := testmodel.Invoice{ID: 5, OrgID: 1, Number: "N"}
	created, err := db.Insert(&inv).OnConflict(testmodel.Invoices.ID).GetOrCreate(ctx)
	if !errors.Is(err, boom) || created {
		t.Errorf("GetOrCreate() with a failing read = %v, %v, want false, %v", created, err, boom)
	}
	if e.Calls != 1 {
		t.Errorf("GetOrCreate() with a failing read sent %d statements %q, want 1", e.Calls, e.Log)
	}
}

// TestGetOrCreateUnknownCount: on MySQL, an insert whose driver could not
// report its count (affected -1) cannot say whether it wrote the row, so
// GetOrCreate fails.
func TestGetOrCreateUnknownCount(t *testing.T) {
	e := &fakeconn.Exec{Affected: -1}
	db := openFake(velox.MySQL, e)
	inv := testmodel.Invoice{ID: 5, OrgID: 1, Number: "N"}
	created, err := db.Insert(&inv).OnConflict(testmodel.Invoices.ID).GetOrCreate(ctx)
	if err == nil || created || !strings.Contains(err.Error(), "the driver did not report whether the insert wrote its row") {
		t.Errorf("GetOrCreate() with an unknown count = %v, %v, want false and an error", created, err)
	}
}

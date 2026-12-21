package apitest

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/syssam/velox"
	"github.com/syssam/velox/internal/fakeconn"
	"github.com/syssam/velox/internal/testmodel"
)

// TestGetOrCreateLostRowIsNotDenied: the insert kept an existing row, and
// the second read finds none, with no policy that could hide it: the row was
// deleted in between, or, under PostgreSQL's REPEATABLE READ or
// SERIALIZABLE, committed after this transaction's snapshot. That is a race
// to run again, not a denial; it was reported as a *PolicyError.
func TestGetOrCreateLostRowIsNotDenied(t *testing.T) {
	e := &fakeconn.Exec{} // every read finds nothing; the insert affects no row
	db := openFake(velox.SQLite, e).WithoutPolicy("velox tests")
	inv := testmodel.Invoice{ID: 5, OrgID: 1, Number: "N"}
	created, err := db.Insert(&inv).OnConflict(testmodel.Invoices.ID).GetOrCreate(ctx)
	if created || err == nil || errors.Is(err, velox.ErrDenied) || !errors.Is(err, velox.ErrNotFound) {
		t.Fatalf("GetOrCreate() = %v, %v; want ErrNotFound, not ErrDenied; sent %q", created, err, e.Log)
	}
}

// gcCode has a nullable unique key column that a hook fills, for
// TestGetOrCreateKeyFilledByAHook.
type gcCode struct {
	ID    int64
	OrgID *int64
	Name  string
}

var gcCodes = struct {
	ID    velox.NumberCol[gcCode, int64]
	OrgID velox.NullNumberCol[gcCode, int64]
	Name  velox.StringCol[gcCode, string]
}{velox.NumberCol[gcCode, int64]{I: 0}, velox.NullNumberCol[gcCode, int64]{I: 1}, velox.StringCol[gcCode, string]{I: 2}}

var gcCodeMeta velox.MetaOnce[gcCode]

func (*gcCode) VeloxMeta() *velox.Meta[gcCode] { return gcCodeMeta.Load(gcCodeDescriptor) }

func (*gcCode) VeloxKey(int64) {}

func gcCodeDescriptor() velox.Descriptor[gcCode] {
	return velox.Descriptor[gcCode]{
		Table:      "gc_codes",
		Columns:    []velox.ColumnDescriptor{{Field: "ID", Name: "id"}, {Field: "OrgID", Name: "org_id"}, {Field: "Name", Name: "name"}},
		PrimaryKey: []int{0},
		Indexes:    []velox.IndexInfo{{Columns: []int{1, 2}, Unique: true}},
		FieldPtr:   func(x *gcCode, i int) any { return [...]any{&x.ID, &x.OrgID, &x.Name}[i] },
	}
}

// TestGetOrCreateKeyFilledByAHook: a key column a hook fills, as a scope
// fills org_id, holds NULL before the hooks run. The first read was refused
// for it, though the hooks were about to give it a value; the read after the
// insert takes the values as the hooks left them.
func TestGetOrCreateKeyFilledByAHook(t *testing.T) {
	raw, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	exec(t, raw, `CREATE TABLE gc_codes (id INTEGER PRIMARY KEY, org_id INTEGER, name TEXT NOT NULL, UNIQUE (org_id, name))`)
	exec(t, raw, `INSERT INTO gc_codes (id, org_id, name) VALUES (1, 7, 'a')`)
	db := velox.Open(velox.SQLite, raw, velox.WithHooks[gcCode](velox.Before(func(_ context.Context, m *velox.Mutation) error {
		return m.Set("org_id", int64(7))
	}, velox.OpInsert)))
	c := gcCode{Name: "a"}
	created, err := db.Insert(&c).OnConflict(gcCodes.OrgID, gcCodes.Name).GetOrCreate(ctx)
	if err != nil || created || c.ID != 1 {
		t.Fatalf("an existing row: GetOrCreate() = %v, %v, row %+v; want the row of id 1", created, err, c)
	}
	c = gcCode{Name: "b"}
	created, err = db.Insert(&c).OnConflict(gcCodes.OrgID, gcCodes.Name).GetOrCreate(ctx)
	if err != nil || !created || c.OrgID == nil || *c.OrgID != 7 {
		t.Fatalf("a new row: GetOrCreate() = %v, %v, row %+v; want it inserted in org 7", created, err, c)
	}
}

// TestGetOrCreateKeyLeftNullByTheHooks: a key column that holds NULL once
// the hooks have run fails before the insert is sent, as it does with no
// hook: NULL matches no row, so the insert would add one every time.
func TestGetOrCreateKeyLeftNullByTheHooks(t *testing.T) {
	e := &fakeconn.Exec{}
	pass := velox.Before(func(context.Context, *velox.Mutation) error { return nil }, velox.OpInsert)
	db := openFake(velox.SQLite, e, velox.WithHooks[gcCode](pass))
	c := gcCode{Name: "a"}
	created, err := db.Insert(&c).OnConflict(gcCodes.OrgID, gcCodes.Name).GetOrCreate(ctx)
	if err == nil || created || !strings.Contains(err.Error(), "holds NULL") || e.Calls != 0 {
		t.Fatalf("GetOrCreate() = %v, %v, sent %q; want the NULL error and nothing sent", created, err, e.Log)
	}
}
